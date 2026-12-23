import { onBeforeUnmount, onMounted, ref, watch, type ComputedRef, type Ref } from 'vue';
import type { FullscreenTimelineMode } from './FullscreenTimelineOverlay.vue';

/**
 * Manages fullscreen theater toggling and scrubber-hover multi-lane timeline visibility.
 */
export function useFullscreenTimeline(stageContainerEl: Ref<HTMLElement | null>, enabled?: ComputedRef<boolean>) {
  const isFullscreen = ref(false);
  const fullscreenTimelineOpen = ref(false);
  const fullscreenTimelineMode = ref<FullscreenTimelineMode>('actors');
  const scrubberHoverSec = ref<number | null>(null);

  let fullscreenTimelinePointerInside = false;
  let fullscreenTimelineDragging = false;
  let fullscreenTimelineHideTimer: ReturnType<typeof setTimeout> | null = null;

  function clearFullscreenTimelineHideTimer(): void {
    if (fullscreenTimelineHideTimer !== null) {
      clearTimeout(fullscreenTimelineHideTimer);
      fullscreenTimelineHideTimer = null;
    }
  }

  function requestFullscreen(): void {
    const el = stageContainerEl.value;
    if (!el || document.fullscreenElement) return;
    void el.requestFullscreen?.().catch(() => {});
  }

  function exitFullscreen(): void {
    if (!document.fullscreenElement) return;
    void document.exitFullscreen?.().catch(() => {});
  }

  function toggleFullscreen(): void {
    if (document.fullscreenElement) {
      exitFullscreen();
    } else {
      requestFullscreen();
    }
  }

  function handleScrubberAreaEnter(): void {
    fullscreenTimelinePointerInside = true;
    clearFullscreenTimelineHideTimer();
    const isEnabled = enabled ? enabled.value : true;
    if (isFullscreen.value && isEnabled) {
      fullscreenTimelineOpen.value = true;
    }
  }

  function handleScrubberAreaLeave(): void {
    fullscreenTimelinePointerInside = false;
    if (fullscreenTimelineDragging) return;
    clearFullscreenTimelineHideTimer();
    fullscreenTimelineHideTimer = setTimeout(() => {
      fullscreenTimelineHideTimer = null;
      if (!fullscreenTimelinePointerInside && !fullscreenTimelineDragging) {
        fullscreenTimelineOpen.value = false;
      }
    }, 140);
  }

  function handleFullscreenTimelineDragChange(dragging: boolean): void {
    fullscreenTimelineDragging = dragging;
    if (!dragging && !fullscreenTimelinePointerInside) {
      handleScrubberAreaLeave();
    }
  }

  function onFullscreenChange(): void {
    const doc = document as Document & { webkitFullscreenElement?: Element | null };
    isFullscreen.value = Boolean(document.fullscreenElement || doc.webkitFullscreenElement);
    if (!isFullscreen.value) {
      clearFullscreenTimelineHideTimer();
      fullscreenTimelineOpen.value = false;
      fullscreenTimelinePointerInside = false;
      fullscreenTimelineDragging = false;
      scrubberHoverSec.value = null;
    }
  }

  if (enabled) {
    watch(enabled, (isEnabled) => {
      if (!isEnabled) {
        clearFullscreenTimelineHideTimer();
        fullscreenTimelineOpen.value = false;
        fullscreenTimelineDragging = false;
      }
    });
  }

  onMounted(() => {
    document.addEventListener('fullscreenchange', onFullscreenChange);
  });

  onBeforeUnmount(() => {
    clearFullscreenTimelineHideTimer();
    document.removeEventListener('fullscreenchange', onFullscreenChange);
  });

  return {
    isFullscreen,
    fullscreenTimelineOpen,
    fullscreenTimelineMode,
    scrubberHoverSec,
    toggleFullscreen,
    requestFullscreen,
    exitFullscreen,
    handleScrubberAreaEnter,
    handleScrubberAreaLeave,
    handleFullscreenTimelineDragChange,
  };
}
