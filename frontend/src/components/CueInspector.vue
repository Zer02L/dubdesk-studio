<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import {
  Check,
  Mic,
  Play,
  Plus,
  Square,
  Trash2,
  Upload,
} from '@lucide/vue';
import { apiClient, audioStreamUrl, type CueTakeDTO } from '../api/client';
import { useProjectStore } from '../stores/project';
import { useToastStore } from '../stores/toast';
import { useTransportStore } from '../stores/transport';
import { CUE_STATUS_META, formatFullTimecode } from '../utils/studioConstants';

const projectStore = useProjectStore();
const transport = useTransportStore();
const toastStore = useToastStore();

const selectedCue = computed(() => {
  const id = projectStore.selectedCueId;
  if (!id || !projectStore.snapshot) return null;
  return projectStore.snapshot.cues.find((c) => c.id === id) || null;
});

const charId = ref('');
const startMs = ref(0);
const endMs = ref(0);
const text = ref('');
const secondaryText = ref('');
const status = ref('pending');
const reviewNote = ref('');
const saving = ref(false);

const isRecording = ref(false);
const recordElapsedMs = ref(0);
const uploadingTake = ref(false);
const takeInputEl = ref<HTMLInputElement | null>(null);
const previewAudio = ref<HTMLAudioElement | null>(null);

let mediaRecorder: MediaRecorder | null = null;
let recordChunks: Blob[] = [];
let recordTimer: ReturnType<typeof setInterval> | null = null;
let mediaStream: MediaStream | null = null;

const assignedActorId = computed(() => {
  if (!charId.value || !projectStore.snapshot) return '';
  const ch = projectStore.snapshot.characters.find((c) => c.id === charId.value);
  return ch?.actor_id || '';
});

watch(
  selectedCue,
  (cue) => {
    if (!cue) return;
    charId.value = cue.character_id || '';
    startMs.value = cue.start_ms;
    endMs.value = cue.end_ms;
    text.value = cue.text;
    secondaryText.value = cue.secondary_text || '';
    status.value = cue.status || 'pending';
    reviewNote.value = cue.review_note || '';
  },
  { immediate: true }
);

async function saveCue(): Promise<void> {
  if (!selectedCue.value) return;
  saving.value = true;
  try {
    await projectStore.updateCue(selectedCue.value.id, {
      character_id: charId.value,
      start_ms: Math.max(0, Math.round(startMs.value)),
      end_ms: Math.max(Math.round(startMs.value) + 100, Math.round(endMs.value)),
      text: text.value,
      secondary_text: secondaryText.value,
      status: status.value,
      review_note: reviewNote.value,
    });
    toastStore.success('Реплика сохранена');
  } finally {
    saving.value = false;
  }
}

function setStartFromPlayhead(): void {
  const curMs = Math.round(transport.currentTimeSec * 1000);
  startMs.value = curMs;
  if (endMs.value <= curMs + 100) {
    endMs.value = curMs + 1500;
  }
}

function setEndFromPlayhead(): void {
  const curMs = Math.round(transport.currentTimeSec * 1000);
  endMs.value = Math.max(startMs.value + 150, curMs);
}

async function createCueHere(): Promise<void> {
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
  }
}

async function deleteSelectedCue(): Promise<void> {
  if (!selectedCue.value || !projectStore.projectId) return;
  await apiClient.DELETE('/api/cues/{cueId}', {
    params: { path: { cueId: selectedCue.value.id } },
  });
  projectStore.selectedCueId = null;
  await projectStore.openProject(projectStore.projectId);
  toastStore.info('Реплика удалена');
}

function cleanupRecorder(): void {
  if (recordTimer) {
    clearInterval(recordTimer);
    recordTimer = null;
  }
  if (mediaStream) {
    for (const tr of mediaStream.getTracks()) tr.stop();
    mediaStream = null;
  }
  mediaRecorder = null;
  isRecording.value = false;
}

async function toggleMicRecording(): Promise<void> {
  if (!selectedCue.value) return;
  if (isRecording.value && mediaRecorder) {
    mediaRecorder.stop();
    return;
  }
  try {
    mediaStream = await navigator.mediaDevices.getUserMedia({ audio: true });
    recordChunks = [];
    const mime = MediaRecorder.isTypeSupported('audio/webm;codecs=opus') ? 'audio/webm;codecs=opus' : '';
    mediaRecorder = mime ? new MediaRecorder(mediaStream, { mimeType: mime }) : new MediaRecorder(mediaStream);
    const targetCueId = selectedCue.value.id;
    const actor = assignedActorId.value;
    const startedAt = Date.now();
    recordElapsedMs.value = 0;

    mediaRecorder.ondataavailable = (ev) => {
      if (ev.data.size > 0) recordChunks.push(ev.data);
    };
    mediaRecorder.onstop = async () => {
      const blob = new Blob(recordChunks, { type: mediaRecorder?.mimeType || 'audio/webm' });
      cleanupRecorder();
      if (blob.size < 256) return;
      uploadingTake.value = true;
      try {
        await projectStore.uploadCueTake(targetCueId, blob, {
          actorId: actor,
          filename: `take_${Date.now()}.webm`,
        });
        toastStore.success('Дубль записан и привязан к реплике');
      } catch (err) {
        toastStore.error(err instanceof Error ? err.message : 'Ошибка загрузки дубля');
      } finally {
        uploadingTake.value = false;
      }
    };

    mediaRecorder.start(100);
    isRecording.value = true;
    recordTimer = setInterval(() => {
      recordElapsedMs.value = Date.now() - startedAt;
    }, 100);
  } catch {
    cleanupRecorder();
    toastStore.error('Нет доступа к микрофону в браузере');
  }
}

async function handleTakeFileUpload(e: Event): Promise<void> {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = '';
  if (!file || !selectedCue.value) return;
  uploadingTake.value = true;
  try {
    await projectStore.uploadCueTake(selectedCue.value.id, file, {
      actorId: assignedActorId.value,
      filename: file.name,
    });
    toastStore.success(`Дубль «${file.name}» добавлен`);
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Ошибка загрузки файла дубля');
  } finally {
    uploadingTake.value = false;
  }
}

function playTake(tk: CueTakeDTO): void {
  if (!projectStore.projectId) return;
  const rel = tk.opus_rel_path || tk.wav_rel_path;
  if (!rel) return;
  if (previewAudio.value) {
    previewAudio.value.pause();
  }
  const aud = new Audio(audioStreamUrl(projectStore.projectId, rel));
  previewAudio.value = aud;
  void aud.play().catch(() => {});
}

async function setActiveTake(takeId: string): Promise<void> {
  if (!selectedCue.value) return;
  await projectStore.updateCue(selectedCue.value.id, { active_take_id: takeId });
  toastStore.info('Выбран активный дубль');
}

async function removeTake(takeId: string): Promise<void> {
  if (!selectedCue.value) return;
  try {
    await projectStore.deleteCueTake(selectedCue.value.id, takeId);
    toastStore.info('Дубль удалён');
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Ошибка удаления дубля');
  }
}

onBeforeUnmount(() => {
  cleanupRecorder();
  previewAudio.value?.pause();
});
</script>

<template>
  <div class="flex h-full min-h-0 flex-col overflow-y-auto p-3 text-xs">
    <input ref="takeInputEl" type="file" accept="audio/*" class="hidden" @change="handleTakeFileUpload" />

    <div class="mb-2.5 flex items-center justify-between">
      <h3 class="font-display text-xs font-bold tracking-wide text-ink uppercase">Инспектор реплики</h3>
      <div class="flex items-center gap-1">
        <button
          type="button"
          class="inline-flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] font-semibold text-amber hover:border-amber/60 hover:bg-hover"
          @click="createCueHere"
        >
          <Plus class="h-3 w-3" />
          Добавить
        </button>
        <button
          v-if="selectedCue"
          type="button"
          aria-label="Удалить реплику"
          class="rounded border border-hairline bg-elevated p-1 text-ink-muted hover:border-record/50 hover:text-record"
          @click="deleteSelectedCue"
        >
          <Trash2 class="h-3.5 w-3.5" />
        </button>
      </div>
    </div>

    <div v-if="!selectedCue" class="rounded-lg border border-dashed border-hairline bg-elevated/40 p-5 text-center text-ink-muted">
      Выберите реплику в сценарии слева или на таймлайне, чтобы редактировать текст, тайминги и дубли.
    </div>

    <form v-else class="space-y-3" @submit.prevent="saveCue">
      <div>
        <label class="mb-1 block text-[11px] font-medium text-ink-muted">Персонаж</label>
        <select
          v-model="charId"
          class="w-full rounded border border-hairline bg-elevated px-2.5 py-1.5 text-xs text-ink"
        >
          <option value="">— Без персонажа —</option>
          <option
            v-for="ch in projectStore.snapshot?.characters || []"
            :key="ch.id"
            :value="ch.id"
          >
            {{ ch.name }}
          </option>
        </select>
      </div>

      <!-- Timing grid with playhead capture -->
      <div class="grid grid-cols-2 gap-2">
        <div>
          <div class="mb-1 flex items-center justify-between text-[11px] text-ink-muted">
            <span>Начало (мс)</span>
            <button type="button" class="text-[10px] text-amber hover:underline" @click="setStartFromPlayhead">
              От курсора
            </button>
          </div>
          <input
            v-model.number="startMs"
            type="number"
            min="0"
            step="50"
            class="w-full rounded border border-hairline bg-elevated px-2 py-1 font-mono-tabular text-xs text-ink"
          />
        </div>
        <div>
          <div class="mb-1 flex items-center justify-between text-[11px] text-ink-muted">
            <span>Конец (мс)</span>
            <button type="button" class="text-[10px] text-amber hover:underline" @click="setEndFromPlayhead">
              От курсора
            </button>
          </div>
          <input
            v-model.number="endMs"
            type="number"
            min="100"
            step="50"
            class="w-full rounded border border-hairline bg-elevated px-2 py-1 font-mono-tabular text-xs text-ink"
          />
        </div>
      </div>

      <div>
        <label class="mb-1 block text-[11px] font-medium text-ink-muted">Текст дубляжа</label>
        <textarea
          v-model="text"
          rows="3"
          class="w-full rounded border border-hairline bg-elevated px-2.5 py-1.5 text-xs text-ink"
          @keydown.ctrl.enter.prevent="saveCue"
        />
      </div>

      <div>
        <label class="mb-1 block text-[11px] font-medium text-ink-muted">Оригинал / EN</label>
        <textarea
          v-model="secondaryText"
          rows="2"
          class="w-full rounded border border-hairline bg-elevated px-2.5 py-1.5 text-xs text-ink-muted"
          @keydown.ctrl.enter.prevent="saveCue"
        />
      </div>

      <!-- Status pills -->
      <div>
        <label class="mb-1 block text-[11px] font-medium text-ink-muted">Статус реплики</label>
        <div class="grid grid-cols-4 gap-1">
          <button
            v-for="(meta, key) in CUE_STATUS_META"
            :key="key"
            type="button"
            class="rounded border px-1.5 py-1 text-[10px] font-semibold transition-colors"
            :class="status === key ? meta.badgeCls : 'border-hairline bg-elevated text-ink-subtle hover:text-ink'"
            @click="status = key"
          >
            {{ meta.label }}
          </button>
        </div>
      </div>

      <div>
        <label class="mb-1 block text-[11px] font-medium text-ink-muted">Режиссёрская заметка</label>
        <input
          v-model="reviewNote"
          type="text"
          placeholder="Интонация, пауза, акцент..."
          class="w-full rounded border border-hairline bg-elevated px-2.5 py-1 text-xs text-ink"
        />
      </div>

      <button
        type="submit"
        :disabled="saving"
        class="w-full rounded bg-amber py-1.5 text-xs font-bold text-canvas hover:bg-amber/90 disabled:opacity-50"
      >
        {{ saving ? 'Сохранение...' : 'Сохранить (Ctrl+Enter)' }}
      </button>

      <!-- Per-cue voice takes (MediaRecorder + file upload + active take selector) -->
      <div class="border-t border-hairline pt-3">
        <div class="mb-2 flex items-center justify-between">
          <span class="font-display text-[11px] font-bold tracking-wide text-ink uppercase">
            Дубли ({{ selectedCue.takes.length }})
          </span>
          <div class="flex items-center gap-1.5">
            <button
              type="button"
              :disabled="uploadingTake"
              class="flex items-center gap-1 rounded border px-2 py-1 text-[11px] font-semibold transition-colors"
              :class="
                isRecording
                  ? 'border-record bg-record text-white animate-pulse'
                  : 'border-rose-500/40 bg-rose-500/15 text-rose-300 hover:bg-rose-500/25'
              "
              @click="toggleMicRecording"
            >
              <Square v-if="isRecording" class="h-3 w-3 fill-current" />
              <Mic v-else class="h-3 w-3" />
              <span>{{ isRecording ? formatFullTimecode(recordElapsedMs).slice(0, 5) : 'Записать' }}</span>
            </button>

            <button
              type="button"
              :disabled="uploadingTake"
              title="Загрузить WAV/MP3 дубль"
              class="rounded border border-hairline bg-elevated p-1 text-ink-muted hover:text-ink"
              @click="takeInputEl?.click()"
            >
              <Upload class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        <div v-if="selectedCue.takes.length === 0" class="rounded bg-elevated/40 p-2 text-center text-[11px] text-ink-subtle">
          Дубли не записаны — используйте микрофон или комнату Double-Ender.
        </div>

        <div v-else class="space-y-1.5">
          <div
            v-for="(tk, idx) in selectedCue.takes"
            :key="tk.id"
            class="flex items-center justify-between gap-2 rounded border px-2 py-1.5"
            :class="
              selectedCue.active_take_id === tk.id
                ? 'border-teal/60 bg-teal/10'
                : 'border-hairline bg-elevated'
            "
          >
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-1.5">
                <span class="font-mono-tabular text-[11px] font-semibold text-ink">
                  Дубль #{{ selectedCue.takes.length - idx }}
                </span>
                <span v-if="tk.duration_ms > 0" class="font-mono-tabular text-[10px] text-ink-subtle">
                  {{ (tk.duration_ms / 1000).toFixed(1) }}с
                </span>
              </div>
            </div>

            <div class="flex shrink-0 items-center gap-1">
              <button
                type="button"
                title="Прослушать дубль"
                class="rounded border border-hairline bg-surface p-1 text-ink-muted hover:text-ink"
                @click="playTake(tk)"
              >
                <Play class="h-3 w-3" />
              </button>
              <button
                type="button"
                :title="selectedCue.active_take_id === tk.id ? 'Активный дубль' : 'Выбрать активным'"
                class="rounded border p-1 transition-colors"
                :class="
                  selectedCue.active_take_id === tk.id
                    ? 'border-teal bg-teal text-canvas'
                    : 'border-hairline bg-surface text-ink-muted hover:text-ink'
                "
                @click="setActiveTake(tk.id)"
              >
                <Check class="h-3 w-3" />
              </button>
              <button
                type="button"
                title="Удалить дубль"
                class="rounded border border-hairline bg-surface p-1 text-ink-subtle hover:border-record/50 hover:text-record"
                @click="removeTake(tk.id)"
              >
                <Trash2 class="h-3 w-3" />
              </button>
            </div>
          </div>
        </div>
      </div>
    </form>
  </div>
</template>
