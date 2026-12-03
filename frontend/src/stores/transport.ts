import { defineStore } from 'pinia';
import { ref } from 'vue';
import { DubPreviewMixer } from '../audio/previewMixer';

export interface TransportHandlers {
  togglePlay?: () => void;
  seekTo?: (sec: number) => void;
}

export const useTransportStore = defineStore('transport', () => {
  const currentTimeSec = ref(0);
  const playing = ref(false);
  const rate = ref(1.0);
  const zoomPxPerSec = ref(28);
  const scrollStartSec = ref(0);
  const autoFollow = ref(true);
  const externalMpvActive = ref(false);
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

  return {
    currentTimeSec,
    playing,
    rate,
    zoomPxPerSec,
    scrollStartSec,
    autoFollow,
    externalMpvActive,
    mixer,
    setTime,
    setPlaying,
    setRate,
    registerHandlers,
    requestTogglePlay,
    requestSeek,
  };
});
