import { onBeforeUnmount, onMounted, ref, watch, type ComputedRef, type Ref } from 'vue';
import type HlsType from 'hls.js';
import type JassubType from 'jassub';
import { fontFileUrl } from '../../api/client';
import type { useProjectStore } from '../../stores/project';
import type { useToastStore } from '../../stores/toast';
import type { useTransportStore } from '../../stores/transport';
import { buildClientASS } from '../../utils/assClient';
import { effectiveVideoHeight, formatQualityLabel } from './playerQuality';

type ProjectStore = ReturnType<typeof useProjectStore>;
type ToastStore = ReturnType<typeof useToastStore>;
type TransportStore = ReturnType<typeof useTransportStore>;

interface UseVideoEnginesOptions {
  videoEl: Ref<HTMLVideoElement | null>;
  resolvedPlaybackUrl: ComputedRef<string>;
  projectStore: ProjectStore;
  toastStore: ToastStore;
  transport: TransportStore;
  onBeforeAttach: () => void;
  onStopVirtualClock: () => void;
  consumeStartPositionSec?: () => number;
}

/**
 * Selects the highest >=720p HLS level (falling back to >=480p only when no >=720p
 * level exists) and computes minAutoBitrate so ABR never drops below the active tier.
 */
export function selectPreferredHlsLevel(levels: Array<{ width?: number; height?: number; bitrate?: number }>): {
  bestLevel: number;
  minBitrate: number;
  qualifyingCount: number;
} {
  const entries = levels.map((lvl, idx) => ({
    idx,
    effH: effectiveVideoHeight(lvl.width, lvl.height),
    bitrate: lvl.bitrate || 0,
  }));

  let pool = entries.filter((e) => e.effH >= 720);
  if (pool.length === 0) {
    pool = entries.filter((e) => e.effH >= 480);
  }
  if (pool.length === 0) {
    return { bestLevel: -1, minBitrate: 0, qualifyingCount: 0 };
  }

  let best = pool[0];
  let minBitrate = 0;
  for (const item of pool) {
    if (item.effH > best.effH || (item.effH === best.effH && item.bitrate > best.bitrate)) {
      best = item;
    }
    if (item.bitrate > 0 && (minBitrate === 0 || item.bitrate < minBitrate)) {
      minBitrate = item.bitrate;
    }
  }
  return { bestLevel: best.idx, minBitrate, qualifyingCount: pool.length };
}

export interface HlsQualityOption {
  index: number;
  height: number;
  width: number;
  bitrate: number;
  label: string;
}

/**
 * Manages lazy-loaded hls.js attachment and JASSUB WebAssembly subtitle worker lifecycle
 * with monotonic epoch guards and worker reuse via renderer.setTrack().
 */
export function useVideoEngines(opts: UseVideoEnginesOptions) {
  const {
    videoEl,
    resolvedPlaybackUrl,
    projectStore,
    toastStore,
    transport,
    onBeforeAttach,
    onStopVirtualClock,
    consumeStartPositionSec,
  } = opts;

  const jassubActive = ref(false);
  const hlsLevels = ref<HlsQualityOption[]>([]);
  const selectedHlsLevel = ref(-1);
  const activeHlsHeight = ref(0);

  let hlsInstance: HlsType | null = null;
  let jassubInstance: JassubType | null = null;
  let attachEpoch = 0;
  let jassubEpoch = 0;
  let jassubTimer: ReturnType<typeof setTimeout> | null = null;
  let jassubVideoEl: HTMLVideoElement | null = null;
  let jassubFontsKey = '';
  let hlsModulePromise: Promise<(typeof import('hls.js'))['default']> | null = null;
  let jassubModulePromise: Promise<(typeof import('jassub'))['default']> | null = null;

  function loadHls(): Promise<(typeof import('hls.js'))['default']> {
    if (!hlsModulePromise) {
      hlsModulePromise = import('hls.js').then((m) => m.default);
    }
    return hlsModulePromise;
  }

  function loadJassub(): Promise<(typeof import('jassub'))['default']> {
    if (!jassubModulePromise) {
      jassubModulePromise = import('jassub').then((m) => m.default);
    }
    return jassubModulePromise;
  }

  function setHlsLevel(index: number): void {
    selectedHlsLevel.value = index;
    if (hlsInstance) {
      hlsInstance.currentLevel = index;
      if (index >= 0) {
        const lvl = hlsInstance.levels?.[index];
        if (lvl) {
          const eff = effectiveVideoHeight(lvl.width, lvl.height);
          if (eff > 0) activeHlsHeight.value = eff;
        }
      }
    }
  }

  async function attachSource(url: string, kind: string): Promise<void> {
    const epoch = ++attachEpoch;
    const v = videoEl.value;
    if (!v) return;

    onBeforeAttach();

    if (hlsInstance) {
      hlsInstance.destroy();
      hlsInstance = null;
    }
    hlsLevels.value = [];
    selectedHlsLevel.value = -1;
    activeHlsHeight.value = 0;

    if (!url) {
      v.removeAttribute('src');
      v.load();
      return;
    }

    onStopVirtualClock();
    v.volume = transport.muted ? 0 : transport.volume;
    v.muted = transport.muted;
    v.playbackRate = transport.rate;
    v.preservesPitch = true;

    if (kind === 'hls' || url.toLowerCase().includes('.m3u8')) {
      try {
        const Hls = await loadHls();
        if (epoch !== attachEpoch || videoEl.value !== v) return;
        if (Hls.isSupported()) {
          const startPosition = consumeStartPositionSec ? consumeStartPositionSec() : -1;
          const hls = new Hls({
            enableWorker: true,
            lowLatencyMode: false,
            capLevelToPlayerSize: false,
            startFragPrefetch: true,
            maxBufferLength: 20,
            maxMaxBufferLength: 60,
            backBufferLength: 30,
            manifestLoadingTimeOut: 10000,
            fragLoadingTimeOut: 15000,
            ...(startPosition > 0 ? { startPosition } : {}),
          });
          hlsInstance = hls;
          hls.on(Hls.Events.MANIFEST_PARSED, (_ev, data) => {
            if (hlsInstance !== hls) return;
            const rawLevels = data.levels || [];
            const has480Plus = rawLevels.some((lvl) => effectiveVideoHeight(lvl.width, lvl.height) >= 460);
            const seenHeights = new Map<number, HlsQualityOption>();
            for (let i = 0; i < rawLevels.length; i++) {
              const lvl = rawLevels[i];
              const eff = effectiveVideoHeight(lvl.width, lvl.height);
              if (eff <= 0 || (has480Plus && eff < 460)) continue;
              const prev = seenHeights.get(eff);
              const bitrate = lvl.bitrate || 0;
              if (!prev || bitrate > prev.bitrate) {
                seenHeights.set(eff, {
                  index: i,
                  height: eff,
                  width: lvl.width || 0,
                  bitrate,
                  label: formatQualityLabel(eff) || `${eff}p`,
                });
              }
            }
            hlsLevels.value = [...seenHeights.values()].sort((a, b) => b.height - a.height);

            const { bestLevel, minBitrate, qualifyingCount } = selectPreferredHlsLevel(rawLevels);
            if (minBitrate > 0) {
              hls.config.minAutoBitrate = minBitrate;
            }
            if (bestLevel >= 0) {
              hls.startLevel = bestLevel;
              activeHlsHeight.value = rawLevels[bestLevel]?.height || 0;
              if (qualifyingCount > 1 && minBitrate > 0) {
                hls.nextAutoLevel = bestLevel;
              } else {
                hls.currentLevel = bestLevel;
                selectedHlsLevel.value = bestLevel;
              }
            }
          });
          hls.on(Hls.Events.LEVEL_SWITCHED, (_ev, data) => {
            if (hlsInstance !== hls) return;
            const lvl = hls.levels?.[data.level];
            if (lvl?.height) {
              activeHlsHeight.value = lvl.height;
            }
          });
          hls.loadSource(url);
          hls.attachMedia(v);
          hls.on(Hls.Events.ERROR, (_ev, data) => {
            if (!data.fatal) return;
            if (!projectStore.activeVideoProxyRequired && projectStore.activeVideoUrl.startsWith('https://')) {
              projectStore.activeVideoProxyRequired = true;
              return;
            }
            const next = projectStore.tryNextCatalogVideoFallback();
            if (next) {
              toastStore.info(`Переключение на резервный поток: ${next.source_label}`);
              return;
            }
            if (url.startsWith('https://') || url.startsWith('/api/proxy/media')) {
              toastStore.error('Ошибка HLS-потока. Выберите другой источник в «Онлайн-потоки».');
            }
          });
        } else if (v.canPlayType('application/vnd.apple.mpegurl')) {
          v.src = url;
        }
      } catch {
        if (epoch === attachEpoch && v.canPlayType('application/vnd.apple.mpegurl')) {
          v.src = url;
        }
      }
    } else {
      v.src = url;
    }
  }

  async function destroyJassub(): Promise<void> {
    const inst = jassubInstance;
    jassubInstance = null;
    jassubVideoEl = null;
    jassubFontsKey = '';
    jassubActive.value = false;
    if (inst) {
      try {
        await inst.destroy();
      } catch {
        // Ignore cleanup errors
      }
    }
  }

  async function syncJassub(): Promise<void> {
    const epoch = ++jassubEpoch;
    const v = videoEl.value;
    const snap = projectStore.snapshot;
    const style = projectStore.activeSubtitleStyle;
    const hasEmbeddedFonts = (snap?.fonts || []).length > 0;
    const canShow = Boolean(
      v && snap && snap.cues.length && resolvedPlaybackUrl.value && transport.showSubtitles && style && hasEmbeddedFonts
    );

    if (!canShow || !v || !snap || !style) {
      await destroyJassub();
      return;
    }

    const fontsKey = `${snap.project.id}::${(snap.fonts || []).join('|')}`;
    const assContent = buildClientASS(
      snap.project.title_ru || snap.project.title_en,
      snap.cues,
      snap.characters,
      style,
      snap.actors
    );

    // Reuse existing worker via renderer.setTrack() when video and font list match
    if (jassubInstance && !jassubInstance._destroyed && jassubVideoEl === v && jassubFontsKey === fontsKey) {
      try {
        await jassubInstance.ready;
        if (epoch !== jassubEpoch || !jassubInstance || jassubInstance._destroyed) return;
        await jassubInstance.renderer.setTrack(assContent);
        if (epoch !== jassubEpoch) return;
        jassubActive.value = true;
        return;
      } catch {
        // Fall through to full worker recreation
      }
    }

    await destroyJassub();
    if (epoch !== jassubEpoch) return;

    const fontUrls = (snap.fonts || []).map((f) => fontFileUrl(snap.project.id, f));
    try {
      const JASSUB = await loadJassub();
      if (epoch !== jassubEpoch || videoEl.value !== v) return;

      const inst = new JASSUB({
        video: v,
        subContent: assContent,
        fonts: fontUrls,
        libassMemoryLimit: 64,
        libassGlyphLimit: 2000,
      });

      try {
        await inst.ready;
      } catch {
        await inst.destroy().catch(() => {});
        if (epoch === jassubEpoch) {
          jassubActive.value = false;
        }
        return;
      }

      if (epoch !== jassubEpoch || videoEl.value !== v) {
        await inst.destroy().catch(() => {});
        return;
      }

      jassubInstance = inst;
      jassubVideoEl = v;
      jassubFontsKey = fontsKey;
      jassubActive.value = true;
    } catch {
      if (epoch === jassubEpoch) {
        jassubActive.value = false;
      }
    }
  }

  function scheduleJassubSync(immediate = false): void {
    if (jassubTimer !== null) {
      clearTimeout(jassubTimer);
      jassubTimer = null;
    }
    if (immediate) {
      void syncJassub();
      return;
    }
    jassubTimer = setTimeout(() => {
      jassubTimer = null;
      void syncJassub();
    }, 130);
  }

  watch([resolvedPlaybackUrl, () => projectStore.activeVideoKind], ([url, kind]) => {
    void attachSource(url || '', kind || '');
    scheduleJassubSync(true);
  });

  watch(
    [
      () => projectStore.snapshot?.cues,
      () => projectStore.snapshot?.characters,
      () => projectStore.activeSubtitleStyle,
      () => projectStore.snapshot?.fonts,
      () => transport.showSubtitles,
    ],
    (_next, prev) => {
      const showChanged = Boolean(prev) && prev[4] !== transport.showSubtitles;
      scheduleJassubSync(showChanged);
    }
  );

  onMounted(() => {
    if (resolvedPlaybackUrl.value) {
      void attachSource(resolvedPlaybackUrl.value, projectStore.activeVideoKind);
    }
    scheduleJassubSync(true);
  });

  onBeforeUnmount(() => {
    ++attachEpoch;
    ++jassubEpoch;
    if (jassubTimer !== null) {
      clearTimeout(jassubTimer);
      jassubTimer = null;
    }
    if (hlsInstance) hlsInstance.destroy();
    void destroyJassub();
  });

  return {
    jassubActive,
    hlsLevels,
    selectedHlsLevel,
    activeHlsHeight,
    setHlsLevel,
  };
}
