import { defineStore } from 'pinia';
import { computed, markRaw, ref } from 'vue';
import {
  apiClient,
  audioStreamUrl,
  normalizeCharacterDTO,
  normalizeSnapshot,
  normalizeWorkload,
  peaksUrl,
  uploadCueTakeMultipart,
  type AudioTrackDTO,
  type CharacterDTO,
  type CueDTO,
  type OnlineVideoSource,
  type ProjectDTO,
  type ProjectSnapshotDTO,
  type SubtitleStyle,
  type SubtitleStyleRecordDTO,
  type WorkloadReport,
} from '../api/client';
import { decodePeaksBinary, type PeakFile } from '../audio/peaks';
import { formatVideoSourceSite, resolveStreamKind } from '../utils/studioConstants';

/** Character IDs that actually speak in the current episode's cues. */
export function episodeCharacterIds(snapshot?: ProjectSnapshotDTO | null): Set<string> {
  const ids = new Set<string>();
  for (const cue of snapshot?.cues || []) {
    if (cue.character_id) ids.add(cue.character_id);
  }
  return ids;
}

/** Cast scoped to the current episode — whole-title extras are excluded. */
export function charactersInCurrentEpisode(snapshot?: ProjectSnapshotDTO | null): CharacterDTO[] {
  const ids = episodeCharacterIds(snapshot);
  return (snapshot?.characters || []).filter((ch) => ids.has(ch.id));
}

export const useProjectStore = defineStore('project', () => {
  const projectsList = ref<ProjectDTO[]>([]);
  const snapshot = ref<ProjectSnapshotDTO | null>(null);
  const workload = ref<WorkloadReport | null>(null);
  const peaksCache = ref<Record<string, PeakFile>>({});
  const selectedCueId = ref<string | null>(null);
  const loading = ref(false);
  const error = ref('');

  // Active video stream source (resolved from HLS proxy, online URL, or local Syncplay ObjectURL)
  const activeVideoUrl = ref<string>('');
  const activeVideoKind = ref<'hls' | 'mp4' | 'syncplay' | ''>('');
  const activeVideoLabel = ref<string>('');
  const activeVideoSourceSite = ref<string>('');
  const activeVideoProxyRequired = ref<boolean>(false);
  const localSyncplayFileName = ref('');
  const localSyncplayFingerprint = ref('');
  const mediaDurationSec = ref(0);
  const catalogLoading = ref(false);
  const catalogLoadingStatus = ref('');
  const catalogVideoSources = ref<OnlineVideoSource[]>([]);
  const catalogVideoCursor = ref(0);
  const previewSubtitleStyle = ref<SubtitleStyle | null>(null);

  const projectId = computed(() => snapshot.value?.project.id || '');
  const durationSec = computed(() => {
    if (mediaDurationSec.value > 0) return Math.max(0.1, mediaDurationSec.value);
    return Math.max(10, (snapshot.value?.project.duration_ms || 75000) / 1000);
  });
  const activeSubtitleStyle = computed<SubtitleStyle | null>(() => {
    if (previewSubtitleStyle.value) return previewSubtitleStyle.value;
    const styles = snapshot.value?.subtitle_styles || [];
    const active = styles.find((s) => s.is_active) || styles[0];
    return active?.style || null;
  });

  function setPreviewSubtitleStyle(style: SubtitleStyle | null): void {
    previewSubtitleStyle.value = style ? { ...style } : null;
  }

  function updateSubtitleStyleLocal(updated: SubtitleStyleRecordDTO): void {
    if (!snapshot.value) return;
    snapshot.value = {
      ...snapshot.value,
      subtitle_styles: snapshot.value.subtitle_styles.map((s) =>
        s.id === updated.id ? updated : s
      ),
    };
  }

  function activateSubtitleStyleLocal(styleId: string): void {
    if (!snapshot.value) return;
    previewSubtitleStyle.value = null;
    snapshot.value = {
      ...snapshot.value,
      subtitle_styles: snapshot.value.subtitle_styles.map((s) => ({
        ...s,
        is_active: s.id === styleId,
      })),
    };
  }

  async function fetchProjectsList(): Promise<void> {
    const { data } = await apiClient.GET('/api/projects');
    projectsList.value = data?.projects || [];
  }

  async function openProject(id: string, opts?: { preserveVideo?: boolean }): Promise<void> {
    const isSameProject = snapshot.value?.project.id === id;
    if (!isSameProject) {
      previewSubtitleStyle.value = null;
    }
    loading.value = true;
    error.value = '';
    try {
      const { data, error: apiErr } = await apiClient.GET('/api/projects/{id}', {
        params: { path: { id } },
      });
      if (apiErr || !data) {
        error.value = 'Не удалось загрузить проект';
        return;
      }
      applySnapshot(normalizeSnapshot(data));
      await refreshWorkload();
      void loadAllPeaks();
      if (!isSameProject || (!opts?.preserveVideo && !activeVideoUrl.value)) {
        resolveDefaultVideoSource();
      }
    } catch (e) {
      error.value = e instanceof Error ? e.message : 'Ошибка загрузки';
    } finally {
      loading.value = false;
    }
  }

  async function refreshProjectSnapshot(): Promise<void> {
    if (!projectId.value) return;
    await openProject(projectId.value, { preserveVideo: true });
  }

  async function ensureInitialProject(): Promise<void> {
    loading.value = true;
    error.value = '';
    try {
      await fetchProjectsList();
      if (projectsList.value.length > 0) {
        await openProject(projectsList.value[0].id);
      } else {
        await createDemoProject();
      }
    } catch (e) {
      error.value = e instanceof Error ? e.message : 'Ошибка инициализации студии';
    } finally {
      loading.value = false;
    }
  }

  async function createDemoProject(): Promise<void> {
    loading.value = true;
    error.value = '';
    try {
      const { data, error: apiErr } = await apiClient.POST('/api/projects/demo');
      if (apiErr || !data) {
        error.value = 'Не удалось создать демо-проект';
        return;
      }
      applySnapshot(normalizeSnapshot(data));
      await fetchProjectsList();
      await refreshWorkload();
    } finally {
      loading.value = false;
    }
  }

  async function createNewProject(titleRu: string, titleEn = ''): Promise<void> {
    const { data, error: apiErr } = await apiClient.POST('/api/projects', {
      body: { title_ru: titleRu, title_en: titleEn },
    });
    if (apiErr || !data) {
      throw new Error('Ошибка создания проекта');
    }
    applySnapshot(normalizeSnapshot(data));
    await fetchProjectsList();
    await refreshWorkload();
  }

  async function deleteProject(id: string): Promise<void> {
    const { error: apiErr } = await apiClient.DELETE('/api/projects/{id}', {
      params: { path: { id } },
    });
    if (apiErr) {
      throw new Error('Не удалось удалить проект');
    }
    await fetchProjectsList();
    if (projectId.value === id) {
      if (projectsList.value.length > 0) {
        await openProject(projectsList.value[0].id);
      } else {
        snapshot.value = null;
        workload.value = null;
        activeVideoUrl.value = '';
        activeVideoKind.value = '';
        activeVideoLabel.value = '';
        activeVideoSourceSite.value = '';
        mediaDurationSec.value = 0;
        selectedCueId.value = null;
      }
    }
  }

  function applySnapshot(data: ProjectSnapshotDTO): void {
    snapshot.value = data;
    if (selectedCueId.value && !data.cues.some((c) => c.id === selectedCueId.value)) {
      selectedCueId.value = null;
    }
  }

  async function refreshWorkload(): Promise<void> {
    if (!projectId.value) return;
    const { data } = await apiClient.GET('/api/projects/{id}/casting/workload', {
      params: { path: { id: projectId.value } },
    });
    if (data) {
      workload.value = normalizeWorkload(data);
    }
  }

  const peaksInFlight = new Set<string>();

  async function loadAllPeaks(): Promise<void> {
    const snap = snapshot.value;
    if (!snap) return;
    const pid = snap.project.id;

    const pending: string[] = [];
    const seen = new Set<string>();
    for (const tr of snap.audio_tracks) {
      const rel = tr.peaks_rel_path;
      if (!rel || seen.has(rel) || peaksCache.value[rel]) continue;
      const key = `${pid}::${rel}`;
      if (peaksInFlight.has(key)) continue;
      seen.add(rel);
      peaksInFlight.add(key);
      pending.push(rel);
    }
    if (!pending.length) return;

    const loaded: Record<string, PeakFile> = {};
    let cursor = 0;
    const workers = Array.from({ length: Math.min(4, pending.length) }, async () => {
      while (cursor < pending.length) {
        const rel = pending[cursor++];
        const key = `${pid}::${rel}`;
        try {
          const res = await fetch(peaksUrl(pid, rel));
          if (!res.ok) continue;
          const buf = await res.arrayBuffer();
          loaded[rel] = markRaw(decodePeaksBinary(buf));
        } catch {
          // Ignore single peak load error
        } finally {
          peaksInFlight.delete(key);
        }
      }
    });

    await Promise.all(workers);
    if (Object.keys(loaded).length > 0 && snapshot.value?.project.id === pid) {
      peaksCache.value = {
        ...peaksCache.value,
        ...loaded,
      };
    }
  }

  function resolveDefaultVideoSource(): void {
    mediaDurationSec.value = 0;
    if (!snapshot.value) return;
    const assets = snapshot.value.media_assets || [];
    const latest = assets.find((a) => a.kind === 'online_stream' || a.kind === 'original_video');
    if (latest?.kind === 'online_stream') {
      let parsed: { kind?: string; label?: string; source_site?: string; proxy_required?: boolean } = {};
      if (latest.codec_info_json) {
        try {
          parsed = JSON.parse(latest.codec_info_json) as {
            kind?: string;
            label?: string;
            source_site?: string;
            proxy_required?: boolean;
          };
        } catch {
          parsed = {};
        }
      }
      if (parsed.kind === 'mkv') {
        activeVideoUrl.value = '';
        activeVideoKind.value = 'hls';
        activeVideoLabel.value = parsed.label || 'Онлайн-поток (HLS)';
        activeVideoSourceSite.value = formatVideoSourceSite(undefined, parsed.source_site, latest.rel_path);
        activeVideoProxyRequired.value = false;
        void startHlsStream(0, 0, false);
        return;
      }
      activeVideoUrl.value = latest.rel_path;
      activeVideoKind.value =
        parsed.kind === 'hls' || parsed.kind === 'mp4'
          ? parsed.kind
          : latest.rel_path.toLowerCase().includes('.m3u8')
            ? 'hls'
            : 'mp4';
      activeVideoLabel.value = parsed.label || 'Онлайн-поток';
      activeVideoSourceSite.value = formatVideoSourceSite(undefined, parsed.source_site, latest.rel_path);
      activeVideoProxyRequired.value = Boolean(parsed.proxy_required);
      return;
    }
    if (latest?.kind === 'original_video') {
      // Check if an HLS playlist is already active or fall back to Range asset streaming
      activeVideoUrl.value = `/api/projects/${encodeURIComponent(snapshot.value.project.id)}/media/assets/${encodeURIComponent(latest.id)}/stream`;
      activeVideoKind.value = 'mp4';
      activeVideoLabel.value = latest.rel_path.split('/').pop() || 'Локальное видео';
      activeVideoSourceSite.value = 'Локальный файл';
      activeVideoProxyRequired.value = false;
      return;
    }
    activeVideoUrl.value = '';
    activeVideoKind.value = '';
    activeVideoLabel.value = '';
    activeVideoSourceSite.value = '';
    activeVideoProxyRequired.value = false;
  }

  function setOnlineVideoSource(
    url: string,
    kind: 'hls' | 'mp4' | 'mkv' | 'syncplay' | '' = '',
    label = '',
    proxyRequired = false,
    sourceSite = ''
  ): void {
    mediaDurationSec.value = 0;
    if (kind === 'mkv') {
      activeVideoUrl.value = '';
      activeVideoKind.value = 'hls';
    } else {
      activeVideoUrl.value = url;
      if (kind) {
        activeVideoKind.value = kind;
      } else if (!url) {
        activeVideoKind.value = '';
      } else {
        activeVideoKind.value = url.toLowerCase().includes('.m3u8') ? 'hls' : 'mp4';
      }
    }
    activeVideoLabel.value = label;
    if (!url) {
      activeVideoSourceSite.value = '';
    } else if (kind === 'syncplay') {
      activeVideoSourceSite.value = sourceSite || 'Syncplay';
    } else {
      activeVideoSourceSite.value = formatVideoSourceSite(undefined, sourceSite, url);
    }
    activeVideoProxyRequired.value = proxyRequired;
  }

  async function persistOnlineVideoSource(
    url: string,
    kind: 'hls' | 'mp4' | 'mkv' | 'syncplay' | '' = '',
    label = '',
    proxyRequired = false,
    durationMs?: number,
    sourceSite = ''
  ): Promise<void> {
    setOnlineVideoSource(url, kind, label, proxyRequired, sourceSite);
    const pid = projectId.value;
    if (!pid || !url || (!url.startsWith('https://') && !url.startsWith('http://') && !url.startsWith('/api/proxy/'))) {
      return;
    }
    try {
      const resolvedKind =
        kind === 'mkv'
          ? 'mkv'
          : activeVideoKind.value === 'hls' || activeVideoKind.value === 'mp4'
            ? activeVideoKind.value
            : undefined;
      const { data } = await apiClient.POST('/api/projects/{id}/media/attach-url', {
        params: { path: { id: pid } },
        body: {
          url,
          kind: resolvedKind,
          label: label || undefined,
          source_site: activeVideoSourceSite.value || undefined,
          proxy_required: proxyRequired,
          duration_ms: durationMs && durationMs > 0 ? Math.round(durationMs) : undefined,
        },
      });
      if (data && snapshot.value?.project.id === pid) {
        snapshot.value = {
          ...snapshot.value,
          media_assets: [data, ...snapshot.value.media_assets.filter((a) => a.id !== data.id)],
        };
      }
      if (kind === 'mkv') {
        await startHlsStream(0, 0, false);
      }
    } catch {
      // Non-fatal persistence failure: video still plays in-memory
    }
  }

  function setCatalogVideoSources(sources: OnlineVideoSource[], activeIndex = 0): void {
    catalogVideoSources.value = sources;
    catalogVideoCursor.value = activeIndex;
  }

  function tryNextCatalogVideoFallback(): OnlineVideoSource | null {
    for (let i = catalogVideoCursor.value + 1; i < catalogVideoSources.value.length; i++) {
      const cand = catalogVideoSources.value[i];
      if (cand?.stream_url && cand.stream_url !== activeVideoUrl.value) {
        catalogVideoCursor.value = i;
        const site = formatVideoSourceSite(cand.provider, cand.source_site, cand.stream_url);
        void persistOnlineVideoSource(
          cand.stream_url,
          resolveStreamKind(cand.stream_type),
          `${site || cand.source_label} (${cand.quality || cand.stream_type.toUpperCase()})`,
          cand.proxy_required,
          cand.duration_sec ? cand.duration_sec * 1000 : undefined,
          site
        );
        return cand;
      }
    }
    return null;
  }

  async function startHlsStream(audioTrackIndex = 0, startSec = 0, lowBitrate720p = false): Promise<void> {
    if (!projectId.value) return;
    const { data } = await apiClient.POST('/api/projects/{id}/media/hls/start', {
      params: { path: { id: projectId.value } },
      body: { audio_track_index: audioTrackIndex, start_sec: startSec, low_bitrate_720p: lowBitrate720p },
    });
    if (data?.playlist_url) {
      activeVideoUrl.value = `${data.playlist_url}?v=${Date.now()}`;
      activeVideoKind.value = 'hls';
    }
  }

  async function updateCue(cueId: string, patch: Partial<CueDTO>): Promise<void> {
    const { data } = await apiClient.PATCH('/api/cues/{cueId}', {
      params: { path: { cueId } },
      body: {
        character_id: patch.character_id,
        start_ms: patch.start_ms,
        end_ms: patch.end_ms,
        text: patch.text,
        secondary_text: patch.secondary_text,
        status: patch.status,
        active_take_id: patch.active_take_id,
        review_note: patch.review_note,
      },
    });
    if (data && snapshot.value) {
      const normalizedCue: CueDTO = { ...data, takes: data.takes || [] };
      snapshot.value = {
        ...snapshot.value,
        cues: snapshot.value.cues.map((c) => (c.id === cueId ? normalizedCue : c)),
      };
      await refreshWorkload();
    }
  }

  async function createCueAt(
    startMs: number,
    opts?: {
      characterId?: string;
      durationMs?: number;
      text?: string;
      secondaryText?: string;
    }
  ): Promise<CueDTO | null> {
    if (!projectId.value) return null;
    const safeStart = Math.max(0, Math.round(startMs));
    const safeDur = Math.max(150, Math.round(opts?.durationMs ?? 2500));
    const characterId = opts?.characterId ?? snapshot.value?.characters[0]?.id ?? '';
    const { data, error: apiErr } = await apiClient.POST('/api/projects/{id}/cues', {
      params: { path: { id: projectId.value } },
      body: {
        character_id: characterId,
        start_ms: safeStart,
        end_ms: safeStart + safeDur,
        text: opts?.text ?? 'Новая реплика',
        secondary_text: opts?.secondaryText,
      },
    });
    if (apiErr || !data) return null;
    await refreshProjectSnapshot();
    selectedCueId.value = data.id;
    return { ...data, takes: data.takes || [] };
  }

  async function duplicateCue(cueId: string): Promise<CueDTO | null> {
    const cue = snapshot.value?.cues.find((c) => c.id === cueId);
    if (!cue) return null;
    const dur = Math.max(400, cue.end_ms - cue.start_ms);
    return createCueAt(cue.end_ms + 100, {
      characterId: cue.character_id || '',
      durationMs: dur,
      text: cue.text,
      secondaryText: cue.secondary_text,
    });
  }

  async function deleteCue(cueId: string): Promise<boolean> {
    if (!projectId.value) return false;
    const { error: apiErr } = await apiClient.DELETE('/api/cues/{cueId}', {
      params: { path: { cueId } },
    });
    if (apiErr) return false;
    if (selectedCueId.value === cueId) {
      selectedCueId.value = null;
    }
    await refreshProjectSnapshot();
    return true;
  }

  async function updateProjectMeta(patch: {
    title_ru?: string;
    title_en?: string;
    duration_ms?: number;
    mal_id?: number;
    imdb_id?: string;
    anilibria_id?: number;
    anidb_id?: number;
    season?: number;
    episode_num?: number;
    episode_title?: string;
    poster_url?: string;
    media_type?: 'anime' | 'series' | 'movie';
  }): Promise<void> {
    if (!projectId.value) return;
    const { data } = await apiClient.PATCH('/api/projects/{id}', {
      params: { path: { id: projectId.value } },
      body: patch,
    });
    if (data) {
      applySnapshot(normalizeSnapshot(data));
      await fetchProjectsList();
    }
  }

  async function batchCreateCharacters(
    characters: Array<{
      name: string;
      role?: string;
      gender?: string;
      actor_id?: string;
      color_hex?: string;
      note?: string;
      avatar_url?: string;
      aliases?: string[];
    }>,
    replace = false
  ): Promise<CharacterDTO[]> {
    if (!projectId.value || characters.length === 0) return [];
    const { data, error: apiErr } = await apiClient.POST('/api/projects/{id}/characters/batch', {
      params: { path: { id: projectId.value } },
      body: { characters, replace },
    });
    if (apiErr || !data) {
      throw new Error('Не удалось импортировать персонажей');
    }
    const list = (data.characters || []).map(normalizeCharacterDTO);
    if (snapshot.value) {
      snapshot.value = { ...snapshot.value, characters: list };
      await refreshWorkload();
    }
    return list;
  }

  async function classifyGenders(forceRedetect = false): Promise<{
    male_count: number;
    female_count: number;
    neutral_count: number;
  }> {
    if (!projectId.value) return { male_count: 0, female_count: 0, neutral_count: 0 };
    const { data, error: apiErr } = await apiClient.POST('/api/projects/{id}/casting/classify-genders', {
      params: { path: { id: projectId.value } },
      body: { force_redetect: forceRedetect },
    });
    if (apiErr || !data) {
      throw new Error('Ошибка автоопределения пола');
    }
    if (snapshot.value) {
      snapshot.value = {
        ...snapshot.value,
        characters: (data.characters || []).map(normalizeCharacterDTO),
      };
      await refreshWorkload();
    }
    return {
      male_count: data.male_count,
      female_count: data.female_count,
      neutral_count: data.neutral_count,
    };
  }

  async function shiftAllCues(deltaMs: number): Promise<void> {
    if (!projectId.value || deltaMs === 0) return;
    const { data, error: apiErr } = await apiClient.POST('/api/projects/{id}/cues/shift', {
      params: { path: { id: projectId.value } },
      body: { delta_ms: Math.round(deltaMs) },
    });
    if (apiErr || !data) {
      throw new Error('Не удалось сдвинуть тайминги');
    }
    applySnapshot(normalizeSnapshot(data));
    await refreshWorkload();
  }

  async function swapCueLanguages(): Promise<void> {
    if (!projectId.value) return;
    const { data, error: apiErr } = await apiClient.POST('/api/projects/{id}/cues/swap-languages', {
      params: { path: { id: projectId.value } },
    });
    if (apiErr || !data) {
      throw new Error('Не удалось поменять языки реплик');
    }
    applySnapshot(normalizeSnapshot(data));
  }

  async function uploadCueTake(
    cueId: string,
    file: Blob | File,
    opts: { actorId?: string; startOffsetMs?: number; filename?: string } = {}
  ): Promise<CueDTO> {
    const updatedCue = await uploadCueTakeMultipart(cueId, file, opts);
    if (snapshot.value) {
      snapshot.value = {
        ...snapshot.value,
        cues: snapshot.value.cues.map((c) => (c.id === cueId ? updatedCue : c)),
      };
      await refreshWorkload();
    }
    return updatedCue;
  }

  async function deleteCueTake(cueId: string, takeId: string): Promise<void> {
    const { data, error: apiErr } = await apiClient.DELETE('/api/cues/{cueId}/takes/{takeId}', {
      params: { path: { cueId, takeId } },
    });
    if (apiErr || !data) {
      throw new Error('Не удалось удалить дубль');
    }
    const normalized: CueDTO = { ...data, takes: data.takes || [] };
    if (snapshot.value) {
      snapshot.value = {
        ...snapshot.value,
        cues: snapshot.value.cues.map((c) => (c.id === cueId ? normalized : c)),
      };
      await refreshWorkload();
    }
  }

  async function deleteSubtitleStyle(styleId: string): Promise<void> {
    const { error: apiErr } = await apiClient.DELETE('/api/subtitle-styles/{styleId}', {
      params: { path: { styleId } },
    });
    if (apiErr) {
      throw new Error('Нельзя удалить встроенный стиль');
    }
    if (snapshot.value) {
      snapshot.value = {
        ...snapshot.value,
        subtitle_styles: snapshot.value.subtitle_styles.filter((s) => s.id !== styleId),
      };
    }
  }

  async function importAudioFromUrl(payload: {
    url: string;
    name?: string;
    source?: string;
    kind?: string;
    actor_id?: string;
    start_ms?: number;
  }): Promise<AudioTrackDTO> {
    if (!projectId.value) throw new Error('Нет активного проекта');
    const { data, error: apiErr } = await apiClient.POST('/api/projects/{id}/audio/import-url', {
      params: { path: { id: projectId.value } },
      body: payload,
    });
    if (apiErr || !data) {
      throw new Error('Не удалось импортировать аудио по ссылке');
    }
    await openProject(projectId.value);
    return data;
  }

  async function importBestSubtitles(query: {
    title?: string;
    title_en?: string;
    title_ru?: string;
    imdb_id?: string;
    type?: string;
    mal_id?: number;
    anilibria_id?: number;
    season?: number;
    episode?: number;
    video_duration_ms?: number;
    video_filename?: string;
  }) {
    if (!projectId.value) throw new Error('Нет активного проекта');
    const { data, error: apiErr } = await apiClient.POST(
      '/api/projects/{id}/catalog/import-best-subtitles',
      {
        params: { path: { id: projectId.value } },
        body: query,
      }
    );
    if (apiErr || !data) {
      throw new Error('Подходящие RU/EN субтитры не найдены');
    }
    applySnapshot(normalizeSnapshot(data.snapshot));
    await refreshWorkload();
    return data;
  }

  async function updateTrack(trackId: string, patch: Partial<AudioTrackDTO>): Promise<void> {
    const { data } = await apiClient.PATCH('/api/audio-tracks/{trackId}', {
      params: { path: { trackId } },
      body: {
        name: patch.name,
        actor_id: patch.actor_id,
        start_ms: patch.start_ms,
        offset_ms: patch.offset_ms,
        volume: patch.volume,
        muted: patch.muted,
        solo: patch.solo,
        color_hex: patch.color_hex,
      },
    });
    if (data && snapshot.value) {
      snapshot.value = {
        ...snapshot.value,
        audio_tracks: snapshot.value.audio_tracks.map((t) => (t.id === trackId ? data : t)),
      };
    }
  }

  function trackStreamUrl(tr: AudioTrackDTO): string {
    const rel = tr.opus_rel_path || tr.wav_rel_path;
    return audioStreamUrl(projectId.value, rel);
  }

  return {
    projectsList,
    snapshot,
    workload,
    peaksCache,
    selectedCueId,
    loading,
    error,
    activeVideoUrl,
    activeVideoKind,
    activeVideoLabel,
    activeVideoSourceSite,
    activeVideoProxyRequired,
    localSyncplayFileName,
    localSyncplayFingerprint,
    mediaDurationSec,
    catalogLoading,
    catalogLoadingStatus,
    catalogVideoSources,
    catalogVideoCursor,
    projectId,
    durationSec,
    activeSubtitleStyle,
    fetchProjectsList,
    openProject,
    refreshProjectSnapshot,
    ensureInitialProject,
    createDemoProject,
    createNewProject,
    deleteProject,
    applySnapshot,
    refreshWorkload,
    loadAllPeaks,
    resolveDefaultVideoSource,
    setOnlineVideoSource,
    persistOnlineVideoSource,
    setCatalogVideoSources,
    tryNextCatalogVideoFallback,
    startHlsStream,
    setPreviewSubtitleStyle,
    updateSubtitleStyleLocal,
    activateSubtitleStyleLocal,
    updateCue,
    createCueAt,
    duplicateCue,
    deleteCue,
    updateTrack,
    updateProjectMeta,
    batchCreateCharacters,
    classifyGenders,
    shiftAllCues,
    swapCueLanguages,
    uploadCueTake,
    deleteCueTake,
    deleteSubtitleStyle,
    importAudioFromUrl,
    importBestSubtitles,
    trackStreamUrl,
  };
});
