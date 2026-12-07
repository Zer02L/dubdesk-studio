import { onBeforeUnmount, onMounted, ref } from 'vue';

/**
 * Reactive viewport breakpoint helper matching Tailwind md (<768px), lg (<1024px), and xl (>=1280px).
 */
export function useViewport() {
  const isMobile = ref(false);
  const isCompact = ref(false);
  const isWide = ref(true);

  const cleanups: Array<() => void> = [];

  function bindMedia(query: string, update: (matches: boolean) => void): void {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
    const mq = window.matchMedia(query);
    update(mq.matches);
    const handler = (ev: MediaQueryListEvent) => update(ev.matches);
    mq.addEventListener('change', handler);
    cleanups.push(() => mq.removeEventListener('change', handler));
  }

  onMounted(() => {
    bindMedia('(max-width: 767px)', (m) => {
      isMobile.value = m;
    });
    bindMedia('(max-width: 1023px)', (m) => {
      isCompact.value = m;
    });
    bindMedia('(min-width: 1280px)', (m) => {
      isWide.value = m;
    });
  });

  onBeforeUnmount(() => {
    for (const stop of cleanups) {
      stop();
    }
    cleanups.length = 0;
  });

  return {
    isMobile,
    isCompact,
    isWide,
  };
}
