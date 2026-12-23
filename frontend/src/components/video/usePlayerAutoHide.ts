import { computed, onBeforeUnmount, onMounted, ref, watch, type ComputedRef } from 'vue';

export interface UsePlayerAutoHideOptions {
  playing: ComputedRef<boolean>;
  hasVideo: ComputedRef<boolean>;
  pinned: ComputedRef<boolean>;
  idleMs?: number;
}

/**
 * Smoothly hides player chrome and cursor after inactivity during video playback,
 * waking immediately on pointer movement, keyboard input, pause, control hover, or pinned overlays.
 */
export function usePlayerAutoHide(opts: UsePlayerAutoHideOptions) {
  const idleMs = opts.idleMs ?? 2500;
  const controlsVisible = ref(true);
  const chromeHovered = ref(false);

  let hideTimer: ReturnType<typeof setTimeout> | null = null;
  let lastPointerX = -1;
  let lastPointerY = -1;

  const canHide = computed(
    () => opts.playing.value && opts.hasVideo.value && !opts.pinned.value && !chromeHovered.value
  );

  function clearTimer(): void {
    if (hideTimer !== null) {
      clearTimeout(hideTimer);
      hideTimer = null;
    }
  }

  function scheduleHide(delayMs = idleMs): void {
    clearTimer();
    if (!canHide.value) return;
    hideTimer = setTimeout(() => {
      hideTimer = null;
      if (canHide.value) {
        controlsVisible.value = false;
      }
    }, delayMs);
  }

  function notifyActivity(delayMs = idleMs): void {
    controlsVisible.value = true;
    scheduleHide(delayMs);
  }

  function handlePointerMove(e: PointerEvent | MouseEvent): void {
    if (lastPointerX >= 0 && lastPointerY >= 0) {
      const dx = Math.abs(e.clientX - lastPointerX);
      const dy = Math.abs(e.clientY - lastPointerY);
      if (dx < 2 && dy < 2) return;
    }
    lastPointerX = e.clientX;
    lastPointerY = e.clientY;
    notifyActivity();
  }

  function handlePointerLeave(): void {
    if (canHide.value) {
      scheduleHide(600);
    }
  }

  function setChromeHover(hovered: boolean): void {
    chromeHovered.value = hovered;
    if (hovered) {
      clearTimer();
      controlsVisible.value = true;
    } else if (canHide.value) {
      scheduleHide();
    }
  }

  function handleKeyDown(): void {
    if (opts.playing.value && opts.hasVideo.value) {
      notifyActivity();
    }
  }

  watch(canHide, (hideAllowed) => {
    if (!hideAllowed) {
      clearTimer();
      controlsVisible.value = true;
    } else {
      scheduleHide();
    }
  });

  onMounted(() => {
    window.addEventListener('keydown', handleKeyDown);
  });

  onBeforeUnmount(() => {
    clearTimer();
    window.removeEventListener('keydown', handleKeyDown);
  });

  return {
    controlsVisible,
    chromeHovered,
    canHide,
    notifyActivity,
    handlePointerMove,
    handlePointerLeave,
    setChromeHover,
  };
}
