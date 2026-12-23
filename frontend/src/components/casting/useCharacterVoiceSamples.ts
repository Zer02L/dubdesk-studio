import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { characterVoiceSampleUrl } from '../../api/client';
import { useCatalogStore } from '../../stores/catalog';
import { useProjectStore } from '../../stores/project';
import { useSystemStore } from '../../stores/system';
import { useToastStore } from '../../stores/toast';

interface CachedVoiceSample {
  blobUrl: string;
  cueId: string;
  startMs: number;
  durationMs: number;
  total: number;
  index: number;
}

interface ActiveSampleMeta {
  charId: string;
  charName: string;
  cueId: string;
  index: number;
  total: number;
  startMs: number;
  durationMs: number;
  text: string;
}

export function useCharacterVoiceSamples() {
  const projectStore = useProjectStore();
  const catalogStore = useCatalogStore();
  const systemStore = useSystemStore();
  const toastStore = useToastStore();

  const playingCharId = ref<string | null>(null);
  const loadingCharId = ref<string | null>(null);
  const activeIndexByChar = ref<Record<string, number>>({});
  const totalByChar = ref<Record<string, number>>({});
  const activeSampleMeta = ref<ActiveSampleMeta | null>(null);
  const progress = ref(0);
  const batchState = ref({
    active: false,
    done: 0,
    total: 0,
    failed: 0,
  });

  const blobCache = new Map<string, CachedVoiceSample>();
  let fetchAbort: AbortController | null = null;
  let batchAbort: AbortController | null = null;
  let playSeq = 0;

  const hasVideoSource = computed(() => {
    if (projectStore.activeVideoUrl) return true;
    const assets = projectStore.snapshot?.media_assets || [];
    return assets.some((a) => a.kind === 'original_video' || a.kind === 'online_stream');
  });

  const videoLoading = computed(() => catalogStore.episodePrep?.videoStatus === 'loading');

  const subtitlesUnattributed = computed(() => Boolean(projectStore.snapshot?.subtitles_unattributed));
  const subtitlesLegacyGuessed = computed(() => Boolean(projectStore.snapshot?.subtitles_legacy_guessed));

  const ffmpegAvailable = computed(() => (systemStore.health ? systemStore.health.ffmpeg.available : true));

  const canPlay = computed(() =>
    Boolean(
      projectStore.projectId &&
      hasVideoSource.value &&
      !videoLoading.value &&
      ffmpegAvailable.value &&
      !subtitlesLegacyGuessed.value
    )
  );

  const disabledReason = computed(() => {
    if (!ffmpegAvailable.value) return 'FFmpeg не найден (настройте в «Система»)';
    if (videoLoading.value) return 'Видео серии ещё загружается…';
    if (!hasVideoSource.value) return 'Сначала выберите или загрузите видео серии';
    if (subtitlesLegacyGuessed.value) {
      return 'В субтитрах нет имён персонажей (SRT) — выберите ASS с ролями или переимпортируйте субтитры';
    }
    return '';
  });

  const cacheRevision = computed(() => {
    const snap = projectStore.snapshot;
    const pid = projectStore.projectId || '';
    const assets = (snap?.media_assets || []).filter((a) => a.kind === 'original_video' || a.kind === 'online_stream');
    const latestAsset = assets.length > 0 ? assets[assets.length - 1] : null;
    const assetKey = latestAsset ? `${latestAsset.id}:${latestAsset.created_at}` : '';
    const cues = snap?.cues || [];
    const first = cues[0];
    const last = cues.length > 0 ? cues[cues.length - 1] : null;
    const cuesKey = `${cues.length}:${first?.id || ''}:${first?.start_ms ?? ''}:${first?.end_ms ?? ''}:${last?.id || ''}:${last?.start_ms ?? ''}:${last?.end_ms ?? ''}`;
    return `${pid}|${assetKey}|${projectStore.activeVideoUrl || ''}|${cuesKey}`;
  });

  const audio = typeof Audio !== 'undefined' ? new Audio() : null;
  if (audio) {
    audio.preload = 'auto';
  }

  function onTimeUpdate(): void {
    if (!audio || !audio.duration || !Number.isFinite(audio.duration) || audio.duration <= 0) {
      progress.value = 0;
      return;
    }
    progress.value = Math.max(0, Math.min(1, audio.currentTime / audio.duration));
  }

  function onEnded(): void {
    playingCharId.value = null;
    progress.value = 0;
  }

  function onPause(): void {
    if (!audio || audio.ended) return;
    if (playingCharId.value !== null && audio.paused) {
      playingCharId.value = null;
    }
  }

  function onAudioError(): void {
    if (!playingCharId.value) return;
    playingCharId.value = null;
    progress.value = 0;
    toastStore.error('Не удалось воспроизвести аудио-пример');
  }

  if (audio) {
    audio.addEventListener('timeupdate', onTimeUpdate);
    audio.addEventListener('ended', onEnded);
    audio.addEventListener('pause', onPause);
    audio.addEventListener('error', onAudioError);
  }

  function stop(): void {
    playSeq += 1;
    if (fetchAbort) {
      fetchAbort.abort();
      fetchAbort = null;
    }
    loadingCharId.value = null;
    playingCharId.value = null;
    progress.value = 0;
    if (audio) {
      audio.pause();
      audio.currentTime = 0;
    }
  }

  function revokeAllBlobs(): void {
    const revoked = new Set<string>();
    for (const entry of blobCache.values()) {
      if (!revoked.has(entry.blobUrl)) {
        URL.revokeObjectURL(entry.blobUrl);
        revoked.add(entry.blobUrl);
      }
    }
    blobCache.clear();
  }

  function cancelBatch(): void {
    if (batchAbort) {
      batchAbort.abort();
      batchAbort = null;
    }
    batchState.value = { active: false, done: 0, total: 0, failed: 0 };
  }

  function clearCache(): void {
    stop();
    cancelBatch();
    revokeAllBlobs();
    activeIndexByChar.value = {};
    totalByChar.value = {};
    activeSampleMeta.value = null;
  }

  watch(cacheRevision, (_next, prev) => {
    if (prev !== undefined) {
      clearCache();
    }
  });

  function resolveSampleMeta(charId: string, entry: CachedVoiceSample): ActiveSampleMeta {
    const ch = (projectStore.snapshot?.characters || []).find((c) => c.id === charId);
    const cue = (projectStore.snapshot?.cues || []).find((c) => c.id === entry.cueId);
    return {
      charId,
      charName: ch?.name || 'Персонаж',
      cueId: entry.cueId,
      index: entry.index,
      total: entry.total,
      startMs: entry.startMs,
      durationMs: entry.durationMs,
      text: cue?.text || '',
    };
  }

  async function fetchSampleEntry(
    projectId: string,
    charId: string,
    index: number,
    signal: AbortSignal
  ): Promise<CachedVoiceSample> {
    const key = `${charId}:${index}`;
    const existing = blobCache.get(key);
    if (existing) {
      return existing;
    }

    const url = characterVoiceSampleUrl(projectId, charId, index, cacheRevision.value);
    const res = await fetch(url, { signal });
    if (!res.ok) {
      let msg = 'Не удалось загрузить пример голоса';
      try {
        const raw = await res.text();
        const parsed = JSON.parse(raw) as { error?: string };
        if (parsed.error) msg = parsed.error;
        else if (raw.trim()) msg = raw.trim();
      } catch {
        // Ignore parse failures and keep default Russian message
      }
      throw new Error(msg);
    }

    const blob = await res.blob();
    const parsedIndex = Number.parseInt(res.headers.get('X-Voice-Sample-Index') || '', 10);
    const parsedTotal = Number.parseInt(res.headers.get('X-Voice-Sample-Total') || '', 10);
    const parsedStart = Number.parseInt(res.headers.get('X-Voice-Sample-Start-Ms') || '', 10);
    const parsedDur = Number.parseInt(res.headers.get('X-Voice-Sample-Duration-Ms') || '', 10);

    const entry: CachedVoiceSample = {
      blobUrl: URL.createObjectURL(blob),
      cueId: res.headers.get('X-Voice-Sample-Cue-Id') || '',
      startMs: Number.isFinite(parsedStart) ? parsedStart : 0,
      durationMs: Number.isFinite(parsedDur) ? parsedDur : 0,
      total: Number.isFinite(parsedTotal) && parsedTotal > 0 ? parsedTotal : 1,
      index: Number.isFinite(parsedIndex) && parsedIndex >= 0 ? parsedIndex : index,
    };

    const actualKey = `${charId}:${entry.index}`;
    const prevActual = blobCache.get(actualKey);
    if (prevActual && prevActual.blobUrl !== entry.blobUrl) {
      URL.revokeObjectURL(prevActual.blobUrl);
    }
    blobCache.set(actualKey, entry);
    totalByChar.value = { ...totalByChar.value, [charId]: entry.total };
    return entry;
  }

  async function playSample(charId: string, requestedIndex?: number): Promise<void> {
    if (!canPlay.value || !projectStore.projectId) {
      if (disabledReason.value) {
        toastStore.info(disabledReason.value);
      }
      return;
    }

    if (requestedIndex === undefined && (playingCharId.value === charId || loadingCharId.value === charId)) {
      stop();
      return;
    }

    const targetIndex = requestedIndex ?? activeIndexByChar.value[charId] ?? 0;
    stop();
    const seq = playSeq;
    const projectId = projectStore.projectId;
    const cached = blobCache.get(`${charId}:${targetIndex}`);

    let entry: CachedVoiceSample;
    if (cached) {
      entry = cached;
    } else {
      const ac = new AbortController();
      fetchAbort = ac;
      loadingCharId.value = charId;
      try {
        entry = await fetchSampleEntry(projectId, charId, targetIndex, ac.signal);
      } catch (err) {
        if ((err instanceof DOMException && err.name === 'AbortError') || ac.signal.aborted) {
          return;
        }
        toastStore.error(err instanceof Error ? err.message : 'Не удалось загрузить пример голоса');
        return;
      } finally {
        if (fetchAbort === ac) {
          fetchAbort = null;
        }
        if (seq === playSeq && loadingCharId.value === charId) {
          loadingCharId.value = null;
        }
      }
    }

    if (seq !== playSeq) return;
    activeIndexByChar.value = { ...activeIndexByChar.value, [charId]: entry.index };
    totalByChar.value = { ...totalByChar.value, [charId]: entry.total };
    activeSampleMeta.value = resolveSampleMeta(charId, entry);
    playingCharId.value = charId;
    progress.value = 0;

    if (audio) {
      audio.src = entry.blobUrl;
      audio.currentTime = 0;
      try {
        await audio.play();
      } catch {
        if (seq === playSeq) {
          playingCharId.value = null;
          progress.value = 0;
        }
      }
    }
  }

  async function cycleSample(charId: string, cueCount: number): Promise<void> {
    const total = totalByChar.value[charId] || Math.min(3, Math.max(1, cueCount));
    const current = activeIndexByChar.value[charId] ?? 0;
    const nextIdx = (current + 1) % total;
    await playSample(charId, nextIdx);
  }

  async function prepareAllSamples(charIds: string[]): Promise<void> {
    if (!canPlay.value || !projectStore.projectId) {
      if (disabledReason.value) {
        toastStore.info(disabledReason.value);
      }
      return;
    }
    const targets = charIds.filter(Boolean);
    if (targets.length === 0 || batchState.value.active) return;

    const projectId = projectStore.projectId;
    const ac = new AbortController();
    batchAbort = ac;
    batchState.value = { active: true, done: 0, total: targets.length, failed: 0 };

    let cursor = 0;
    const worker = async (): Promise<void> => {
      while (!ac.signal.aborted) {
        const idx = cursor++;
        if (idx >= targets.length) break;
        const cid = targets[idx];
        try {
          await fetchSampleEntry(projectId, cid, 0, ac.signal);
          batchState.value = {
            ...batchState.value,
            done: batchState.value.done + 1,
          };
        } catch {
          if (ac.signal.aborted) return;
          batchState.value = {
            ...batchState.value,
            done: batchState.value.done + 1,
            failed: batchState.value.failed + 1,
          };
        }
      }
    };

    try {
      await Promise.all([worker(), worker()]);
      if (!ac.signal.aborted) {
        const { done, failed } = batchState.value;
        const okCount = done - failed;
        if (failed > 0) {
          toastStore.info(`Примеры голосов: готово ${okCount} из ${done}, ошибок: ${failed}`);
        } else {
          toastStore.success(`Примеры голосов готовы (${okCount})`);
        }
      }
    } finally {
      if (batchAbort === ac) {
        batchAbort = null;
        batchState.value = { active: false, done: 0, total: 0, failed: 0 };
      }
    }
  }

  onBeforeUnmount(() => {
    clearCache();
    if (audio) {
      audio.removeEventListener('timeupdate', onTimeUpdate);
      audio.removeEventListener('ended', onEnded);
      audio.removeEventListener('pause', onPause);
      audio.removeEventListener('error', onAudioError);
    }
  });

  return {
    canPlay,
    disabledReason,
    subtitlesUnattributed,
    subtitlesLegacyGuessed,
    playingCharId,
    loadingCharId,
    activeIndexByChar,
    totalByChar,
    activeSampleMeta,
    progress,
    batchState,
    playSample,
    cycleSample,
    stop,
    prepareAllSamples,
    cancelBatch,
  };
}
