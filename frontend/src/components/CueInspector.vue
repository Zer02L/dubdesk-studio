<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { ArrowLeft, Check, ChevronLeft, ChevronRight, Clock, Plus, Trash2 } from '@lucide/vue';
import { apiClient } from '../api/client';
import { useProjectStore } from '../stores/project';
import { useToastStore } from '../stores/toast';
import { useTransportStore } from '../stores/transport';
import { formatTimecodeSec } from '../utils/timelineMath';

const props = defineProps<{
  hasPrev?: boolean;
  hasNext?: boolean;
  showBackToList?: boolean;
}>();

const emit = defineEmits<{
  (e: 'seek', sec: number): void;
  (e: 'prev'): void;
  (e: 'next'): void;
  (e: 'back'): void;
}>();

const projectStore = useProjectStore();
const toastStore = useToastStore();
const transport = useTransportStore();

const cue = computed(() => {
  const id = projectStore.selectedCueId;
  return projectStore.snapshot?.cues.find((c) => c.id === id) || null;
});

const editText = ref('');
const editSecondary = ref('');
const editCharId = ref('');
const editStatus = ref('pending');
const editStartSec = ref(0);
const editEndSec = ref(1);
const editNote = ref('');
const saving = ref(false);

const durationBadge = computed(() => Math.max(0.2, editEndSec.value - editStartSec.value).toFixed(2));

const statusOptions = [
  { id: 'pending', label: 'Ожидает' },
  { id: 'recorded', label: 'Записан' },
  { id: 'approved', label: 'Утверждён' },
];

watch(
  cue,
  (val) => {
    if (!val) return;
    editText.value = val.text;
    editSecondary.value = val.secondary_text;
    editCharId.value = val.character_id || '';
    editStatus.value = val.status;
    editStartSec.value = Number((val.start_ms / 1000).toFixed(2));
    editEndSec.value = Number((val.end_ms / 1000).toFixed(2));
    editNote.value = val.review_note;
  },
  { immediate: true }
);

async function saveCue(): Promise<void> {
  if (!cue.value || saving.value) return;
  saving.value = true;
  try {
    await projectStore.updateCue(cue.value.id, {
      character_id: editCharId.value,
      start_ms: Math.round(editStartSec.value * 1000),
      end_ms: Math.round(Math.max(editStartSec.value + 0.2, editEndSec.value) * 1000),
      text: editText.value,
      secondary_text: editSecondary.value,
      status: editStatus.value,
      review_note: editNote.value,
    });
    toastStore.success('Реплика сохранена');
  } catch (e) {
    toastStore.error(e instanceof Error ? e.message : 'Ошибка сохранения реплики');
  } finally {
    saving.value = false;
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
    toastStore.success('Добавлена новая реплика');
  }
}

async function deleteSelectedCue(): Promise<void> {
  if (!cue.value || !projectStore.projectId) return;
  await apiClient.DELETE('/api/cues/{cueId}', {
    params: { path: { cueId: cue.value.id } },
  });
  projectStore.selectedCueId = null;
  await projectStore.openProject(projectStore.projectId);
  toastStore.info('Реплика удалена');
}

function stampStartFromPlayhead(): void {
  editStartSec.value = Number(transport.currentTimeSec.toFixed(2));
  if (editEndSec.value <= editStartSec.value) {
    editEndSec.value = Number((editStartSec.value + 1.5).toFixed(2));
  }
}

function stampEndFromPlayhead(): void {
  editEndSec.value = Number(Math.max(editStartSec.value + 0.3, transport.currentTimeSec).toFixed(2));
}
</script>

<template>
  <div class="flex flex-col gap-3">
    <div class="flex flex-wrap items-center justify-between gap-2 border-b border-hairline pb-2">
      <div class="flex items-center gap-1.5">
        <button
          v-if="props.showBackToList"
          type="button"
          class="inline-flex items-center gap-1 rounded border border-border-strong bg-elevated px-2 py-1 text-xs text-ink-muted hover:bg-hover hover:text-ink"
          @click="emit('back')"
        >
          <ArrowLeft class="h-3.5 w-3.5 shrink-0" />
          <span>Список</span>
        </button>

        <button
          type="button"
          aria-label="Предыдущая реплика"
          :disabled="props.hasPrev === false"
          class="rounded border border-border-strong bg-elevated p-1 text-ink-muted hover:bg-hover hover:text-ink disabled:opacity-40"
          @click="emit('prev')"
        >
          <ChevronLeft class="h-3.5 w-3.5" />
        </button>
        <button
          type="button"
          aria-label="Следующая реплика"
          :disabled="props.hasNext === false"
          class="rounded border border-border-strong bg-elevated p-1 text-ink-muted hover:bg-hover hover:text-ink disabled:opacity-40"
          @click="emit('next')"
        >
          <ChevronRight class="h-3.5 w-3.5" />
        </button>
      </div>

      <button
        type="button"
        class="inline-flex items-center gap-1 rounded border border-border-strong bg-elevated px-2.5 py-1 text-xs font-medium text-ink hover:bg-hover"
        @click="addCueAtPlayhead"
      >
        <Plus class="h-3.5 w-3.5 shrink-0 text-amber" />
        <span>Добавить</span>
      </button>
    </div>

    <div v-if="!cue" class="space-y-2 py-2 text-xs text-ink-muted">
      <p>Выберите реплику на таймлайне или из списка, чтобы отредактировать текст, таймкод и статус.</p>
      <div v-if="projectStore.loading" class="rounded bg-elevated p-3 text-ink-muted">Загрузка реплик...</div>
      <div v-else-if="projectStore.error" class="rounded bg-elevated p-3 text-record">
        {{ projectStore.error }}
        <button type="button" class="ml-2 underline" @click="projectStore.ensureInitialProject()">Повторить</button>
      </div>
      <div v-else-if="!(projectStore.snapshot?.cues || []).length" class="rounded bg-elevated p-3 text-ink-muted">
        Список реплик пуст. Нажмите «Добавить» или импортируйте субтитры.
      </div>
      <div v-else class="max-h-72 space-y-1 overflow-y-auto pt-1">
        <button
          v-for="row in (projectStore.snapshot?.cues || []).slice(0, 80)"
          :key="row.id"
          type="button"
          class="flex w-full items-start justify-between gap-2 rounded border border-hairline bg-elevated px-2.5 py-1.5 text-left hover:bg-hover"
          @click="
            projectStore.selectedCueId = row.id;
            emit('seek', row.start_ms / 1000);
          "
        >
          <div class="min-w-0 flex-1">
            <div class="font-mono-tabular text-[11px] text-amber">{{ formatTimecodeSec(row.start_ms / 1000) }}</div>
            <div class="truncate text-xs text-ink">{{ row.text }}</div>
          </div>
          <span class="shrink-0 rounded bg-canvas px-1.5 py-0.5 text-[10px] text-ink-muted">{{ row.status }}</span>
        </button>
      </div>
    </div>

    <div v-else class="space-y-2.5 text-xs" @keydown.ctrl.enter.prevent="saveCue" @keydown.meta.enter.prevent="saveCue">
      <div class="grid grid-cols-2 gap-2">
        <div>
          <div class="mb-1 flex items-center justify-between">
            <label for="cue-start" class="text-ink-muted">Начало (с)</label>
            <button
              type="button"
              class="inline-flex items-center gap-0.5 text-[11px] text-amber hover:underline"
              title="Подставить текущее время плеера"
              @click="stampStartFromPlayhead"
            >
              <Clock class="h-3 w-3 shrink-0" />
              <span>С плеера</span>
            </button>
          </div>
          <input
            id="cue-start"
            v-model.number="editStartSec"
            type="number"
            step="0.05"
            class="font-mono-tabular w-full rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-ink"
          />
        </div>
        <div>
          <div class="mb-1 flex items-center justify-between">
            <label for="cue-end" class="text-ink-muted">Конец (с) · {{ durationBadge }} с</label>
            <button
              type="button"
              class="inline-flex items-center gap-0.5 text-[11px] text-amber hover:underline"
              title="Подставить текущее время плеера"
              @click="stampEndFromPlayhead"
            >
              <Clock class="h-3 w-3 shrink-0" />
              <span>С плеера</span>
            </button>
          </div>
          <input
            id="cue-end"
            v-model.number="editEndSec"
            type="number"
            step="0.05"
            class="font-mono-tabular w-full rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-ink"
          />
        </div>
      </div>

      <div>
        <label for="cue-char" class="mb-1 block text-ink-muted">Персонаж</label>
        <select
          id="cue-char"
          v-model="editCharId"
          class="w-full rounded border border-border-strong bg-elevated px-2 py-1.5 text-ink"
        >
          <option value="">Без персонажа</option>
          <option v-for="ch in projectStore.snapshot?.characters || []" :key="ch.id" :value="ch.id">
            {{ ch.name }}
          </option>
        </select>
      </div>

      <div>
        <span class="mb-1 block text-ink-muted">Статус дубля</span>
        <div class="grid grid-cols-3 gap-1">
          <button
            v-for="opt in statusOptions"
            :key="opt.id"
            type="button"
            class="rounded border px-2 py-1 font-semibold transition-colors"
            :class="
              editStatus === opt.id
                ? 'border-amber bg-amber text-canvas'
                : 'border-border-strong bg-elevated text-ink-muted hover:bg-hover hover:text-ink'
            "
            @click="editStatus = opt.id"
          >
            {{ opt.label }}
          </button>
        </div>
      </div>

      <div>
        <label for="cue-text" class="mb-1 block text-ink-muted">Текст дубляжа</label>
        <textarea
          id="cue-text"
          v-model="editText"
          rows="3"
          class="w-full rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-ink"
        />
      </div>

      <div>
        <label for="cue-secondary" class="mb-1 block text-ink-muted">Оригинальный текст (EN / JP)</label>
        <textarea
          id="cue-secondary"
          v-model="editSecondary"
          rows="2"
          class="w-full rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-ink-muted"
        />
      </div>

      <div>
        <label for="cue-note" class="mb-1 block text-ink-muted">Режиссёрская заметка</label>
        <input
          id="cue-note"
          v-model="editNote"
          type="text"
          class="w-full rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-ink"
        />
      </div>

      <div class="flex items-center justify-between gap-2 pt-1">
        <button
          type="button"
          class="inline-flex items-center gap-1 rounded border border-record/40 px-2.5 py-1.5 text-record hover:bg-hover"
          @click="deleteSelectedCue"
        >
          <Trash2 class="h-3.5 w-3.5 shrink-0" />
          <span>Удалить</span>
        </button>

        <button
          type="button"
          :disabled="saving"
          class="inline-flex items-center gap-1.5 rounded bg-amber px-3 py-1.5 font-semibold text-canvas hover:opacity-90 disabled:opacity-50"
          @click="saveCue"
        >
          <Check class="h-3.5 w-3.5 shrink-0" />
          <span>{{ saving ? 'Сохранение...' : 'Сохранить (Ctrl+Enter)' }}</span>
        </button>
      </div>
    </div>
  </div>
</template>
