import { defineStore } from 'pinia';
import { computed, ref } from 'vue';
import {
  apiClient,
  audioStreamUrl,
  normalizeSnapshot,
  normalizeWorkload,
  peaksUrl,
  type AudioTrackDTO,
  type CueDTO,
  type ProjectDTO,
  type ProjectSnapshotDTO,
  type SubtitleStyle,
  type WorkloadReport,
} from '../api/client';
import { decodePeaksBinary, type PeakFile } from '../audio/peaks';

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
  const localSyncplayFileName = ref('');
  const localSyncplayFingerprint = ref('');

  const projectId = computed(() => snapshot.value?.project.id || '');
  const durationSec = computed(() => Math.max(10, (snapshot.value?.project.duration_ms || 75000) / 1000));
  const activeSubtitleStyle = computed<SubtitleStyle | null>(() => {
    const styles = snapshot.value?.subtitle_styles || [];
    const active = styles.find((s) => s.is_active) || styles[0];
    return active?.style || null;
  });

  async function fetchProjectsList(): Promise<void> {
    const { data } = await apiClient.GET('/api/projects');
    projectsList.value = data?.projects || [];
  }

  async function openProject(id: string): Promise<void> {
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
      resolveDefaultVideoSource();
    } catch (e) {
      error.value = e instanceof Error ? e.message : 'Ошибка загрузки';
    } finally {
      loading.value = false;
    }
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

  async function loadAllPeaks(): Promise<void> {
    if (!snapshot.value) return;
    const pid = snapshot.value.project.id;
    for (const tr of snapshot.value.audio_tracks) {
      if (!tr.peaks_rel_path || peaksCache.value[tr.peaks_rel_path]) continue;
      try {
        const res = await fetch(peaksUrl(pid, tr.peaks_rel_path));
        if (!res.ok) continue;
        const buf = await res.arrayBuffer();
        peaksCache.value = {
          ...peaksCache.value,
          [tr.peaks_rel_path]: decodePeaksBinary(buf),
        };
      } catch {
        // Ignore single peak load error
      }
    }
  }

  function resolveDefaultVideoSource(): void {
    if (!snapshot.value) return;
    const assets = snapshot.value.media_assets || [];
    const online = assets.find((a) => a.kind === 'online_stream');
    if (online) {
      activeVideoUrl.value = online.rel_path;
      activeVideoKind.value = online.rel_path.includes('.m3u8') ? 'hls' : 'mp4';
      return;
    }
    const localVideo = assets.find((a) => a.kind === 'original_video');
    if (localVideo) {
      // Check if an HLS playlist is already active or fall back to Range asset streaming
      activeVideoUrl.value = `/api/projects/${encodeURIComponent(snapshot.value.project.id)}/media/assets/${encodeURIComponent(localVideo.id)}/stream`;
      activeVideoKind.value = 'mp4';
      return;
    }
    activeVideoUrl.value = '';
    activeVideoKind.value = '';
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
    localSyncplayFileName,
    localSyncplayFingerprint,
    projectId,
    durationSec,
    activeSubtitleStyle,
    fetchProjectsList,
    openProject,
    ensureInitialProject,
    createDemoProject,
    createNewProject,
    deleteProject,
    applySnapshot,
    refreshWorkload,
    loadAllPeaks,
    resolveDefaultVideoSource,
    startHlsStream,
    updateCue,
    updateTrack,
    trackStreamUrl,
  };
});
