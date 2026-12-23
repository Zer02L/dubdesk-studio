<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { Check, Download, Loader2, Plus, RefreshCw, Scan, Subtitles, Trash2, Upload } from '@lucide/vue';
import {
  apiClient,
  normalizeSnapshot,
  uploadSubtitlesMultipart,
  type SubtitleStyle,
  type SubtitleTrack,
} from '../api/client';
import { useCatalogStore } from '../stores/catalog';
import { useProjectStore } from '../stores/project';
import { useToastStore } from '../stores/toast';
import { useTransportStore } from '../stores/transport';
import {
  SUBTITLE_FONTS,
  normalizeSubtitleBgMode,
  normalizeSubtitleBottomOffset,
  normalizeSubtitleFontFamily,
  parseOriginalVideoCodecInfo,
} from '../utils/studioConstants';
import { formatVideoSubtitleMatchToast, resolveOriginalVideoSubtitleMatch } from '../utils/videoSubtitleMatcher';

const catalogStore = useCatalogStore();
const projectStore = useProjectStore();
const toastStore = useToastStore();
const transport = useTransportStore();

const encodingHint = ref('auto');
const importMode = ref<'replace' | 'secondary'>('replace');
const dragOver = ref(false);
const savingStyle = ref(false);
const extractingStream = ref<number | null>(null);
const newPresetName = ref('');
const creatingPreset = ref(false);
const teamSubs = ref<SubtitleTrack[]>([]);
const teamSubsLoading = ref(false);
const importingTeamSub = ref(false);
const selectedTeamSubUrl = ref('');
let teamSubsSeq = 0;

const activeRecord = computed(() => {
  const list = projectStore.snapshot?.subtitle_styles || [];
  return list.find((s) => s.is_active) || list[0] || null;
});

const embeddedSubStreams = computed(
  () => parseOriginalVideoCodecInfo(projectStore.snapshot?.media_assets).subtitleStreams
);

const draft = ref<SubtitleStyle | null>(null);
const preMatchValues = ref<{
  fontSize: number;
  bottomOffset: number;
  lineHeight: number;
  maxWidthPercent: number;
} | null>(null);
let syncingFromRecord = false;
let autoSaveTimer: ReturnType<typeof setTimeout> | null = null;

function normalizeDraftStyle(src: SubtitleStyle): SubtitleStyle {
  return {
    ...src,
    fontFamily: normalizeSubtitleFontFamily(src.fontFamily),
    bgMode: normalizeSubtitleBgMode(src.bgMode),
    bottomOffset: normalizeSubtitleBottomOffset(src.bottomOffset),
    textColorFromActor: Boolean(src.textColorFromActor),
    shadowColorFromActor: Boolean(src.shadowColorFromActor),
    outlineEnabled: src.outlineEnabled !== false,
    shadowEnabled: src.shadowEnabled !== false,
    speakerColorFromTrack: src.speakerColorFromTrack !== false,
    matchOriginalVideo: Boolean(src.matchOriginalVideo),
  };
}

function applyMatchOriginalVideo(): void {
  if (!draft.value) return;
  const detected = transport.requestMeasureVideoSubtitles({
    bgMode: draft.value.bgMode,
    bgPaddingY: draft.value.bgPaddingY,
  });
  const matched = resolveOriginalVideoSubtitleMatch({
    detected,
    assMetrics: projectStore.snapshot?.subtitle_source_metrics,
    currentStyle: draft.value,
  });
  draft.value.matchOriginalVideo = true;
  draft.value.fontSize = matched.fontSize;
  draft.value.bottomOffset = matched.bottomOffset;
  draft.value.lineHeight = matched.lineHeight;
  if (matched.maxWidthPercent && matched.maxWidthPercent > draft.value.maxWidthPercent) {
    draft.value.maxWidthPercent = matched.maxWidthPercent;
  }
  toastStore.info(formatVideoSubtitleMatchToast(matched));
}

function toggleMatchOriginalVideo(e: Event): void {
  if (!draft.value) return;
  const checked = (e.target as HTMLInputElement).checked;
  if (checked) {
    preMatchValues.value = {
      fontSize: draft.value.fontSize,
      bottomOffset: draft.value.bottomOffset,
      lineHeight: draft.value.lineHeight,
      maxWidthPercent: draft.value.maxWidthPercent,
    };
    applyMatchOriginalVideo();
  } else {
    draft.value.matchOriginalVideo = false;
    if (preMatchValues.value) {
      draft.value.fontSize = preMatchValues.value.fontSize;
      draft.value.bottomOffset = preMatchValues.value.bottomOffset;
      draft.value.lineHeight = preMatchValues.value.lineHeight;
      draft.value.maxWidthPercent = preMatchValues.value.maxWidthPercent;
      preMatchValues.value = null;
    }
  }
}

watch(
  activeRecord,
  (rec) => {
    if (!rec) return;
    syncingFromRecord = true;
    draft.value = normalizeDraftStyle(rec.style);
    queueMicrotask(() => {
      syncingFromRecord = false;
    });
  },
  { immediate: true }
);

async function persistDraftStyle(showToast: boolean): Promise<void> {
  if (!activeRecord.value || !draft.value || !projectStore.projectId) return;
  savingStyle.value = true;
  try {
    const { data, error } = await apiClient.PATCH('/api/subtitle-styles/{styleId}', {
      params: { path: { styleId: activeRecord.value.id } },
      body: {
        name: activeRecord.value.name,
        style: draft.value,
      },
    });
    if (error || !data) {
      if (showToast) toastStore.error('Не удалось сохранить стиль субтитров');
      return;
    }
    projectStore.updateSubtitleStyleLocal(data);
    projectStore.setPreviewSubtitleStyle(null);
    if (showToast) {
      toastStore.success('Стиль субтитров сохранён');
    }
  } finally {
    savingStyle.value = false;
  }
}

watch(
  draft,
  (val) => {
    if (syncingFromRecord || !val) return;
    projectStore.setPreviewSubtitleStyle(val);
    if (autoSaveTimer !== null) {
      clearTimeout(autoSaveTimer);
    }
    autoSaveTimer = setTimeout(() => {
      autoSaveTimer = null;
      void persistDraftStyle(false);
    }, 500);
  },
  { deep: true }
);

async function importSubtitleFile(file: File): Promise<void> {
  if (!projectStore.projectId) return;
  try {
    const res = await uploadSubtitlesMultipart(projectStore.projectId, file, encodingHint.value, importMode.value);
    projectStore.applySnapshot(res.snapshot);
    if (importMode.value === 'replace') {
      projectStore.resetSessionCueShift();
    }
    await projectStore.refreshWorkload();
    toastStore.success(`Загружено ${res.count} реплик (${res.format.toUpperCase()} · ${res.encoding})`);
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Ошибка импорта субтитров');
  }
}

async function handleSubtitleFile(e: Event): Promise<void> {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  if (file) await importSubtitleFile(file);
  input.value = '';
}

async function handleDropSubtitles(e: DragEvent): Promise<void> {
  dragOver.value = false;
  const file = e.dataTransfer?.files?.[0];
  if (file) await importSubtitleFile(file);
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
    projectStore.resetSessionCueShift();
    await projectStore.refreshWorkload();
    toastStore.success(`Извлечена дорожка субтитров #${streamIndex}`);
  } finally {
    extractingStream.value = null;
  }
}

async function activatePreset(styleId: string): Promise<void> {
  if (!projectStore.projectId) return;
  if (autoSaveTimer !== null) {
    clearTimeout(autoSaveTimer);
    autoSaveTimer = null;
  }
  await apiClient.PUT('/api/projects/{id}/subtitle-styles/{styleId}/activate', {
    params: { path: { id: projectStore.projectId, styleId } },
  });
  projectStore.activateSubtitleStyleLocal(styleId);
}

async function saveStyle(): Promise<void> {
  if (autoSaveTimer !== null) {
    clearTimeout(autoSaveTimer);
    autoSaveTimer = null;
  }
  await persistDraftStyle(true);
}

async function saveAsCustomPreset(): Promise<void> {
  const name = newPresetName.value.trim();
  if (!name || !draft.value || !projectStore.projectId) return;
  creatingPreset.value = true;
  try {
    await apiClient.POST('/api/projects/{id}/subtitle-styles', {
      params: { path: { id: projectStore.projectId } },
      body: {
        name,
        activate: true,
        style: draft.value,
      },
    });
    newPresetName.value = '';
    projectStore.setPreviewSubtitleStyle(null);
    await projectStore.refreshProjectSnapshot();
    toastStore.success(`Пресет «${name}» сохранён`);
  } finally {
    creatingPreset.value = false;
  }
}

async function removePreset(styleId: string): Promise<void> {
  try {
    await projectStore.deleteSubtitleStyle(styleId);
    await projectStore.refreshProjectSnapshot();
    toastStore.info('Пресет удалён');
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Нельзя удалить пресет');
  }
}

function currentSubParams() {
  const snap = projectStore.snapshot;
  if (!snap) return null;
  const ep = snap.episode;
  const titleEn = snap.project.title_en || '';
  const titleRu = snap.project.title_ru || '';
  if (!titleEn && !titleRu && !ep?.mal_id && !ep?.imdb_id) return null;
  const isMovie = ep?.media_type === 'movie' || (!ep?.season && !ep?.episode_num && !ep?.mal_id);
  return {
    title: titleEn || titleRu,
    title_en: titleEn || undefined,
    title_ru: titleRu || undefined,
    imdb_id: ep?.imdb_id || undefined,
    type: ep?.media_type || 'anime',
    mal_id: ep?.mal_id || undefined,
    anilibria_id: ep?.anilibria_id || undefined,
    season: isMovie ? 0 : ep?.season || 1,
    episode: isMovie ? 0 : ep?.episode_num || 1,
  };
}

function syncCachedTeamSubtitles(): void {
  const params = currentSubParams();
  if (!params) {
    teamSubs.value = [];
    selectedTeamSubUrl.value = '';
    return;
  }
  const cached = catalogStore.getCachedSubtitles(params);
  if (cached) {
    teamSubs.value = cached.tracks;
    if (!cached.tracks.some((t) => t.url === selectedTeamSubUrl.value)) {
      selectedTeamSubUrl.value = cached.tracks[0]?.url || '';
    }
  } else {
    teamSubs.value = [];
    selectedTeamSubUrl.value = '';
  }
}

async function loadTeamSubtitles(force = false): Promise<void> {
  const params = currentSubParams();
  if (!params) return;

  const seq = ++teamSubsSeq;
  teamSubsLoading.value = true;
  try {
    const norm = await catalogStore.fetchEpisodeSubtitles(params, { force });
    if (seq !== teamSubsSeq) return;
    teamSubs.value = norm.tracks;
    if (!norm.tracks.some((t) => t.url === selectedTeamSubUrl.value)) {
      selectedTeamSubUrl.value = norm.tracks[0]?.url || '';
    }
  } finally {
    if (seq === teamSubsSeq) {
      teamSubsLoading.value = false;
    }
  }
}

watch(
  () =>
    [
      projectStore.projectId,
      projectStore.snapshot?.episode?.mal_id || 0,
      projectStore.snapshot?.episode?.season || 0,
      projectStore.snapshot?.episode?.episode_num || 0,
    ].join(':'),
  () => {
    syncCachedTeamSubtitles();
  },
  { immediate: true }
);

async function importSelectedTeamSubtitle(): Promise<void> {
  if (!selectedTeamSubUrl.value || importingTeamSub.value) return;
  importingTeamSub.value = true;
  try {
    const ok = await projectStore.importSubtitlesFromUrl(selectedTeamSubUrl.value, importMode.value === 'secondary');
    if (!ok) {
      toastStore.error('Не удалось загрузить выбранную дорожку (источник недоступен)');
      return;
    }
    if (importMode.value !== 'secondary') {
      catalogStore.activeSubtitleUrl = selectedTeamSubUrl.value;
    }
    const chosen = teamSubs.value.find((t) => t.url === selectedTeamSubUrl.value);
    toastStore.success(`Субтитры загружены: ${chosen?.source || chosen?.filename || 'дорожка команды'}`);
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Ошибка загрузки субтитров команды');
  } finally {
    importingTeamSub.value = false;
  }
}

onBeforeUnmount(() => {
  if (autoSaveTimer !== null) {
    clearTimeout(autoSaveTimer);
    autoSaveTimer = null;
    void persistDraftStyle(false);
  }
});
</script>

<template>
  <div class="flex h-full min-h-0 flex-col gap-3 overflow-y-auto p-3 text-xs">
    <!-- Quick subtitle dropzone -->
    <div
      class="space-y-2 rounded border border-dashed bg-elevated/80 p-2.5 transition-colors"
      :class="dragOver ? 'border-amber bg-hover' : 'border-border-strong'"
      @dragover.prevent="dragOver = true"
      @dragleave="dragOver = false"
      @drop.prevent="handleDropSubtitles"
    >
      <div class="flex gap-1.5">
        <select
          v-model="encodingHint"
          aria-label="Кодировка субтитров"
          class="flex-1 rounded border border-hairline bg-canvas px-2 py-1 text-[11px] text-ink"
        >
          <option value="auto">Авто (UTF-8 / 1251)</option>
          <option value="utf-8">UTF-8</option>
          <option value="windows-1251">Windows-1251</option>
          <option value="utf-16le">UTF-16 LE</option>
        </select>
        <select
          v-model="importMode"
          aria-label="Режим импорта"
          class="flex-1 rounded border border-hairline bg-canvas px-2 py-1 text-[11px] text-ink"
        >
          <option value="replace">Основной текст</option>
          <option value="secondary">2-й язык (оригинал)</option>
        </select>
      </div>
      <label
        class="flex w-full cursor-pointer items-center justify-center gap-1.5 rounded bg-amber/20 py-1.5 font-semibold text-amber hover:bg-amber/30"
      >
        <Upload class="h-3.5 w-3.5" />
        <span>Файл ASS / SRT / VTT</span>
        <input type="file" accept=".ass,.ssa,.srt,.vtt,.csv,.txt" class="sr-only" @change="handleSubtitleFile" />
      </label>
    </div>

    <!-- Online subtitle tracks from different dub / fansub teams -->
    <div class="space-y-1.5 rounded border border-hairline bg-elevated/60 p-2">
      <div class="flex items-center justify-between gap-1.5 text-[11px]">
        <span class="font-medium text-ink-muted">
          Субтитры команд
          <span v-if="teamSubs.length > 0" class="font-mono-tabular text-[10px] text-teal">
            ({{ teamSubs.length }})
          </span>
        </span>
        <button
          type="button"
          :disabled="teamSubsLoading"
          title="Найти или обновить список субтитров разных команд"
          class="flex items-center gap-1 rounded border border-hairline bg-canvas px-1.5 py-0.5 text-[10px] text-ink-muted hover:border-amber/50 hover:text-ink disabled:opacity-50"
          @click="loadTeamSubtitles(true)"
        >
          <RefreshCw class="h-2.5 w-2.5" :class="teamSubsLoading ? 'animate-spin' : ''" />
          <span>{{ teamSubsLoading ? 'Поиск...' : teamSubs.length > 0 ? 'Обновить' : 'Найти' }}</span>
        </button>
      </div>

      <div v-if="teamSubs.length > 0" class="flex items-center gap-1.5">
        <select
          v-model="selectedTeamSubUrl"
          aria-label="Выбор субтитров команды"
          class="min-w-0 flex-1 rounded border border-hairline bg-canvas px-2 py-1 text-[11px] text-ink"
        >
          <option v-for="tr in teamSubs" :key="tr.id" :value="tr.url">
            [{{ (tr.lang || 'ru').toUpperCase() }} · {{ tr.format || 'SUB' }}] {{ tr.source || tr.filename }}
          </option>
        </select>
        <button
          type="button"
          :disabled="importingTeamSub || !selectedTeamSubUrl"
          class="flex shrink-0 items-center gap-1 rounded bg-teal/20 px-2 py-1 text-[11px] font-semibold text-teal hover:bg-teal/30 disabled:opacity-50"
          @click="importSelectedTeamSubtitle"
        >
          <Loader2 v-if="importingTeamSub" class="h-3 w-3 animate-spin" />
          <Download v-else class="h-3 w-3" />
          <span>{{ importingTeamSub ? '...' : 'Выбрать' }}</span>
        </button>
      </div>
      <p v-else-if="!teamSubsLoading" class="text-[10px] text-ink-subtle">Дорожки команд для серии не найдены.</p>
    </div>

    <!-- Embedded MKV subtitle tracks -->
    <div v-if="embeddedSubStreams.length > 0" class="space-y-1">
      <div class="text-[11px] font-medium text-ink-muted">Встроенные дорожки MKV</div>
      <button
        v-for="st in embeddedSubStreams"
        :key="st.index"
        type="button"
        :disabled="extractingStream !== null"
        class="flex w-full items-center justify-between rounded border border-hairline bg-elevated px-2 py-1 text-left text-[11px] text-ink hover:border-amber/60"
        @click="extractMkvSubtitles(st.index)"
      >
        <span class="flex items-center gap-1.5 truncate">
          <Subtitles class="h-3 w-3 text-teal" />
          #{{ st.index + 1 }} · {{ st.language || 'und' }} {{ st.title || '' }}
        </span>
        <span class="text-[10px] text-amber">
          {{ extractingStream === st.index ? '...' : 'Извлечь' }}
        </span>
      </button>
    </div>

    <!-- Style Presets -->
    <div class="space-y-1.5">
      <div class="flex items-center justify-between text-[11px] font-medium text-ink-muted">
        <span>Пресеты стиля титров</span>
        <span class="text-[10px] text-teal">Живой предпросмотр</span>
      </div>
      <div class="grid grid-cols-2 gap-1.5">
        <div
          v-for="st in projectStore.snapshot?.subtitle_styles || []"
          :key="st.id"
          class="group flex items-center justify-between rounded border px-2 py-1.5 text-[11px] transition-colors"
          :class="
            st.is_active
              ? 'border-amber bg-amber/15 text-ink font-semibold'
              : 'border-hairline bg-elevated text-ink-muted hover:border-border-strong hover:text-ink'
          "
        >
          <button type="button" class="flex min-w-0 flex-1 items-center gap-1 text-left" @click="activatePreset(st.id)">
            <Check v-if="st.is_active" class="h-3 w-3 shrink-0 text-amber" />
            <span class="truncate">{{ st.name }}</span>
          </button>
          <button
            v-if="!st.is_builtin"
            type="button"
            aria-label="Удалить пресет"
            title="Удалить пресет"
            class="ml-1 text-ink-subtle hover:text-record"
            @click="removePreset(st.id)"
          >
            <Trash2 class="h-3 w-3" />
          </button>
        </div>
      </div>
    </div>

    <!-- Typography & Actor Color Inspector -->
    <div v-if="draft" class="space-y-3 border-t border-hairline pt-2.5">
      <div class="space-y-1.5 rounded border border-hairline bg-canvas p-2">
        <label class="flex cursor-pointer items-center justify-between gap-2 text-[11px] font-medium text-ink">
          <span>Подгонять под титры видео</span>
          <input
            data-testid="match-original-video-toggle"
            type="checkbox"
            class="accent-amber"
            :checked="Boolean(draft.matchOriginalVideo)"
            @change="toggleMatchOriginalVideo"
          />
        </label>
        <p class="text-[10px] leading-snug text-ink-subtle">
          Фиксирует титры по кадру видео без подъёма от панели и подбирает высоту и размер по кадру или ASS.
        </p>
        <button
          type="button"
          data-testid="match-original-video-btn"
          class="flex w-full items-center justify-center gap-1.5 rounded border border-amber/40 bg-amber/15 py-1 text-[11px] font-semibold text-amber hover:bg-amber/25"
          @click="applyMatchOriginalVideo"
        >
          <Scan class="h-3.5 w-3.5" />
          <span>Подогнать по кадру</span>
        </button>
      </div>

      <div>
        <label class="mb-1 block text-[11px] text-ink-muted">Шрифт титров</label>
        <select
          v-model="draft.fontFamily"
          aria-label="Шрифт титров"
          class="w-full rounded border border-hairline bg-elevated px-2 py-1.5 text-xs text-ink"
        >
          <option v-for="f in SUBTITLE_FONTS" :key="f.id" :value="f.id">{{ f.label }}</option>
        </select>
      </div>

      <div class="grid grid-cols-2 gap-2">
        <div>
          <label class="mb-1 block font-mono-tabular text-[11px] text-ink-muted"
            >Размер ({{ draft.fontSize }} px)</label
          >
          <input v-model.number="draft.fontSize" type="range" min="16" max="64" class="studio-slider w-full" />
        </div>
        <div>
          <label class="mb-1 block text-[11px] text-ink-muted">Жирность</label>
          <select
            v-model.number="draft.fontWeight"
            aria-label="Жирность"
            class="w-full rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink"
          >
            <option :value="400">Обычный (400)</option>
            <option :value="500">Средний (500)</option>
            <option :value="600">Полужирный (600)</option>
            <option :value="700">Жирный (700)</option>
            <option :value="800">Сверхжирный (800)</option>
          </select>
        </div>
      </div>

      <!-- Colors -->
      <div class="grid grid-cols-4 gap-1.5">
        <div>
          <span class="mb-1 block text-[10px] text-ink-muted">Текст</span>
          <input
            v-model="draft.textColor"
            aria-label="Цвет текста"
            type="color"
            class="h-7 w-full cursor-pointer rounded border border-hairline bg-canvas p-0.5"
          />
        </div>
        <div>
          <span class="mb-1 block text-[10px] text-ink-muted">Обводка</span>
          <input
            v-model="draft.outlineColor"
            aria-label="Цвет обводки"
            type="color"
            class="h-7 w-full cursor-pointer rounded border border-hairline bg-canvas p-0.5"
          />
        </div>
        <div>
          <span class="mb-1 block text-[10px] text-ink-muted">Тень</span>
          <input
            v-model="draft.shadowColor"
            aria-label="Цвет тени"
            type="color"
            class="h-7 w-full cursor-pointer rounded border border-hairline bg-canvas p-0.5"
          />
        </div>
        <div>
          <span class="mb-1 block text-[10px] text-ink-muted">Фон</span>
          <input
            v-model="draft.bgColor"
            aria-label="Цвет фона"
            type="color"
            class="h-7 w-full cursor-pointer rounded border border-hairline bg-canvas p-0.5"
          />
        </div>
      </div>

      <div class="space-y-1.5 rounded border border-hairline bg-canvas p-2">
        <label class="flex cursor-pointer items-center justify-between text-[11px] text-ink">
          <span>Цвет текста от актёра / роли</span>
          <input v-model="draft.textColorFromActor" type="checkbox" class="accent-amber" />
        </label>
        <label class="flex cursor-pointer items-center justify-between text-[11px] text-ink">
          <span>Цвет тени от актёра / роли</span>
          <input v-model="draft.shadowColorFromActor" type="checkbox" class="accent-amber" />
        </label>
        <label class="flex cursor-pointer items-center justify-between text-[11px] text-ink">
          <span>Имя персонажа перед строкой</span>
          <input v-model="draft.showSpeakerName" type="checkbox" class="accent-amber" />
        </label>
        <label class="flex cursor-pointer items-center justify-between text-[11px] text-ink">
          <span>Цвет имени от персонажа</span>
          <input v-model="draft.speakerColorFromTrack" type="checkbox" class="accent-amber" />
        </label>
        <label class="flex cursor-pointer items-center justify-between text-[11px] text-ink">
          <span>Показывать 2-й язык (оригинал)</span>
          <input v-model="draft.showSecondaryLang" type="checkbox" class="accent-amber" />
        </label>
        <div class="grid grid-cols-2 gap-2 border-t border-hairline/70 pt-1.5">
          <label class="flex cursor-pointer items-center justify-between text-[11px] text-ink">
            <span>Обводка</span>
            <input v-model="draft.outlineEnabled" type="checkbox" class="accent-amber" />
          </label>
          <label class="flex cursor-pointer items-center justify-between text-[11px] text-ink">
            <span>Тень</span>
            <input v-model="draft.shadowEnabled" type="checkbox" class="accent-amber" />
          </label>
        </div>
      </div>

      <div class="grid grid-cols-2 gap-2">
        <div>
          <label class="mb-1 block font-mono-tabular text-[10px] text-ink-muted"
            >Толщина обводки: {{ draft.outlineWidth }}</label
          >
          <input
            v-model.number="draft.outlineWidth"
            type="range"
            min="0"
            max="6"
            step="0.5"
            class="studio-slider w-full"
          />
        </div>
        <div>
          <label class="mb-1 block font-mono-tabular text-[10px] text-ink-muted"
            >Смещение тени Y: {{ draft.shadowOffsetY }}</label
          >
          <input
            v-model.number="draft.shadowOffsetY"
            type="range"
            min="0"
            max="8"
            step="0.5"
            class="studio-slider w-full"
          />
        </div>
      </div>

      <div class="grid grid-cols-2 gap-2">
        <div>
          <label class="mb-1 block font-mono-tabular text-[10px] text-ink-muted"
            >Отступ снизу: {{ draft.bottomOffset }}%</label
          >
          <input
            v-model.number="draft.bottomOffset"
            type="range"
            min="0"
            max="35"
            step="0.5"
            class="studio-slider w-full"
          />
        </div>
        <div>
          <label class="mb-1 block font-mono-tabular text-[10px] text-ink-muted"
            >Ширина блока: {{ draft.maxWidthPercent }}%</label
          >
          <input
            v-model.number="draft.maxWidthPercent"
            type="range"
            min="45"
            max="100"
            step="1"
            class="studio-slider w-full"
          />
        </div>
      </div>

      <div>
        <label class="mb-1 block font-mono-tabular text-[10px] text-ink-muted"
          >Межстрочный интервал: {{ (draft.lineHeight || 1.3).toFixed(2) }}</label
        >
        <input
          v-model.number="draft.lineHeight"
          type="range"
          min="1"
          max="1.6"
          step="0.02"
          class="studio-slider w-full"
        />
      </div>

      <div>
        <label class="mb-1 block font-mono-tabular text-[10px] text-ink-muted">
          Подложка: {{ draft.bgMode !== 'none' ? `${Math.round(draft.bgOpacity * 100)}%` : 'выкл' }}
        </label>
        <div class="flex items-center gap-1.5">
          <select
            v-model="draft.bgMode"
            aria-label="Режим подложки"
            class="rounded border border-hairline bg-elevated px-2 py-1 text-[10px] text-ink"
          >
            <option value="none">Выкл</option>
            <option value="per-line">Подложка строк</option>
            <option value="box">Сплошная плашка</option>
          </select>
          <input
            v-model.number="draft.bgOpacity"
            type="range"
            min="0"
            max="1"
            step="0.05"
            class="studio-slider flex-1"
          />
        </div>
      </div>

      <!-- Text align -->
      <div>
        <span class="mb-1 block text-[10px] text-ink-muted">Выравнивание текста</span>
        <div class="grid grid-cols-3 gap-1">
          <button
            v-for="al in [
              { id: 'left', label: 'Слева' },
              { id: 'center', label: 'По центру' },
              { id: 'right', label: 'Справа' },
            ]"
            :key="al.id"
            type="button"
            class="rounded border py-1 text-[10px] font-semibold transition-colors"
            :class="
              draft.textAlign === al.id
                ? 'border-amber bg-amber text-canvas'
                : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
            "
            @click="draft.textAlign = al.id"
          >
            {{ al.label }}
          </button>
        </div>
      </div>

      <button
        type="button"
        :disabled="savingStyle"
        class="w-full rounded bg-amber py-1.5 text-xs font-bold text-canvas hover:bg-amber/90 disabled:opacity-50"
        @click="saveStyle"
      >
        {{ savingStyle ? 'Сохранение...' : 'Сохранить стиль' }}
      </button>

      <!-- Save as custom preset -->
      <div class="flex gap-1.5 border-t border-hairline pt-2">
        <input
          v-model="newPresetName"
          type="text"
          placeholder="Новый пресет..."
          class="min-w-0 flex-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink"
        />
        <button
          type="button"
          :disabled="creatingPreset || !newPresetName.trim()"
          class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] font-semibold text-amber hover:border-amber/60 disabled:opacity-40"
          @click="saveAsCustomPreset"
        >
          <Plus class="h-3 w-3" />
          Сохранить
        </button>
      </div>
    </div>
  </div>
</template>
