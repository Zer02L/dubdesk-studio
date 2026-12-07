<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  ArrowRight,
  CheckCircle2,
  Download,
  Film,
  Loader2,
  Play,
  RefreshCw,
  Sparkles,
  Subtitles,
  Tv,
  Users,
} from '@lucide/vue';
import {
  apiClient,
  normalizeCharacterSearchResponse,
  normalizeSnapshot,
  normalizeSubtitlesResponse,
  normalizeVideosResponse,
  proxiedImageUrl,
  type CatalogDetails,
  type OnlineVideoSource,
  type ProviderStatus,
  type SubtitleTrack,
} from '../../api/client';
import { dedupeAndRankCharacters, normalizeCharacterKey, useCatalogStore } from '../../stores/catalog';
import { useProjectStore } from '../../stores/project';
import { useToastStore } from '../../stores/toast';
import {
  formatVideoSourceSite,
  GENDER_META,
  isPriorityVideoSource,
  STUDIO_PALETTE,
} from '../../utils/studioConstants';

type DetailsTab = 'episodes' | 'videos' | 'subtitles' | 'characters';

const props = defineProps<{
  details: CatalogDetails | null;
  loading: boolean;
}>();

const emit = defineEmits<{
  (e: 'go-to-casting'): void;
  (e: 'applied-to-studio'): void;
  (e: 'open-torrents', query: string): void;
}>();

const catalogStore = useCatalogStore();
const projectStore = useProjectStore();
const toastStore = useToastStore();

const tab = ref<DetailsTab>('episodes');
const selectedSeason = ref(1);
const selectedEpisode = ref(1);
const onlyNoSubtitles = ref(false);

const videosLoading = ref(false);
const videos = ref<OnlineVideoSource[]>([]);
const videoStatuses = ref<ProviderStatus[]>([]);

const subsLoading = ref(false);
const subtitles = ref<SubtitleTrack[]>([]);
const subStatuses = ref<ProviderStatus[]>([]);
const importingSub = ref(false);
const charsPulling = ref(false);
const applyingAll = computed(() => projectStore.catalogLoading);

const item = computed(() => props.details?.item || null);
const isMovie = computed(() => item.value?.type === 'movie');
const episodes = computed(() => props.details?.episodes || []);
const characters = computed(() => props.details?.characters || []);

const seasons = computed(() => {
  const set = new Set<number>();
  for (const ep of episodes.value) {
    set.add(ep.season && ep.season > 0 ? ep.season : 1);
  }
  const arr = [...set].sort((a, b) => a - b);
  return arr.length > 0 ? arr : [1];
});

const filteredEpisodes = computed(() => {
  if (isMovie.value) return [];
  const targetSeason = selectedSeason.value || 1;
  return episodes.value.filter((ep) => (ep.season && ep.season > 0 ? ep.season : 1) === targetSeason);
});

const filteredVideos = computed(() => {
  const withoutRuDub = videos.value.filter((src) => !src.has_russian_dub);
  if (!onlyNoSubtitles.value) return withoutRuDub;
  return withoutRuDub.filter(
    (src) => src.is_original_audio && (!src.subtitle_mode || src.subtitle_mode === 'none')
  );
});

const selectionTag = computed(() =>
  isMovie.value
    ? 'Фильм'
    : `S${String(selectedSeason.value || 1).padStart(2, '0')}E${String(selectedEpisode.value || 1).padStart(2, '0')}`
);

watch(
  () => props.details?.item.id,
  () => {
    if (item.value?.type === 'movie') {
      selectedSeason.value = 0;
      selectedEpisode.value = 0;
      if (tab.value === 'episodes') {
        tab.value = 'characters';
      }
    } else {
      const firstSeason = seasons.value[0] || 1;
      selectedSeason.value = firstSeason;
      const firstInSeason = episodes.value.find((e) => (e.season || 1) === firstSeason);
      selectedEpisode.value = firstInSeason?.number || episodes.value[0]?.number || 1;
      if (tab.value === 'characters' && episodes.value.length > 0) {
        tab.value = 'episodes';
      }
    }
    videos.value = [];
    subtitles.value = [];
    if (tab.value === 'videos') void loadVideos();
    if (tab.value === 'subtitles') void loadSubtitles();
  }
);

watch(tab, (nextTab) => {
  if (nextTab === 'videos' && videos.value.length === 0) void loadVideos();
  if (nextTab === 'subtitles' && subtitles.value.length === 0) void loadSubtitles();
});

function selectSeason(seasonNum: number): void {
  selectedSeason.value = seasonNum;
  const first = episodes.value.find((ep) => (ep.season || 1) === seasonNum);
  selectedEpisode.value = first?.number || 1;
  videos.value = [];
  subtitles.value = [];
  if (tab.value === 'videos') void loadVideos();
  if (tab.value === 'subtitles') void loadSubtitles();
}

async function loadVideos(): Promise<void> {
  if (!item.value) return;
  videosLoading.value = true;
  try {
    const { data } = await apiClient.GET('/api/catalog/videos', {
      params: {
        query: {
          title: item.value.title_en || item.value.title_ru,
          title_en: item.value.title_en,
          title_ru: item.value.title_ru,
          title_romaji: item.value.title_romaji,
          title_ja: item.value.title_ja,
          imdb_id: item.value.imdb_id,
          mal_id: item.value.mal_id,
          anilibria_id: item.value.anilibria_id,
          season: isMovie.value ? 0 : selectedSeason.value,
          episode: isMovie.value ? 0 : selectedEpisode.value,
          type: item.value.type,
          original_only: true,
        },
      },
    });
    if (data) {
      const norm = normalizeVideosResponse(data);
      videos.value = norm.sources.filter((src) => !src.has_russian_dub);
      videoStatuses.value = norm.statuses;
    }
  } finally {
    videosLoading.value = false;
  }
}

async function loadSubtitles(): Promise<void> {
  if (!item.value) return;
  subsLoading.value = true;
  try {
    const { data } = await apiClient.GET('/api/catalog/subtitles', {
      params: {
        query: {
          title: item.value.title_en || item.value.title_ru,
          title_en: item.value.title_en,
          title_ru: item.value.title_ru,
          imdb_id: item.value.imdb_id,
          type: item.value.type,
          mal_id: item.value.mal_id,
          anilibria_id: item.value.anilibria_id,
          season: isMovie.value ? 0 : selectedSeason.value,
          episode: isMovie.value ? 0 : selectedEpisode.value,
        },
      },
    });
    if (data) {
      const norm = normalizeSubtitlesResponse(data);
      subtitles.value = norm.tracks;
      subStatuses.value = norm.statuses;
    }
  } finally {
    subsLoading.value = false;
  }
}

function startEpisodeCasting(epNum: number): void {
  selectedEpisode.value = epNum;
  if (!item.value) return;
  emit('go-to-casting');
  void catalogStore.openItemInStudio(item.value, {
    season: isMovie.value ? 0 : selectedSeason.value,
    episodeNum: isMovie.value ? 0 : epNum,
    existingDetails: props.details,
    originalOnly: true,
  });
}

function openEpisodeInPlayer(epNum: number): void {
  selectedEpisode.value = epNum;
  if (!item.value) return;
  emit('applied-to-studio');
  void catalogStore.openItemInStudio(item.value, {
    season: isMovie.value ? 0 : selectedSeason.value,
    episodeNum: isMovie.value ? 0 : epNum,
    existingDetails: props.details,
    originalOnly: true,
  });
}

function loadVideoIntoMonitor(src: OnlineVideoSource): void {
  if (!item.value) return;
  emit('applied-to-studio');
  void catalogStore.openItemInStudio(item.value, {
    season: isMovie.value ? 0 : selectedSeason.value,
    episodeNum: isMovie.value ? 0 : selectedEpisode.value,
    existingDetails: props.details,
    preferredVideo: src,
    knownSources: videos.value,
    skipContentSync: true,
  });
}

async function importSingleSubtitle(url: string, asSecondary = false): Promise<void> {
  if (!projectStore.projectId || importingSub.value) return;
  importingSub.value = true;
  try {
    const { data, error } = await apiClient.POST('/api/projects/{id}/catalog/import-subtitles', {
      params: { path: { id: projectStore.projectId } },
      body: { url, as_secondary: asSecondary },
    });
    if (error || !data) {
      toastStore.error('Не удалось скачать или разобрать файл субтитров');
      return;
    }
    projectStore.applySnapshot(normalizeSnapshot(data));
    await projectStore.refreshWorkload();
    toastStore.success(asSecondary ? 'Второй язык привязан' : 'Субтитры импортированы в проект');
  } finally {
    importingSub.value = false;
  }
}

async function autoImportBestSubtitles(): Promise<void> {
  if (!item.value || importingSub.value) return;
  importingSub.value = true;
  try {
    const res = await projectStore.importBestSubtitles({
      title: item.value.title_en || item.value.title_ru,
      title_en: item.value.title_en,
      title_ru: item.value.title_ru,
      imdb_id: item.value.imdb_id,
      type: item.value.type,
      mal_id: item.value.mal_id,
      anilibria_id: item.value.anilibria_id,
      season: isMovie.value ? 0 : selectedSeason.value,
      episode: isMovie.value ? 0 : selectedEpisode.value,
    });
    toastStore.success(
      `Загружено ${res.count} строк (${(res.primary_lang || 'sub').toUpperCase()}${res.secondary_lang ? ` + ${res.secondary_lang.toUpperCase()}` : ''})`
    );
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Лучшие субтитры не найдены');
  } finally {
    importingSub.value = false;
  }
}

async function pullDetailsCharacters(): Promise<void> {
  if (!item.value || charsPulling.value) return;
  charsPulling.value = true;
  try {
    const { data, error } = await apiClient.GET('/api/catalog/characters/search', {
      params: {
        query: {
          mal_id: item.value.mal_id || undefined,
          anidb_id: item.value.anidb_id || undefined,
          imdb_id: item.value.imdb_id || undefined,
          season: isMovie.value ? 0 : selectedSeason.value,
          episode: isMovie.value ? 0 : selectedEpisode.value,
          type: item.value.type,
          title: item.value.title_en || item.value.title_ru,
        },
      },
    });
    if (error || !data) {
      toastStore.error('Не удалось подтянуть персонажей из онлайн-баз');
      return;
    }
    const found = dedupeAndRankCharacters(normalizeCharacterSearchResponse(data).characters);
    if (found.length === 0) {
      toastStore.info('Персонажи для этого тайтла не найдены');
      return;
    }
    const existing = props.details?.characters || [];
    const seen = new Set(existing.flatMap((c) => [normalizeCharacterKey(c.name), ...(c.aliases || []).map(normalizeCharacterKey)]).filter(Boolean));
    const merged = [...existing];
    let added = 0;
    for (const g of found) {
      const keys = [normalizeCharacterKey(g.name), ...(g.aliases || []).map(normalizeCharacterKey)].filter(Boolean);
      if (keys.some((k) => seen.has(k))) continue;
      for (const k of keys) seen.add(k);
      merged.push({
        id: g.id,
        name: g.name,
        role: g.role || 'Supporting',
        gender: g.gender || '',
        aliases: g.aliases || [],
        avatar: g.avatar || '',
      });
      added++;
    }
    if (catalogStore.details && catalogStore.details.item.id === item.value.id) {
      catalogStore.details = { ...catalogStore.details, characters: merged };
    }
    toastStore.success(added > 0 ? `Подтянуто персонажей: ${added}` : 'Все доступные персонажи уже в списке');
  } finally {
    charsPulling.value = false;
  }
}

async function importCharactersToCast(): Promise<void> {
  if (!characters.value.length) return;
  const baseLen = projectStore.snapshot?.characters.length || 0;
  try {
    await projectStore.batchCreateCharacters(
      characters.value.map((ch, idx) => ({
        name: ch.name,
        role: ch.role || 'Supporting',
        gender: ch.gender || '',
        color_hex: STUDIO_PALETTE[(baseLen + idx) % STUDIO_PALETTE.length],
        avatar_url: ch.avatar || '',
        aliases: ch.aliases || [],
      }))
    );
    toastStore.success(`Каст дополнен персонажами (${characters.value.length})`);
    emit('go-to-casting');
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Ошибка импорта персонажей');
  }
}

function goToCastingStep(): void {
  if (!item.value) return;
  emit('go-to-casting');
  void catalogStore.openItemInStudio(item.value, {
    season: isMovie.value ? 0 : selectedSeason.value,
    episodeNum: isMovie.value ? 0 : selectedEpisode.value,
    existingDetails: props.details,
    originalOnly: true,
  });
}

function applyFullEpisodeToProject(): void {
  if (!item.value) return;
  emit('applied-to-studio');
  void catalogStore.openItemInStudio(item.value, {
    season: isMovie.value ? 0 : selectedSeason.value,
    episodeNum: isMovie.value ? 0 : selectedEpisode.value,
    existingDetails: props.details,
    originalOnly: true,
  });
}

function streamBadgeMeta(src: OnlineVideoSource): { label: string; cls: string } {
  if (src.is_original_audio) {
    if (!src.subtitle_mode || src.subtitle_mode === 'none') {
      return { label: 'Оригинал · Без субтитров', cls: 'bg-teal/15 text-teal' };
    }
    if (src.subtitle_mode === 'ru') {
      return { label: 'Оригинал · Вшитые RU сабы', cls: 'bg-amber/15 text-amber' };
    }
    return { label: `Оригинал · Вшитые ${src.subtitle_mode.toUpperCase()} сабы`, cls: 'bg-cobalt/15 text-cobalt' };
  }
  if (src.has_russian_dub) {
    return { label: 'RU Озвучка', cls: 'bg-rose/15 text-rose' };
  }
  return { label: src.audio_label || 'Поток', cls: 'bg-elevated text-ink-muted' };
}
</script>

<template>
  <section class="flex h-full min-h-0 flex-col overflow-hidden bg-canvas text-xs">
    <div v-if="props.loading" class="flex flex-1 items-center justify-center gap-2 text-ink-muted">
      <Loader2 class="h-5 w-5 animate-spin text-amber" />
      <span>Загрузка серий, персонажей (AniList · AniDB · TVmaze · Wikidata) и потоков...</span>
    </div>

    <div v-else-if="!item" class="flex flex-1 flex-col items-center justify-center p-8 text-center text-ink-muted">
      <Tv class="mb-2 h-8 w-8 text-ink-subtle" />
      <p class="font-display text-sm font-semibold text-ink">Шаг 1 · Выберите аниме, сериал или фильм слева</p>
      <p class="mt-1 max-w-md text-xs text-ink-muted">
        После выбора серии автоматически подтянутся персонажи для распределения ролей, субтитры и чистый видеопоток в оригинальной озвучке без вшитых субтитров.
      </p>
    </div>

    <template v-else>
      <!-- Hero metadata header -->
      <div class="shrink-0 border-b border-hairline bg-surface p-4">
        <div class="flex flex-wrap gap-4">
          <img
            v-if="item.poster"
            :src="proxiedImageUrl(item.poster)"
            :alt="item.title_ru || item.title_en"
            loading="lazy"
            decoding="async"
            class="h-32 w-22 shrink-0 rounded-lg border border-hairline object-cover shadow"
          />

          <div class="min-w-[220px] flex-1 space-y-2">
            <div class="flex flex-wrap items-start justify-between gap-2">
              <div>
                <h3 class="font-display text-base font-bold text-ink">
                  {{ item.title_ru || item.title_en }}
                </h3>
                <p class="text-xs text-ink-muted">
                  {{ item.title_en }}
                  <span v-if="item.title_romaji && item.title_romaji !== item.title_en"> · {{ item.title_romaji }}</span>
                </p>
              </div>

              <div class="flex flex-wrap items-center gap-1.5">
                <button
                  type="button"
                  :disabled="applyingAll"
                  class="flex items-center gap-1.5 rounded bg-amber px-3.5 py-1.5 text-xs font-bold text-canvas hover:bg-amber/90 disabled:opacity-50"
                  @click="goToCastingStep"
                >
                  <Users class="h-3.5 w-3.5" />
                  <span>{{ applyingAll ? 'Загрузка...' : `Распределить роли · ${selectionTag}` }}</span>
                  <ArrowRight class="h-3.5 w-3.5" />
                </button>
                <button
                  type="button"
                  :disabled="applyingAll"
                  class="flex items-center gap-1 rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-xs font-medium text-ink hover:border-amber/60"
                  @click="applyFullEpisodeToProject"
                >
                  <Play class="h-3.5 w-3.5 text-amber" />
                  <span>Сразу в плеер</span>
                </button>
              </div>
            </div>

            <div class="flex flex-wrap items-center gap-1.5 font-mono-tabular text-[10px] text-ink-muted">
              <span
                v-for="src in item.score_sources || []"
                :key="src.source"
                class="rounded bg-amber/15 px-1.5 py-0.5 font-bold text-amber"
              >
                ★ {{ src.score }} · {{ src.label }}
              </span>
              <span
                v-if="(!item.score_sources || item.score_sources.length === 0) && item.score"
                class="rounded bg-amber/15 px-1.5 py-0.5 font-bold text-amber"
              >
                ★ {{ item.score }}
              </span>
              <span v-if="item.mal_id" class="rounded bg-elevated px-1.5 py-0.5">MAL #{{ item.mal_id }}</span>
              <span v-if="item.anidb_id" class="rounded bg-elevated px-1.5 py-0.5 text-teal">AniDB #{{ item.anidb_id }}</span>
              <span v-if="item.imdb_id" class="rounded bg-elevated px-1.5 py-0.5">IMDb {{ item.imdb_id }}</span>
              <span v-if="item.anilibria_id" class="rounded bg-teal/15 px-1.5 py-0.5 text-teal">AniLibria #{{ item.anilibria_id }}</span>
              <span v-if="item.year" class="rounded bg-elevated px-1.5 py-0.5">{{ item.year }}</span>
            </div>

            <p v-if="item.synopsis" class="line-clamp-2 text-[11px] leading-relaxed text-ink-muted">
              {{ item.synopsis }}
            </p>
          </div>
        </div>

        <!-- Detail sub-tabs & Season/Episode selectors -->
        <div class="mt-3 flex flex-wrap items-center justify-between gap-2 border-t border-hairline pt-2.5">
          <div class="flex flex-wrap gap-1">
            <button
              v-for="t in [
                ...(!isMovie ? [{ id: 'episodes', label: `Серии (${episodes.length})`, icon: Tv }] : []),
                { id: 'characters', label: `Персонажи (${characters.length})`, icon: Users },
                { id: 'videos', label: 'Видеопотоки', icon: Film },
                { id: 'subtitles', label: 'Субтитры RU/EN', icon: Subtitles },
              ]"
              :key="t.id"
              type="button"
              class="flex items-center gap-1 rounded border px-2.5 py-1 text-[11px] font-semibold transition-colors"
              :class="
                tab === t.id
                  ? 'border-amber bg-amber/20 text-amber'
                  : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
              "
              @click="tab = t.id as DetailsTab"
            >
              <component :is="t.icon" class="h-3.5 w-3.5" />
              <span>{{ t.label }}</span>
            </button>
          </div>

          <div v-if="!isMovie" class="flex items-center gap-1.5 font-mono-tabular text-[11px]">
            <label class="flex items-center gap-1 text-ink-muted">
              <span>Сезон</span>
              <input
                v-model.number="selectedSeason"
                type="number"
                min="1"
                class="w-12 rounded border border-hairline bg-elevated px-1.5 py-0.5 text-center text-ink"
              />
            </label>
            <label class="flex items-center gap-1 text-ink-muted">
              <span>Серия</span>
              <input
                v-model.number="selectedEpisode"
                type="number"
                min="1"
                class="w-14 rounded border border-hairline bg-elevated px-1.5 py-0.5 text-center text-amber font-bold"
              />
            </label>
          </div>
          <span v-else class="rounded bg-elevated px-2 py-0.5 text-[11px] font-medium text-teal">
            Полнометражный фильм
          </span>
        </div>
      </div>

      <!-- Tab content body -->
      <div class="min-h-0 flex-1 overflow-y-auto p-4">
        <!-- EPISODES TAB -->
        <div v-if="tab === 'episodes' && !isMovie" class="space-y-3">
          <div v-if="seasons.length > 1" class="flex flex-wrap items-center gap-1.5">
            <button
              v-for="s in seasons"
              :key="s"
              type="button"
              class="rounded border px-2.5 py-1 font-mono-tabular text-[11px] font-semibold transition-colors"
              :class="
                selectedSeason === s
                  ? 'border-amber bg-amber/20 text-amber'
                  : 'border-hairline bg-surface text-ink-muted hover:text-ink'
              "
              @click="selectSeason(s)"
            >
              Сезон {{ s }}
            </button>
          </div>

          <div v-if="filteredEpisodes.length === 0" class="rounded-lg border border-dashed border-hairline p-6 text-center text-ink-muted">
            В этом сезоне список серий не найден. Укажите номер серии вверху и нажмите «Распределить роли».
          </div>

          <div v-else class="grid gap-1.5 sm:grid-cols-2 lg:grid-cols-3">
            <div
              v-for="ep in filteredEpisodes"
              :key="`${ep.season || 1}-${ep.number}`"
              class="flex items-center justify-between gap-2 rounded-lg border p-2.5 transition-colors"
              :class="
                selectedEpisode === ep.number
                  ? 'border-amber bg-amber/10'
                  : 'border-hairline bg-surface hover:border-border-strong'
              "
            >
              <button
                type="button"
                class="min-w-0 flex-1 text-left"
                @click="startEpisodeCasting(ep.number)"
              >
                <div class="flex items-center gap-1.5">
                  <span class="font-mono-tabular font-bold text-amber">E{{ String(ep.number).padStart(2, '0') }}</span>
                  <span class="truncate font-medium text-ink">{{ ep.title || `Серия ${ep.number}` }}</span>
                </div>
                <div class="mt-0.5 flex gap-2 text-[10px] text-ink-subtle">
                  <span v-if="ep.aired">{{ ep.aired }}</span>
                  <span v-if="ep.duration_sec">{{ Math.round(ep.duration_sec / 60) }} мин</span>
                  <span class="text-amber/80">→ Роли</span>
                </div>
              </button>

              <div class="flex shrink-0 items-center gap-1">
                <button
                  type="button"
                  title="Открыть серию сразу в плеере"
                  aria-label="Открыть серию сразу в плеере"
                  class="rounded border border-hairline bg-elevated p-1.5 text-ink-muted hover:border-amber/60 hover:text-amber"
                  @click="openEpisodeInPlayer(ep.number)"
                >
                  <Play class="h-3 w-3" />
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- VIDEOS TAB -->
        <div v-else-if="tab === 'videos'" class="space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex flex-wrap items-center gap-2">
              <label class="flex cursor-pointer items-center gap-1.5 rounded border border-hairline bg-surface px-2.5 py-1 text-ink">
                <input v-model="onlyNoSubtitles" type="checkbox" class="accent-teal" />
                <span>Только без вшитых субтитров</span>
              </label>
              <button
                type="button"
                :disabled="videosLoading"
                class="rounded bg-amber px-3 py-1 font-bold text-canvas hover:bg-amber/90"
                @click="loadVideos"
              >
                {{ videosLoading ? 'Поиск...' : 'Искать потоки' }}
              </button>
              <button
                type="button"
                class="rounded border border-border-strong bg-surface px-2.5 py-1 font-medium text-ink-muted hover:text-ink"
                @click="emit('open-torrents', item?.title_en || item?.title_romaji || item?.title_ru || '')"
              >
                Найти вручную на Nyaa →
              </button>
            </div>

            <div class="flex flex-wrap gap-1">
              <span
                v-for="st in videoStatuses"
                :key="st.provider"
                class="rounded border px-1.5 py-0.5 font-mono-tabular text-[9px]"
                :class="
                  isPriorityVideoSource(st.provider) && st.count > 0
                    ? 'border-teal/40 bg-teal/10 text-teal font-semibold'
                    : 'border-hairline bg-surface text-ink-muted'
                "
              >
                {{ formatVideoSourceSite(st.provider) }}: {{ st.count }}
              </span>
            </div>
          </div>

          <div v-if="videosLoading" class="flex items-center justify-center gap-2 py-10 text-ink-muted">
            <Loader2 class="h-4 w-4 animate-spin text-amber" />
            <span>Поиск на nyaa.si, anisub.tv, yummyanime.tv, old.yummyani.me (оригинал без субтитров)...</span>
          </div>
          <div v-else-if="filteredVideos.length === 0" class="rounded-lg border border-dashed border-hairline p-8 text-center text-ink-muted">
            Потоки для {{ selectionTag }} по выбранным фильтрам не найдены.
          </div>
          <div v-else class="space-y-2">
            <div
              v-for="src in filteredVideos"
              :key="src.id"
              class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-hairline bg-surface p-3 hover:border-amber/50"
            >
              <div class="min-w-0 flex-1 space-y-1">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span class="rounded border border-amber/35 bg-amber/10 px-1.5 py-0.5 font-mono-tabular text-[10px] font-bold text-amber">
                    Источник: {{ formatVideoSourceSite(src.provider, src.source_site, src.stream_url) }}
                  </span>
                  <span
                    v-if="isPriorityVideoSource(src.provider, src.source_site)"
                    class="rounded bg-teal/15 px-1.5 py-0.5 text-[10px] font-semibold text-teal"
                  >
                    Приоритет
                  </span>
                  <span class="font-semibold text-ink">{{ src.source_label }}</span>
                  <span class="rounded bg-amber/15 px-1.5 py-0.5 font-mono-tabular text-[10px] font-bold text-amber">
                    {{ src.quality || src.stream_type.toUpperCase() }}
                  </span>
                  <span
                    class="rounded px-1.5 py-0.5 text-[10px] font-semibold"
                    :class="streamBadgeMeta(src).cls"
                  >
                    {{ streamBadgeMeta(src).label }}
                  </span>
                  <span v-if="src.codec" class="rounded bg-elevated px-1.5 py-0.5 text-[10px] text-ink-muted">
                    {{ src.codec }}
                  </span>
                </div>
                <p class="truncate text-[11px] text-ink-muted">{{ src.title }}</p>
              </div>

              <button
                type="button"
                class="flex shrink-0 items-center gap-1.5 rounded bg-amber px-3 py-1.5 text-xs font-bold text-canvas hover:bg-amber/90"
                @click="loadVideoIntoMonitor(src)"
              >
                <Play class="h-3.5 w-3.5" />
                <span>В плеер</span>
              </button>
            </div>
          </div>
        </div>

        <!-- SUBTITLES TAB -->
        <div v-else-if="tab === 'subtitles'" class="space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex flex-wrap items-center gap-2">
              <button
                type="button"
                :disabled="importingSub"
                class="flex items-center gap-1.5 rounded bg-amber px-3.5 py-1.5 font-bold text-canvas hover:bg-amber/90 disabled:opacity-50"
                @click="autoImportBestSubtitles"
              >
                <Sparkles class="h-3.5 w-3.5" />
                <span>{{ importingSub ? 'Импорт...' : 'Авто-импорт лучших RU + EN' }}</span>
              </button>
              <button
                type="button"
                :disabled="subsLoading"
                class="rounded border border-hairline bg-surface px-3 py-1.5 text-ink hover:border-amber/60"
                @click="loadSubtitles"
              >
                {{ subsLoading ? 'Поиск...' : 'Обновить список' }}
              </button>
            </div>

            <div class="flex flex-wrap gap-1">
              <span
                v-for="st in subStatuses"
                :key="st.provider"
                class="rounded border border-hairline bg-surface px-1.5 py-0.5 font-mono-tabular text-[9px] text-ink-muted"
              >
                {{ st.provider }}: {{ st.count }}
              </span>
            </div>
          </div>

          <div v-if="subsLoading" class="flex items-center justify-center gap-2 py-10 text-ink-muted">
            <Loader2 class="h-4 w-4 animate-spin text-amber" />
            <span>Поиск на Anime365, AniSub.tv, OpenSubtitles, SubtitleCat...</span>
          </div>
          <div v-else-if="subtitles.length === 0" class="rounded-lg border border-dashed border-hairline p-8 text-center text-ink-muted">
            Внешние субтитры для {{ selectionTag }} не найдены.
          </div>
          <div v-else class="space-y-1.5">
            <div
              v-for="sub in subtitles"
              :key="sub.id"
              class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-hairline bg-surface px-3 py-2"
            >
              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-1.5">
                  <span
                    class="rounded px-1.5 py-0.2 font-mono-tabular text-[10px] font-bold uppercase"
                    :class="sub.lang === 'ru' ? 'bg-teal/20 text-teal' : 'bg-cobalt/20 text-cobalt'"
                  >
                    {{ sub.lang }}
                  </span>
                  <span class="truncate font-semibold text-ink">{{ sub.filename }}</span>
                </div>
                <p class="mt-0.5 text-[10px] text-ink-muted">{{ sub.source }}</p>
              </div>

              <div class="flex shrink-0 items-center gap-1.5">
                <button
                  type="button"
                  :disabled="importingSub"
                  class="flex items-center gap-1 rounded bg-amber/20 px-2.5 py-1 text-[11px] font-semibold text-amber hover:bg-amber/30"
                  @click="importSingleSubtitle(sub.url, false)"
                >
                  <Download class="h-3 w-3" />
                  <span>Основной</span>
                </button>
                <button
                  type="button"
                  :disabled="importingSub"
                  class="rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted hover:text-ink"
                  @click="importSingleSubtitle(sub.url, true)"
                >
                  + 2-й яз
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- CHARACTERS TAB -->
        <div v-else-if="tab === 'characters'" class="space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-ink-muted">Найдено персонажей с профилем пола и псевдонимами: {{ characters.length }}</span>
            <div class="flex flex-wrap items-center gap-1.5">
              <button
                type="button"
                :disabled="charsPulling"
                class="flex items-center gap-1.5 rounded border border-hairline bg-elevated px-2.5 py-1.5 font-semibold text-ink hover:border-amber/60 disabled:opacity-50"
                @click="pullDetailsCharacters"
              >
                <RefreshCw class="h-3.5 w-3.5 text-amber" :class="charsPulling ? 'animate-spin' : ''" />
                <span>{{ charsPulling ? 'Поиск...' : 'Подтянуть из баз' }}</span>
              </button>
              <button
                type="button"
                :disabled="characters.length === 0"
                class="flex items-center gap-1.5 rounded bg-teal px-3 py-1.5 font-bold text-canvas hover:opacity-90 disabled:opacity-40"
                @click="importCharactersToCast"
              >
                <CheckCircle2 class="h-3.5 w-3.5" />
                <span>Импортировать и перейти к ролям</span>
              </button>
            </div>
          </div>

          <div v-if="characters.length === 0" class="rounded-lg border border-dashed border-hairline p-8 text-center text-ink-muted">
            Персонажи для этого тайтла пока не найдены в базах. Вы можете добавить роли вручную на шаге «Роли» или импортировать их из файла субтитров.
          </div>

          <div v-else class="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
            <div
              v-for="ch in characters"
              :key="ch.id"
              class="flex items-center gap-2.5 rounded-lg border border-hairline bg-surface p-2.5"
            >
              <img
                v-if="ch.avatar"
                :src="proxiedImageUrl(ch.avatar)"
                :alt="ch.name"
                loading="lazy"
                decoding="async"
                class="h-10 w-10 shrink-0 rounded object-cover"
              />
              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-1.5">
                  <span class="truncate font-semibold text-ink">{{ ch.name }}</span>
                  <span
                    v-if="ch.gender && GENDER_META[ch.gender]"
                    class="rounded border px-1 py-0.2 text-[9px] font-bold"
                    :class="GENDER_META[ch.gender].cls"
                  >
                    {{ GENDER_META[ch.gender].short }}
                  </span>
                </div>
                <p class="truncate text-[10px] text-ink-muted">
                  {{ ch.role }} {{ (ch.aliases || []).length ? `· ${(ch.aliases || []).slice(0, 2).join(', ')}` : '' }}
                </p>
              </div>
            </div>
          </div>
        </div>
      </div>
    </template>
  </section>
</template>
