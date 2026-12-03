<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { List, Pencil, Plus, Search, Type } from '@lucide/vue';
import { apiClient } from '../api/client';
import { useProjectStore } from '../stores/project';
import { useToastStore } from '../stores/toast';
import { useTransportStore } from '../stores/transport';
import { formatTimecodeSec } from '../utils/timelineMath';
import CueInspector from './CueInspector.vue';
import SubtitleStylerPanel from './SubtitleStylerPanel.vue';

const emit = defineEmits<{
  (e: 'seek', sec: number): void;
}>();

const projectStore = useProjectStore();
const toastStore = useToastStore();
const transport = useTransportStore();

type DockTab = 'list' | 'editor' | 'subtitles';
const dockTab = ref<DockTab>('list');
const searchQuery = ref('');
const statusFilter = ref<'all' | 'pending' | 'recorded' | 'approved'>('all');

const sortedCues = computed(() => {
  const cues = projectStore.snapshot?.cues || [];
  return [...cues].sort((a, b) => a.start_ms - b.start_ms);
});

const charById = computed(() => {
  const map = new Map<string, { name: string; color: string }>();
  for (const ch of projectStore.snapshot?.characters || []) {
    map.set(ch.id, { name: ch.name, color: ch.color_hex || '#3B82F6' });
  }
  return map;
});

const progressStats = computed(() => {
  const cues = sortedCues.value;
  const done = cues.filter((c) => c.status === 'recorded' || c.status === 'approved').length;
  return {
    done,
    total: cues.length,
    pct: cues.length > 0 ? Math.round((done / cues.length) * 100) : 0,
  };
});

const filteredCues = computed(() => {
  const q = searchQuery.value.trim().toLowerCase();
  return sortedCues.value.filter((cue) => {
    if (statusFilter.value !== 'all' && cue.status !== statusFilter.value) {
      return false;
    }
    if (!q) return true;
    const charName = charById.value.get(cue.character_id || '')?.name.toLowerCase() || '';
    return (
      cue.text.toLowerCase().includes(q) ||
      cue.secondary_text.toLowerCase().includes(q) ||
      charName.includes(q)
    );
  });
});

const selectedIndex = computed(() => {
  if (!projectStore.selectedCueId) return -1;
  return sortedCues.value.findIndex((c) => c.id === projectStore.selectedCueId);
});

const activeNowCueId = computed(() => {
  const nowMs = transport.currentTimeSec * 1000;
  return sortedCues.value.find((c) => nowMs >= c.start_ms && nowMs <= c.end_ms)?.id || null;
});

// Automatically jump to editor only when explicitly requested, keeping list responsive.
watch(
  () => projectStore.selectedCueId,
  (id) => {
    if (!id && dockTab.value === 'editor') {
      dockTab.value = 'list';
    }
  }
);

function selectCue(cueId: string, startMs: number, openEditor = false): void {
  projectStore.selectedCueId = cueId;
  emit('seek', startMs / 1000);
  if (openEditor) {
    dockTab.value = 'editor';
  }
}

function stepCue(delta: number): void {
  if (!sortedCues.value.length) return;
  const cur = selectedIndex.value;
  const nextIdx =
    cur === -1
      ? 0
      : Math.max(0, Math.min(sortedCues.value.length - 1, cur + delta));
  const target = sortedCues.value[nextIdx];
  if (target) {
    selectCue(target.id, target.start_ms, false);
  }
}

async function addCueAtPlayhead(): Promise<void> {
  if (!projectStore.projectId) return;
  const startMs = Math.round(transport.currentTimeSec * 1000);
  const firstChar = projectStore.snapshot?.characters[0]?.id || '';
  const { data } = await apiClient.POST('/api/projects/{id}/cues', {
    params: { path: { id: projectStore.projectId } },
    body: {
      character_id: firstChar,
      start_ms: startMs,
      end_ms: startMs + 3000,
      text: 'Новая реплика',
      status: 'pending',
    },
  });
  if (data) {
    await projectStore.openProject(projectStore.projectId);
    projectStore.selectedCueId = data.id;
    dockTab.value = 'editor';
    toastStore.success('Добавлена реплика на текущей позиции');
  }
}

function statusLabel(status: string): string {
  switch (status) {
    case 'recorded':
      return 'Записан';
    case 'approved':
      return 'Утверждён';
    default:
      return 'Ожидает';
  }
}
</script>

<template>
  <aside class="flex flex-col rounded-lg border border-hairline bg-surface lg:h-[540px]">
    <!-- Dock Tab Header -->
    <div class="flex items-center justify-between gap-2 border-b border-hairline px-3 py-2">
      <div class="flex items-center gap-1 text-xs">
        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded px-2.5 py-1 font-semibold transition-colors"
          :class="dockTab === 'list' ? 'bg-amber text-canvas' : 'text-ink-muted hover:bg-hover hover:text-ink'"
          @click="dockTab = 'list'"
        >
          <List class="h-3.5 w-3.5 shrink-0" />
          <span>Сценарий</span>
          <span class="font-mono-tabular text-[10px] opacity-80">{{ sortedCues.length }}</span>
        </button>

        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded px-2.5 py-1 font-semibold transition-colors"
          :class="dockTab === 'editor' ? 'bg-amber text-canvas' : 'text-ink-muted hover:bg-hover hover:text-ink'"
          @click="dockTab = 'editor'"
        >
          <Pencil class="h-3.5 w-3.5 shrink-0" />
          <span>Редактор</span>
        </button>

        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded px-2.5 py-1 font-semibold transition-colors"
          :class="dockTab === 'subtitles' ? 'bg-amber text-canvas' : 'text-ink-muted hover:bg-hover hover:text-ink'"
          @click="dockTab = 'subtitles'"
        >
          <Type class="h-3.5 w-3.5 shrink-0" />
          <span>Субтитры</span>
        </button>
      </div>
    </div>

    <!-- Dock Content -->
    <div class="min-h-0 flex-1 overflow-y-auto p-3">
      <!-- Tab 1: Script Cue List -->
      <div v-if="dockTab === 'list'" class="flex h-full flex-col gap-2.5 text-xs">
        <!-- Progress & Quick Add -->
        <div class="space-y-1.5 rounded border border-hairline bg-elevated p-2.5">
          <div class="flex items-center justify-between gap-2">
            <span class="text-ink-muted">
              Готовность озвучки:
              <strong class="font-mono-tabular text-ink">{{ progressStats.done }}/{{ progressStats.total }}</strong>
              <span class="font-mono-tabular text-ink-subtle"> ({{ progressStats.pct }}%)</span>
            </span>
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded bg-amber px-2 py-1 text-[11px] font-bold text-canvas hover:opacity-90"
              @click="addCueAtPlayhead"
            >
              <Plus class="h-3 w-3 shrink-0" />
              <span>Реплика</span>
            </button>
          </div>
          <div class="h-1.5 w-full overflow-hidden rounded bg-canvas">
            <div class="h-full bg-ready" :style="{ width: `${progressStats.pct}%` }" />
          </div>
        </div>

        <!-- Search & Filter -->
        <div class="flex gap-1.5">
          <div class="relative min-w-0 flex-1">
            <Search class="pointer-events-none absolute top-2 left-2.5 h-3.5 w-3.5 text-ink-subtle" />
            <input
              v-model="searchQuery"
              type="text"
              aria-label="Поиск реплик"
              placeholder="Фильтр по тексту или роли..."
              class="w-full rounded border border-border-strong bg-elevated py-1.5 pr-2.5 pl-8 text-ink placeholder:text-ink-subtle"
            />
          </div>
          <select
            v-model="statusFilter"
            aria-label="Фильтр по статусу"
            class="rounded border border-border-strong bg-elevated px-2 py-1.5 text-ink"
          >
            <option value="all">Все</option>
            <option value="pending">Ожидает</option>
            <option value="recorded">Записан</option>
            <option value="approved">Утверждён</option>
          </select>
        </div>

        <!-- 4 Data States -->
        <div v-if="projectStore.loading && !projectStore.snapshot" class="rounded bg-elevated p-4 text-ink-muted">
          Загрузка реплик...
        </div>
        <div v-else-if="projectStore.error" class="rounded bg-elevated p-4 text-record">
          {{ projectStore.error }}
          <button type="button" class="ml-2 underline" @click="projectStore.ensureInitialProject()">Повторить</button>
        </div>
        <div v-else-if="!filteredCues.length" class="rounded border border-hairline bg-elevated p-4 text-center text-ink-muted">
          {{ sortedCues.length ? 'Совпадений по фильтру нет.' : 'Реплик пока нет. Добавьте вручную или импортируйте субтитры.' }}
        </div>
        <div v-else class="min-h-0 flex-1 space-y-1.5 overflow-y-auto pr-0.5">
          <div
            v-for="cue in filteredCues"
            :key="cue.id"
            class="flex items-start gap-2 rounded border px-2.5 py-2 transition-colors"
            :class="
              projectStore.selectedCueId === cue.id
                ? 'border-amber bg-hover'
                : activeNowCueId === cue.id
                  ? 'border-teal/60 bg-elevated'
                  : 'border-hairline bg-elevated hover:bg-hover'
            "
          >
            <span
              class="mt-1 h-2.5 w-1 shrink-0 rounded-full"
              :style="{ backgroundColor: charById.get(cue.character_id || '')?.color || 'var(--color-cobalt)' }"
            />
            <button
              type="button"
              class="min-w-0 flex-1 text-left"
              @click="selectCue(cue.id, cue.start_ms, false)"
              @dblclick="selectCue(cue.id, cue.start_ms, true)"
            >
              <div class="flex items-center justify-between gap-2">
                <span class="truncate text-[11px] font-semibold text-amber">
                  {{ charById.get(cue.character_id || '')?.name || 'Без персонажа' }}
                </span>
                <span class="font-mono-tabular shrink-0 text-[10px] text-ink-subtle">
                  {{ formatTimecodeSec(cue.start_ms / 1000) }}
                </span>
              </div>
              <div class="line-clamp-2 text-xs leading-snug text-ink">{{ cue.text }}</div>
            </button>
            <div class="flex shrink-0 flex-col items-end gap-1">
              <span
                class="rounded px-1.5 py-0.5 text-[10px] font-medium"
                :class="
                  cue.status === 'approved'
                    ? 'bg-ready/20 text-ready'
                    : cue.status === 'recorded'
                      ? 'bg-cobalt/20 text-cobalt'
                      : 'bg-canvas text-ink-muted'
                "
              >
                {{ statusLabel(cue.status) }}
              </span>
              <button
                type="button"
                aria-label="Редактировать реплику"
                class="rounded p-1 text-ink-subtle hover:bg-canvas hover:text-ink"
                @click="selectCue(cue.id, cue.start_ms, true)"
              >
                <Pencil class="h-3 w-3" />
              </button>
            </div>
          </div>
        </div>
      </div>

      <!-- Tab 2: Cue Inspector -->
      <CueInspector
        v-else-if="dockTab === 'editor'"
        :has-prev="selectedIndex > 0"
        :has-next="selectedIndex >= 0 && selectedIndex < sortedCues.length - 1"
        show-back-to-list
        @seek="emit('seek', $event)"
        @prev="stepCue(-1)"
        @next="stepCue(1)"
        @back="dockTab = 'list'"
      />

      <!-- Tab 3: Subtitle Importer & JASSUB Style -->
      <SubtitleStylerPanel v-else />
    </div>
  </aside>
</template>
