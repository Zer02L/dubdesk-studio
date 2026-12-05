<script setup lang="ts">
import { ref, watch } from 'vue';
import { ListVideo, SlidersHorizontal, X } from '@lucide/vue';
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

const layoutPreset = ref<EditorLayoutPreset>('montage');
const inspectorTab = ref<InspectorTab>('style');
const compactDrawer = ref<'script' | 'inspector' | null>(null);
const subtitleDrawerOpen = ref(false);

const inspectorTabs: Array<{ id: InspectorTab; label: string }> = [
  { id: 'style', label: 'Субтитры' },
  { id: 'roles', label: 'Роли' },
  { id: 'cue', label: 'Реплика' },
];

function openSubtitleStyler(): void {
  inspectorTab.value = 'style';
  if (layoutPreset.value === 'montage') {
    compactDrawer.value = 'inspector';
  } else {
    subtitleDrawerOpen.value = true;
  }
}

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
        <!-- Narrow viewport quick drawers -->
        <div
          v-if="layoutPreset === 'montage'"
          class="flex items-center justify-between gap-2 border-b border-hairline bg-canvas px-3 py-1 text-[11px] lg:hidden"
        >
          <button
            type="button"
            class="flex items-center gap-1.5 rounded border border-hairline bg-elevated px-2 py-1 text-ink hover:border-amber/50 md:hidden"
            @click="compactDrawer = compactDrawer === 'script' ? null : 'script'"
          >
            <ListVideo class="h-3.5 w-3.5 text-amber" />
            <span>Реплики ({{ projectStore.snapshot?.cues.length || 0 }})</span>
          </button>
          <button
            type="button"
            class="ml-auto flex items-center gap-1.5 rounded border border-hairline bg-elevated px-2 py-1 text-ink hover:border-amber/50"
            @click="compactDrawer = compactDrawer === 'inspector' ? null : 'inspector'"
          >
            <SlidersHorizontal class="h-3.5 w-3.5 text-amber" />
            <span>Инспектор (Субтитры / Роли / Реплика)</span>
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
          class="flex h-full w-full max-w-[360px] flex-col border-l border-border-strong bg-surface shadow-2xl"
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
          class="flex h-full w-full max-w-[360px] flex-col border-l border-border-strong bg-surface shadow-2xl"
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

    <!-- Bottom Multi-Track Timeline -->
    <div
      v-if="layoutPreset !== 'watch'"
      class="shrink-0"
      :class="layoutPreset === 'balanced' ? 'h-[172px] xl:h-[192px]' : 'h-[236px] xl:h-[264px]'"
    >
      <CanvasTimeline
        @seek="transport.requestSeek($event)"
        @open-online-audio="emit('open-online-audio')"
      />
    </div>
  </div>
</template>
