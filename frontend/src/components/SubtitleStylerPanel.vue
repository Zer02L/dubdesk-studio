<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { Upload, Check, Subtitles } from '@lucide/vue';
import { apiClient, normalizeSnapshot, uploadSubtitlesMultipart, type SubtitleStyle } from '../api/client';
import { useProjectStore } from '../stores/project';
import { useToastStore } from '../stores/toast';

interface ProbeSubStream {
  index: number;
  codec_name?: string;
  language?: string;
  title?: string;
}

const projectStore = useProjectStore();
const toastStore = useToastStore();

const encodingHint = ref('auto');
const importMode = ref<'replace' | 'secondary'>('replace');
const importMsg = ref('');
const dragOver = ref(false);
const savingStyle = ref(false);
const extractingStream = ref<number | null>(null);

const activeRecord = computed(() => {
  const list = projectStore.snapshot?.subtitle_styles || [];
  return list.find((s) => s.is_active) || list[0] || null;
});

const embeddedSubStreams = computed<ProbeSubStream[]>(() => {
  const assets = projectStore.snapshot?.media_assets || [];
  const orig = [...assets].reverse().find((a) => a.kind === 'original_video');
  if (!orig?.codec_info_json) return [];
  try {
    const parsed = JSON.parse(orig.codec_info_json) as { subtitle_streams?: ProbeSubStream[] };
    return parsed.subtitle_streams || [];
  } catch {
    return [];
  }
});

const draft = ref<SubtitleStyle | null>(null);

watch(
  activeRecord,
  (rec) => {
    if (rec) {
      draft.value = { ...rec.style };
    }
  },
  { immediate: true }
);

async function importSubtitleFile(file: File): Promise<void> {
  if (!projectStore.projectId) return;
  importMsg.value = 'Импорт субтитров...';
  try {
    const res = await uploadSubtitlesMultipart(projectStore.projectId, file, encodingHint.value, importMode.value);
    projectStore.applySnapshot(res.snapshot);
    await projectStore.refreshWorkload();
    importMsg.value = `Загружено ${res.count} реплик (${res.format.toUpperCase()}, ${res.encoding})`;
    toastStore.success(importMsg.value);
  } catch (err) {
    const msg = err instanceof Error ? err.message : 'Ошибка импорта субтитров';
    importMsg.value = msg;
    toastStore.error(msg);
  }
}

async function handleSubtitleFile(e: Event): Promise<void> {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  if (file) {
    await importSubtitleFile(file);
  }
  input.value = '';
}

async function handleDropSubtitles(e: DragEvent): Promise<void> {
  dragOver.value = false;
  const file = e.dataTransfer?.files?.[0];
  if (file) {
    await importSubtitleFile(file);
  }
}

async function extractMkvSubtitles(streamIndex: number): Promise<void> {
  if (!projectStore.projectId || extractingStream.value !== null) return;
  extractingStream.value = streamIndex;
  try {
    const { data, error } = await apiClient.POST('/api/projects/{id}/subtitles/extract', {
      params: { path: { id: projectStore.projectId } },
      body: { stream_index: streamIndex },
    });
    if (error || !data) {
      toastStore.error('Не удалось извлечь субтитры из MKV (проверьте FFmpeg)');
      return;
    }
    projectStore.applySnapshot(normalizeSnapshot(data));
    await projectStore.refreshWorkload();
    toastStore.success(`Извлечена дорожка субтитров #${streamIndex}`);
  } finally {
    extractingStream.value = null;
  }
}

async function activatePreset(styleId: string): Promise<void> {
  if (!projectStore.projectId) return;
  await apiClient.PUT('/api/projects/{id}/subtitle-styles/{styleId}/activate', {
    params: { path: { id: projectStore.projectId, styleId } },
  });
  await projectStore.openProject(projectStore.projectId);
}

async function saveStyle(): Promise<void> {
  if (!activeRecord.value || !draft.value || !projectStore.projectId) return;
  savingStyle.value = true;
  try {
    await apiClient.PATCH('/api/subtitle-styles/{styleId}', {
      params: { path: { styleId: activeRecord.value.id } },
      body: {
        name: activeRecord.value.name,
        style: draft.value,
      },
    });
    await projectStore.openProject(projectStore.projectId);
    toastStore.success('Стиль субтитров применён в JASSUB');
  } finally {
    savingStyle.value = false;
  }
}
</script>

<template>
  <div class="flex flex-col gap-3 text-xs">
    <div v-if="importMsg" class="rounded border border-teal/40 bg-elevated px-2.5 py-1.5 text-teal">
      {{ importMsg }}
    </div>

    <!-- Drag-and-Drop Import Bar -->
    <div
      class="space-y-2 rounded border border-dashed bg-elevated p-2.5 transition-colors"
      :class="dragOver ? 'border-amber bg-hover' : 'border-border-strong'"
      @dragover.prevent="dragOver = true"
      @dragleave="dragOver = false"
      @drop.prevent="handleDropSubtitles"
    >
      <div class="flex flex-wrap items-center gap-1.5">
        <select
          v-model="encodingHint"
          aria-label="Кодировка субтитров"
          class="flex-1 rounded border border-border-strong bg-canvas px-2 py-1 text-ink"
        >
          <option value="auto">Авто (UTF-8 / Win-1251)</option>
          <option value="utf-8">UTF-8</option>
          <option value="windows-1251">Windows-1251</option>
          <option value="utf-16le">UTF-16 LE</option>
        </select>

        <select
          v-model="importMode"
          aria-label="Режим импорта субтитров"
          class="flex-1 rounded border border-border-strong bg-canvas px-2 py-1 text-ink"
        >
          <option value="replace">Основная дорожка</option>
          <option value="secondary">Второй язык (оригинал)</option>
        </select>
      </div>

      <label class="flex w-full cursor-pointer items-center justify-center gap-1.5 rounded bg-amber px-2.5 py-1.5 font-semibold text-canvas hover:opacity-90">
        <Upload class="h-3.5 w-3.5 shrink-0" />
        <span>Импорт или перетащите ASS / SRT / VTT</span>
        <input type="file" accept=".ass,.ssa,.srt,.vtt,.csv,.txt" class="sr-only" @change="handleSubtitleFile" />
      </label>
    </div>

    <!-- Embedded MKV Subtitle Tracks -->
    <div v-if="embeddedSubStreams.length" class="space-y-1.5 rounded border border-hairline bg-elevated p-2.5">
      <div class="flex items-center gap-1.5 font-semibold text-ink">
        <Subtitles class="h-3.5 w-3.5 shrink-0 text-teal" />
        <span>Встроенные субтитры в MKV</span>
      </div>
      <div class="flex flex-wrap gap-1.5">
        <button
          v-for="sub in embeddedSubStreams"
          :key="sub.index"
          type="button"
          :disabled="extractingStream !== null"
          class="rounded border border-border-strong bg-canvas px-2 py-1 text-[11px] font-medium text-ink hover:border-amber hover:bg-hover disabled:opacity-50"
          @click="extractMkvSubtitles(sub.index)"
        >
          {{ extractingStream === sub.index ? 'Извлечение...' : `#${sub.index} ${sub.language || sub.title || sub.codec_name || 'track'}` }}
        </button>
      </div>
    </div>

    <!-- Presets -->
    <div class="space-y-1">
      <div class="text-ink-muted">Пресеты стиля</div>
      <div class="flex flex-wrap gap-1.5">
        <button
          v-for="preset in projectStore.snapshot?.subtitle_styles || []"
          :key="preset.id"
          type="button"
          class="rounded border px-2.5 py-1 font-medium transition-colors"
          :class="
            preset.is_active
              ? 'border-amber bg-amber text-canvas'
              : 'border-border-strong bg-elevated text-ink-muted hover:bg-hover hover:text-ink'
          "
          @click="activatePreset(preset.id)"
        >
          {{ preset.name }}
        </button>
      </div>
    </div>

    <!-- Style Parameters -->
    <div v-if="draft" class="grid grid-cols-2 gap-2.5">
      <div>
        <label for="ass-font" class="mb-1 block text-ink-muted">Шрифт</label>
        <select
          id="ass-font"
          v-model="draft.fontFamily"
          class="w-full rounded border border-border-strong bg-elevated px-2 py-1 text-ink"
        >
          <option value="'Manrope', sans-serif">Manrope</option>
          <option value="'Plus Jakarta Sans', sans-serif">Plus Jakarta Sans</option>
          <option value="'Montserrat', sans-serif">Montserrat</option>
          <option value="'Rubik', sans-serif">Rubik</option>
          <option value="'Oswald', sans-serif">Oswald</option>
          <option value="'JetBrains Mono', monospace">JetBrains Mono</option>
        </select>
      </div>

      <div>
        <label for="ass-size" class="mb-1 block text-ink-muted">Размер ({{ draft.fontSize }}px)</label>
        <input
          id="ass-size"
          v-model.number="draft.fontSize"
          type="range"
          min="16"
          max="56"
          class="studio-slider mt-2 w-full"
        />
      </div>

      <div>
        <label for="ass-offset" class="mb-1 block text-ink-muted">Отступ снизу ({{ draft.bottomOffset }}%)</label>
        <input
          id="ass-offset"
          v-model.number="draft.bottomOffset"
          type="range"
          min="2"
          max="35"
          class="studio-slider mt-2 w-full"
        />
      </div>

      <div>
        <label for="ass-bg" class="mb-1 block text-ink-muted">Подложка</label>
        <select
          id="ass-bg"
          v-model="draft.bgMode"
          class="w-full rounded border border-border-strong bg-elevated px-2 py-1 text-ink"
        >
          <option value="none">Без подложки</option>
          <option value="box">Общий бокс</option>
          <option value="per-line">Построчная</option>
        </select>
      </div>

      <label class="col-span-2 flex items-center gap-2 text-ink-muted">
        <input v-model="draft.showSpeakerName" type="checkbox" class="accent-amber" />
        <span>Показывать имя говорящего в JASSUB / суфлёре</span>
      </label>

      <div class="col-span-2 flex justify-end">
        <button
          type="button"
          :disabled="savingStyle"
          class="inline-flex items-center gap-1.5 rounded border border-border-strong bg-elevated px-3 py-1.5 font-semibold text-ink hover:bg-hover disabled:opacity-50"
          @click="saveStyle"
        >
          <Check class="h-3.5 w-3.5 shrink-0 text-amber" />
          <span>{{ savingStyle ? 'Сохранение...' : 'Применить стиль в JASSUB' }}</span>
        </button>
      </div>
    </div>
  </div>
</template>
