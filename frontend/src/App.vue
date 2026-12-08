<script setup lang="ts">
import { defineAsyncComponent, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { AlertTriangle, X } from '@lucide/vue';
import TopBar, { type StudioTab } from './components/TopBar.vue';
import MobileBottomNav from './components/MobileBottomNav.vue';
import ToastHost from './components/ToastHost.vue';
import { useGlobalHotkeys } from './composables/useGlobalHotkeys';
import { useProjectStore } from './stores/project';
import { useRoomStore } from './stores/room';
import { useSystemStore } from './stores/system';
import { useTransportStore } from './stores/transport';

const EditorWorkspace = defineAsyncComponent(() => import('./components/EditorWorkspace.vue'));
const CatalogView = defineAsyncComponent(() => import('./components/CatalogView.vue'));
const CastingPanel = defineAsyncComponent(() => import('./components/CastingPanel.vue'));
const ActorRoomView = defineAsyncComponent(() => import('./components/ActorRoomView.vue'));
const ExportDawPanel = defineAsyncComponent(() => import('./components/ExportDawPanel.vue'));
const VideoUrlModal = defineAsyncComponent(() => import('./components/VideoUrlModal.vue'));
const OnlineAudioModal = defineAsyncComponent(() => import('./components/OnlineAudioModal.vue'));
const ExportModal = defineAsyncComponent(() => import('./components/ExportModal.vue'));
const SystemModal = defineAsyncComponent(() => import('./components/SystemModal.vue'));
const HotkeysModal = defineAsyncComponent(() => import('./components/HotkeysModal.vue'));

const validTabs = new Set<StudioTab>(['catalog', 'casting', 'studio', 'room', 'export']);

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
const transport = useTransportStore();

function openSystemModal(tab: 'network' | 'ffmpeg'): void {
  systemModalTab.value = tab;
  systemModalOpen.value = true;
}

useGlobalHotkeys({
  activeTab,
  modalOpenRefs: [systemModalOpen, hotkeysModalOpen, videoUrlModalOpen, onlineAudioModalOpen, exportModalOpen],
  onOpenHotkeys: () => {
    hotkeysModalOpen.value = true;
  },
  onCloseTopModal: () => {
    if (videoUrlModalOpen.value) {
      videoUrlModalOpen.value = false;
      return true;
    }
    if (onlineAudioModalOpen.value) {
      onlineAudioModalOpen.value = false;
      return true;
    }
    if (exportModalOpen.value) {
      exportModalOpen.value = false;
      return true;
    }
    return false;
  },
});

watch(
  () => projectStore.projectId,
  (pid) => {
    if (pid) roomStore.connectRoom(pid);
  }
);

onMounted(async () => {
  await Promise.all([systemStore.refresh(), projectStore.fetchProjectsList()]);

  const params = new URLSearchParams(window.location.search);
  const requestedProject = params.get('project');
  const requestedTab = params.get('tab') as StudioTab | null;
  if (requestedTab && validTabs.has(requestedTab)) {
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
  roomStore.client.disconnect();
});
</script>

<template>
  <div class="flex h-dvh w-full flex-col overflow-hidden bg-canvas text-ink">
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
      class="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-amber/30 bg-amber-tint px-3 py-1.5 text-xs sm:px-4"
    >
      <div class="flex items-center gap-2 text-amber">
        <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
        <span>
          FFmpeg не найден: перекодировка аудио, нарезка HLS и рендер видео отключены. Работает прямой онлайн-просмотр и
          запись дублей.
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
      <div
        v-if="projectStore.loading && !projectStore.snapshot"
        class="flex flex-1 items-center justify-center p-6 text-xs text-ink-muted sm:p-8"
      >
        Загрузка студии и проектов...
      </div>

      <div
        v-else-if="projectStore.error"
        class="flex flex-1 flex-col items-center justify-center gap-3 p-6 text-center sm:p-8"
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
        class="flex flex-1 flex-col items-center justify-center gap-3 p-6 text-center sm:p-8"
      >
        <h1 class="font-display text-lg font-bold text-ink">Добро пожаловать в DubDesk Studio</h1>
        <p class="max-w-md text-xs text-ink-muted">
          Создайте новый проект или откройте демонстрационный эпизод «Ковбой Бибоп» с предзагруженными ролями и
          субтитрами.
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

        <div v-else-if="activeTab === 'room'" class="min-h-0 flex-1 overflow-y-auto p-2.5 sm:p-4">
          <ActorRoomView />
        </div>

        <div v-else-if="activeTab === 'export'" class="min-h-0 flex-1 overflow-y-auto p-2.5 sm:p-4">
          <ExportDawPanel @open-settings="openSystemModal" />
        </div>
      </template>
    </main>

    <MobileBottomNav v-model:activeTab="activeTab" />

    <VideoUrlModal v-if="videoUrlModalOpen" :open="videoUrlModalOpen" @close="videoUrlModalOpen = false" />
    <OnlineAudioModal v-if="onlineAudioModalOpen" :open="onlineAudioModalOpen" @close="onlineAudioModalOpen = false" />
    <ExportModal
      v-if="exportModalOpen"
      :open="exportModalOpen"
      @close="exportModalOpen = false"
      @open-daw="activeTab = 'export'"
    />
    <SystemModal
      v-if="systemModalOpen"
      :open="systemModalOpen"
      :initial-tab="systemModalTab"
      @close="systemModalOpen = false"
    />
    <HotkeysModal v-if="hotkeysModalOpen" :open="hotkeysModalOpen" @close="hotkeysModalOpen = false" />
    <ToastHost />
  </div>
</template>
