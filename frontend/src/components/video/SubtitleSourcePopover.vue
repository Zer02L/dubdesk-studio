<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  Check,
  ChevronDown,
  Download,
  Loader2,
  RefreshCw,
  SlidersHorizontal,
  Sparkles,
  Subtitles,
  Upload,
} from '@lucide/vue';
import { apiClient, normalizeSnapshot, uploadSubtitlesMultipart, type SubtitleTrack } from '../../api/client';
import { useCatalogStore } from '../../stores/catalog';
import { useProjectStore } from '../../stores/project';
import { useToastStore } from '../../stores/toast';
import { useTransportStore } from '../../stores/transport';
import { parseOriginalVideoCodecInfo } from '../../utils/studioConstants';
import { formatVideoSubtitleMatchToast, resolveOriginalVideoSubtitleMatch } from '../../utils/videoSubtitleMatcher';

const props = defineProps<{
  open: boolean;
}>();

const emit = defineEmits<{
  (e: 'toggle'): void;
  (e: 'close'): void;
  (e: 'open-subtitle-styler'): void;
}>();

const catalogStore = useCatalogStore();
const projectStore = useProjectStore();
const toastStore = useToastStore();
const transport = useTransportStore();

const loading = ref(false);
const importing = ref(false);
const extractingStream = ref<number | null>(null);
const langFilter = ref<'all' | 'ru' | 'en'>('all');
const searchText = ref('');
const tracks = ref<SubtitleTrack[]>([]);
let reqSeq = 0;

const cueCount = computed(() => projectStore.snapshot?.cues.length || 0);
const embeddedSubStreams = computed(
  () => parseOriginalVideoCodecInfo(projectStore.snapshot?.media_assets).subtitleStreams
);

const ruCount = computed(() => tracks.value.filter((t) => (t.lang || '').toLowerCase() === 'ru').length);
const enCount = computed(() => tracks.value.filter((t) => (t.lang || '').toLowerCase() === 'en').length);

const filteredTracks = computed(() => {
  let list = tracks.value;
  if (langFilter.value !== 'all') {
    list = list.filter((t) => (t.lang || '').toLowerCase() === langFilter.value);
  }
  const q = searchText.value.trim().toLowerCase();
  if (q) {
    list = list.filter(
      (t) => (t.source || '').toLowerCase().includes(q) || (t.filename || '').toLowerCase().includes(q)
    );
  }
  return list;
});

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

async function loadSubtitles(force = false): Promise<void> {
  const params = currentSubParams();
  if (!params) return;
  const seq = ++reqSeq;
  loading.value = true;
  try {
    const res = await catalogStore.fetchEpisodeSubtitles(params, { force });
    if (seq !== reqSeq) return;
    tracks.value = res.tracks;
  } finally {
    if (seq === reqSeq) {
      loading.value = false;
    }
  }
}

watch(
  () => [
    projectStore.projectId,
    projectStore.snapshot?.episode?.mal_id,
    projectStore.snapshot?.episode?.season,
    projectStore.snapshot?.episode?.episode_num,
  ],
  () => {
    tracks.value = [];
    langFilter.value = 'all';
    searchText.value = '';
  }
);

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return;
    const params = currentSubParams();
    if (!params) return;
    if (tracks.value.length === 0) {
      const cached = catalogStore.getCachedSubtitles(params);
      if (cached && cached.tracks.length > 0) {
        tracks.value = cached.tracks;
        return;
      }
      void loadSubtitles(false);
    }
  }
);

async function toggleMatchOriginalVideo(e: Event): Promise<void> {
  const checked = (e.target as HTMLInputElement).checked;
  if (!checked) {
    await projectStore.patchActiveSubtitleStyle({ matchOriginalVideo: false });
    return;
  }
  const cur = projectStore.activeSubtitleStyle;
  const detected = transport.requestMeasureVideoSubtitles({
    bgMode: cur?.bgMode,
    bgPaddingY: cur?.bgPaddingY,
  });
  const matched = resolveOriginalVideoSubtitleMatch({
    detected,
    assMetrics: projectStore.snapshot?.subtitle_source_metrics,
    currentStyle: cur,
  });
  await projectStore.patchActiveSubtitleStyle({
    matchOriginalVideo: true,
    fontSize: matched.fontSize,
    bottomOffset: matched.bottomOffset,
    lineHeight: matched.lineHeight,
    ...(matched.maxWidthPercent && cur && matched.maxWidthPercent > cur.maxWidthPercent
      ? { maxWidthPercent: matched.maxWidthPercent }
      : {}),
  });
  toastStore.info(formatVideoSubtitleMatchToast(matched));
}

async function autoImportBest(): Promise<void> {
  const params = currentSubParams();
  if (!params || importing.value) return;
  importing.value = true;
  try {
    const res = await projectStore.importBestSubtitles(params);
    toastStore.success(
      `Загружено ${res.count} строк (${(res.primary_lang || 'sub').toUpperCase()}${res.secondary_lang ? ` + ${res.secondary_lang.toUpperCase()}` : ''})`
    );
    emit('close');
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Лучшие субтитры не найдены');
  } finally {
    importing.value = false;
  }
}

async function importTrack(track: SubtitleTrack, asSecondary = false): Promise<void> {
  if (!track.url || importing.value) return;
  importing.value = true;
  try {
    const ok = await projectStore.importSubtitlesFromUrl(track.url, asSecondary);
    if (!ok) {
      toastStore.error('Не удалось загрузить выбранную дорожку');
      return;
    }
    if (!asSecondary) {
      catalogStore.activeSubtitleUrl = track.url;
    }
    toastStore.success(
      asSecondary
        ? `2-й язык привязан: ${track.source || track.filename}`
        : `Субтитры загружены: ${track.source || track.filename}`
    );
  } finally {
    importing.value = false;
  }
}

async function handleSubtitleFile(e: Event): Promise<void> {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file || !projectStore.projectId) return;
  importing.value = true;
  try {
    const res = await uploadSubtitlesMultipart(projectStore.projectId, file, 'auto', 'replace');
    projectStore.applySnapshot(res.snapshot);
    projectStore.resetSessionCueShift();
    await projectStore.refreshWorkload();
    catalogStore.activeSubtitleUrl = '';
    toastStore.success(`Загружено ${res.count} реплик (${res.format.toUpperCase()})`);
    emit('close');
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Ошибка импорта субтитров');
  } finally {
    importing.value = false;
    input.value = '';
  }
}

async function shiftCues(deltaMs: number): Promise<void> {
  try {
    await projectStore.shiftAllCues(deltaMs);
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Не удалось сдвинуть тайминги');
  }
}

async function resetShift(): Promise<void> {
  try {
    await projectStore.resetCueShift();
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Не удалось сбросить сдвиг субтитров');
  }
}

function formatShiftBadge(ms = 0): string {
  if (ms === 0) return '0с';
  const sec = (ms / 1000).toFixed(1).replace(/\.0$/, '');
  return `${ms > 0 ? '+' : ''}${sec}с`;
}

async function extractMkvStream(streamIndex: number): Promise<void> {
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
    catalogStore.activeSubtitleUrl = '';
    toastStore.success(`Извлечена дорожка субтитров #${streamIndex}`);
  } finally {
    extractingStream.value = null;
  }
}
</script>

<template>
  <div class="relative shrink-0">
    <button
      type="button"
      aria-label="Выбор источника субтитров"
      :aria-expanded="props.open"
      title="Выбрать дорожку субтитров (файлы, команды, MKV)"
      class="flex items-center gap-1 rounded border border-hairline bg-elevated/90 px-2 py-1 text-xs text-ink-muted transition-colors hover:border-amber/50 hover:text-ink"
      :class="props.open ? 'border-amber bg-amber/15 text-ink' : ''"
      @click="emit('toggle')"
    >
      <Subtitles class="h-3.5 w-3.5 shrink-0 text-teal" />
      <span class="hidden md:inline">Субтитры</span>
      <span
        v-if="cueCount > 0"
        class="hidden rounded bg-teal/15 px-1 font-mono-tabular text-[10px] text-teal sm:inline"
      >
        {{ cueCount }}
      </span>
      <ChevronDown class="h-3 w-3 transition-transform" :class="props.open ? 'rotate-180' : ''" />
    </button>

    <div
      v-if="props.open"
      data-testid="subtitle-source-popover"
      class="absolute top-full right-0 z-50 mt-1.5 flex max-h-[72vh] w-[min(430px,92vw)] flex-col overflow-hidden rounded-xl border border-border-strong bg-surface/98 text-xs shadow-2xl backdrop-blur-md"
      @click.stop
    >
      <!-- Quick controls row -->
      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-hairline bg-canvas/90 px-3 py-2">
        <div class="flex items-center gap-2">
          <label class="flex cursor-pointer items-center gap-1 text-[11px] text-ink">
            <input v-model="transport.showSubtitles" type="checkbox" class="accent-amber" />
            <span>Титры</span>
          </label>
          <label class="flex cursor-pointer items-center gap-1 text-[11px] text-ink-muted">
            <input v-model="transport.showSecondaryText" type="checkbox" class="accent-teal" />
            <span>2-й язык</span>
          </label>
          <label
            class="flex cursor-pointer items-center gap-1 text-[11px] text-ink-muted"
            title="Подогнать высоту и размер шрифта под титры в оригинальном видео"
          >
            <input
              data-testid="popover-match-original-video"
              type="checkbox"
              class="accent-amber"
              :checked="Boolean(projectStore.activeSubtitleStyle?.matchOriginalVideo)"
              @change="toggleMatchOriginalVideo"
            />
            <span>Под видео</span>
          </label>
        </div>
        <button
          type="button"
          class="inline-flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-0.5 text-[11px] text-ink-muted hover:border-amber/60 hover:text-ink"
          @click="
            emit('open-subtitle-styler');
            emit('close');
          "
        >
          <SlidersHorizontal class="h-3 w-3 text-amber" />
          <span>Стиль титров</span>
        </button>
      </div>

      <!-- Timeline shift strip -->
      <div
        v-if="cueCount > 0"
        data-testid="popover-sub-shift-controls"
        class="flex flex-wrap items-center justify-between gap-1.5 border-b border-hairline bg-elevated/40 px-3 py-1.5 text-[11px]"
      >
        <div class="flex items-center gap-1.5">
          <span class="text-ink-muted">Сдвиг титров</span>
          <span
            v-if="projectStore.sessionCueShiftMs !== 0"
            class="rounded bg-amber/15 px-1.5 py-0.5 font-mono-tabular text-[10px] font-semibold text-amber"
          >
            {{ formatShiftBadge(projectStore.sessionCueShiftMs) }}
          </span>
        </div>
        <div class="flex items-center gap-1">
          <button
            type="button"
            class="rounded border border-hairline bg-elevated px-1.5 py-0.5 font-mono-tabular text-[10px] text-ink-muted hover:border-amber/60 hover:text-ink"
            @click="shiftCues(-500)"
          >
            -0.5с
          </button>
          <button
            type="button"
            class="rounded border border-hairline bg-elevated px-1.5 py-0.5 font-mono-tabular text-[10px] text-ink-muted hover:border-amber/60 hover:text-ink"
            @click="shiftCues(-100)"
          >
            -0.1с
          </button>
          <button
            type="button"
            class="rounded border border-hairline bg-elevated px-1.5 py-0.5 font-mono-tabular text-[10px] text-ink-muted hover:border-amber/60 hover:text-ink"
            @click="shiftCues(100)"
          >
            +0.1с
          </button>
          <button
            type="button"
            class="rounded border border-hairline bg-elevated px-1.5 py-0.5 font-mono-tabular text-[10px] text-ink-muted hover:border-amber/60 hover:text-ink"
            @click="shiftCues(500)"
          >
            +0.5с
          </button>
          <button
            v-if="projectStore.sessionCueShiftMs !== 0"
            type="button"
            class="rounded border border-amber/50 bg-amber/15 px-1.5 py-0.5 text-[10px] font-semibold text-amber hover:bg-amber/25"
            @click="resetShift"
          >
            Сброс
          </button>
        </div>
      </div>

      <!-- Primary actions -->
      <div class="flex flex-wrap items-center gap-1.5 border-b border-hairline px-3 py-2 text-[11px]">
        <button
          type="button"
          :disabled="importing"
          class="inline-flex flex-1 items-center justify-center gap-1 rounded bg-amber px-2.5 py-1 font-bold text-canvas hover:bg-amber/90 disabled:opacity-50"
          @click="autoImportBest"
        >
          <Sparkles class="h-3 w-3" />
          <span>{{ importing ? 'Импорт...' : 'Авто RU+EN' }}</span>
        </button>
        <label
          class="inline-flex cursor-pointer items-center justify-center gap-1 rounded border border-hairline bg-elevated px-2.5 py-1 text-ink hover:border-amber/60"
        >
          <Upload class="h-3 w-3 text-amber" />
          <span>Файл</span>
          <input type="file" accept=".ass,.ssa,.srt,.vtt,.csv,.txt" class="sr-only" @change="handleSubtitleFile" />
        </label>
        <button
          type="button"
          :disabled="loading"
          class="inline-flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-ink-muted hover:border-amber/60 hover:text-ink disabled:opacity-50"
          @click="loadSubtitles(true)"
        >
          <RefreshCw class="h-3 w-3" :class="loading ? 'animate-spin' : ''" />
          <span>Обновить</span>
        </button>
      </div>

      <!-- Embedded MKV tracks -->
      <div v-if="embeddedSubStreams.length > 0" class="space-y-1 border-b border-hairline bg-elevated/35 px-3 py-2">
        <div class="text-[10px] font-semibold text-ink-muted uppercase">Встроенные в MKV</div>
        <button
          v-for="st in embeddedSubStreams"
          :key="st.index"
          type="button"
          :disabled="extractingStream !== null"
          class="flex w-full items-center justify-between rounded border border-hairline bg-elevated px-2 py-1 text-left text-[11px] text-ink hover:border-teal/60"
          @click="extractMkvStream(st.index)"
        >
          <span class="truncate">#{{ st.index + 1 }} · {{ st.language || 'und' }} {{ st.title || '' }}</span>
          <span class="shrink-0 text-[10px] font-semibold text-amber">
            {{ extractingStream === st.index ? '...' : 'Извлечь' }}
          </span>
        </button>
      </div>

      <!-- Language filter + search -->
      <div
        v-if="tracks.length > 0"
        class="flex flex-wrap items-center gap-1.5 border-b border-hairline px-3 py-1.5 text-[10px]"
      >
        <button
          type="button"
          class="rounded border px-2 py-0.5 font-semibold"
          :class="
            langFilter === 'all'
              ? 'border-amber bg-amber/20 text-amber'
              : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
          "
          @click="langFilter = 'all'"
        >
          Все ({{ tracks.length }})
        </button>
        <button
          type="button"
          class="rounded border px-2 py-0.5 font-semibold"
          :class="
            langFilter === 'ru'
              ? 'border-teal bg-teal/20 text-teal'
              : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
          "
          @click="langFilter = 'ru'"
        >
          RU ({{ ruCount }})
        </button>
        <button
          type="button"
          class="rounded border px-2 py-0.5 font-semibold"
          :class="
            langFilter === 'en'
              ? 'border-cobalt bg-cobalt/20 text-cobalt'
              : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
          "
          @click="langFilter = 'en'"
        >
          EN ({{ enCount }})
        </button>
        <input
          v-if="tracks.length > 8"
          v-model="searchText"
          type="text"
          aria-label="Фильтр субтитров"
          placeholder="Команда или файл..."
          class="min-w-[110px] flex-1 rounded border border-hairline bg-elevated px-2 py-0.5 text-[11px] text-ink placeholder:text-ink-subtle"
        />
      </div>

      <!-- Online subtitle tracks -->
      <div class="min-h-0 flex-1 overflow-y-auto p-2">
        <div v-if="loading" class="flex items-center justify-center gap-2 py-8 text-xs text-ink-muted">
          <Loader2 class="h-4 w-4 animate-spin text-amber" />
          <span>Поиск субтитров команд...</span>
        </div>
        <div v-else-if="filteredTracks.length === 0" class="py-8 text-center text-xs text-ink-muted">
          Дорожки субтитров не найдены.
        </div>
        <div v-else class="space-y-1">
          <div
            v-for="tr in filteredTracks"
            :key="tr.id"
            class="flex items-center justify-between gap-2 rounded-lg border p-2 transition-colors"
            :class="
              tr.url === catalogStore.activeSubtitleUrl
                ? 'border-teal bg-teal/10'
                : 'border-hairline bg-elevated hover:border-border-strong'
            "
          >
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-1">
                <Check v-if="tr.url === catalogStore.activeSubtitleUrl" class="h-3 w-3 shrink-0 text-teal" />
                <span
                  class="rounded px-1.5 py-0.5 font-mono-tabular text-[9px] font-bold uppercase"
                  :class="tr.lang === 'ru' ? 'bg-teal/20 text-teal' : 'bg-cobalt/20 text-cobalt'"
                >
                  {{ tr.lang }}
                </span>
                <span class="rounded bg-canvas px-1 py-0.5 font-mono-tabular text-[9px] font-semibold text-amber">
                  {{ tr.format || 'SUB' }}
                </span>
                <span class="truncate text-[10px] font-semibold text-ink">{{ tr.source }}</span>
              </div>
              <p class="mt-0.5 truncate text-[10px] text-ink-muted" :title="tr.filename">{{ tr.filename }}</p>
            </div>
            <div class="flex shrink-0 items-center gap-1">
              <button
                type="button"
                :disabled="importing"
                class="inline-flex items-center gap-1 rounded bg-amber/20 px-2 py-1 text-[10px] font-semibold text-amber hover:bg-amber/30 disabled:opacity-50"
                @click="importTrack(tr, false)"
              >
                <Download class="h-2.5 w-2.5" />
                <span>Основной</span>
              </button>
              <button
                type="button"
                :disabled="importing"
                class="rounded border border-hairline bg-canvas px-1.5 py-1 text-[10px] text-ink-muted hover:text-ink disabled:opacity-50"
                @click="importTrack(tr, true)"
              >
                +2-й
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
