<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { Film, ListVideo, SlidersHorizontal, X } from '@lucide/vue';
import { useViewport } from '../composables/useViewport';
import { useProjectStore } from '../stores/project';
import { useTransportStore } from '../stores/transport';
import type { EditorLayoutPreset } from './video/MonitorHeaderBar.vue';
import CueScriptPanel from './CueScriptPanel.vue';
import VideoMonitor from './VideoMonitor.vue';
import SubtitleStylerPanel from './SubtitleStylerPanel.vue';
import CueInspector from './CueInspector.vue';
import CanvasTimeline from './CanvasTimeline.vue';
import RoleAssignmentList from './casting/RoleAssignmentList.vue';

export type InspectorTab = 'style' | 'roles' | 'cue';

const emit = defineEmits<{
  (e: 'open-video-url'): void;
  (e: 'open-online-audio'): void;
}>();

const projectStore = useProjectStore();
const transport = useTransportStore();
const { isMobile } = useViewport();

const layoutPreset = ref<EditorLayoutPreset>('montage');
const inspectorTab = ref<InspectorTab>('style');
const compactDrawer = ref<'script' | 'inspector' | null>(null);
const subtitleDrawerOpen = ref(false);
const mobileTimelineOpen = ref(false);
const timelineHeightPx = ref(236);

let resizingTimeline = false;
let resizeStartY = 0;
let resizeStartH = 236;

const inspectorTabs: Array<{ id: InspectorTab; label: string }> = [
  { id: 'style', label: 'Субтитры' },
  { id: 'roles', label: 'Роли' },
  { id: 'cue', label: 'Реплика' },
];

const showTimeline = computed(() => {
  if (layoutPreset.value === 'watch') return false;
  if (isMobile.value) return mobileTimelineOpen.value;
  return true;
});

const effectiveTimelineHeight = computed(() => {
  if (isMobile.value) return 196;
  if (layoutPreset.value === 'balanced') return Math.min(timelineHeightPx.value, 184);
  return timelineHeightPx.value;
});

function openCompactInspector(tab: InspectorTab): void {
  inspectorTab.value = tab;
  compactDrawer.value = 'inspector';
}

function openSubtitleStyler(): void {
  inspectorTab.value = 'style';
  if (layoutPreset.value === 'montage') {
    compactDrawer.value = 'inspector';
  } else {
    subtitleDrawerOpen.value = true;
  }
}

function startTimelineResize(e: PointerEvent): void {
  if (isMobile.value || layoutPreset.value !== 'montage') return;
  resizingTimeline = true;
  resizeStartY = e.clientY;
  resizeStartH = timelineHeightPx.value;
  (e.currentTarget as HTMLElement)?.setPointerCapture?.(e.pointerId);
}

function onTimelineResizeMove(e: PointerEvent): void {
  if (!resizingTimeline) return;
  const delta = resizeStartY - e.clientY;
  timelineHeightPx.value = Math.max(136, Math.min(420, resizeStartH + delta));
}

function stopTimelineResize(e: PointerEvent): void {
  if (!resizingTimeline) return;
  resizingTimeline = false;
  (e.currentTarget as HTMLElement)?.releasePointerCapture?.(e.pointerId);
}

function handleEscape(e: KeyboardEvent): void {
  if (e.key !== 'Escape') return;
  if (subtitleDrawerOpen.value) {
    subtitleDrawerOpen.value = false;
  } else if (compactDrawer.value) {
    compactDrawer.value = null;
  }
}

onMounted(() => window.addEventListener('keydown', handleEscape));
onBeforeUnmount(() => window.removeEventListener('keydown', handleEscape));

watch(layoutPreset, (val) => {
  if (val === 'montage') {
    subtitleDrawerOpen.value = false;
  }
});

// Switch compact drawer / inspector nicely when a cue is selected from timeline or script
watch(
  () => projectStore.selectedCueId,
  (id) => {
    if (id && inspectorTab.value !== 'style') {
      inspectorTab.value = 'cue';
    }
  }
);
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col overflow-hidden">
    <!-- Top 3-column Studio Desk -->
    <div class="relative flex min-h-0 flex-1 overflow-hidden">
      <!-- Left: Cue Script Panel -->
      <aside
        v-if="layoutPreset === 'montage'"
        class="hidden min-h-0 w-[290px] shrink-0 flex-col md:flex xl:w-[316px]"
      >
        <CueScriptPanel />
      </aside>

      <!-- Center: Video Monitor -->
      <section class="relative flex min-h-0 min-w-0 flex-1 flex-col">
        <!-- Narrow viewport quick drawers & timeline toggle -->
        <div
          v-if="layoutPreset === 'montage'"
          class="no-scrollbar flex shrink-0 items-center gap-1.5 overflow-x-auto border-b border-hairline bg-canvas px-2.5 py-1 text-[11px] lg:hidden"
        >
          <button
            type="button"
            class="flex shrink-0 items-center gap-1.5 rounded border px-2 py-1 transition-colors md:hidden"
            :class="
              compactDrawer === 'script'
                ? 'border-amber bg-amber/15 text-amber font-semibold'
                : 'border-hairline bg-elevated text-ink hover:border-amber/50'
            "
            @click="compactDrawer = compactDrawer === 'script' ? null : 'script'"
          >
            <ListVideo class="h-3.5 w-3.5 text-amber" />
            <span>Реплики ({{ projectStore.snapshot?.cues.length || 0 }})</span>
          </button>

          <button
            v-for="tb in inspectorTabs"
            :key="tb.id"
            type="button"
            class="flex shrink-0 items-center gap-1 rounded border px-2 py-1 transition-colors"
            :class="
              compactDrawer === 'inspector' && inspectorTab === tb.id
                ? 'border-amber bg-amber/15 text-amber font-semibold'
                : 'border-hairline bg-elevated text-ink-muted hover:border-amber/50 hover:text-ink'
            "
            @click="openCompactInspector(tb.id)"
          >
            <SlidersHorizontal v-if="tb.id === 'style'" class="h-3 w-3 text-amber" />
            <span>{{ tb.label }}</span>
          </button>

          <button
            type="button"
            class="ml-auto flex shrink-0 items-center gap-1 rounded border px-2 py-1 transition-colors md:hidden"
            :class="
              mobileTimelineOpen
                ? 'border-teal/60 bg-teal/15 text-teal font-semibold'
                : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
            "
            @click="mobileTimelineOpen = !mobileTimelineOpen"
          >
            <Film class="h-3 w-3" />
            <span>Таймлайн</span>
          </button>
        </div>

        <VideoMonitor
          v-model:layout-preset="layoutPreset"
          @open-video-url="emit('open-video-url')"
          @open-subtitle-styler="openSubtitleStyler"
        />
      </section>

      <!-- Right: Tabbed Inspector (Subtitles / Roles / Cue+Takes) -->
      <aside
        v-if="layoutPreset === 'montage'"
        class="hidden min-h-0 w-[328px] shrink-0 flex-col border-l border-hairline bg-surface lg:flex xl:w-[356px]"
      >
        <div class="grid shrink-0 grid-cols-3 border-b border-hairline bg-canvas">
          <button
            v-for="tb in inspectorTabs"
            :key="tb.id"
            type="button"
            class="border-b-2 py-2 text-xs font-semibold transition-colors"
            :class="
              inspectorTab === tb.id
                ? 'border-amber text-amber'
                : 'border-transparent text-ink-muted hover:text-ink'
            "
            @click="inspectorTab = tb.id"
          >
            {{ tb.label }}
          </button>
        </div>

        <div class="min-h-0 flex-1 overflow-hidden">
          <SubtitleStylerPanel v-if="inspectorTab === 'style'" />
          <div v-else-if="inspectorTab === 'roles'" class="h-full overflow-y-auto p-3">
            <RoleAssignmentList compact />
          </div>
          <CueInspector v-else />
        </div>
      </aside>

      <!-- Narrow Screen Drawer -->
      <div
        v-if="layoutPreset === 'montage' && compactDrawer"
        class="absolute inset-0 z-40 flex justify-end bg-black/60 lg:hidden"
        @click="compactDrawer = null"
      >
        <div
          role="dialog"
          aria-modal="true"
          :aria-label="compactDrawer === 'script' ? 'Сценарий' : 'Инспектор'"
          class="flex h-full w-[min(360px,92vw)] flex-col border-l border-border-strong bg-surface shadow-2xl"
          @click.stop
        >
          <div class="flex shrink-0 items-center justify-between border-b border-hairline px-3.5 py-2 text-xs">
            <span class="font-display font-bold text-ink">
              {{ compactDrawer === 'script' ? 'Сценарий' : 'Инспектор' }}
            </span>
            <button
              type="button"
              aria-label="Закрыть панель"
              class="rounded p-1 text-ink-muted hover:text-ink"
              @click="compactDrawer = null"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <div class="min-h-0 flex-1 overflow-hidden">
            <CueScriptPanel v-if="compactDrawer === 'script'" />
            <div v-else class="flex h-full flex-col">
              <div class="grid shrink-0 grid-cols-3 border-b border-hairline bg-canvas">
                <button
                  v-for="tb in inspectorTabs"
                  :key="tb.id"
                  type="button"
                  class="border-b-2 py-2 text-xs font-semibold"
                  :class="inspectorTab === tb.id ? 'border-amber text-amber' : 'border-transparent text-ink-muted'"
                  @click="inspectorTab = tb.id"
                >
                  {{ tb.label }}
                </button>
              </div>
              <div class="min-h-0 flex-1 overflow-hidden">
                <SubtitleStylerPanel v-if="inspectorTab === 'style'" />
                <div v-else-if="inspectorTab === 'roles'" class="h-full overflow-y-auto p-3">
                  <RoleAssignmentList compact />
                </div>
                <CueInspector v-else />
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- Subtitle Styler Slide-over Drawer (in balanced / watch presets) -->
      <div
        v-if="layoutPreset !== 'montage' && subtitleDrawerOpen"
        class="absolute inset-0 z-40 flex justify-end bg-black/60"
        @click="subtitleDrawerOpen = false"
      >
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Настройка субтитров"
          class="flex h-full w-[min(360px,92vw)] flex-col border-l border-border-strong bg-surface shadow-2xl"
          @click.stop
        >
          <div class="flex shrink-0 items-center justify-between border-b border-hairline px-3.5 py-2 text-xs">
            <span class="font-display font-bold text-ink">Настройка субтитров</span>
            <button
              type="button"
              aria-label="Закрыть настройку субтитров"
              class="rounded p-1 text-ink-muted hover:text-ink"
              @click="subtitleDrawerOpen = false"
            >
              <X class="h-4 w-4" />
            </button>
          </div>
          <div class="min-h-0 flex-1 overflow-hidden">
            <SubtitleStylerPanel />
          </div>
        </div>
      </div>
    </div>

    <!-- Desktop timeline drag-resize splitter -->
    <div
      v-if="showTimeline && !isMobile && layoutPreset === 'montage'"
      role="separator"
      aria-orientation="horizontal"
      aria-label="Изменить высоту таймлайна"
      title="Потяните для изменения высоты таймлайна (двойной клик — сброс)"
      class="hidden h-1.5 shrink-0 cursor-row-resize items-center justify-center border-t border-hairline bg-canvas transition-colors hover:bg-amber/30 md:flex"
      @pointerdown="startTimelineResize"
      @pointermove="onTimelineResizeMove"
      @pointerup="stopTimelineResize"
      @pointercancel="stopTimelineResize"
      @dblclick="timelineHeightPx = 236"
    >
      <span class="h-0.5 w-10 rounded-full bg-border-strong" />
    </div>

    <!-- Bottom Multi-Track Timeline -->
    <div
      v-if="showTimeline"
      class="shrink-0"
      :style="{ height: `${effectiveTimelineHeight}px` }"
    >
      <CanvasTimeline
        @seek="transport.requestSeek($event)"
        @open-online-audio="emit('open-online-audio')"
      />
    </div>
  </div>
</template>
