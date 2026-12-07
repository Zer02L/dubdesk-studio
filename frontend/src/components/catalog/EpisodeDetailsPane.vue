<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { storeToRefs } from 'pinia';
import {
  ArrowLeft,
  ArrowRight,
  Film,
  Loader2,
  Play,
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
import { STUDIO_PALETTE } from '../../utils/studioConstants';
import EpisodeCharactersTab from './EpisodeCharactersTab.vue';
import EpisodeSubtitlesTab from './EpisodeSubtitlesTab.vue';
import EpisodeVideosTab from './EpisodeVideosTab.vue';

type DetailsTab = 'episodes' | 'videos' | 'subtitles' | 'characters';

const props = defineProps<{
  details: CatalogDetails | null;
  loading: boolean;
  showBackButton?: boolean;
}>();

const emit = defineEmits<{
  (e: 'go-to-casting'): void;
  (e: 'applied-to-studio'): void;
  (e: 'open-torrents', query: string): void;
  (e: 'back'): void;
}>();

const catalogStore = useCatalogStore();
const projectStore = useProjectStore();
const toastStore = useToastStore();

const tab = ref<DetailsTab>('episodes');
const { selectedSeason, selectedEpisode } = storeToRefs(catalogStore);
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

const availableEpisodes = computed(() => {
  if (isMovie.value) return [];
  if (filteredEpisodes.value.length > 0) {
    const seen = new Set<number>();
    const list: Array<{ number: number; title: string }> = [];
    for (const ep of filteredEpisodes.value) {
      if (!ep.number || ep.number < 1 || seen.has(ep.number)) continue;
      seen.add(ep.number);
      list.push({ number: ep.number, title: ep.title || `Серия ${ep.number}` });
    }
    return list.sort((a, b) => a.number - b.number);
  }
  const total = item.value?.episodes_count ?? 0;
  if (total > 0) {
    return Array.from({ length: total }, (_, idx) => ({
      number: idx + 1,
      title: `Серия ${idx + 1}`,
    }));
  }
  return [];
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
  (newId, oldId) => {
    if (item.value?.type === 'movie') {
      selectedSeason.value = 0;
      selectedEpisode.value = 0;
      if (tab.value === 'episodes') {
        tab.value = 'characters';
      }
    } else if (newId !== oldId && oldId !== undefined) {
      const firstSeason = seasons.value[0] || 1;
      selectedSeason.value = firstSeason;
      const firstInSeason = episodes.value.find((e) => (e.season || 1) === firstSeason);
      selectedEpisode.value = firstInSeason?.number || episodes.value[0]?.number || 1;
      if (tab.value === 'characters' && episodes.value.length > 0) {
        tab.value = 'episodes';
      }
    } else {
      if (!seasons.value.includes(selectedSeason.value)) {
        selectedSeason.value = seasons.value[0] || 1;
      }
      clampSelectedEpisode();
    }
    videos.value = [];
    subtitles.value = [];
    if (tab.value === 'videos') void loadVideos();
    if (tab.value === 'subtitles') void loadSubtitles();
  },
  { immediate: true }
);

watch(tab, (nextTab) => {
  if (nextTab === 'videos' && videos.value.length === 0) void loadVideos();
  if (nextTab === 'subtitles' && subtitles.value.length === 0) void loadSubtitles();
});

function clampSelectedEpisode(): void {
  if (isMovie.value) return;
  if (availableEpisodes.value.length > 0) {
    if (!availableEpisodes.value.some((ep) => ep.number === selectedEpisode.value)) {
      selectedEpisode.value = availableEpisodes.value[0].number;
    }
    return;
  }
  const normalized = Math.floor(Number(selectedEpisode.value) || 1);
  selectedEpisode.value = normalized >= 1 ? normalized : 1;
}

function selectSeason(seasonNum: number): void {
  selectedSeason.value = seasons.value.includes(seasonNum) ? seasonNum : seasons.value[0] || 1;
  clampSelectedEpisode();
  videos.value = [];
  subtitles.value = [];
  if (tab.value === 'videos') void loadVideos();
  if (tab.value === 'subtitles') void loadSubtitles();
}

function onEpisodeChange(): void {
  clampSelectedEpisode();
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
    const seen = new Set(
      existing.flatMap((c) => [normalizeCharacterKey(c.name), ...(c.aliases || []).map(normalizeCharacterKey)]).filter(Boolean)
    );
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
</script>

<template>
  <section class="flex h-full min-h-0 flex-col overflow-hidden bg-canvas text-xs">
    <div v-if="showBackButton" class="flex shrink-0 items-center border-b border-hairline bg-surface px-3 py-2">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded border border-hairline bg-elevated px-2.5 py-1 text-[11px] font-semibold text-ink hover:border-amber/60"
        @click="emit('back')"
      >
        <ArrowLeft class="h-3.5 w-3.5 text-amber" />
        <span>К общему каталогу</span>
      </button>
    </div>

    <div v-if="props.loading" class="flex flex-1 items-center justify-center gap-2 p-6 text-ink-muted">
      <Loader2 class="h-5 w-5 animate-spin text-amber" />
      <span>Загрузка серий, персонажей (AniList · AniDB · TVmaze · Wikidata) и потоков...</span>
    </div>

    <div v-else-if="!item" class="flex flex-1 flex-col items-center justify-center p-6 text-center text-ink-muted sm:p-8">
      <Tv class="mb-2 h-8 w-8 text-ink-subtle" />
      <p class="font-display text-sm font-semibold text-ink">Шаг 1 · Выберите аниме, сериал или фильм слева</p>
      <p class="mt-1 max-w-md text-xs text-ink-muted">
        После выбора серии автоматически подтянутся персонажи для распределения ролей, субтитры и чистый видеопоток в оригинальной озвучке без вшитых субтитров.
      </p>
    </div>

    <template v-else>
      <!-- Hero metadata header -->
      <div class="shrink-0 border-b border-hairline bg-surface p-3 sm:p-4">
        <div class="flex flex-wrap gap-3 sm:gap-4">
          <img
            v-if="item.poster"
            :src="proxiedImageUrl(item.poster)"
            :alt="item.title_ru || item.title_en"
            loading="lazy"
            decoding="async"
            class="h-24 w-16 shrink-0 rounded-lg border border-hairline object-cover shadow sm:h-32 sm:w-22"
          />

          <div class="min-w-[200px] flex-1 space-y-2">
            <div class="flex flex-wrap items-start justify-between gap-2">
              <div class="min-w-0">
                <h3 class="font-display text-sm font-bold text-ink sm:text-base">
                  {{ item.title_ru || item.title_en }}
                </h3>
                <p class="text-xs text-ink-muted">
                  {{ item.title_en }}
                  <span v-if="item.title_romaji && item.title_romaji !== item.title_en"> · {{ item.title_romaji }}</span>
                </p>
              </div>

              <div class="flex w-full flex-wrap items-center gap-1.5 sm:w-auto">
                <button
                  type="button"
                  :disabled="applyingAll"
                  class="flex flex-1 items-center justify-center gap-1.5 rounded bg-amber px-3.5 py-1.5 text-xs font-bold text-canvas hover:bg-amber/90 disabled:opacity-50 sm:flex-initial"
                  @click="goToCastingStep"
                >
                  <Users class="h-3.5 w-3.5" />
                  <span>{{ applyingAll ? 'Загрузка...' : `Распределить роли · ${selectionTag}` }}</span>
                  <ArrowRight class="h-3.5 w-3.5" />
                </button>
                <button
                  type="button"
                  :disabled="applyingAll"
                  class="flex items-center justify-center gap-1 rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-xs font-medium text-ink hover:border-amber/60"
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
          <div class="no-scrollbar flex max-w-full gap-1 overflow-x-auto">
            <button
              v-for="t in [
                ...(!isMovie ? [{ id: 'episodes', label: `Серии (${episodes.length})`, icon: Tv }] : []),
                { id: 'characters', label: `Персонажи (${characters.length})`, icon: Users },
                { id: 'videos', label: 'Видеопотоки', icon: Film },
                { id: 'subtitles', label: 'Субтитры RU/EN', icon: Subtitles },
              ]"
              :key="t.id"
              type="button"
              class="flex shrink-0 items-center gap-1 rounded border px-2.5 py-1 text-[11px] font-semibold transition-colors"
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
              <select
                v-model.number="selectedSeason"
                :disabled="seasons.length <= 1"
                aria-label="Сезон"
                class="w-14 rounded border border-hairline bg-elevated px-1.5 py-0.5 text-center text-ink disabled:cursor-default disabled:opacity-75"
                @change="selectSeason(selectedSeason)"
              >
                <option v-for="s in seasons" :key="s" :value="s">
                  {{ s }}
                </option>
              </select>
            </label>
            <label class="flex items-center gap-1 text-ink-muted">
              <span>Серия</span>
              <select
                v-if="availableEpisodes.length > 0"
                v-model.number="selectedEpisode"
                :disabled="availableEpisodes.length <= 1"
                aria-label="Серия"
                class="w-16 rounded border border-hairline bg-elevated px-1.5 py-0.5 text-center font-bold text-amber disabled:cursor-default disabled:opacity-75"
                @change="onEpisodeChange"
              >
                <option
                  v-for="ep in availableEpisodes"
                  :key="ep.number"
                  :value="ep.number"
                  :title="ep.title"
                >
                  {{ ep.number }}
                </option>
              </select>
              <input
                v-else
                v-model.number="selectedEpisode"
                type="number"
                min="1"
                aria-label="Серия"
                class="w-14 rounded border border-hairline bg-elevated px-1.5 py-0.5 text-center font-bold text-amber"
                @change="onEpisodeChange"
              />
            </label>
          </div>
          <span v-else class="rounded bg-elevated px-2 py-0.5 text-[11px] font-medium text-teal">
            Полнометражный фильм
          </span>
        </div>
      </div>

      <!-- Tab content body -->
      <div class="min-h-0 flex-1 overflow-y-auto p-3 sm:p-4">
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

          <div v-else class="grid grid-cols-1 gap-1.5 sm:grid-cols-2 lg:grid-cols-3">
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

        <EpisodeVideosTab
          v-else-if="tab === 'videos'"
          v-model:only-no-subtitles="onlyNoSubtitles"
          :videos="filteredVideos"
          :statuses="videoStatuses"
          :loading="videosLoading"
          :selection-tag="selectionTag"
          @reload="loadVideos"
          @open-torrents="emit('open-torrents', item?.title_en || item?.title_romaji || item?.title_ru || '')"
          @play-video="loadVideoIntoMonitor"
        />

        <EpisodeSubtitlesTab
          v-else-if="tab === 'subtitles'"
          :subtitles="subtitles"
          :statuses="subStatuses"
          :loading="subsLoading"
          :importing="importingSub"
          :selection-tag="selectionTag"
          @auto-import="autoImportBestSubtitles"
          @reload="loadSubtitles"
          @import-track="importSingleSubtitle"
        />

        <EpisodeCharactersTab
          v-else-if="tab === 'characters'"
          :characters="characters"
          :pulling="charsPulling"
          @pull="pullDetailsCharacters"
          @import-all="importCharactersToCast"
        />
      </div>
    </template>
  </section>
</template>
