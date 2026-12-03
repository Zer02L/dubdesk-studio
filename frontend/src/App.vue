<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { AlertTriangle, X } from '@lucide/vue';
import TopBar, { type StudioTab } from './components/TopBar.vue';
import VideoMonitor from './components/VideoMonitor.vue';
import CanvasTimeline from './components/CanvasTimeline.vue';
import StudioDock from './components/StudioDock.vue';
import CastingPanel from './components/CastingPanel.vue';
import ActorRoomView from './components/ActorRoomView.vue';
import CatalogView from './components/CatalogView.vue';
import ExportDawPanel from './components/ExportDawPanel.vue';
import SystemModal from './components/SystemModal.vue';
import HotkeysModal from './components/HotkeysModal.vue';
import ToastHost from './components/ToastHost.vue';
import { useProjectStore } from './stores/project';
import { useRoomStore } from './stores/room';
import { useSystemStore } from './stores/system';
import { useTransportStore } from './stores/transport';

const validTabs: StudioTab[] = ['studio', 'casting', 'room', 'catalog', 'export'];

const activeTab = ref<StudioTab>('studio');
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

function handleTimelineSeek(sec: number): void {
  transport.requestSeek(sec);
}

function stepSelectedCue(delta: number): void {
  const cues = [...(projectStore.snapshot?.cues || [])].sort((a, b) => a.start_ms - b.start_ms);
  if (!cues.length) return;
  const idx = cues.findIndex((c) => c.id === projectStore.selectedCueId);
  const nextIdx = idx === -1 ? 0 : Math.max(0, Math.min(cues.length - 1, idx + delta));
  const cue = cues[nextIdx];
  if (cue) {
    projectStore.selectedCueId = cue.id;
    handleTimelineSeek(cue.start_ms / 1000);
  }
}

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable;
}

function handleGlobalKeyDown(e: KeyboardEvent): void {
  if (systemModalOpen.value || hotkeysModalOpen.value) return;
  if (isEditableTarget(e.target)) return;

  if (e.key === '?') {
    e.preventDefault();
    hotkeysModalOpen.value = !hotkeysModalOpen.value;
    return;
  }

  if (e.altKey) {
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
    const tabIdxMap: Record<string, StudioTab> = {
      Digit1: 'studio',
      Digit2: 'casting',
      Digit3: 'room',
      Digit4: 'catalog',
      Digit5: 'export',
    };
    const nextTab = tabIdxMap[e.code];
    if (nextTab) {
      e.preventDefault();
      activeTab.value = nextTab;
      return;
    }
  }

  if (e.ctrlKey || e.metaKey || e.altKey) return;

  switch (e.code) {
    case 'Space':
      e.preventDefault();
      transport.requestTogglePlay();
      break;
    case 'ArrowLeft':
      e.preventDefault();
      handleTimelineSeek(transport.currentTimeSec - (e.shiftKey ? 5 : 2));
      break;
    case 'ArrowRight':
      e.preventDefault();
      handleTimelineSeek(transport.currentTimeSec + (e.shiftKey ? 5 : 2));
      break;
    case 'KeyJ':
      e.preventDefault();
      handleTimelineSeek(transport.currentTimeSec - 5);
      break;
    case 'KeyK':
      e.preventDefault();
      transport.requestTogglePlay();
      break;
    case 'KeyL':
      e.preventDefault();
      handleTimelineSeek(transport.currentTimeSec + 5);
      break;
  }
}

function syncUrlQuery(): void {
  if (typeof window === 'undefined') return;
  const url = new URL(window.location.href);
  if (projectStore.projectId) {
    url.searchParams.set('project', projectStore.projectId);
  } else {
    url.searchParams.delete('project');
  }
  if (activeTab.value !== 'studio') {
    url.searchParams.set('tab', activeTab.value);
  } else {
    url.searchParams.delete('tab');
  }
  window.history.replaceState(null, '', url.toString());
}

watch([activeTab, () => projectStore.projectId], syncUrlQuery);

onMounted(async () => {
  window.addEventListener('keydown', handleGlobalKeyDown);

  const params = typeof window !== 'undefined' ? new URLSearchParams(window.location.search) : null;
  const requestedTab = params?.get('tab') as StudioTab | null;
  if (requestedTab && validTabs.includes(requestedTab)) {
    activeTab.value = requestedTab;
  }
  const requestedProject = params?.get('project') || '';

  await Promise.all([systemStore.refresh(), projectStore.fetchProjectsList().catch(() => {})]);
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
});
</script>

<template>
  <div class="flex min-h-screen flex-col bg-canvas text-ink">
    <TopBar
      v-model:activeTab="activeTab"
      @open-system="openSystemModal"
      @open-hotkeys="hotkeysModalOpen = true"
    />

    <main class="mx-auto w-full max-w-[1680px] flex-1 space-y-3 p-4">
      <!-- Compact actionable banner when FFmpeg is missing -->
      <div
        v-if="systemStore.health && !systemStore.health.ffmpeg.available && !ffmpegBannerDismissed"
        class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber/50 bg-surface px-3.5 py-2 text-xs"
      >
        <div class="flex items-center gap-2 text-amber">
          <AlertTriangle class="h-4 w-4 shrink-0" />
          <span>
            FFmpeg не обнаружен: HLS-прокси, извлечение шрифтов MKV и финальный рендер отключены.
          </span>
        </div>
        <div class="flex items-center gap-2">
          <button
            type="button"
            class="rounded bg-amber px-3 py-1 font-bold text-canvas hover:opacity-90"
            @click="openSystemModal('ffmpeg')"
          >
            Настроить FFmpeg
          </button>
          <button
            type="button"
            aria-label="Скрыть предупреждение о FFmpeg"
            class="rounded p-1 text-ink-subtle hover:bg-hover hover:text-ink"
            @click="ffmpegBannerDismissed = true"
          >
            <X class="h-3.5 w-3.5" />
          </button>
        </div>
      </div>

      <!-- Loading skeleton -->
      <div v-if="projectStore.loading && !projectStore.snapshot" class="grid gap-4 lg:grid-cols-12">
        <div class="h-80 rounded-lg border border-hairline bg-surface lg:col-span-8" />
        <div class="h-80 rounded-lg border border-hairline bg-surface lg:col-span-4" />
      </div>

      <!-- Error state with explicit retry -->
      <div
        v-else-if="projectStore.error"
        class="flex flex-col items-center justify-center gap-3 rounded-lg border border-record/40 bg-surface p-8 text-center"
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

      <!-- Empty project state -->
      <div
        v-else-if="!projectStore.snapshot"
        class="flex flex-col items-center justify-center gap-3 rounded-lg border border-hairline bg-surface p-10 text-center"
      >
        <h1 class="font-display text-lg font-bold text-ink">Добро пожаловать в DubDesk Studio</h1>
        <p class="max-w-md text-xs text-ink-muted">
          Создайте новый проект или откройте демонстрационный эпизод «Ковбой Бибоп» для работы с таймлайном, кастингом и Double-Ender комнатой.
        </p>
        <button
          type="button"
          class="rounded bg-amber px-4 py-2 text-xs font-bold text-canvas"
          @click="projectStore.createDemoProject()"
        >
          Открыть демо-проект
        </button>
      </div>

      <!-- Studio Workspace -->
      <template v-else>
        <div v-if="activeTab === 'studio'" class="space-y-3">
          <div class="grid items-start gap-3 lg:grid-cols-12">
            <div class="lg:col-span-8">
              <VideoMonitor />
            </div>
            <div class="lg:col-span-4">
              <StudioDock @seek="handleTimelineSeek" />
            </div>
          </div>

          <CanvasTimeline @seek="handleTimelineSeek" />
        </div>

        <CastingPanel
          v-else-if="activeTab === 'casting'"
          @seek="
            (s) => {
              handleTimelineSeek(s);
              activeTab = 'studio';
            }
          "
        />

        <ActorRoomView v-else-if="activeTab === 'room'" />

        <CatalogView
          v-else-if="activeTab === 'catalog'"
          @open-studio="activeTab = 'studio'"
        />

        <ExportDawPanel
          v-else-if="activeTab === 'export'"
          @open-settings="openSystemModal"
        />
      </template>
    </main>

    <SystemModal
      :open="systemModalOpen"
      :initial-tab="systemModalTab"
      @close="systemModalOpen = false"
    />
    <HotkeysModal
      :open="hotkeysModalOpen"
      @close="hotkeysModalOpen = false"
    />
    <ToastHost />
  </div>
</template>
