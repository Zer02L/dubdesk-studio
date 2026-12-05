<script setup lang="ts">
import { defineAsyncComponent, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { AlertTriangle, X } from '@lucide/vue';
import TopBar, { type StudioTab } from './components/TopBar.vue';
import EditorWorkspace from './components/EditorWorkspace.vue';
import ToastHost from './components/ToastHost.vue';
import { apiClient } from './api/client';
import { useProjectStore } from './stores/project';
import { useRoomStore } from './stores/room';
import { useSystemStore } from './stores/system';
import { useToastStore } from './stores/toast';
import { useTransportStore } from './stores/transport';

const CatalogView = defineAsyncComponent(() => import('./components/CatalogView.vue'));
const CastingPanel = defineAsyncComponent(() => import('./components/CastingPanel.vue'));
const ActorRoomView = defineAsyncComponent(() => import('./components/ActorRoomView.vue'));
const ExportDawPanel = defineAsyncComponent(() => import('./components/ExportDawPanel.vue'));
const VideoUrlModal = defineAsyncComponent(() => import('./components/VideoUrlModal.vue'));
const OnlineAudioModal = defineAsyncComponent(() => import('./components/OnlineAudioModal.vue'));
const ExportModal = defineAsyncComponent(() => import('./components/ExportModal.vue'));
const SystemModal = defineAsyncComponent(() => import('./components/SystemModal.vue'));
const HotkeysModal = defineAsyncComponent(() => import('./components/HotkeysModal.vue'));

const validTabs: StudioTab[] = ['catalog', 'casting', 'studio', 'room', 'export'];

const activeTab = ref<StudioTab>('catalog');
const videoUrlModalOpen = ref(false);
const onlineAudioModalOpen = ref(false);
const exportModalOpen = ref(false);
const systemModalOpen = ref(false);
const systemModalTab = ref<'network' | 'ffmpeg'>('network');
const hotkeysModalOpen = ref(false);
const ffmpegBannerDismissed = ref(false);

const projectStore = useProjectStore();
const roomStore = useRoomStore();
const systemStore = useSystemStore();
const toastStore = useToastStore();
const transport = useTransportStore();

function openSystemModal(tab: 'network' | 'ffmpeg'): void {
  systemModalTab.value = tab;
  systemModalOpen.value = true;
}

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
  if (!projectStore.projectId) return;
  const s = Math.round(transport.currentTimeSec * 1000);
  const { data } = await apiClient.POST('/api/projects/{id}/cues', {
    params: { path: { id: projectStore.projectId } },
    body: {
      character_id: projectStore.snapshot?.characters[0]?.id || '',
      start_ms: s,
      end_ms: s + 2500,
      text: 'Новая реплика',
    },
  });
  if (data) {
    await projectStore.openProject(projectStore.projectId);
    projectStore.selectedCueId = data.id;
    toastStore.info('Реплика добавлена');
  }
}

async function duplicateSelectedCue(): Promise<void> {
  const id = projectStore.selectedCueId;
  const cue = id ? projectStore.snapshot?.cues.find((c) => c.id === id) : null;
  if (!cue || !projectStore.projectId) return;
  const dur = Math.max(400, cue.end_ms - cue.start_ms);
  const { data } = await apiClient.POST('/api/projects/{id}/cues', {
    params: { path: { id: projectStore.projectId } },
    body: {
      character_id: cue.character_id || '',
      start_ms: cue.end_ms + 100,
      end_ms: cue.end_ms + 100 + dur,
      text: cue.text,
      secondary_text: cue.secondary_text,
    },
  });
  if (data) {
    await projectStore.openProject(projectStore.projectId);
    projectStore.selectedCueId = data.id;
    toastStore.info('Реплика продублирована');
  }
}

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable;
}

function handleGlobalKeyDown(e: KeyboardEvent): void {
  if (e.key === 'Escape') {
    if (videoUrlModalOpen.value) {
      videoUrlModalOpen.value = false;
      return;
    }
    if (onlineAudioModalOpen.value) {
      onlineAudioModalOpen.value = false;
      return;
    }
    if (exportModalOpen.value) {
      exportModalOpen.value = false;
      return;
    }
  }

  if (
    systemModalOpen.value ||
    hotkeysModalOpen.value ||
    videoUrlModalOpen.value ||
    onlineAudioModalOpen.value ||
    exportModalOpen.value
  ) {
    return;
  }
  if (isEditableTarget(e.target)) return;

  if (e.key === '?') {
    e.preventDefault();
    hotkeysModalOpen.value = true;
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
      activeTab.value = nextTab;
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

watch(
  () => projectStore.projectId,
  (pid) => {
    if (pid) roomStore.connectRoom(pid);
  }
);

onMounted(async () => {
  window.addEventListener('keydown', handleGlobalKeyDown);
  await Promise.all([systemStore.refresh(), projectStore.fetchProjectsList()]);

  const params = new URLSearchParams(window.location.search);
  const requestedProject = params.get('project');
  const requestedTab = params.get('tab') as StudioTab | null;
  if (requestedTab && validTabs.includes(requestedTab)) {
    activeTab.value = requestedTab;
  }

  if (requestedProject && projectStore.projectsList.some((p) => p.id === requestedProject)) {
    await projectStore.openProject(requestedProject);
  } else {
    await projectStore.ensureInitialProject();
  }
  if (projectStore.projectId) {
    roomStore.connectRoom(projectStore.projectId);
  }
});

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleGlobalKeyDown);
  roomStore.client.disconnect();
});
</script>

<template>
  <div class="flex h-screen w-screen flex-col overflow-hidden bg-canvas text-ink">
    <TopBar
      v-model:activeTab="activeTab"
      @open-video-url="videoUrlModalOpen = true"
      @open-online-audio="onlineAudioModalOpen = true"
      @open-export="exportModalOpen = true"
      @open-system="openSystemModal"
      @open-hotkeys="hotkeysModalOpen = true"
    />

    <!-- Compact FFmpeg missing warning strip -->
    <div
      v-if="systemStore.health && !systemStore.health.ffmpeg.available && !ffmpegBannerDismissed"
      class="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-amber/30 bg-[#18150E] px-4 py-1.5 text-xs"
    >
      <div class="flex items-center gap-2 text-amber">
        <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
        <span>
          FFmpeg не найден: перекодировка аудио, нарезка HLS и рендер видео отключены. Работает прямой онлайн-просмотр и запись дублей.
        </span>
      </div>
      <div class="flex items-center gap-2">
        <button
          type="button"
          class="rounded bg-amber px-2.5 py-0.5 text-[11px] font-bold text-canvas hover:opacity-90"
          @click="openSystemModal('ffmpeg')"
        >
          Настроить FFmpeg
        </button>
        <button
          type="button"
          aria-label="Скрыть предупреждение"
          class="rounded p-0.5 text-ink-muted hover:text-ink"
          @click="ffmpegBannerDismissed = true"
        >
          <X class="h-3.5 w-3.5" />
        </button>
      </div>
    </div>

    <!-- Main Full-Viewport Workspace -->
    <main class="flex min-h-0 flex-1 flex-col overflow-hidden">
      <div v-if="projectStore.loading && !projectStore.snapshot" class="flex flex-1 items-center justify-center p-8 text-xs text-ink-muted">
        Загрузка студии и проектов...
      </div>

      <div
        v-else-if="projectStore.error"
        class="flex flex-1 flex-col items-center justify-center gap-3 p-8 text-center"
      >
        <p class="text-sm text-record">{{ projectStore.error }}</p>
        <button
          type="button"
          class="rounded bg-amber px-4 py-2 text-xs font-bold text-canvas"
          @click="projectStore.ensureInitialProject()"
        >
          Повторить подключение
        </button>
      </div>

      <div
        v-else-if="!projectStore.snapshot"
        class="flex flex-1 flex-col items-center justify-center gap-3 p-8 text-center"
      >
        <h1 class="font-display text-lg font-bold text-ink">Добро пожаловать в DubDesk Studio</h1>
        <p class="max-w-md text-xs text-ink-muted">
          Создайте новый проект или откройте демонстрационный эпизод «Ковбой Бибоп» с предзагруженными ролями и субтитрами.
        </p>
        <button
          type="button"
          class="rounded bg-amber px-4 py-2 text-xs font-bold text-canvas"
          @click="projectStore.createDemoProject()"
        >
          Открыть демо-проект
        </button>
      </div>

      <template v-else>
        <EditorWorkspace
          v-if="activeTab === 'studio'"
          @open-video-url="videoUrlModalOpen = true"
          @open-online-audio="onlineAudioModalOpen = true"
        />

        <CatalogView
          v-else-if="activeTab === 'catalog'"
          @go-to-casting="activeTab = 'casting'"
          @applied-to-studio="activeTab = 'studio'"
        />

        <CastingPanel
          v-else-if="activeTab === 'casting'"
          @go-to-player="activeTab = 'studio'"
          @go-to-room="activeTab = 'room'"
          @back-to-catalog="activeTab = 'catalog'"
          @jump-to-time="
            (sec) => {
              transport.requestSeek(sec);
              activeTab = 'studio';
            }
          "
        />

        <div v-else-if="activeTab === 'room'" class="min-h-0 flex-1 overflow-y-auto p-4">
          <ActorRoomView />
        </div>

        <div v-else-if="activeTab === 'export'" class="min-h-0 flex-1 overflow-y-auto p-4">
          <ExportDawPanel @open-settings="openSystemModal" />
        </div>
      </template>
    </main>

    <VideoUrlModal v-if="videoUrlModalOpen" :open="videoUrlModalOpen" @close="videoUrlModalOpen = false" />
    <OnlineAudioModal v-if="onlineAudioModalOpen" :open="onlineAudioModalOpen" @close="onlineAudioModalOpen = false" />
    <ExportModal v-if="exportModalOpen" :open="exportModalOpen" @close="exportModalOpen = false" @open-daw="activeTab = 'export'" />
    <SystemModal v-if="systemModalOpen" :open="systemModalOpen" :initial-tab="systemModalTab" @close="systemModalOpen = false" />
    <HotkeysModal v-if="hotkeysModalOpen" :open="hotkeysModalOpen" @close="hotkeysModalOpen = false" />
    <ToastHost />
  </div>
</template>
