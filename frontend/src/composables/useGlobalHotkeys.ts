import { onBeforeUnmount, onMounted, type Ref } from 'vue';
import type { StudioTab } from '../components/TopBar.vue';
import { useProjectStore } from '../stores/project';
import { useToastStore } from '../stores/toast';
import { useTransportStore } from '../stores/transport';

interface UseGlobalHotkeysOptions {
  activeTab: Ref<StudioTab>;
  modalOpenRefs: Array<Ref<boolean>>;
  onOpenHotkeys: () => void;
  onCloseTopModal: () => boolean;
}

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable;
}

/**
 * Registers layout-independent KeyboardEvent.code studio shortcuts when modals and inputs are inactive.
 */
export function useGlobalHotkeys(opts: UseGlobalHotkeysOptions): void {
  const projectStore = useProjectStore();
  const transport = useTransportStore();
  const toastStore = useToastStore();

  function stepSelectedCue(delta: number): void {
    const cues = [...(projectStore.snapshot?.cues || [])].sort((a, b) => a.start_ms - b.start_ms);
    if (!cues.length) return;
    const idx = cues.findIndex((c) => c.id === projectStore.selectedCueId);
    const nextIdx = idx === -1 ? 0 : Math.max(0, Math.min(cues.length - 1, idx + delta));
    const cue = cues[nextIdx];
    if (cue) {
      projectStore.selectedCueId = cue.id;
      transport.requestSeek(cue.start_ms / 1000);
    }
  }

  async function createCueAtPlayhead(): Promise<void> {
    const cue = await projectStore.createCueAt(Math.round(transport.currentTimeSec * 1000));
    if (cue) {
      toastStore.info('Реплика добавлена');
    }
  }

  async function duplicateSelectedCue(): Promise<void> {
    const id = projectStore.selectedCueId;
    if (!id) return;
    const cue = await projectStore.duplicateCue(id);
    if (cue) {
      toastStore.info('Реплика продублирована');
    }
  }

  function handleGlobalKeyDown(e: KeyboardEvent): void {
    if (e.key === 'Escape' && opts.onCloseTopModal()) {
      return;
    }

    if (opts.modalOpenRefs.some((r) => r.value)) {
      return;
    }
    if (isEditableTarget(e.target)) return;

    if (e.key === '?') {
      e.preventDefault();
      opts.onOpenHotkeys();
      return;
    }

    if (e.altKey) {
      const tabMap: Record<string, StudioTab> = {
        Digit1: 'catalog',
        Digit2: 'casting',
        Digit3: 'studio',
        Digit4: 'room',
        Digit5: 'export',
      };
      const nextTab = tabMap[e.code];
      if (nextTab) {
        e.preventDefault();
        opts.activeTab.value = nextTab;
        return;
      }
      if (e.code === 'ArrowUp') {
        e.preventDefault();
        stepSelectedCue(-1);
        return;
      }
      if (e.code === 'ArrowDown') {
        e.preventDefault();
        stepSelectedCue(1);
        return;
      }
    }

    if (e.ctrlKey || e.metaKey || e.altKey) return;

    // Layout-independent KeyboardEvent.code bindings (identical across EN & RU keyboards)
    switch (e.code) {
      case 'Space':
        e.preventDefault();
        if (!e.repeat) transport.requestTogglePlay();
        break;
      case 'KeyJ':
        e.preventDefault();
        transport.requestSeek(transport.currentTimeSec - 2);
        break;
      case 'KeyK':
        e.preventDefault();
        if (transport.playing) transport.requestTogglePlay();
        break;
      case 'KeyL':
        e.preventDefault();
        transport.requestSeek(transport.currentTimeSec + 2);
        break;
      case 'ArrowLeft':
        e.preventDefault();
        transport.requestSeek(transport.currentTimeSec - (e.shiftKey ? 1 : 0.1));
        break;
      case 'ArrowRight':
        e.preventDefault();
        transport.requestSeek(transport.currentTimeSec + (e.shiftKey ? 1 : 0.1));
        break;
      case 'BracketLeft':
        e.preventDefault();
        stepSelectedCue(-1);
        break;
      case 'BracketRight':
        e.preventDefault();
        stepSelectedCue(1);
        break;
      case 'KeyN':
        e.preventDefault();
        void createCueAtPlayhead();
        break;
      case 'KeyD':
        e.preventDefault();
        void duplicateSelectedCue();
        break;
      case 'KeyM':
        e.preventDefault();
        transport.toggleMuted();
        break;
      case 'KeyS':
        e.preventDefault();
        transport.showSubtitles = !transport.showSubtitles;
        break;
      case 'KeyR':
        e.preventDefault();
        if (projectStore.selectedCueId) {
          transport.toggleLoopCue(projectStore.selectedCueId);
        }
        break;
    }
  }

  onMounted(() => {
    window.addEventListener('keydown', handleGlobalKeyDown);
  });

  onBeforeUnmount(() => {
    window.removeEventListener('keydown', handleGlobalKeyDown);
  });
}
