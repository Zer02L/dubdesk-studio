import { computed, ref, type ComputedRef, type Ref } from 'vue';
import {
  apiClient,
  audioStreamUrl,
  normalizeCharacterDTO,
  normalizeSnapshot,
  uploadCueTakeMultipart,
  type AudioTrackDTO,
  type CharacterDTO,
  type CueDTO,
  type ProjectSnapshotDTO,
  type SubtitleStyle,
  type SubtitleStyleRecordDTO,
} from '../../api/client';

export function useProjectMutations(deps: {
  snapshot: Ref<ProjectSnapshotDTO | null>;
  projectId: ComputedRef<string>;
  selectedCueId: Ref<string | null>;
  applySnapshot: (data: ProjectSnapshotDTO) => void;
  refreshWorkload: () => Promise<void>;
  refreshProjectSnapshot: () => Promise<void>;
  openProject: (id: string, opts?: { preserveVideo?: boolean }) => Promise<void>;
  fetchProjectsList: () => Promise<void>;
}) {
  const {
    snapshot,
    projectId,
    selectedCueId,
    applySnapshot,
    refreshWorkload,
    refreshProjectSnapshot,
    openProject,
    fetchProjectsList,
  } = deps;

  const previewSubtitleStyle = ref<SubtitleStyle | null>(null);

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
      subtitle_styles: snapshot.value.subtitle_styles.map((s) => (s.id === updated.id ? updated : s)),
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

  async function patchActiveSubtitleStyle(patch: Partial<SubtitleStyle>): Promise<boolean> {
    const styles = snapshot.value?.subtitle_styles || [];
    const active = styles.find((s) => s.is_active) || styles[0];
    if (!active || !projectId.value) return false;
    const nextStyle: SubtitleStyle = { ...active.style, ...patch };
    setPreviewSubtitleStyle(nextStyle);
    const { data, error: apiErr } = await apiClient.PATCH('/api/subtitle-styles/{styleId}', {
      params: { path: { styleId: active.id } },
      body: {
        name: active.name,
        style: nextStyle,
      },
    });
    if (apiErr || !data) return false;
    updateSubtitleStyleLocal(data);
    setPreviewSubtitleStyle(null);
    return true;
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

  const sessionCueShiftMs = ref(0);
  let shiftInFlight = false;
  let queuedShiftDeltaMs = 0;

  function resetSessionCueShift(): void {
    sessionCueShiftMs.value = 0;
  }

  async function drainCueShiftQueue(): Promise<void> {
    if (shiftInFlight || queuedShiftDeltaMs === 0) return;
    shiftInFlight = true;
    try {
      while (queuedShiftDeltaMs !== 0) {
        const batch = queuedShiftDeltaMs;
        queuedShiftDeltaMs = 0;
        if (!projectId.value) continue;
        const { data, error: apiErr } = await apiClient.POST('/api/projects/{id}/cues/shift', {
          params: { path: { id: projectId.value } },
          body: { delta_ms: batch },
        });
        if (apiErr || !data) {
          const failedDelta = batch + queuedShiftDeltaMs;
          queuedShiftDeltaMs = 0;
          sessionCueShiftMs.value -= failedDelta;
          await refreshProjectSnapshot();
          throw new Error('Не удалось сдвинуть тайминги');
        }
        if (queuedShiftDeltaMs === 0) {
          applySnapshot(normalizeSnapshot(data));
          await refreshWorkload();
        }
      }
    } finally {
      shiftInFlight = false;
    }
  }

  async function shiftAllCues(deltaMs: number): Promise<void> {
    const step = Math.round(deltaMs);
    if (!projectId.value || step === 0) return;
    sessionCueShiftMs.value += step;
    if (snapshot.value) {
      snapshot.value = {
        ...snapshot.value,
        cues: snapshot.value.cues.map((c) => {
          const nextStart = Math.max(0, c.start_ms + step);
          const nextEnd = Math.max(nextStart + 100, c.end_ms + step);
          return { ...c, start_ms: nextStart, end_ms: nextEnd };
        }),
      };
    }
    queuedShiftDeltaMs += step;
    await drainCueShiftQueue();
  }

  async function resetCueShift(): Promise<void> {
    if (sessionCueShiftMs.value === 0) return;
    await shiftAllCues(-sessionCueShiftMs.value);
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
    const { data, error: apiErr } = await apiClient.POST('/api/projects/{id}/catalog/import-best-subtitles', {
      params: { path: { id: projectId.value } },
      body: query,
    });
    if (apiErr || !data) {
      throw new Error('Подходящие RU/EN субтитры не найдены');
    }
    applySnapshot(normalizeSnapshot(data.snapshot));
    resetSessionCueShift();
    await refreshWorkload();
    return data;
  }

  async function importSubtitlesFromUrl(url: string, asSecondary = false): Promise<boolean> {
    if (!projectId.value) throw new Error('Нет активного проекта');
    const { data, error } = await apiClient.POST('/api/projects/{id}/catalog/import-subtitles', {
      params: { path: { id: projectId.value } },
      body: { url, as_secondary: asSecondary },
    });
    if (error || !data) return false;
    applySnapshot(normalizeSnapshot(data));
    if (!asSecondary) {
      resetSessionCueShift();
    }
    await refreshWorkload();
    return true;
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
    activeSubtitleStyle,
    setPreviewSubtitleStyle,
    updateSubtitleStyleLocal,
    activateSubtitleStyleLocal,
    patchActiveSubtitleStyle,
    deleteSubtitleStyle,
    updateCue,
    createCueAt,
    duplicateCue,
    deleteCue,
    updateProjectMeta,
    batchCreateCharacters,
    classifyGenders,
    shiftAllCues,
    sessionCueShiftMs,
    resetSessionCueShift,
    resetCueShift,
    swapCueLanguages,
    uploadCueTake,
    deleteCueTake,
    importAudioFromUrl,
    importBestSubtitles,
    importSubtitlesFromUrl,
    updateTrack,
    trackStreamUrl,
  };
}
