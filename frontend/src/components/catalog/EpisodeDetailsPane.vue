<script setup lang="ts">
import { computed } from 'vue';
import { ArrowLeft, ArrowRight, Film, Loader2, Play, Subtitles, Tv, Users } from '@lucide/vue';
import { proxiedImageUrl, type CatalogDetails } from '../../api/client';
import EpisodeCharactersTab from './EpisodeCharactersTab.vue';
import EpisodeListTab from './EpisodeListTab.vue';
import EpisodeSubtitlesTab from './EpisodeSubtitlesTab.vue';
import EpisodeVideosTab from './EpisodeVideosTab.vue';
import { useEpisodeDetails, type DetailsTab } from './useEpisodeDetails';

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

const {
  tab,
  selectedSeason,
  selectedEpisode,
  onlyNoSubtitles,
  videosLoading,
  videosChecking,
  videoStatuses,
  subsLoading,
  subtitles,
  subStatuses,
  importingSub,
  charsPulling,
  episodeCharsLoading,
  episodeCharsSource,
  episodeSubtitleFilename,
  applyingAll,
  item,
  isMovie,
  episodes,
  characters,
  seasons,
  seasonCounts,
  filteredEpisodes,
  availableEpisodes,
  filteredVideos,
  selectionTag,
  selectSeason,
  onEpisodeChange,
  loadVideos,
  checkVideosAvailability,
  loadSubtitles,
  openStudio,
  loadVideoIntoMonitor,
  importSingleSubtitle,
  autoImportBestSubtitles,
  pullDetailsCharacters,
  loadEpisodeCharactersFromSubtitles,
  importCharactersToCast,
} = useEpisodeDetails({
  getDetails: () => props.details,
  emitGoToCasting: () => emit('go-to-casting'),
  emitAppliedToStudio: () => emit('applied-to-studio'),
});

const primaryScoreBadge = computed(() => {
  const cur = item.value;
  if (!cur) return '';
  if (cur.score_sources && cur.score_sources.length > 0) return cur.score_sources[0].score;
  return cur.score || '';
});

const metadataTooltip = computed(() => {
  const cur = item.value;
  if (!cur) return '';
  const parts: string[] = [];
  if (cur.score_sources?.length) {
    parts.push(...cur.score_sources.map((s) => `${s.label}: ${s.score}`));
  }
  if (cur.mal_id) parts.push(`MAL #${cur.mal_id}`);
  if (cur.anidb_id) parts.push(`AniDB #${cur.anidb_id}`);
  if (cur.imdb_id) parts.push(`IMDb ${cur.imdb_id}`);
  if (cur.anilibria_id) parts.push(`AniLibria #${cur.anilibria_id}`);
  return parts.join(' · ');
});
</script>

<template>
  <section class="flex h-full min-h-0 flex-col overflow-hidden bg-canvas text-xs">
    <div
      v-if="showBackButton"
      class="flex shrink-0 items-center justify-between gap-2 border-b border-hairline bg-surface px-3 py-2 sm:px-4"
    >
      <div class="flex min-w-0 items-center gap-2">
        <button
          type="button"
          class="inline-flex shrink-0 items-center gap-1.5 rounded border border-hairline bg-elevated px-2.5 py-1 text-[11px] font-semibold text-ink transition-colors hover:border-amber/60"
          @click="emit('back')"
        >
          <ArrowLeft class="h-3.5 w-3.5 text-amber" />
          <span>К общему каталогу</span>
        </button>
        <span v-if="item" class="truncate text-[11px] text-ink-muted">
          {{ item.title_ru || item.title_en }}
          <span class="font-mono-tabular text-ink-subtle"> · {{ selectionTag }}</span>
        </span>
      </div>
    </div>

    <div v-if="props.loading" class="flex flex-1 items-center justify-center gap-2 p-6 text-ink-muted">
      <Loader2 class="h-5 w-5 animate-spin text-amber" />
      <span>Загрузка серий, персонажей (AniList · AniDB · TVmaze · Wikidata) и потоков...</span>
    </div>

    <div
      v-else-if="!item"
      class="flex flex-1 flex-col items-center justify-center p-6 text-center text-ink-muted sm:p-8"
    >
      <Tv class="mb-2 h-8 w-8 text-ink-subtle" />
      <p class="font-display text-sm font-semibold text-ink">Шаг 1 · Выберите аниме, сериал или фильм слева</p>
      <p class="mt-1 max-w-md text-xs text-ink-muted">
        После выбора серии автоматически подтянутся персонажи для распределения ролей, субтитры и чистый видеопоток в
        оригинальной озвучке без вшитых субтитров.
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
                <h3 class="font-display text-base font-bold text-ink sm:text-lg">
                  {{ item.title_ru || item.title_en }}
                </h3>
                <p class="text-xs text-ink-muted">
                  {{ item.title_en }}
                  <span v-if="item.title_romaji && item.title_romaji !== item.title_en">
                    · {{ item.title_romaji }}</span
                  >
                </p>
              </div>

              <div class="flex w-full flex-wrap items-center gap-1.5 sm:w-auto">
                <button
                  type="button"
                  :disabled="applyingAll"
                  class="flex flex-1 items-center justify-center gap-1.5 rounded bg-amber px-3.5 py-1.5 text-xs font-bold text-canvas hover:bg-amber/90 disabled:opacity-50 sm:flex-initial"
                  @click="openStudio('casting')"
                >
                  <Users class="h-3.5 w-3.5" />
                  <span>{{ applyingAll ? 'Загрузка...' : `Распределить роли · ${selectionTag}` }}</span>
                  <ArrowRight class="h-3.5 w-3.5" />
                </button>
                <button
                  type="button"
                  :disabled="applyingAll"
                  class="flex items-center justify-center gap-1 rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-xs font-medium text-ink hover:border-amber/60"
                  @click="openStudio('player')"
                >
                  <Play class="h-3.5 w-3.5 text-amber" />
                  <span>Сразу в плеер</span>
                </button>
              </div>
            </div>

            <div
              class="flex flex-wrap items-center gap-1.5 font-mono-tabular text-xs text-ink-muted"
              :title="metadataTooltip || undefined"
            >
              <span v-if="primaryScoreBadge" class="rounded bg-amber/15 px-2 py-0.5 font-bold text-amber">
                ★ {{ primaryScoreBadge }}
              </span>
              <span
                v-if="item.season_label"
                class="rounded bg-teal/15 px-2 py-0.5 font-sans text-[11px] font-medium text-teal"
              >
                {{ item.season_label }}
              </span>
              <span v-if="item.year" class="rounded bg-elevated px-2 py-0.5">{{ item.year }}</span>
              <span
                v-if="!isMovie && (item.episodes_count || episodes.length > 0)"
                class="rounded bg-elevated px-2 py-0.5"
              >
                {{ item.episodes_count || episodes.length }} эп.
              </span>
            </div>

            <p v-if="item.synopsis" class="line-clamp-2 text-xs leading-relaxed text-ink-muted">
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
              class="flex shrink-0 items-center gap-1 rounded border px-2.5 py-1 text-xs font-semibold transition-colors"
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

          <div v-if="!isMovie" class="flex items-center gap-1.5 font-mono-tabular text-xs">
            <label v-if="seasons.length > 1" class="flex items-center gap-1 text-ink-muted">
              <span>Сезон</span>
              <select
                v-model.number="selectedSeason"
                aria-label="Сезон"
                class="w-14 rounded border border-hairline bg-elevated px-1.5 py-0.5 text-center text-ink"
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
                <option v-for="ep in availableEpisodes" :key="ep.number" :value="ep.number" :title="ep.title">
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
        <EpisodeListTab
          v-if="tab === 'episodes' && !isMovie"
          :seasons="seasons"
          :season-counts="seasonCounts"
          :selected-season="selectedSeason"
          :selected-episode="selectedEpisode"
          :episodes="filteredEpisodes"
          @select-season="selectSeason"
          @start-casting="openStudio('casting', $event)"
          @open-player="openStudio('player', $event)"
        />

        <EpisodeVideosTab
          v-else-if="tab === 'videos'"
          v-model:only-no-subtitles="onlyNoSubtitles"
          :videos="filteredVideos"
          :statuses="videoStatuses"
          :loading="videosLoading"
          :checking-availability="videosChecking"
          :selection-tag="selectionTag"
          @reload="loadVideos(true)"
          @check-availability="checkVideosAvailability"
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
          @reload="loadSubtitles(true)"
          @import-track="importSingleSubtitle"
        />

        <EpisodeCharactersTab
          v-else-if="tab === 'characters'"
          :characters="characters"
          :pulling="charsPulling"
          :parsing-subtitles="episodeCharsLoading"
          :cast-source="episodeCharsSource"
          :subtitle-filename="episodeSubtitleFilename"
          :selection-tag="selectionTag"
          @pull="pullDetailsCharacters"
          @parse-subtitles="loadEpisodeCharactersFromSubtitles(true)"
          @import-all="importCharactersToCast"
        />
      </div>
    </template>
  </section>
</template>
