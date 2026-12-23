import { defineStore } from 'pinia';
import { ref } from 'vue';
import { DubPreviewMixer } from '../audio/previewMixer';
import type { DetectedVideoSubtitleMetrics, VideoSubtitleMatchOptions } from '../utils/videoSubtitleMatcher';

export interface TransportHandlers {
  togglePlay?: () => void;
  seekTo?: (sec: number) => void;
  measureVideoSubtitles?: (opts?: VideoSubtitleMatchOptions) => DetectedVideoSubtitleMetrics | null;
}

export const useTransportStore = defineStore('transport', () => {
  const currentTimeSec = ref(0);
  const playing = ref(false);
  const rate = ref(1.0);
  const zoomPxPerSec = ref(28);
  const scrollStartSec = ref(0);
  const autoFollow = ref(true);
  const externalMpvActive = ref(false);
  const volume = ref(0.85);
  const muted = ref(false);
  const loopCueId = ref<string | null>(null);
  const showSubtitles = ref(true);
  const showSecondaryText = ref(true);
  const showWaveform = ref(true);
  const showRythmo = ref(false);
  const showFullscreenTimeline = ref(true);
  const mixer = new DubPreviewMixer();

  let activeHandlers: TransportHandlers | null = null;

  function setTime(sec: number): void {
    currentTimeSec.value = Math.max(0, sec);
  }

  function setPlaying(val: boolean): void {
    playing.value = val;
  }

  function setRate(val: number): void {
    rate.value = val;
  }

  function registerHandlers(handlers: TransportHandlers): () => void {
    activeHandlers = handlers;
    return () => {
      if (activeHandlers === handlers) {
        activeHandlers = null;
      }
    };
  }

  function requestTogglePlay(): void {
    if (activeHandlers?.togglePlay) {
      activeHandlers.togglePlay();
      return;
    }
    playing.value = !playing.value;
  }

  function requestSeek(sec: number): void {
    const target = Math.max(0, sec);
    if (activeHandlers?.seekTo) {
      activeHandlers.seekTo(target);
      return;
    }
    setTime(target);
  }

  function requestMeasureVideoSubtitles(opts?: VideoSubtitleMatchOptions): DetectedVideoSubtitleMetrics | null {
    return activeHandlers?.measureVideoSubtitles?.(opts) ?? null;
  }

  function setVolume(val: number): void {
    volume.value = Math.max(0, Math.min(1, val));
    if (volume.value > 0 && muted.value) {
      muted.value = false;
    }
  }

  function toggleMuted(): void {
    muted.value = !muted.value;
  }

  function toggleLoopCue(cueId: string | null): void {
    if (!cueId) {
      loopCueId.value = null;
      return;
    }
    loopCueId.value = loopCueId.value === cueId ? null : cueId;
  }

  return {
    currentTimeSec,
    playing,
    rate,
    zoomPxPerSec,
    scrollStartSec,
    autoFollow,
    externalMpvActive,
    volume,
    muted,
    loopCueId,
    showSubtitles,
    showSecondaryText,
    showWaveform,
    showRythmo,
    showFullscreenTimeline,
    mixer,
    setTime,
    setPlaying,
    setRate,
    setVolume,
    toggleMuted,
    toggleLoopCue,
    registerHandlers,
    requestTogglePlay,
    requestSeek,
    requestMeasureVideoSubtitles,
  };
});
