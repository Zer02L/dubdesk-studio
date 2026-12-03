<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import Hls from 'hls.js';
import JASSUB from 'jassub';
import {
  Play,
  Pause,
  RotateCcw,
  RotateCw,
  Upload,
  HardDrive,
  Volume2,
  VolumeX,
  Radio,
} from '@lucide/vue';
import { fontFileUrl, uploadMediaMultipart } from '../api/client';
import { useProjectStore } from '../stores/project';
import { useRoomStore } from '../stores/room';
import { useToastStore } from '../stores/toast';
import { useTransportStore } from '../stores/transport';
import { computeExpectedMediaSec, computeFileQuickFingerprint, evaluateDriftCorrection } from '../sync/roomClient';
import { buildClientASS } from '../utils/assClient';
import { formatTimecodeSec } from '../utils/timelineMath';

interface ProbeAudioStream {
  index: number;
  codec_name?: string;
  language?: string;
  title?: string;
}

const projectStore = useProjectStore();
const roomStore = useRoomStore();
const toastStore = useToastStore();
const transport = useTransportStore();

const videoEl = ref<HTMLVideoElement | null>(null);
const uploadBusy = ref(false);
const uploadStatus = ref('');
const dragOver = ref(false);
const videoMuted = ref(false);
const origVolume = ref(0.8);
const selectedAudioStream = ref(0);
const syncStatusNote = ref('');

let hlsInstance: Hls | null = null;
let jassubInstance: JASSUB | null = null;
let driftInterval: ReturnType<typeof setInterval> | null = null;
let virtualRafId: number | null = null;
let lastVirtualTs = 0;
let wasRateNudging = false;
let localObjectUrl = '';
let unregisterHandlers: (() => void) | null = null;

const activeCueOverlay = computed(() => {
  const snap = projectStore.snapshot;
  if (!snap) return null;
  const nowMs = transport.currentTimeSec * 1000;
  return snap.cues.find((c) => nowMs >= c.start_ms && nowMs <= c.end_ms) || null;
});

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
    if (!transport.playing || projectStore.activeVideoUrl) {
      virtualRafId = null;
      return;
    }
    const dtSec = Math.min(0.25, Math.max(0, (now - lastVirtualTs) / 1000));
    lastVirtualTs = now;
    const nextSec = transport.currentTimeSec + dtSec * transport.rate;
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

function attachSource(url: string, kind: string): void {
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
  if (kind === 'hls' || url.includes('.m3u8')) {
    if (Hls.isSupported()) {
      hlsInstance = new Hls({ enableWorker: true, lowLatencyMode: false });
      hlsInstance.loadSource(url);
      hlsInstance.attachMedia(v);
    } else if (v.canPlayType('application/vnd.apple.mpegurl')) {
      v.src = url;
    }
  } else {
    v.src = url;
  }
}

async function initOrReloadJassub(): Promise<void> {
  const v = videoEl.value;
  const snap = projectStore.snapshot;
  if (!v || !snap || !snap.cues.length) return;
  const style = projectStore.activeSubtitleStyle;
  if (!style) return;

  const assContent = buildClientASS(
    snap.project.title_ru || snap.project.title_en,
    snap.cues,
    snap.characters,
    style
  );

  if (jassubInstance) {
    try {
      await jassubInstance.destroy();
    } catch {
      // Ignore cleanup errors
    }
    jassubInstance = null;
  }

  const fontUrls = (snap.fonts || []).map((f) => fontFileUrl(snap.project.id, f));
  try {
    jassubInstance = new JASSUB({
      video: v,
      subContent: assContent,
      fonts: fontUrls,
      libassMemoryLimit: 64,
      libassGlyphLimit: 2000,
    });
  } catch {
    // Fallback DOM subtitle bar renders cleanly if OffscreenCanvas/WASM is unavailable in test/headless browser
  }
}

function handleTimeUpdate(): void {
  const v = videoEl.value;
  if (!v) return;
  transport.setTime(v.currentTime);
  transport.mixer.updateTransport(v.currentTime, !v.paused, v.playbackRate);
}

function handleWaiting(): void {
  if (roomStore.connected) {
    roomStore.client.sendBuffering(true);
  }
}

function handleCanPlay(): void {
  if (roomStore.connected) {
    roomStore.client.sendBuffering(false);
  }
}

function togglePlay(): void {
  const v = videoEl.value;
  if (roomStore.connected && projectStore.activeVideoUrl) {
    const nextAction = roomStore.anchor.state === 'playing' ? 'pause' : 'play';
    roomStore.client.sendTransport({
      action: nextAction,
      mediaSec: v ? v.currentTime : transport.currentTimeSec,
    });
    return;
  }
  if (!v || !projectStore.activeVideoUrl) {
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

function seekBy(deltaSec: number): void {
  const next = Math.max(0, Math.min(projectStore.durationSec, transport.currentTimeSec + deltaSec));
  seekTo(next);
}

function seekTo(sec: number): void {
  const v = videoEl.value;
  const clamped = Math.max(0, Math.min(projectStore.durationSec, sec));
  transport.setTime(clamped);
  if (v && Number.isFinite(v.duration)) {
    v.currentTime = Math.min(clamped, v.duration);
  } else if (v && projectStore.activeVideoUrl) {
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

async function unlockAutoplaySync(): Promise<void> {
  roomStore.autoplayBlocked = false;
  const v = videoEl.value;
  if (!v) return;
  const expected = computeExpectedMediaSec(roomStore.anchor, roomStore.client.serverNowMs());
  v.currentTime = expected;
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
    uploadStatus.value = `Готово: ${file.name}`;
    toastStore.success(`Видео «${file.name}» готово к работе`);
  } catch (err) {
    const msg = err instanceof Error ? err.message : 'Ошибка загрузки видео';
    uploadStatus.value = msg;
    toastStore.error(msg);
  } finally {
    uploadBusy.value = false;
  }
}

async function handleLocalVideoUpload(e: Event): Promise<void> {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  if (file) {
    await uploadVideoFile(file);
  }
  input.value = '';
}

async function handleDropVideo(e: DragEvent): Promise<void> {
  dragOver.value = false;
  const file = e.dataTransfer?.files?.[0];
  if (file) {
    await uploadVideoFile(file);
  }
}

async function handleSyncplayLocalFile(e: Event): Promise<void> {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file) return;

  if (localObjectUrl) {
    URL.revokeObjectURL(localObjectUrl);
  }
  localObjectUrl = URL.createObjectURL(file);
  projectStore.localSyncplayFileName = file.name;
  projectStore.activeVideoUrl = localObjectUrl;
  projectStore.activeVideoKind = 'syncplay';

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
      if (projectStore.activeVideoUrl && Math.abs(v.currentTime - anchor.anchorMediaSec) > 0.08) {
        v.currentTime = anchor.anchorMediaSec;
      }
      return;
    }

    if (!projectStore.activeVideoUrl) {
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
      syncStatusNote.value = `Подтяжка ${corr.targetRate.toFixed(2)}x (${Math.round(corr.driftMs)} мс)`;
    } else {
      if (v.playbackRate !== anchor.rate) {
        v.playbackRate = anchor.rate;
      }
      wasRateNudging = false;
      syncStatusNote.value = `Синхрон (${Math.round(corr.driftMs)} мс)`;
    }
    transport.setPlaying(true);
    transport.setTime(v.currentTime || expected);
  } else {
    if (!v.paused) v.pause();
    if (projectStore.activeVideoUrl && Math.abs(v.currentTime - expected) > 0.1) {
      v.currentTime = expected;
    }
    if (projectStore.activeVideoUrl) {
      transport.setPlaying(false);
      transport.setTime(expected);
    }
  }
}

watch(
  () => [transport.playing, projectStore.activeVideoUrl] as const,
  ([playing, url]) => {
    if (playing && !url) {
      startVirtualClock();
    } else {
      stopVirtualClock();
    }
  },
  { immediate: true }
);

watch(
  () => [projectStore.activeVideoUrl, projectStore.activeVideoKind],
  ([url, kind]) => {
    attachSource(url || '', kind || '');
  }
);

watch(
  () => [projectStore.snapshot?.cues, projectStore.activeSubtitleStyle, projectStore.snapshot?.fonts],
  () => {
    void initOrReloadJassub();
  },
  { deep: true }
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
  { deep: true, immediate: true }
);

onMounted(() => {
  unregisterHandlers = transport.registerHandlers({ togglePlay, seekTo });

  if (projectStore.activeVideoUrl) {
    attachSource(projectStore.activeVideoUrl, projectStore.activeVideoKind);
  }
  void initOrReloadJassub();

  roomStore.setPrepareVideoHook(async (targetSec: number) => {
    const v = videoEl.value;
    if (!v || !projectStore.activeVideoUrl) return true;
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
  stopVirtualClock();
  unregisterHandlers?.();
  if (driftInterval) clearInterval(driftInterval);
  roomStore.setPrepareVideoHook(null);
  if (hlsInstance) hlsInstance.destroy();
  if (jassubInstance) void jassubInstance.destroy().catch(() => {});
  if (localObjectUrl) URL.revokeObjectURL(localObjectUrl);
});
</script>

<template>
  <section class="flex flex-col rounded-lg border border-hairline bg-surface">
    <div
      class="relative aspect-video w-full overflow-hidden rounded-t-lg bg-canvas transition-colors"
      :class="dragOver ? 'ring-2 ring-amber ring-inset' : ''"
      @dragover.prevent="dragOver = true"
      @dragleave="dragOver = false"
      @drop.prevent="handleDropVideo"
    >
      <video
        ref="videoEl"
        class="h-full w-full cursor-pointer object-contain"
        playsinline
        :muted="videoMuted"
        :volume="origVolume"
        @click="togglePlay"
        @timeupdate="handleTimeUpdate"
        @waiting="handleWaiting"
        @canplay="handleCanPlay"
        @play="transport.setPlaying(true)"
        @pause="transport.setPlaying(false)"
      />

      <!-- Empty video state -->
      <div
        v-if="!projectStore.activeVideoUrl"
        class="absolute inset-0 flex flex-col items-center justify-center gap-3 p-6 text-center"
      >
        <p class="max-w-md text-xs text-ink-muted sm:text-sm">
          Перетащите MKV/MP4 сюда (сервер автоматически нарежет HLS и извлечёт шрифты), выберите серию в «Каталоге» или подключите файл через Syncplay.
        </p>
        <div class="flex flex-wrap items-center justify-center gap-2">
          <label class="inline-flex cursor-pointer items-center gap-2 rounded bg-amber px-3.5 py-2 text-xs font-semibold text-canvas hover:opacity-90">
            <Upload class="h-4 w-4 shrink-0" />
            <span>{{ uploadBusy ? 'Загрузка...' : 'Загрузить видео на хаб' }}</span>
            <input type="file" accept="video/*,.mkv" class="sr-only" @change="handleLocalVideoUpload" />
          </label>
          <label class="inline-flex cursor-pointer items-center gap-2 rounded border border-border-strong bg-elevated px-3.5 py-2 text-xs font-medium text-ink hover:bg-hover">
            <HardDrive class="h-4 w-4 shrink-0 text-teal" />
            <span>Локальный Syncplay (0 Мбит/с)</span>
            <input type="file" accept="video/*,.mkv" class="sr-only" @change="handleSyncplayLocalFile" />
          </label>
        </div>
      </div>

      <!-- Fallback lightweight subtitle overlay when no video is loaded -->
      <div
        v-if="activeCueOverlay && !projectStore.activeVideoUrl"
        class="pointer-events-none absolute inset-x-6 bottom-6 flex justify-center"
      >
        <div class="max-w-xl rounded border border-hairline bg-canvas/90 px-4 py-2 text-center">
          <div class="text-xs font-semibold text-amber">
            {{ projectStore.snapshot?.characters.find((c) => c.id === activeCueOverlay?.character_id)?.name || 'Реплика' }}
          </div>
          <div class="text-base font-semibold text-ink">{{ activeCueOverlay.text }}</div>
          <div v-if="activeCueOverlay.secondary_text" class="mt-0.5 text-xs text-ink-muted">
            {{ activeCueOverlay.secondary_text }}
          </div>
        </div>
      </div>

      <!-- Syncplay file badge -->
      <div
        v-if="projectStore.activeVideoKind === 'syncplay' && projectStore.localSyncplayFileName"
        class="absolute top-3 right-3 rounded border border-teal/50 bg-canvas/85 px-2.5 py-1 text-[11px] text-teal"
      >
        Syncplay: {{ projectStore.localSyncplayFileName }}
      </div>

      <!-- Waiting for buffering banner (Strict Sync) -->
      <div
        v-if="roomStore.anchor.state === 'waiting_for'"
        class="absolute top-3 left-3 flex items-center gap-2 rounded border border-amber bg-canvas/90 px-3 py-1.5 text-xs font-medium text-amber"
      >
        <Radio class="h-3.5 w-3.5 shrink-0" />
        <span>Ожидание буферизации: {{ (roomStore.anchor.waitingFor || []).join(', ') }}</span>
      </div>

      <!-- 3-2-1 Countdown overlay -->
      <div
        v-if="roomStore.countdownSecLeft !== null"
        class="absolute inset-0 flex items-center justify-center bg-canvas/60"
      >
        <div class="font-display font-mono-tabular text-6xl font-bold text-amber">
          {{ roomStore.countdownSecLeft }}
        </div>
      </div>

      <!-- Autoplay unlock prompt -->
      <div
        v-if="roomStore.autoplayBlocked"
        class="absolute inset-0 flex items-center justify-center bg-canvas/80"
      >
        <button
          type="button"
          class="rounded bg-amber px-4 py-2 text-sm font-bold text-canvas"
          @click="unlockAutoplaySync"
        >
          Нажмите для синхронизации
        </button>
      </div>
    </div>

    <!-- Scrub Progress Bar -->
    <div class="border-t border-hairline px-3 pt-2">
      <input
        type="range"
        min="0"
        :max="projectStore.durationSec"
        step="0.05"
        :value="transport.currentTimeSec"
        aria-label="Позиция воспроизведения"
        class="studio-slider w-full cursor-pointer"
        @input="seekTo(Number(($event.target as HTMLInputElement).value))"
      />
    </div>

    <!-- Transport & Media Bar -->
    <div class="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
      <div class="flex items-center gap-1.5">
        <button
          type="button"
          aria-label="Назад на 5 секунд"
          class="rounded border border-border-strong bg-elevated p-1.5 text-ink-muted hover:bg-hover hover:text-ink"
          @click="seekBy(-5)"
        >
          <RotateCcw class="h-4 w-4" />
        </button>

        <button
          type="button"
          :aria-label="transport.playing ? 'Пауза' : 'Воспроизвести'"
          class="inline-flex items-center gap-1.5 rounded bg-amber px-3 py-1.5 text-xs font-bold text-canvas hover:opacity-90"
          @click="togglePlay"
        >
          <Pause v-if="transport.playing" class="h-3.5 w-3.5 shrink-0" />
          <Play v-else class="h-3.5 w-3.5 shrink-0" />
          <span>{{ transport.playing ? 'Пауза' : 'Плей' }}</span>
        </button>

        <button
          type="button"
          aria-label="Вперёд на 5 секунд"
          class="rounded border border-border-strong bg-elevated p-1.5 text-ink-muted hover:bg-hover hover:text-ink"
          @click="seekBy(5)"
        >
          <RotateCw class="h-4 w-4" />
        </button>

        <span class="font-mono-tabular ml-2 text-xs text-ink">
          {{ formatTimecodeSec(transport.currentTimeSec) }}
          <span class="text-ink-subtle">/ {{ formatTimecodeSec(projectStore.durationSec) }}</span>
        </span>
      </div>

      <div class="flex flex-wrap items-center gap-2 text-xs">
        <span v-if="syncStatusNote && roomStore.connected" class="font-mono-tabular text-ink-muted">
          {{ syncStatusNote }}
        </span>
        <span v-if="uploadStatus" class="text-amber">{{ uploadStatus }}</span>

        <select
          v-if="sourceAudioStreams.length > 1"
          :value="selectedAudioStream"
          aria-label="Аудиодорожка видео"
          class="rounded border border-border-strong bg-elevated px-2 py-1 text-xs text-ink"
          @change="switchAudioTrack(Number(($event.target as HTMLSelectElement).value))"
        >
          <option v-for="(st, idx) in sourceAudioStreams" :key="st.index" :value="idx">
            Дорожка {{ idx + 1 }} ({{ st.language || st.title || st.codec_name || 'audio' }})
          </option>
        </select>

        <div class="flex items-center gap-1.5">
          <button
            type="button"
            :aria-label="videoMuted ? 'Включить звук оригинала' : 'Выключить звук оригинала'"
            class="rounded border border-border-strong bg-elevated p-1.5 text-ink-muted hover:bg-hover hover:text-ink"
            @click="videoMuted = !videoMuted"
          >
            <VolumeX v-if="videoMuted" class="h-3.5 w-3.5" />
            <Volume2 v-else class="h-3.5 w-3.5" />
          </button>
          <input
            v-model.number="origVolume"
            type="range"
            min="0"
            max="1"
            step="0.05"
            aria-label="Громкость оригинального видео"
            class="studio-slider hidden w-16 sm:block"
          />
        </div>

        <label for="rate-select" class="sr-only">Скорость воспроизведения</label>
        <select
          id="rate-select"
          :value="transport.rate"
          class="font-mono-tabular rounded border border-border-strong bg-elevated px-2 py-1 text-xs text-ink"
          @change="setPlaybackRate(Number(($event.target as HTMLSelectElement).value))"
        >
          <option :value="0.75">0.75x</option>
          <option :value="1">1.0x</option>
          <option :value="1.25">1.25x</option>
          <option :value="1.5">1.5x</option>
        </select>

        <label class="inline-flex cursor-pointer items-center gap-1 rounded border border-border-strong bg-elevated px-2.5 py-1 text-xs text-ink-muted hover:bg-hover hover:text-ink">
          <Upload class="h-3.5 w-3.5 shrink-0" />
          <span>{{ uploadBusy ? 'Загрузка...' : 'Видео' }}</span>
          <input type="file" accept="video/*,.mkv" class="sr-only" @change="handleLocalVideoUpload" />
        </label>
      </div>
    </div>
  </section>
</template>
