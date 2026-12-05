<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import type HlsType from 'hls.js';
import type JassubType from 'jassub';
import { AlertTriangle, Loader2, Upload } from '@lucide/vue';
import { apiClient, fontFileUrl, proxiedMediaUrl, uploadMediaMultipart, type CueDTO } from '../api/client';
import { useProjectStore } from '../stores/project';
import { useRoomStore } from '../stores/room';
import { useToastStore } from '../stores/toast';
import { useTransportStore } from '../stores/transport';
import { computeExpectedMediaSec, computeFileQuickFingerprint, evaluateDriftCorrection } from '../sync/roomClient';
import { buildClientASS } from '../utils/assClient';
import { pickStoryboardFrame } from '../utils/studioConstants';
import { buildPrefixMaxEnd, findActiveCue } from '../utils/timelineMath';
import MonitorHeaderBar, { type EditorLayoutPreset } from './video/MonitorHeaderBar.vue';
import SubtitleOverlay from './video/SubtitleOverlay.vue';
import VideoScrubber from './video/VideoScrubber.vue';
import TransportBar from './video/TransportBar.vue';
import RythmoBand from './RythmoBand.vue';

interface ProbeAudioStream {
  index: number;
  codec_name?: string;
  language?: string;
  title?: string;
}

const props = withDefaults(
  defineProps<{
    layoutPreset?: EditorLayoutPreset;
    compactRoomMode?: boolean;
  }>(),
  {
    layoutPreset: 'montage',
    compactRoomMode: false,
  }
);

const emit = defineEmits<{
  (e: 'update:layoutPreset', val: EditorLayoutPreset): void;
  (e: 'open-video-url'): void;
}>();

const projectStore = useProjectStore();
const roomStore = useRoomStore();
const toastStore = useToastStore();
const transport = useTransportStore();

const stageContainerEl = ref<HTMLElement | null>(null);
const videoEl = ref<HTMLVideoElement | null>(null);
const uploadInputEl = ref<HTMLInputElement | null>(null);
const syncplayInputEl = ref<HTMLInputElement | null>(null);

const uploadBusy = ref(false);
const uploadStatus = ref('');
const dragOver = ref(false);
const selectedAudioStream = ref(0);
const syncStatusNote = ref('');
const jassubActive = ref(false);
const isFullscreen = ref(false);

let hlsInstance: HlsType | null = null;
let jassubInstance: JassubType | null = null;
let attachEpoch = 0;
let jassubEpoch = 0;
let jassubTimer: ReturnType<typeof setTimeout> | null = null;
let jassubVideoEl: HTMLVideoElement | null = null;
let jassubFontsKey = '';
let hlsModulePromise: Promise<typeof import('hls.js')['default']> | null = null;
let jassubModulePromise: Promise<typeof import('jassub')['default']> | null = null;
let driftInterval: ReturnType<typeof setInterval> | null = null;

function loadHls(): Promise<typeof import('hls.js')['default']> {
  if (!hlsModulePromise) {
    hlsModulePromise = import('hls.js').then((m) => m.default);
  }
  return hlsModulePromise;
}

function loadJassub(): Promise<typeof import('jassub')['default']> {
  if (!jassubModulePromise) {
    jassubModulePromise = import('jassub').then((m) => m.default);
  }
  return jassubModulePromise;
}
let virtualRafId: number | null = null;
let lastVirtualTs = 0;
let wasRateNudging = false;
let localObjectUrl = '';
let unregisterHandlers: (() => void) | null = null;

const resolvedPlaybackUrl = computed(() => {
  const raw = projectStore.activeVideoUrl;
  if (!raw) return '';
  if (projectStore.activeVideoProxyRequired && raw.startsWith('https://')) {
    return proxiedMediaUrl(raw, 'stream');
  }
  return raw;
});

const storyboardFrame = computed(() => pickStoryboardFrame(transport.currentTimeSec * 1000));

const sortedCues = computed(() => {
  const cues = projectStore.snapshot?.cues || [];
  return [...cues].sort((a, b) => a.start_ms - b.start_ms);
});
const sortedCuesPrefixMaxEnd = computed(() => buildPrefixMaxEnd(sortedCues.value));
const activeCueOverlay = computed<CueDTO | null>(() =>
  findActiveCue(sortedCues.value, transport.currentTimeSec * 1000, sortedCuesPrefixMaxEnd.value)
);

const sourceAudioStreams = computed<ProbeAudioStream[]>(() => {
  const assets = projectStore.snapshot?.media_assets || [];
  const orig = [...assets].reverse().find((a) => a.kind === 'original_video');
  if (!orig?.codec_info_json) return [];
  try {
    const parsed = JSON.parse(orig.codec_info_json) as { audio_streams?: ProbeAudioStream[] };
    return parsed.audio_streams || [];
  } catch {
    return [];
  }
});

function stopVirtualClock(): void {
  if (virtualRafId !== null) {
    cancelAnimationFrame(virtualRafId);
    virtualRafId = null;
  }
}

function startVirtualClock(): void {
  stopVirtualClock();
  lastVirtualTs = performance.now();
  const step = (now: number) => {
    if (!transport.playing || resolvedPlaybackUrl.value) {
      virtualRafId = null;
      return;
    }
    const dtSec = Math.min(0.25, Math.max(0, (now - lastVirtualTs) / 1000));
    lastVirtualTs = now;
    let nextSec = transport.currentTimeSec + dtSec * transport.rate;

    if (transport.loopCueId && projectStore.snapshot) {
      const lc = projectStore.snapshot.cues.find((c) => c.id === transport.loopCueId);
      if (lc && nextSec * 1000 >= lc.end_ms) {
        nextSec = lc.start_ms / 1000;
      }
    }

    if (nextSec >= projectStore.durationSec) {
      transport.setTime(0);
      transport.setPlaying(false);
      transport.mixer.updateTransport(0, false, transport.rate);
      virtualRafId = null;
      return;
    }
    transport.setTime(nextSec);
    transport.mixer.updateTransport(nextSec, true, transport.rate);
    virtualRafId = requestAnimationFrame(step);
  };
  virtualRafId = requestAnimationFrame(step);
}

async function attachSource(url: string, kind: string): Promise<void> {
  const epoch = ++attachEpoch;
  const v = videoEl.value;
  if (!v) return;

  if (hlsInstance) {
    hlsInstance.destroy();
    hlsInstance = null;
  }

  if (!url) {
    v.removeAttribute('src');
    v.load();
    return;
  }

  stopVirtualClock();
  v.volume = transport.muted ? 0 : transport.volume;
  v.muted = transport.muted;

  if (kind === 'hls' || url.toLowerCase().includes('.m3u8')) {
    try {
      const Hls = await loadHls();
      if (epoch !== attachEpoch || videoEl.value !== v) return;
      if (Hls.isSupported()) {
        hlsInstance = new Hls({ enableWorker: true, lowLatencyMode: false });
        hlsInstance.loadSource(url);
        hlsInstance.attachMedia(v);
        hlsInstance.on(Hls.Events.ERROR, (_ev, data) => {
          if (!data.fatal) return;
          const next = projectStore.tryNextCatalogVideoFallback();
          if (next) {
            toastStore.info(`Переключение на резервный поток: ${next.source_label}`);
            return;
          }
          if (url.startsWith('https://')) {
            toastStore.error('Ошибка HLS-потока. Проверьте другой источник или включите прокси.');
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
  const canShow = Boolean(
    v && snap && snap.cues.length && resolvedPlaybackUrl.value && transport.showSubtitles && style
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
    style
  );

  // Reuse existing worker via renderer.setTrack() when video and font list match
  if (
    jassubInstance &&
    !jassubInstance._destroyed &&
    jassubVideoEl === v &&
    jassubFontsKey === fontsKey
  ) {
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

function handleLoadedMetadata(): void {
  const v = videoEl.value;
  if (v && Number.isFinite(v.duration) && v.duration > 1) {
    projectStore.mediaDurationSec = v.duration;
  }
  handleTimeUpdate();
}

function handleVideoError(): void {
  if (!resolvedPlaybackUrl.value || projectStore.activeVideoKind === 'hls') return;
  const next = projectStore.tryNextCatalogVideoFallback();
  if (next) {
    toastStore.info(`Переключение на резервный поток: ${next.source_label}`);
    return;
  }
  if (!projectStore.activeVideoProxyRequired && projectStore.activeVideoUrl.startsWith('https://')) {
    projectStore.activeVideoProxyRequired = true;
    return;
  }
  toastStore.error('Не удалось воспроизвести видеопоток. Выберите другой источник в «Онлайн-потоки».');
}

function handleTimeUpdate(): void {
  const v = videoEl.value;
  if (!v) return;
  if (transport.loopCueId && projectStore.snapshot && !v.paused) {
    const lc = projectStore.snapshot.cues.find((c) => c.id === transport.loopCueId);
    if (lc && v.currentTime * 1000 >= lc.end_ms) {
      v.currentTime = lc.start_ms / 1000;
    }
  }
  transport.setTime(v.currentTime);
  transport.mixer.updateTransport(v.currentTime, !v.paused, v.playbackRate);
}

function handlePlayState(isPlay: boolean): void {
  transport.setPlaying(isPlay);
  const v = videoEl.value;
  if (v) {
    transport.mixer.updateTransport(v.currentTime, isPlay, v.playbackRate);
  }
}

function handleWaiting(): void {
  if (roomStore.connected) roomStore.client.sendBuffering(true);
}

function handleCanPlay(): void {
  if (roomStore.connected) roomStore.client.sendBuffering(false);
}

function togglePlay(): void {
  const v = videoEl.value;
  if (roomStore.connected && resolvedPlaybackUrl.value) {
    const nextAction = roomStore.anchor.state === 'playing' ? 'pause' : 'play';
    roomStore.client.sendTransport({
      action: nextAction,
      mediaSec: v ? v.currentTime : transport.currentTimeSec,
    });
    return;
  }
  if (!v || !resolvedPlaybackUrl.value) {
    const nextPlaying = !transport.playing;
    transport.setPlaying(nextPlaying);
    transport.mixer.updateTransport(transport.currentTimeSec, nextPlaying, transport.rate);
    if (roomStore.connected) {
      roomStore.client.sendTransport({
        action: nextPlaying ? 'play' : 'pause',
        mediaSec: transport.currentTimeSec,
      });
    }
    return;
  }
  if (v.paused) {
    void v.play().catch(() => {
      roomStore.autoplayBlocked = true;
    });
  } else {
    v.pause();
  }
}

function seekTo(sec: number): void {
  const v = videoEl.value;
  const clamped = Math.max(0, Math.min(projectStore.durationSec, sec));
  transport.setTime(clamped);
  if (v && Number.isFinite(v.duration)) {
    v.currentTime = Math.min(clamped, v.duration);
  } else if (v && resolvedPlaybackUrl.value) {
    v.currentTime = clamped;
  }
  transport.mixer.updateTransport(clamped, transport.playing, transport.rate);
  if (roomStore.connected) {
    roomStore.client.sendTransport({ action: 'seek', mediaSec: clamped });
  }
  if (transport.externalMpvActive && projectStore.projectId) {
    void fetch(`/api/projects/${encodeURIComponent(projectStore.projectId)}/mpv/command`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action: 'seek', pos_sec: clamped }),
    });
  }
}

function seekBy(deltaSec: number): void {
  seekTo(transport.currentTimeSec + deltaSec);
}

function stepCue(delta: -1 | 1): void {
  const cues = sortedCues.value;
  if (!cues.length) return;
  const idx = cues.findIndex((c) => c.id === projectStore.selectedCueId);
  const nextIdx = idx === -1 ? 0 : Math.max(0, Math.min(cues.length - 1, idx + delta));
  const cue = cues[nextIdx];
  if (cue) {
    projectStore.selectedCueId = cue.id;
    seekTo(cue.start_ms / 1000);
  }
}

function setPlaybackRate(r: number): void {
  transport.setRate(r);
  if (videoEl.value) {
    videoEl.value.playbackRate = r;
    videoEl.value.preservesPitch = true;
  }
  if (roomStore.connected) {
    roomStore.client.sendTransport({ action: 'rate', rate: r });
  }
}

async function switchAudioTrack(idx: number): Promise<void> {
  selectedAudioStream.value = idx;
  await projectStore.startHlsStream(idx, transport.currentTimeSec, false);
  toastStore.info(`Переключена аудиодорожка #${idx + 1}`);
}

async function toggleExternalMpv(): Promise<void> {
  if (!projectStore.projectId) return;
  if (transport.externalMpvActive) {
    await apiClient.POST('/api/projects/{id}/mpv/command', {
      params: { path: { id: projectStore.projectId } },
      body: { action: 'stop' },
    });
    transport.externalMpvActive = false;
    toastStore.info('Внешний mpv остановлен');
    return;
  }
  const { error: apiErr } = await apiClient.POST('/api/projects/{id}/mpv/start', {
    params: { path: { id: projectStore.projectId } },
    body: {
      pos_sec: transport.currentTimeSec,
      subtitles_enabled: transport.showSubtitles,
    },
  });
  if (apiErr) {
    toastStore.error('Не удалось запустить mpv (проверьте наличие mpv в системе)');
    return;
  }
  transport.externalMpvActive = true;
  toastStore.success('Видео открыто во внешнем mpv');
}

async function unlockAutoplaySync(): Promise<void> {
  roomStore.autoplayBlocked = false;
  const v = videoEl.value;
  if (!v) return;
  v.currentTime = computeExpectedMediaSec(roomStore.anchor, roomStore.client.serverNowMs());
  if (roomStore.anchor.state === 'playing') {
    await v.play().catch(() => {});
  }
}

async function uploadVideoFile(file: File): Promise<void> {
  if (!projectStore.projectId || uploadBusy.value) return;
  uploadBusy.value = true;
  uploadStatus.value = `Загрузка ${file.name} и анализ...`;
  try {
    await uploadMediaMultipart(projectStore.projectId, file);
    await projectStore.openProject(projectStore.projectId);
    uploadStatus.value = 'Нарезка локального HLS-потока...';
    await projectStore.startHlsStream(0, 0, false);
    uploadStatus.value = '';
    toastStore.success(`Видео «${file.name}» готово к работе`);
  } catch (err) {
    const msg = err instanceof Error ? err.message : 'Ошибка загрузки видео';
    uploadStatus.value = '';
    toastStore.error(msg);
  } finally {
    uploadBusy.value = false;
  }
}

async function handleLocalVideoUpload(e: Event): Promise<void> {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  if (file) await uploadVideoFile(file);
  input.value = '';
}

async function handleDropVideo(e: DragEvent): Promise<void> {
  dragOver.value = false;
  const file = e.dataTransfer?.files?.[0];
  if (file) await uploadVideoFile(file);
}

async function handleSyncplayLocalFile(e: Event): Promise<void> {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file) return;
  if (localObjectUrl) URL.revokeObjectURL(localObjectUrl);
  localObjectUrl = URL.createObjectURL(file);
  projectStore.localSyncplayFileName = file.name;
  projectStore.setOnlineVideoSource(localObjectUrl, 'syncplay', `Syncplay · ${file.name}`, false);

  const fp = await computeFileQuickFingerprint(file);
  projectStore.localSyncplayFingerprint = fp;
  if (roomStore.connected) {
    roomStore.client.sendTransport({ action: 'delivery_mode', videoDeliveryMode: 'syncplay', fingerprint: fp });
    roomStore.client.sendSyncplayFingerprint(fp);
  }
  toastStore.success(`Локальный Syncplay подключён: ${file.name}`);
  input.value = '';
}

function runDriftLoop(): void {
  const v = videoEl.value;
  const anchor = roomStore.anchor;
  if (!v || !roomStore.connected) return;

  const expected = computeExpectedMediaSec(anchor, roomStore.client.serverNowMs());
  if (anchor.state === 'playing') {
    const serverNow = roomStore.client.serverNowMs();
    if (serverNow < anchor.anchorServerUtcMs) {
      if (!v.paused) v.pause();
      if (resolvedPlaybackUrl.value && Math.abs(v.currentTime - anchor.anchorMediaSec) > 0.08) {
        v.currentTime = anchor.anchorMediaSec;
      }
      return;
    }
    if (!resolvedPlaybackUrl.value) {
      if (!transport.playing) transport.setPlaying(true);
      return;
    }
    if (v.paused) {
      void v.play().catch(() => {
        roomStore.autoplayBlocked = true;
      });
    }
    const corr = evaluateDriftCorrection(v.currentTime, expected, anchor.rate, roomStore.rttMs, wasRateNudging);
    if (corr.action === 'seek') {
      v.currentTime = corr.targetMediaSec;
      v.playbackRate = anchor.rate;
      wasRateNudging = false;
      syncStatusNote.value = `Seek (${Math.round(corr.driftMs)} мс)`;
    } else if (corr.action === 'rate') {
      v.preservesPitch = true;
      v.playbackRate = corr.targetRate;
      wasRateNudging = true;
      syncStatusNote.value = `${corr.targetRate.toFixed(2)}x (${Math.round(corr.driftMs)} мс)`;
    } else {
      if (v.playbackRate !== anchor.rate) v.playbackRate = anchor.rate;
      wasRateNudging = false;
      syncStatusNote.value = `Синхрон (${Math.round(corr.driftMs)} мс)`;
    }
    transport.setPlaying(true);
    transport.setTime(v.currentTime || expected);
  } else {
    if (!v.paused) v.pause();
    if (resolvedPlaybackUrl.value && Math.abs(v.currentTime - expected) > 0.1) {
      v.currentTime = expected;
    }
    if (resolvedPlaybackUrl.value) {
      transport.setPlaying(false);
      transport.setTime(expected);
    }
  }
}

function toggleFullscreen(): void {
  const el = stageContainerEl.value;
  if (!el) return;
  if (!document.fullscreenElement) {
    void el.requestFullscreen?.().catch(() => {});
  } else {
    void document.exitFullscreen?.().catch(() => {});
  }
}

function onFullscreenChange(): void {
  isFullscreen.value = Boolean(document.fullscreenElement);
}

watch(
  () => [transport.playing, resolvedPlaybackUrl.value] as const,
  ([playing, url]) => {
    if (playing && !url) startVirtualClock();
    else stopVirtualClock();
  },
  { immediate: true }
);

watch([resolvedPlaybackUrl, () => projectStore.activeVideoKind], ([url, kind]) => {
  void attachSource(url || '', kind || '');
  scheduleJassubSync(true);
});

watch(
  () => [transport.volume, transport.muted] as const,
  ([vol, isMuted]) => {
    if (videoEl.value) {
      videoEl.value.volume = isMuted ? 0 : vol;
      videoEl.value.muted = isMuted;
    }
  }
);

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

watch(
  () => projectStore.snapshot?.audio_tracks,
  (tracks) => {
    if (!tracks || !projectStore.projectId) return;
    transport.mixer.syncTracks(
      tracks.map((tr) => ({
        id: tr.id,
        streamUrl: projectStore.trackStreamUrl(tr),
        startSec: tr.start_ms / 1000,
        offsetSec: tr.offset_ms / 1000,
        durationSec: Math.max(1, tr.duration_ms / 1000),
        volume: tr.volume,
        muted: tr.muted,
        solo: tr.solo,
      }))
    );
  },
  { immediate: true }
);

onMounted(() => {
  unregisterHandlers = transport.registerHandlers({ togglePlay, seekTo });
  document.addEventListener('fullscreenchange', onFullscreenChange);

  if (resolvedPlaybackUrl.value) {
    void attachSource(resolvedPlaybackUrl.value, projectStore.activeVideoKind);
  }
  scheduleJassubSync(true);

  roomStore.setPrepareVideoHook(async (targetSec: number) => {
    const v = videoEl.value;
    if (!v || !resolvedPlaybackUrl.value) return true;
    v.pause();
    v.currentTime = targetSec;
    if (v.readyState >= 3) return true;
    return await new Promise<boolean>((resolve) => {
      const done = () => {
        v.removeEventListener('seeked', done);
        resolve(true);
      };
      v.addEventListener('seeked', done, { once: true });
      setTimeout(() => resolve(v.readyState >= 2), 2000);
    });
  });

  driftInterval = setInterval(runDriftLoop, 400);
});

onBeforeUnmount(() => {
  ++attachEpoch;
  ++jassubEpoch;
  if (jassubTimer !== null) {
    clearTimeout(jassubTimer);
    jassubTimer = null;
  }
  unregisterHandlers?.();
  document.removeEventListener('fullscreenchange', onFullscreenChange);
  stopVirtualClock();
  if (driftInterval) clearInterval(driftInterval);
  if (hlsInstance) hlsInstance.destroy();
  void destroyJassub();
  if (localObjectUrl) URL.revokeObjectURL(localObjectUrl);
});
</script>

<template>
  <div
    ref="stageContainerEl"
    class="flex h-full min-h-0 flex-col overflow-hidden bg-[#0A0C10]"
  >
    <input ref="uploadInputEl" type="file" accept="video/*,.mkv" class="hidden" @change="handleLocalVideoUpload" />
    <input ref="syncplayInputEl" type="file" accept="video/*,.mkv" class="hidden" @change="handleSyncplayLocalFile" />

    <MonitorHeaderBar
      :layout-preset="props.layoutPreset"
      :compact-room-mode="props.compactRoomMode"
      :mpv-active="transport.externalMpvActive"
      :sync-status-note="syncStatusNote"
      :upload-busy="uploadBusy"
      :audio-streams="sourceAudioStreams"
      :selected-audio-stream="selectedAudioStream"
      @update:layout-preset="emit('update:layoutPreset', $event)"
      @open-video-url="emit('open-video-url')"
      @trigger-upload-video="uploadInputEl?.click()"
      @trigger-syncplay-local="syncplayInputEl?.click()"
      @toggle-mpv="toggleExternalMpv"
      @select-audio-stream="switchAudioTrack"
    />

    <!-- Video Theater Stage -->
    <div
      class="relative flex min-h-0 flex-1 items-center justify-center overflow-hidden bg-black select-none"
      @dragover.prevent="dragOver = true"
      @dragleave="dragOver = false"
      @drop.prevent="handleDropVideo"
      @dblclick="toggleFullscreen"
    >
      <video
        v-show="resolvedPlaybackUrl"
        ref="videoEl"
        class="h-full w-full cursor-pointer object-contain"
        playsinline
        preload="auto"
        :crossorigin="resolvedPlaybackUrl.startsWith('/') || projectStore.activeVideoKind === 'hls' ? 'anonymous' : undefined"
        @click="togglePlay"
        @timeupdate="handleTimeUpdate"
        @play="handlePlayState(true)"
        @pause="handlePlayState(false)"
        @waiting="handleWaiting"
        @canplay="handleCanPlay"
        @loadedmetadata="handleLoadedMetadata"
        @durationchange="handleLoadedMetadata"
        @error="handleVideoError"
      />

      <!-- Crisp 3-frame Storyboard fallback when no video stream is loaded -->
      <div
        v-if="!resolvedPlaybackUrl"
        class="relative flex h-full w-full cursor-pointer items-center justify-center overflow-hidden"
        @click="togglePlay"
      >
        <img
          :src="storyboardFrame.src"
          alt="Раскадровка серии"
          class="h-full w-full object-cover opacity-55 transition-opacity duration-300"
        />
        <div class="pointer-events-none absolute inset-0 bg-gradient-to-t from-black/80 via-black/25 to-black/60" />

        <div class="pointer-events-none absolute top-3 left-3 flex items-center gap-2 rounded bg-black/65 px-2.5 py-1 text-[11px] text-ink-muted backdrop-blur-xs">
          <span>{{ storyboardFrame.caption }}</span>
        </div>

        <div
          v-if="!uploadStatus && !projectStore.catalogLoading"
          class="pointer-events-auto relative z-10 flex flex-col items-center gap-2 rounded-xl border border-border-strong/70 bg-surface/85 px-5 py-3 text-center shadow-2xl backdrop-blur-xs"
          @click.stop
        >
          <p class="text-xs font-medium text-ink">Видео не прикреплено — активен режим раскадровки</p>
          <div class="flex flex-wrap items-center justify-center gap-2">
            <button
              type="button"
              class="rounded bg-amber px-3 py-1 text-[11px] font-bold text-canvas hover:bg-amber/90"
              @click="emit('open-video-url')"
            >
              Подключить URL / HLS
            </button>
            <button
              type="button"
              class="flex items-center gap-1 rounded border border-border-strong bg-elevated px-2.5 py-1 text-[11px] text-ink hover:border-amber/60"
              @click="uploadInputEl?.click()"
            >
              <Upload class="h-3.5 w-3.5 text-amber" />
              Загрузить файл
            </button>
          </div>
        </div>
      </div>

      <!-- DOM Subtitle Preview Overlay (renders whenever JASSUB is inactive or on storyboard) -->
      <SubtitleOverlay
        :cue="activeCueOverlay"
        :characters="projectStore.snapshot?.characters || []"
        :actors="projectStore.snapshot?.actors || []"
        :style-spec="projectStore.activeSubtitleStyle"
        :visible="transport.showSubtitles && (!jassubActive || !resolvedPlaybackUrl)"
        :show-secondary="transport.showSecondaryText"
      />

      <!-- Autoplay unblock prompt for guest browsers in LAN Room -->
      <div
        v-if="roomStore.autoplayBlocked"
        class="absolute inset-0 z-30 flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs"
      >
        <button
          type="button"
          class="flex items-center gap-2 rounded-lg bg-amber px-4 py-2 text-xs font-bold text-canvas shadow-xl hover:bg-amber/90"
          @click="unlockAutoplaySync"
        >
          <AlertTriangle class="h-4 w-4" />
          Нажмите, чтобы синхронизировать звук и видео с комнатой
        </button>
      </div>

      <div
        v-if="projectStore.catalogLoading"
        class="absolute inset-0 z-30 flex flex-col items-center justify-center gap-2 bg-black/80 p-4 text-center backdrop-blur-xs"
      >
        <Loader2 class="h-6 w-6 animate-spin text-amber" />
        <p class="text-xs font-semibold text-ink">
          {{ projectStore.catalogLoadingStatus || 'Загрузка видео из каталога...' }}
        </p>
      </div>

      <div
        v-if="uploadStatus"
        class="absolute inset-0 z-30 flex items-center justify-center bg-black/75 text-xs text-amber"
      >
        {{ uploadStatus }}
      </div>

      <div
        v-if="dragOver"
        class="pointer-events-none absolute inset-3 z-30 flex items-center justify-center rounded-lg border-2 border-dashed border-amber bg-amber/10 text-xs font-semibold text-amber"
      >
        Отпустите видеофайл для импорта в проект
      </div>
    </div>

    <!-- Optional Rythmo-Band strip docked above scrubber -->
    <div v-if="transport.showRythmo && projectStore.snapshot" class="border-t border-hairline">
      <RythmoBand
        :cues="projectStore.snapshot.cues"
        :characters="projectStore.snapshot.characters"
        :current-time-sec="transport.currentTimeSec"
        :countdown-left="null"
      />
    </div>

    <VideoScrubber
      :current-time-sec="transport.currentTimeSec"
      :duration-sec="projectStore.durationSec"
      :cues="projectStore.snapshot?.cues || []"
      :characters="projectStore.snapshot?.characters || []"
      :selected-cue-id="projectStore.selectedCueId"
      :loop-cue-id="transport.loopCueId"
      @seek="seekTo"
      @select-cue="projectStore.selectedCueId = $event.id; seekTo($event.start_ms / 1000)"
    />

    <TransportBar
      :playing="transport.playing"
      :current-time-sec="transport.currentTimeSec"
      :duration-sec="projectStore.durationSec"
      :rate="transport.rate"
      :volume="transport.volume"
      :muted="transport.muted"
      :has-selected-cue="Boolean(projectStore.selectedCueId)"
      :is-looping-selected-cue="Boolean(projectStore.selectedCueId && transport.loopCueId === projectStore.selectedCueId)"
      :is-fullscreen="isFullscreen"
      @toggle-play="togglePlay"
      @seek-by="seekBy"
      @step-cue="stepCue"
      @set-rate="setPlaybackRate"
      @update:volume="transport.setVolume($event)"
      @toggle-mute="transport.toggleMuted()"
      @toggle-loop-cue="transport.toggleLoopCue(projectStore.selectedCueId)"
      @toggle-fullscreen="toggleFullscreen"
    />
  </div>
</template>
