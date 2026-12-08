<script setup lang="ts">
import { ref } from 'vue';
import { Download, Film, Cpu, FolderSync, Upload, XCircle, AlertTriangle } from '@lucide/vue';
import {
  apiClient,
  exportDownloadUrl,
  subtitleExportUrl,
  uploadAudioTrackMultipart,
  type AIJobStatus,
} from '../api/client';
import { useProjectStore } from '../stores/project';
import { useRoomStore } from '../stores/room';
import { useSystemStore } from '../stores/system';
import { useToastStore } from '../stores/toast';

const emit = defineEmits<{
  (e: 'open-settings', tab: 'ffmpeg' | 'network'): void;
}>();

const projectStore = useProjectStore();
const roomStore = useRoomStore();
const systemStore = useSystemStore();
const toastStore = useToastStore();

const renderFormat = ref<'mkv' | 'mp4'>('mkv');
const burnSubtitles = ref(true);
const renderBusy = ref(false);
const importBusy = ref(false);
const importNote = ref('');
const aiJob = ref<AIJobStatus | null>(null);
const aiError = ref('');

async function startRender(): Promise<void> {
  if (!projectStore.projectId || renderBusy.value) return;
  renderBusy.value = true;
  try {
    await apiClient.POST('/api/projects/{id}/render', {
      params: { path: { id: projectStore.projectId } },
      body: {
        format: renderFormat.value,
        burn_subtitles: burnSubtitles.value,
      },
    });
    await projectStore.openProject(projectStore.projectId);
    toastStore.success('Рендер поставлен в очередь');
  } finally {
    renderBusy.value = false;
  }
}

async function cancelRender(jobId: string): Promise<void> {
  await apiClient.POST('/api/render-jobs/{jobId}/cancel', {
    params: { path: { jobId } },
  });
  if (projectStore.projectId) {
    await projectStore.openProject(projectStore.projectId);
  }
  toastStore.info('Задача рендера отменена');
}

async function handleImportExternalAudio(e: Event): Promise<void> {
  const input = e.target as HTMLInputElement;
  const files = Array.from(input.files || []);
  const projectId = projectStore.projectId;
  if (!files.length || !projectId || importBusy.value) return;

  importBusy.value = true;
  let completed = 0;
  const failed: string[] = [];
  importNote.value = `Импорт 0 / ${files.length} дорожек...`;

  try {
    let cursor = 0;
    const workers = Array.from({ length: Math.min(2, files.length) }, async () => {
      while (cursor < files.length) {
        const f = files[cursor++];
        try {
          await uploadAudioTrackMultipart(projectId, f, { source: 'import' });
          completed += 1;
          importNote.value = `Импорт ${completed} / ${files.length} дорожек...`;
        } catch (err) {
          failed.push(err instanceof Error ? err.message : `Ошибка импорта ${f.name}`);
        }
      }
    });

    await Promise.all(workers);

    if (completed > 0) {
      await projectStore.openProject(projectId);
    }

    if (failed.length === 0) {
      importNote.value = `Импортировано дорожек: ${completed}`;
      toastStore.success(importNote.value);
    } else if (completed > 0) {
      importNote.value = `Импортировано: ${completed} из ${files.length} (ошибок: ${failed.length})`;
      toastStore.error(importNote.value);
    } else {
      importNote.value = failed[0] || 'Ошибка импорта аудио';
      toastStore.error(importNote.value);
    }
  } finally {
    importBusy.value = false;
    input.value = '';
  }
}

async function dispatchAI(kind: 'demucs' | 'whisperx' | 'denoise'): Promise<void> {
  if (!projectStore.projectId) return;
  aiError.value = '';
  const { data, error } = await apiClient.POST('/api/projects/{id}/ai/jobs', {
    params: { path: { id: projectStore.projectId } },
    body: { kind },
  });
  if (error || !data) {
    aiError.value = 'Не удалось запустить AI-задачу (проверьте ai-worker)';
    return;
  }
  aiJob.value = data;
  toastStore.info(`AI-задача ${kind} запущена`);
}
</script>

<template>
  <div class="mx-auto grid w-full max-w-[1440px] gap-3 sm:gap-4 lg:grid-cols-12">
    <!-- Left: DAW Exports & Subtitles -->
    <section class="space-y-4 rounded-lg border border-hairline bg-surface p-3 text-xs sm:p-4 lg:col-span-6">
      <div class="flex items-center gap-2 border-b border-hairline pb-3">
        <Download class="h-4 w-4 shrink-0 text-amber" />
        <h2 class="font-display text-sm font-bold text-ink">Экспорт в DAW (.RPP / .otio) и субтитры</h2>
      </div>

      <div v-if="projectStore.projectId" class="grid grid-cols-1 gap-2 sm:grid-cols-3">
        <a
          :href="exportDownloadUrl(projectStore.projectId, 'rpp')"
          class="flex flex-col gap-1 rounded border border-border-strong bg-elevated p-3 hover:border-amber hover:bg-hover"
        >
          <span class="font-bold text-ink">REAPER (.RPP)</span>
          <span class="text-[11px] text-ink-muted">Точный FPS, 0x01BBGGRR, &lt;NOTES&gt;, стемы</span>
        </a>
        <a
          :href="exportDownloadUrl(projectStore.projectId, 'otio')"
          class="flex flex-col gap-1 rounded border border-border-strong bg-elevated p-3 hover:border-amber hover:bg-hover"
        >
          <span class="font-bold text-ink">DaVinci / Premiere (.otio)</span>
          <span class="text-[11px] text-ink-muted">OpenTimelineIO RationalTime</span>
        </a>
        <a
          :href="exportDownloadUrl(projectStore.projectId, 'stems.zip')"
          class="flex flex-col gap-1 rounded border border-border-strong bg-elevated p-3 hover:border-amber hover:bg-hover"
        >
          <span class="font-bold text-ink">Архив проекта (.ZIP)</span>
          <span class="text-[11px] text-ink-muted">Стемы + RPP + OTIO + ASS + project.json</span>
        </a>
      </div>

      <div v-if="projectStore.projectId" class="flex flex-wrap gap-2 border-t border-hairline pt-3">
        <a
          :href="subtitleExportUrl(projectStore.projectId, 'ass')"
          class="rounded border border-border-strong bg-elevated px-3 py-1.5 font-medium text-ink hover:bg-hover"
        >
          Скачать .ASS
        </a>
        <a
          :href="subtitleExportUrl(projectStore.projectId, 'srt')"
          class="rounded border border-border-strong bg-elevated px-3 py-1.5 font-medium text-ink hover:bg-hover"
        >
          Скачать .SRT
        </a>
        <a
          :href="subtitleExportUrl(projectStore.projectId, 'vtt')"
          class="rounded border border-border-strong bg-elevated px-3 py-1.5 font-medium text-ink hover:bg-hover"
        >
          Скачать .VTT
        </a>
        <a
          :href="subtitleExportUrl(projectStore.projectId, 'csv')"
          class="rounded border border-border-strong bg-elevated px-3 py-1.5 font-medium text-ink hover:bg-hover"
        >
          Сценарий Excel (.CSV)
        </a>
      </div>

      <!-- Import external WAV/OGG (e.g. Craig Bot) + reaper_watch status -->
      <div class="space-y-2 border-t border-hairline pt-3">
        <div class="flex items-center justify-between">
          <div class="flex items-center gap-1.5 font-semibold text-ink">
            <FolderSync class="h-4 w-4 shrink-0 text-teal" />
            <span>Мультитрек-импорт &amp; reaper_watch/</span>
          </div>
          <label
            class="inline-flex items-center gap-1 rounded border border-border-strong bg-elevated px-2.5 py-1 font-medium text-ink"
            :class="importBusy ? 'cursor-wait opacity-50' : 'cursor-pointer hover:bg-hover'"
          >
            <Upload class="h-3.5 w-3.5 shrink-0 text-amber" />
            <span>Импорт WAV/OGG</span>
            <input
              type="file"
              multiple
              accept="audio/*"
              :disabled="importBusy"
              class="sr-only"
              @change="handleImportExternalAudio"
            />
          </label>
        </div>
        <p class="text-[11px] text-ink-muted">
          Откройте `.RPP` в REAPER и сделайте рендер в папку
          <code class="font-mono-tabular text-ink">reaper_watch/</code> — хаб автоматически подхватит мастер-дорожку в
          проект.
        </p>
        <p v-if="importNote" class="text-teal">{{ importNote }}</p>
      </div>
    </section>

    <!-- Right: 2-Stage FFmpeg Render & Optional AI Worker -->
    <section class="space-y-4 rounded-lg border border-hairline bg-surface p-3 text-xs sm:p-4 lg:col-span-6">
      <div class="flex items-center gap-2 border-b border-hairline pb-3">
        <Film class="h-4 w-4 shrink-0 text-amber" />
        <h2 class="font-display text-sm font-bold text-ink">Встроенный 2-ступенчатый рендер (FFmpeg)</h2>
      </div>

      <div
        v-if="systemStore.health && !systemStore.health.ffmpeg.available"
        class="flex flex-wrap items-center justify-between gap-2 rounded border border-amber/50 bg-elevated p-3"
      >
        <div class="flex items-center gap-2 text-amber">
          <AlertTriangle class="h-4 w-4 shrink-0" />
          <span>FFmpeg не найден: рендер видео недоступен.</span>
        </div>
        <button
          type="button"
          class="rounded bg-amber px-3 py-1 font-bold text-canvas hover:opacity-90"
          @click="emit('open-settings', 'ffmpeg')"
        >
          Настроить FFmpeg
        </button>
      </div>

      <div class="flex flex-wrap items-center gap-3">
        <select
          v-model="renderFormat"
          aria-label="Формат контейнера рендера"
          class="rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-ink"
        >
          <option value="mkv">MKV (Matroska)</option>
          <option value="mp4">MP4 (H.264 + AAC)</option>
        </select>

        <label class="flex items-center gap-2 text-ink-muted">
          <input v-model="burnSubtitles" type="checkbox" class="accent-amber" />
          <span>Вшить субтитры (.ASS + шрифты MKV)</span>
        </label>

        <button
          type="button"
          :disabled="renderBusy || !systemStore.health?.ffmpeg.available"
          class="w-full rounded bg-amber px-4 py-1.5 font-bold text-canvas hover:opacity-90 disabled:opacity-50 sm:w-auto"
          @click="startRender"
        >
          {{ renderBusy ? 'Запуск...' : 'Собрать финал (Sidechain Ducking)' }}
        </button>
      </div>

      <div v-if="roomStore.renderProgress" class="rounded border border-border-strong bg-elevated p-3">
        <div class="font-mono-tabular flex justify-between">
          <span class="font-semibold text-ink">Статус: {{ roomStore.renderProgress.status }}</span>
          <span class="text-amber">{{ Math.round(roomStore.renderProgress.progress * 100) }}%</span>
        </div>
        <div class="mt-2 h-2 w-full overflow-hidden rounded bg-canvas">
          <div class="h-full bg-amber" :style="{ width: `${Math.round(roomStore.renderProgress.progress * 100)}%` }" />
        </div>
        <p v-if="roomStore.renderProgress.error" class="mt-1.5 text-record">{{ roomStore.renderProgress.error }}</p>
      </div>

      <div class="space-y-1.5">
        <div class="font-semibold text-ink">Очередь рендера</div>
        <div v-if="projectStore.loading && !projectStore.snapshot" class="text-ink-muted">
          Загрузка задач рендера...
        </div>
        <div v-else-if="projectStore.error" class="text-record">
          {{ projectStore.error }}
          <button type="button" class="ml-2 underline" @click="projectStore.ensureInitialProject()">Повторить</button>
        </div>
        <div v-else-if="!projectStore.snapshot?.render_jobs.length" class="text-ink-subtle">
          Задач рендера пока нет.
        </div>
        <div
          v-for="job in projectStore.snapshot?.render_jobs || []"
          :key="job.id"
          class="flex items-center justify-between gap-2 rounded bg-elevated px-3 py-2"
        >
          <div class="min-w-0">
            <div class="font-mono-tabular truncate font-semibold text-ink">{{ job.output_rel_path || job.id }}</div>
            <div class="font-mono-tabular text-[11px] text-ink-muted">
              {{ job.status }} · {{ Math.round(job.progress * 100) }}%
              <span v-if="job.error_text" class="text-record">— {{ job.error_text }}</span>
            </div>
          </div>
          <div class="flex shrink-0 items-center gap-1.5">
            <button
              v-if="job.status === 'running' || job.status === 'queued'"
              type="button"
              aria-label="Отменить задачу рендера"
              class="rounded p-1 text-record hover:bg-hover"
              @click="cancelRender(job.id)"
            >
              <XCircle class="h-4 w-4" />
            </button>
            <a
              v-if="job.status === 'completed' && job.output_rel_path"
              :href="`/api/projects/${encodeURIComponent(projectStore.projectId)}/exports/${encodeURIComponent(job.output_rel_path.replace(/^exports\//, ''))}`"
              class="rounded bg-ready px-2.5 py-1 font-bold text-canvas"
            >
              Скачать
            </a>
          </div>
        </div>
      </div>

      <!-- Optional AI-Worker -->
      <div class="space-y-2 border-t border-hairline pt-3">
        <div class="flex items-center justify-between">
          <div class="flex items-center gap-1.5 font-semibold text-ink">
            <Cpu class="h-4 w-4 shrink-0 text-teal" />
            <span>Опциональный AI-пакет (ai-worker)</span>
          </div>
          <span
            class="font-mono-tabular rounded px-2 py-0.5 text-[11px]"
            :class="systemStore.health?.ai_worker.available ? 'bg-ready/20 text-ready' : 'bg-canvas text-ink-muted'"
          >
            {{
              systemStore.health?.ai_worker.available ? `Онлайн (${systemStore.health.ai_worker.device})` : 'Не запущен'
            }}
          </span>
        </div>

        <p v-if="!systemStore.health?.ai_worker.available" class="text-[11px] text-ink-muted">
          Для выделения чистой M&amp;E-минусовки (Demucs), WhisperX и DeepFilterNet запустите
          <code class="font-mono-tabular text-ink"
            >cd ai-worker &amp;&amp; uv sync --extra all &amp;&amp; uv run uvicorn app:app</code
          >.
        </p>

        <div v-else class="flex flex-wrap gap-2">
          <button
            type="button"
            class="rounded border border-border-strong bg-elevated px-3 py-1.5 font-semibold text-ink hover:bg-hover"
            @click="dispatchAI('demucs')"
          >
            Выделить M&amp;E (Demucs)
          </button>
          <button
            type="button"
            class="rounded border border-border-strong bg-elevated px-3 py-1.5 font-semibold text-ink hover:bg-hover"
            @click="dispatchAI('whisperx')"
          >
            Выровнять тайминги (WhisperX)
          </button>
          <button
            type="button"
            class="rounded border border-border-strong bg-elevated px-3 py-1.5 font-semibold text-ink hover:bg-hover"
            @click="dispatchAI('denoise')"
          >
            Шумодав (DeepFilterNet)
          </button>
        </div>
        <p v-if="aiError" class="text-record">{{ aiError }}</p>
        <p v-if="aiJob" class="font-mono-tabular text-teal">AI Задача {{ aiJob.job_id }}: {{ aiJob.status }}</p>
      </div>
    </section>
  </div>
</template>
