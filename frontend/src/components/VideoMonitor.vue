<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { proxiedMediaUrl, uploadMediaMultipart, type CueDTO } from '../api/client';
import { useProjectStore } from '../stores/project';
import { useRoomStore } from '../stores/room';
import { useToastStore } from '../stores/toast';
import { useTransportStore } from '../stores/transport';
import { computeFileQuickFingerprint } from '../sync/roomClient';
import { parseOriginalVideoCodecInfo, pickStoryboardFrame } from '../utils/studioConstants';
import { buildPrefixMaxEnd, findActiveCue } from '../utils/timelineMath';
import MonitorHeaderBar, { type EditorLayoutPreset } from './video/MonitorHeaderBar.vue';
import SubtitleOverlay from './video/SubtitleOverlay.vue';
import VideoScrubber from './video/VideoScrubber.vue';
import FullscreenTimelineOverlay from './video/FullscreenTimelineOverlay.vue';
import TransportBar from './video/TransportBar.vue';
import VideoStageOverlays from './video/VideoStageOverlays.vue';
import { useFullscreenTimeline } from './video/useFullscreenTimeline';
import { usePlayerAutoHide } from './video/usePlayerAutoHide';
import { useRoomPlaybackSync } from './video/useRoomPlaybackSync';
import { useVideoEngines } from './video/useVideoEngines';
import { useVideoTransport } from './video/useVideoTransport';
import { buildPlayerQualityState, replaceLabelQuality, type PlayerQualityOption } from './video/playerQuality';
import RythmoBand from './RythmoBand.vue';

const props = withDefaults(
  defineProps<{
    layoutPreset?: EditorLayoutPreset;
    compactRoomMode?: boolean;
  }>(),
  {
    layoutPreset: 'simple',
    compactRoomMode: false,
  }
);

const emit = defineEmits<{
  (e: 'update:layoutPreset', val: EditorLayoutPreset): void;
  (e: 'open-video-url'): void;
  (e: 'open-subtitle-styler'): void;
}>();

const projectStore = useProjectStore();
const roomStore = useRoomStore();
const toastStore = useToastStore();
const transport = useTransportStore();

const stageContainerEl = ref<HTMLElement | null>(null);
const videoStageEl = ref<HTMLElement | null>(null);
const videoEl = ref<HTMLVideoElement | null>(null);
const uploadInputEl = ref<HTMLInputElement | null>(null);
const syncplayInputEl = ref<HTMLInputElement | null>(null);

const stageWidth = ref(0);
const stageHeight = ref(0);
const videoAspect = ref(0);
let stageResizeObserver: ResizeObserver | null = null;

function updateStageMetrics(): void {
  const el = videoStageEl.value;
  if (!el) return;
  const rect = el.getBoundingClientRect();
  if (rect.width > 0) stageWidth.value = rect.width;
  if (rect.height > 0) stageHeight.value = rect.height;
}

function handleStageLoadedMetadata(): void {
  const v = videoEl.value;
  if (v && v.videoWidth > 0 && v.videoHeight > 0) {
    videoAspect.value = v.videoWidth / v.videoHeight;
  }
  videoTransport.handleLoadedMetadata();
}

watch(
  videoStageEl,
  (el) => {
    stageResizeObserver?.disconnect();
    stageResizeObserver = null;
    if (!el) return;
    updateStageMetrics();
    if (typeof ResizeObserver !== 'undefined') {
      stageResizeObserver = new ResizeObserver((entries) => {
        for (const entry of entries) {
          const { width, height } = entry.contentRect;
          if (width > 0) stageWidth.value = width;
          if (height > 0) stageHeight.value = height;
        }
      });
      stageResizeObserver.observe(el);
    }
  },
  { immediate: true }
);

const uploadBusy = ref(false);
const uploadStatus = ref('');
const dragOver = ref(false);
let localObjectUrl = '';

const resolvedPlaybackUrl = computed(() => {
  const raw = projectStore.activeVideoUrl;
  if (!raw) return '';
  if (projectStore.activeVideoProxyRequired && raw.startsWith('https://')) {
    return proxiedMediaUrl(raw, 'stream');
  }
  return raw;
});

let pendingQualitySwitch: { sec: number; wasPlaying: boolean } | null = null;
let pendingHlsStartSec = -1;

watch(resolvedPlaybackUrl, (next) => {
  if (!next) {
    videoAspect.value = 0;
    pendingQualitySwitch = null;
    pendingHlsStartSec = -1;
  }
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

const sourceCodecInfo = computed(() => parseOriginalVideoCodecInfo(projectStore.snapshot?.media_assets));
const sourceAudioStreams = computed(() => sourceCodecInfo.value.audioStreams);
const sourceVideoHeight = computed(() => sourceCodecInfo.value.videoHeight);

const activeCatalogSource = computed(
  () =>
    projectStore.catalogVideoSources.find(
      (src) =>
        src.stream_url === projectStore.activeVideoUrl ||
        (src.qualities || []).some((q) => q.stream_url === projectStore.activeVideoUrl)
    ) || null
);

const effectiveQualities = computed(() =>
  projectStore.activeVideoQualities.length > 0
    ? projectStore.activeVideoQualities
    : activeCatalogSource.value?.qualities || []
);

const isLocalProjectVideo = computed(() =>
  Boolean(
    projectStore.activeVideoUrl &&
    (projectStore.activeVideoUrl.includes('/media/hls/') || projectStore.activeVideoUrl.includes('/media/assets/'))
  )
);

const sync = useRoomPlaybackSync({
  videoEl,
  resolvedPlaybackUrl,
  projectStore,
  roomStore,
  transport,
});

const videoTransport = useVideoTransport({
  videoEl,
  resolvedPlaybackUrl,
  sortedCues,
  projectStore,
  roomStore,
  toastStore,
  transport,
  sync,
  consumeQualitySwitchResume: () => {
    const s = pendingQualitySwitch;
    pendingQualitySwitch = null;
    return s;
  },
});

const { jassubActive, hlsLevels, selectedHlsLevel, activeHlsHeight, setHlsLevel } = useVideoEngines({
  videoEl,
  resolvedPlaybackUrl,
  projectStore,
  toastStore,
  transport,
  onBeforeAttach: () => {
    sync.clearPreRollTimer();
    sync.reportBuffering(false);
    roomStore.autoplayBlocked = false;
  },
  onStopVirtualClock: () => videoTransport.stopVirtualClock(),
  consumeStartPositionSec: () => {
    const sec = pendingHlsStartSec;
    pendingHlsStartSec = -1;
    return sec;
  },
});

const qualityState = computed(() =>
  buildPlayerQualityState({
    activeUrl: projectStore.activeVideoUrl,
    activeKind: projectStore.activeVideoKind,
    activeQualities: effectiveQualities.value,
    activeSourceQuality: activeCatalogSource.value?.quality || '',
    hlsLevels: hlsLevels.value,
    selectedHlsLevel: selectedHlsLevel.value,
    activeHlsHeight: activeHlsHeight.value,
    isLocalProjectVideo: isLocalProjectVideo.value,
    localHlsHeight: projectStore.activeLocalHlsHeight,
    sourceVideoHeight: sourceVideoHeight.value,
  })
);

function handleSelectQuality(opt: PlayerQualityOption): void {
  if (opt.id === qualityState.value.activeId) return;
  if (opt.mode === 'hls') {
    setHlsLevel(opt.hlsLevelIndex ?? -1);
    toastStore.info(opt.height > 0 ? `Качество: ${opt.label}${opt.badge ? ` ${opt.badge}` : ''}` : 'Качество: Авто');
    return;
  }
  const curSec = videoEl.value && resolvedPlaybackUrl.value ? videoEl.value.currentTime : transport.currentTimeSec;
  const wasPlaying = transport.playing || Boolean(videoEl.value && !videoEl.value.paused && !videoEl.value.ended);
  if (opt.mode === 'variant' && opt.variantUrl) {
    pendingQualitySwitch = { sec: curSec, wasPlaying };
    pendingHlsStartSec = curSec;
    const nextLabel = replaceLabelQuality(
      projectStore.activeVideoLabel || projectStore.activeVideoSourceSite,
      opt.label
    );
    const site = projectStore.activeVideoSourceSite || activeCatalogSource.value?.source_site || '';
    const durMs = activeCatalogSource.value?.duration_sec ? activeCatalogSource.value.duration_sec * 1000 : undefined;
    void projectStore.persistOnlineVideoSource(
      opt.variantUrl,
      opt.variantKind || 'hls',
      nextLabel,
      projectStore.activeVideoProxyRequired,
      durMs,
      site,
      effectiveQualities.value
    );
    toastStore.info(`Качество: ${opt.label}${opt.badge ? ` ${opt.badge}` : ''}`);
    return;
  }
  if (opt.mode === 'local') {
    pendingQualitySwitch = { sec: 0, wasPlaying };
    pendingHlsStartSec = -1;
    void projectStore.startHlsStream(videoTransport.selectedAudioStream.value, curSec, false, opt.height);
    toastStore.info(`Качество: ${opt.label}${opt.badge ? ` ${opt.badge}` : ''}`);
  }
}

const {
  isFullscreen,
  fullscreenTimelineOpen,
  fullscreenTimelineMode,
  scrubberHoverSec,
  requestFullscreen,
  exitFullscreen,
  handleScrubberAreaEnter,
  handleScrubberAreaLeave,
  handleFullscreenTimelineDragChange,
} = useFullscreenTimeline(
  stageContainerEl,
  computed(() => transport.showFullscreenTimeline)
);

async function handleShiftCues(deltaMs: number): Promise<void> {
  try {
    await projectStore.shiftAllCues(deltaMs);
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Не удалось сдвинуть тайминги');
  }
}

async function handleResetCueShift(): Promise<void> {
  try {
    await projectStore.resetCueShift();
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Не удалось сбросить сдвиг субтитров');
  }
}

const headerPopoverOpen = ref(false);
const qualityPopoverOpen = ref(false);
const timelineDragging = ref(false);

function onFullscreenTimelineDragChange(dragging: boolean): void {
  timelineDragging.value = dragging;
  handleFullscreenTimelineDragChange(dragging);
}

const autoHidePinned = computed(
  () =>
    projectStore.catalogLoading ||
    uploadBusy.value ||
    roomStore.autoplayBlocked ||
    dragOver.value ||
    headerPopoverOpen.value ||
    qualityPopoverOpen.value ||
    fullscreenTimelineOpen.value ||
    timelineDragging.value
);

const autoHide = usePlayerAutoHide({
  playing: computed(() => transport.playing),
  hasVideo: computed(() => Boolean(resolvedPlaybackUrl.value)),
  pinned: autoHidePinned,
  idleMs: 2500,
});

/**
 * «Кинорежим» и «Во весь экран» — одно действие: раскладка watch + системный fullscreen.
 * Оба направления синхронизируются, в том числе при выходе по ESC.
 */
const cinemaActive = ref(false);
let layoutBeforeCinema: EditorLayoutPreset = 'simple';

function enterCinema(skipFullscreenRequest = false): void {
  if (cinemaActive.value) return;
  layoutBeforeCinema = props.layoutPreset === 'watch' ? 'simple' : props.layoutPreset;
  cinemaActive.value = true;
  emit('update:layoutPreset', 'watch');
  if (!skipFullscreenRequest) requestFullscreen();
}

function exitCinema(skipFullscreenExit = false): void {
  if (!skipFullscreenExit) exitFullscreen();
  if (!cinemaActive.value) return;
  cinemaActive.value = false;
  emit('update:layoutPreset', layoutBeforeCinema);
}

function handleSelectLayoutPreset(next: EditorLayoutPreset): void {
  if (cinemaActive.value && next !== 'watch') {
    cinemaActive.value = false;
    exitFullscreen();
  }
  emit('update:layoutPreset', next);
}

function toggleCinema(): void {
  if (cinemaActive.value || isFullscreen.value || props.layoutPreset === 'watch') {
    exitCinema();
  } else {
    enterCinema();
  }
}

watch(isFullscreen, (now) => {
  if (now && !cinemaActive.value) {
    // Fullscreen включён внешне (например, двойным кликом или браузером)
    enterCinema(true);
  } else if (!now && cinemaActive.value) {
    // Выход по ESC / извне браузера — возвращаем прежнюю раскладку
    exitCinema(true);
  }
});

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

onBeforeUnmount(() => {
  stageResizeObserver?.disconnect();
  stageResizeObserver = null;
  if (localObjectUrl) URL.revokeObjectURL(localObjectUrl);
});
</script>

<template>
  <div
    ref="stageContainerEl"
    class="relative flex h-full min-h-0 flex-col overflow-hidden bg-canvas-deep"
    @pointermove="autoHide.handlePointerMove"
    @pointerleave="autoHide.handlePointerLeave"
  >
    <input ref="uploadInputEl" type="file" accept="video/*,.mkv" class="hidden" @change="handleLocalVideoUpload" />
    <input ref="syncplayInputEl" type="file" accept="video/*,.mkv" class="hidden" @change="handleSyncplayLocalFile" />

    <!-- Video Theater Stage (full height, zero layout shift when HUD hides) -->
    <div
      ref="videoStageEl"
      class="relative flex min-h-[180px] flex-1 items-center justify-center overflow-hidden bg-black select-none sm:min-h-[220px]"
      :class="!autoHide.controlsVisible.value ? 'cursor-none' : ''"
      @dragover.prevent="dragOver = true"
      @dragleave="dragOver = false"
      @drop.prevent="handleDropVideo"
      @dblclick="toggleCinema"
    >
      <video
        v-show="resolvedPlaybackUrl"
        ref="videoEl"
        class="h-full w-full object-contain"
        :class="!autoHide.controlsVisible.value ? 'cursor-none' : 'cursor-pointer'"
        playsinline
        preload="auto"
        :crossorigin="
          resolvedPlaybackUrl.startsWith('/') || projectStore.activeVideoKind === 'hls' ? 'anonymous' : undefined
        "
        @click="videoTransport.togglePlay"
        @timeupdate="videoTransport.handleTimeUpdate"
        @play="videoTransport.handlePlayState(true)"
        @playing="videoTransport.handlePlaying"
        @pause="videoTransport.handlePlayState(false)"
        @ended="videoTransport.handleEnded"
        @waiting="videoTransport.handleWaiting"
        @canplay="videoTransport.handleCanPlay"
        @loadedmetadata="handleStageLoadedMetadata"
        @durationchange="handleStageLoadedMetadata"
        @error="videoTransport.handleVideoError"
      />

      <VideoStageOverlays
        :has-video="Boolean(resolvedPlaybackUrl)"
        :storyboard-frame="storyboardFrame"
        :upload-status="uploadStatus"
        :catalog-loading="projectStore.catalogLoading"
        :catalog-loading-status="projectStore.catalogLoadingStatus"
        :autoplay-blocked="roomStore.autoplayBlocked"
        :drag-over="dragOver"
        @toggle-play="videoTransport.togglePlay"
        @open-video-url="emit('open-video-url')"
        @trigger-upload="uploadInputEl?.click()"
        @unlock-autoplay="sync.unlockAutoplaySync"
      />

      <!-- DOM Subtitle Preview Overlay (renders whenever JASSUB is inactive or on storyboard) -->
      <SubtitleOverlay
        :cue="activeCueOverlay"
        :characters="projectStore.snapshot?.characters || []"
        :actors="projectStore.snapshot?.actors || []"
        :style-spec="projectStore.activeSubtitleStyle"
        :visible="transport.showSubtitles && (!jassubActive || !resolvedPlaybackUrl)"
        :show-secondary="transport.showSecondaryText"
        :stage-width="stageWidth"
        :stage-height="stageHeight"
        :video-aspect="videoAspect"
        :controls-lift-px="
          autoHide.controlsVisible.value && !projectStore.activeSubtitleStyle?.matchOriginalVideo ? 72 : 0
        "
      />

      <!-- Auto-hiding Top HUD -->
      <div
        data-testid="player-top-hud"
        class="absolute inset-x-0 top-0 z-30 transition-[opacity,transform] duration-200 will-change-transform"
        :class="
          autoHide.controlsVisible.value ? 'translate-y-0 opacity-100' : 'pointer-events-none -translate-y-2 opacity-0'
        "
        @pointerenter="autoHide.setChromeHover(true)"
        @pointerleave="autoHide.setChromeHover(false)"
        @dblclick.stop
      >
        <MonitorHeaderBar
          :layout-preset="props.layoutPreset"
          :compact-room-mode="props.compactRoomMode"
          :mpv-active="transport.externalMpvActive"
          :sync-status-note="sync.syncStatusNote.value"
          :upload-busy="uploadBusy"
          :audio-streams="sourceAudioStreams"
          :selected-audio-stream="videoTransport.selectedAudioStream.value"
          :quality-options="qualityState.options"
          :active-quality-id="qualityState.activeId"
          :quality-trigger-label="qualityState.triggerLabel"
          @update:layout-preset="handleSelectLayoutPreset"
          @toggle-cinema="toggleCinema"
          @open-video-url="emit('open-video-url')"
          @trigger-upload-video="uploadInputEl?.click()"
          @trigger-syncplay-local="syncplayInputEl?.click()"
          @toggle-mpv="videoTransport.toggleExternalMpv"
          @select-audio-stream="videoTransport.switchAudioTrack"
          @select-quality="handleSelectQuality"
          @open-subtitle-styler="emit('open-subtitle-styler')"
          @popover-open-change="headerPopoverOpen = $event"
        />
      </div>

      <!-- Auto-hiding Bottom HUD -->
      <div
        data-testid="player-bottom-hud"
        class="absolute inset-x-0 bottom-0 z-30 transition-[opacity,transform] duration-200 will-change-transform"
        :class="
          autoHide.controlsVisible.value ? 'translate-y-0 opacity-100' : 'pointer-events-none translate-y-2 opacity-0'
        "
        @pointerenter="autoHide.setChromeHover(true)"
        @pointerleave="autoHide.setChromeHover(false)"
        @dblclick.stop
      >
        <div class="relative shrink-0" @pointerenter="handleScrubberAreaEnter" @pointerleave="handleScrubberAreaLeave">
          <Transition
            :css="isFullscreen"
            enter-active-class="transition duration-150 ease-out"
            enter-from-class="opacity-0 translate-y-1"
            enter-to-class="opacity-100 translate-y-0"
            leave-active-class="transition duration-100 ease-in"
            leave-from-class="opacity-100 translate-y-0"
            leave-to-class="opacity-0 translate-y-1"
          >
            <FullscreenTimelineOverlay
              v-if="isFullscreen && transport.showFullscreenTimeline && fullscreenTimelineOpen"
              v-model:mode="fullscreenTimelineMode"
              :current-time-sec="transport.currentTimeSec"
              :duration-sec="projectStore.durationSec"
              :cues="projectStore.snapshot?.cues || []"
              :characters="projectStore.snapshot?.characters || []"
              :actors="projectStore.snapshot?.actors || []"
              :selected-cue-id="projectStore.selectedCueId"
              :loop-cue-id="transport.loopCueId"
              :external-hover-sec="scrubberHoverSec"
              @seek="videoTransport.seekTo"
              @select-cue="
                projectStore.selectedCueId = $event.id;
                videoTransport.seekTo($event.start_ms / 1000);
              "
              @drag-change="onFullscreenTimelineDragChange"
            />
          </Transition>

          <VideoScrubber
            :current-time-sec="transport.currentTimeSec"
            :duration-sec="projectStore.durationSec"
            :cues="projectStore.snapshot?.cues || []"
            :characters="projectStore.snapshot?.characters || []"
            :selected-cue-id="projectStore.selectedCueId"
            :loop-cue-id="transport.loopCueId"
            :suppress-tooltip="isFullscreen && transport.showFullscreenTimeline && fullscreenTimelineOpen"
            @seek="videoTransport.seekTo"
            @select-cue="
              projectStore.selectedCueId = $event.id;
              videoTransport.seekTo($event.start_ms / 1000);
            "
            @hover-change="scrubberHoverSec = $event"
          />
        </div>

        <TransportBar
          :playing="transport.playing"
          :current-time-sec="transport.currentTimeSec"
          :duration-sec="projectStore.durationSec"
          :rate="transport.rate"
          :volume="transport.volume"
          :muted="transport.muted"
          :has-selected-cue="Boolean(projectStore.selectedCueId)"
          :is-looping-selected-cue="
            Boolean(projectStore.selectedCueId && transport.loopCueId === projectStore.selectedCueId)
          "
          :is-fullscreen="isFullscreen"
          :simple-mode="!props.compactRoomMode && (props.layoutPreset === 'simple' || props.layoutPreset === 'watch')"
          :cue-count="projectStore.snapshot?.cues.length || 0"
          :subtitle-shift-ms="projectStore.sessionCueShiftMs"
          :show-fullscreen-timeline="transport.showFullscreenTimeline"
          :quality-options="qualityState.options"
          :active-quality-id="qualityState.activeId"
          :quality-trigger-label="qualityState.triggerLabel"
          @toggle-play="videoTransport.togglePlay"
          @seek-by="videoTransport.seekBy"
          @step-cue="videoTransport.stepCue"
          @set-rate="videoTransport.setPlaybackRate"
          @update:volume="transport.setVolume($event)"
          @toggle-mute="transport.toggleMuted()"
          @toggle-loop-cue="transport.toggleLoopCue(projectStore.selectedCueId)"
          @toggle-fullscreen="toggleCinema"
          @shift-cues="handleShiftCues"
          @reset-cue-shift="handleResetCueShift"
          @toggle-fullscreen-timeline="transport.showFullscreenTimeline = !transport.showFullscreenTimeline"
          @select-quality="handleSelectQuality"
          @quality-popover-open-change="qualityPopoverOpen = $event"
        />
      </div>
    </div>

    <!-- Optional Rythmo-Band strip docked outside auto-hide stage -->
    <div v-if="transport.showRythmo && projectStore.snapshot" class="shrink-0 border-t border-hairline">
      <RythmoBand
        :cues="projectStore.snapshot.cues"
        :characters="projectStore.snapshot.characters"
        :current-time-sec="transport.currentTimeSec"
        :countdown-left="null"
      />
    </div>
  </div>
</template>
