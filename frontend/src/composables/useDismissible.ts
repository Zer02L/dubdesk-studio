import { onBeforeUnmount, onMounted, type Ref } from 'vue';

/**
 * Closes popovers and drawers when the user presses Escape or interacts outside container refs.
 */
export function useDismissible(
  isOpen: Ref<boolean>,
  containerRefs: Array<Ref<HTMLElement | null>>,
  onClose: () => void
): void {
  function handlePointerDown(e: PointerEvent): void {
    if (!isOpen.value || !(e.target instanceof Node)) return;
    for (const refEl of containerRefs) {
      if (refEl.value?.contains(e.target)) return;
    }
    onClose();
  }

  function handleKeyDown(e: KeyboardEvent): void {
    if (isOpen.value && e.key === 'Escape') {
      onClose();
    }
  }

  onMounted(() => {
    if (typeof document !== 'undefined') {
      document.addEventListener('pointerdown', handlePointerDown);
    }
    if (typeof window !== 'undefined') {
      window.addEventListener('keydown', handleKeyDown);
    }
  });

  onBeforeUnmount(() => {
    if (typeof document !== 'undefined') {
      document.removeEventListener('pointerdown', handlePointerDown);
    }
    if (typeof window !== 'undefined') {
      window.removeEventListener('keydown', handleKeyDown);
    }
  });
}
