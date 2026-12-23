import { defineStore } from 'pinia';
import { computed, ref } from 'vue';
import {
  apiClient,
  normalizeCatalogDetails,
  normalizeRecommendationsResponse,
  normalizeSearchResponse,
  normalizeSubtitlesResponse,
  normalizeVideosResponse,
  type CatalogDetails,
  type CatalogItem,
  type OnlineVideoSource,
  type ProviderStatus,
  type SeasonWindow,
  type SubtitleTrack,
} from '../api/client';
import {
  buildCatalogItemFromSnapshot,
  computeAdjacentEpisode,
  getSortedCatalogEpisodes,
  isDetailsMatchingSnapshot,
  mergeScoreSources,
  type EpisodePrepState,
  type OpenInStudioOptions,
  type SortedCatalogEpisode,
} from './catalog/catalogHelpers';
import {
  dedupeAndRankCharacters,
  EPISODE_CAST_SOURCES,
  filterCharactersByEpisodeCues,
  normalizeCharacterKey,
} from './catalog/characterMatching';
import { useCharacterEnrichment } from './catalog/useCharacterEnrichment';
import { useEpisodeOpen } from './catalog/useEpisodeOpen';
import { useKinopoiskMirrors, type KinopoiskMirrorSource } from './catalog/useKinopoiskMirrors';
import { useTorrentCatalog, type TorrentSearchItem, type TorrentVideoFile } from './catalog/useTorrentCatalog';
import { useProjectStore } from './project';
import { useRoomStore } from './room';
import { useToastStore } from './toast';
import { useTransportStore } from './transport';

export {
  buildCatalogItemFromSnapshot,
  dedupeAndRankCharacters,
  EPISODE_CAST_SOURCES,
  filterCharactersByEpisodeCues,
  getSortedCatalogEpisodes,
  isDetailsMatchingSnapshot,
  normalizeCharacterKey,
  type EpisodePrepState,
  type OpenInStudioOptions,
  type SortedCatalogEpisode,
  type TorrentSearchItem,
  type TorrentVideoFile,
  type KinopoiskMirrorSource,
};

export interface EpisodeVideosParams {
  title?: string;
  title_en?: string;
  title_ru?: string;
  title_romaji?: string;
  title_ja?: string;
  imdb_id?: string;
  mal_id?: number;
  anilibria_id?: number;
  season: number;
  episode: number;
  type?: string;
  original_only?: boolean;
}

export interface EpisodeSubtitlesParams {
  title?: string;
  title_en?: string;
  title_ru?: string;
  imdb_id?: string;
  type?: string;
  mal_id?: number;
  anilibria_id?: number;
  season: number;
  episode: number;
}

const CATALOG_CACHE_TTL_MS = 5 * 60_000;
const CATALOG_CACHE_LIMIT = 64;

function buildVideosCacheKey(p: EpisodeVideosParams): string {
  return [
    (p.title_en || p.title || '').trim().toLowerCase(),
    (p.title_ru || '').trim().toLowerCase(),
    (p.title_romaji || '').trim().toLowerCase(),
    p.imdb_id || '',
    p.mal_id || 0,
    p.anilibria_id || 0,
    p.type || '',
    p.season,
    p.episode,
    p.original_only ?? true,
  ].join('|');
}

function buildSubtitlesCacheKey(p: EpisodeSubtitlesParams): string {
  return [
    (p.title_en || p.title || '').trim().toLowerCase(),
    (p.title_ru || '').trim().toLowerCase(),
    p.imdb_id || '',
    p.mal_id || 0,
    p.anilibria_id || 0,
    p.type || '',
    p.season,
    p.episode,
  ].join('|');
}

export const useCatalogStore = defineStore('catalog', () => {
  const projectStore = useProjectStore();
  const roomStore = useRoomStore();
  const toastStore = useToastStore();
  const transport = useTransportStore();

  const query = ref('');
  const mediaType = ref<'all' | 'anime' | 'series' | 'movie'>('all');
  const searching = ref(false);
  const hasSearched = ref(false);
  const items = ref<CatalogItem[]>([]);
  const statuses = ref<ProviderStatus[]>([]);

  const recommendations = ref<CatalogItem[]>([]);
  const recommendationSeasons = ref<SeasonWindow[]>([]);
  const recommendationsLoading = ref(false);
  const recommendationsError = ref('');
  const recommendationsLoaded = ref(false);
  const selectedRecSeason = ref('all');
  let recommendationsExpiresAt = 0;
  let recommendationsInFlight: Promise<void> | null = null;

  const selectedId = ref<string | null>(null);
  const catalogPane = ref<'list' | 'details'>('list');
  const selectedSeason = ref(1);
  const selectedEpisode = ref(1);
  const detailsLoading = ref(false);
  const matchingDetailsLoading = ref(false);
  const details = ref<CatalogDetails | null>(null);
  const episodePrep = ref<EpisodePrepState | null>(null);
  const activeSubtitleUrl = ref('');

  let inspectSeq = 0;
  let searchSeq = 0;
  let searchAbort: AbortController | null = null;
  const searchCache = new Map<string, { items: CatalogItem[]; statuses: ProviderStatus[]; expiresAt: number }>();
  const detailsCache = new Map<string, { data: CatalogDetails; expiresAt: number }>();
  const detailsInFlight = new Map<string, Promise<CatalogDetails>>();
  const videosCache = new Map<
    string,
    { sources: OnlineVideoSource[]; statuses: ProviderStatus[]; expiresAt: number }
  >();
  const videosInFlight = new Map<string, Promise<{ sources: OnlineVideoSource[]; statuses: ProviderStatus[] }>>();
  const subtitlesCache = new Map<string, { tracks: SubtitleTrack[]; statuses: ProviderStatus[]; expiresAt: number }>();
  const subtitlesInFlight = new Map<string, Promise<{ tracks: SubtitleTrack[]; statuses: ProviderStatus[] }>>();

  function fetchDetailsFor(item: CatalogItem): Promise<CatalogDetails> {
    if (!item.id || !item.provider) {
      return Promise.resolve({ item, characters: [], episodes: [] });
    }
    const extId = item.id.includes(':') ? item.id.split(':').slice(1).join(':') : item.id;
    const reqId = item.provider === 'cinemeta' ? item.id : extId;
    const key = `${item.provider}|${reqId}`;

    const cached = detailsCache.get(key);
    if (cached && cached.expiresAt > Date.now()) {
      return Promise.resolve(cached.data);
    }
    const inflight = detailsInFlight.get(key);
    if (inflight) return inflight;

    const promise = (async (): Promise<CatalogDetails> => {
      try {
        const { data, error } = await apiClient.GET('/api/catalog/details', {
          params: {
            query: {
              provider: item.provider,
              id: reqId,
            },
          },
        });
        if (error || !data) {
          return { item, characters: [], episodes: [] };
        }
        const norm = normalizeCatalogDetails(data);
        if (norm.characters.length > 0 || norm.episodes.length > 0) {
          if (detailsCache.size >= CATALOG_CACHE_LIMIT) detailsCache.clear();
          detailsCache.set(key, { data: norm, expiresAt: Date.now() + CATALOG_CACHE_TTL_MS });
        }
        return norm;
      } finally {
        detailsInFlight.delete(key);
      }
    })();

    detailsInFlight.set(key, promise);
    return promise;
  }

  function getCachedVideos(
    params: EpisodeVideosParams
  ): { sources: OnlineVideoSource[]; statuses: ProviderStatus[] } | null {
    const key = buildVideosCacheKey(params);
    const cached = videosCache.get(key);
    if (cached && cached.expiresAt > Date.now()) {
      return { sources: cached.sources, statuses: cached.statuses };
    }
    return null;
  }

  function setCachedVideos(
    params: EpisodeVideosParams,
    payload: { sources: OnlineVideoSource[]; statuses: ProviderStatus[] }
  ): void {
    if (payload.sources.length === 0) return;
    const key = buildVideosCacheKey(params);
    if (videosCache.size >= CATALOG_CACHE_LIMIT) videosCache.clear();
    videosCache.set(key, {
      sources: payload.sources,
      statuses: payload.statuses,
      expiresAt: Date.now() + CATALOG_CACHE_TTL_MS,
    });
  }

  function fetchEpisodeVideos(
    params: EpisodeVideosParams,
    opts?: { force?: boolean; skipCheck?: boolean }
  ): Promise<{ sources: OnlineVideoSource[]; statuses: ProviderStatus[] }> {
    const key = buildVideosCacheKey(params);
    if (!opts?.force) {
      const cached = videosCache.get(key);
      if (cached && cached.expiresAt > Date.now()) {
        return Promise.resolve({ sources: cached.sources, statuses: cached.statuses });
      }
      const inflight = videosInFlight.get(key);
      if (inflight) return inflight;
    }

    let promise: Promise<{ sources: OnlineVideoSource[]; statuses: ProviderStatus[] }> | null = null;
    promise = (async () => {
      try {
        const { data, error } = await apiClient.GET('/api/catalog/videos', {
          params: {
            query: {
              title: params.title || params.title_en || params.title_ru,
              title_en: params.title_en,
              title_ru: params.title_ru,
              title_romaji: params.title_romaji,
              title_ja: params.title_ja,
              imdb_id: params.imdb_id,
              mal_id: params.mal_id,
              anilibria_id: params.anilibria_id,
              season: params.season,
              episode: params.episode,
              type: params.type,
              original_only: params.original_only ?? true,
              skip_check: opts?.skipCheck || undefined,
            },
          },
        });
        if (error || !data) {
          return { sources: [] as OnlineVideoSource[], statuses: [] as ProviderStatus[] };
        }
        const norm = normalizeVideosResponse(data);
        const filtered = {
          sources: norm.sources.filter((s) => !s.has_russian_dub),
          statuses: norm.statuses,
        };
        if (filtered.sources.length > 0) {
          setCachedVideos(params, filtered);
        }
        return filtered;
      } finally {
        if (promise && videosInFlight.get(key) === promise) {
          videosInFlight.delete(key);
        }
      }
    })();

    if (!opts?.force) {
      videosInFlight.set(key, promise);
    }
    return promise;
  }

  function getCachedSubtitles(
    params: EpisodeSubtitlesParams
  ): { tracks: SubtitleTrack[]; statuses: ProviderStatus[] } | null {
    const key = buildSubtitlesCacheKey(params);
    const cached = subtitlesCache.get(key);
    if (cached && cached.expiresAt > Date.now()) {
      return { tracks: cached.tracks, statuses: cached.statuses };
    }
    return null;
  }

  function fetchEpisodeSubtitles(
    params: EpisodeSubtitlesParams,
    opts?: { force?: boolean }
  ): Promise<{ tracks: SubtitleTrack[]; statuses: ProviderStatus[] }> {
    const key = buildSubtitlesCacheKey(params);
    if (!opts?.force) {
      const cached = subtitlesCache.get(key);
      if (cached && cached.expiresAt > Date.now()) {
        return Promise.resolve({ tracks: cached.tracks, statuses: cached.statuses });
      }
      const inflight = subtitlesInFlight.get(key);
      if (inflight) return inflight;
    }

    let promise: Promise<{ tracks: SubtitleTrack[]; statuses: ProviderStatus[] }> | null = null;
    promise = (async () => {
      try {
        const { data, error } = await apiClient.GET('/api/catalog/subtitles', {
          params: {
            query: {
              title: params.title || params.title_en || params.title_ru,
              title_en: params.title_en || undefined,
              title_ru: params.title_ru || undefined,
              imdb_id: params.imdb_id || undefined,
              type: params.type || 'anime',
              mal_id: params.mal_id || undefined,
              anilibria_id: params.anilibria_id || undefined,
              season: params.season,
              episode: params.episode,
            },
          },
        });
        if (error || !data) {
          return { tracks: [] as SubtitleTrack[], statuses: [] as ProviderStatus[] };
        }
        const norm = normalizeSubtitlesResponse(data);
        if (norm.tracks.length > 0) {
          if (subtitlesCache.size >= CATALOG_CACHE_LIMIT) subtitlesCache.clear();
          subtitlesCache.set(key, {
            tracks: norm.tracks,
            statuses: norm.statuses,
            expiresAt: Date.now() + CATALOG_CACHE_TTL_MS,
          });
        }
        return norm;
      } finally {
        if (promise && subtitlesInFlight.get(key) === promise) {
          subtitlesInFlight.delete(key);
        }
      }
    })();

    if (!opts?.force) {
      subtitlesInFlight.set(key, promise);
    }
    return promise;
  }

  async function runSearch(): Promise<void> {
    const q = query.value.trim();
    const t = mediaType.value;
    const cacheKey = `${q.toLowerCase()}|${q === '' && t === 'all' ? 'anime' : t}`;
    const cached = searchCache.get(cacheKey);
    if (cached && cached.expiresAt > Date.now()) {
      searchAbort?.abort();
      searchAbort = null;
      items.value = cached.items;
      statuses.value = cached.statuses;
      hasSearched.value = true;
      searching.value = false;
      return;
    }

    searchAbort?.abort();
    const ctrl = typeof AbortController !== 'undefined' ? new AbortController() : null;
    searchAbort = ctrl;

    const token = ++searchSeq;
    searching.value = true;
    try {
      const { data, error } = await apiClient.GET('/api/catalog/search', {
        params: {
          query: {
            q,
            type: t,
            limit: 16,
          },
        },
        signal: ctrl?.signal,
      });
      if (token !== searchSeq) return;
      if (error || !data) {
        toastStore.error('Не удалось выполнить поиск по каталогу');
        return;
      }
      const norm = normalizeSearchResponse(data);
      items.value = norm.items;
      statuses.value = norm.statuses;
      hasSearched.value = true;
      if (norm.items.length > 0) {
        if (searchCache.size >= 32) searchCache.clear();
        searchCache.set(cacheKey, {
          items: norm.items,
          statuses: norm.statuses,
          expiresAt: Date.now() + CATALOG_CACHE_TTL_MS,
        });
      }
    } catch (err) {
      if (err instanceof Error && err.name === 'AbortError') return;
      if (token === searchSeq) {
        toastStore.error('Не удалось выполнить поиск по каталогу');
      }
    } finally {
      if (token === searchSeq) {
        searching.value = false;
        if (searchAbort === ctrl) {
          searchAbort = null;
        }
      }
    }
  }

  async function loadRecommendations(force = false): Promise<void> {
    if (!force && recommendationsLoaded.value && recommendationsExpiresAt > Date.now()) {
      return;
    }
    if (!force && recommendationsInFlight) {
      return recommendationsInFlight;
    }
    let promise: Promise<void> | null = null;
    promise = (async (): Promise<void> => {
      recommendationsLoading.value = true;
      recommendationsError.value = '';
      try {
        const { data, error } = await apiClient.GET('/api/catalog/recommendations', {
          params: {
            query: {
              seasons: 3,
              limit: 24,
            },
          },
        });
        if (error || !data) {
          recommendationsError.value = 'Не удалось загрузить рекомендации сезонов';
          return;
        }
        const norm = normalizeRecommendationsResponse(data);
        recommendationSeasons.value = norm.seasons;
        recommendations.value = norm.items;
        recommendationsLoaded.value = true;
        if (!norm.status.ok && norm.items.length === 0) {
          recommendationsError.value = 'Сервисы рекомендаций временно недоступны';
          return;
        }
        recommendationsExpiresAt = Date.now() + 10 * 60_000;
      } catch {
        recommendationsError.value = 'Не удалось загрузить рекомендации сезонов';
      } finally {
        recommendationsLoading.value = false;
        if (promise && recommendationsInFlight === promise) {
          recommendationsInFlight = null;
        }
      }
    })();
    recommendationsInFlight = promise;
    return promise;
  }

  async function inspectItem(item: CatalogItem): Promise<void> {
    const token = ++inspectSeq;
    const isNewTitle = selectedId.value !== item.id;
    selectedId.value = item.id;
    catalogPane.value = 'details';
    if (isNewTitle) {
      selectedSeason.value = 1;
      selectedEpisode.value = 1;
    }
    detailsLoading.value = true;
    try {
      const det = await fetchDetailsFor(item);
      if (token !== inspectSeq) return;
      det.item.score_sources = mergeScoreSources(det.item.score_sources, item.score_sources);
      details.value = det;
    } finally {
      if (token === inspectSeq) {
        detailsLoading.value = false;
      }
    }
  }

  const matchingDetails = computed(() =>
    isDetailsMatchingSnapshot(details.value, projectStore.snapshot) ? details.value : null
  );

  async function ensureMatchingDetailsForSnapshot(): Promise<CatalogDetails | null> {
    if (matchingDetails.value) return matchingDetails.value;
    const snap = projectStore.snapshot;
    const item = buildCatalogItemFromSnapshot(snap);
    if (!item || !item.id) return null;
    matchingDetailsLoading.value = true;
    try {
      const det = await fetchDetailsFor(item);
      if (isDetailsMatchingSnapshot(det, projectStore.snapshot)) {
        details.value = det;
        return det;
      }
      return det;
    } catch {
      return null;
    } finally {
      matchingDetailsLoading.value = false;
    }
  }

  const episodeList = computed(() => getSortedCatalogEpisodes(matchingDetails.value));

  function getAdjacentEpisode(delta: -1 | 1): SortedCatalogEpisode | null {
    return computeAdjacentEpisode(projectStore.snapshot, episodeList.value, delta);
  }

  const charEnrichment = useCharacterEnrichment({
    projectStore,
    toastStore,
    episodePrep,
  });

  const episodeOpen = useEpisodeOpen({
    projectStore,
    roomStore,
    toastStore,
    transport,
    selectedId,
    selectedSeason,
    selectedEpisode,
    details,
    matchingDetails,
    episodePrep,
    activeSubtitleUrl,
    getAdjacentEpisode,
    fetchDetailsFor,
    fetchEpisodeVideos,
    fetchEpisodeSubtitles,
    syncEpisodeCharacters: charEnrichment.syncEpisodeCharacters,
    enrichMissingCharacterAvatars: charEnrichment.enrichMissingCharacterAvatars,
  });

  const torrent = useTorrentCatalog({
    projectStore,
    toastStore,
    getDetailsItem: () => details.value?.item,
  });

  const kinopoiskMirrors = useKinopoiskMirrors({ projectStore, toastStore });

  return {
    query,
    mediaType,
    searching,
    hasSearched,
    items,
    statuses,
    recommendations,
    recommendationSeasons,
    recommendationsLoading,
    recommendationsError,
    recommendationsLoaded,
    selectedRecSeason,
    selectedId,
    catalogPane,
    selectedSeason,
    selectedEpisode,
    detailsLoading,
    matchingDetailsLoading,
    charactersLoading: charEnrichment.charactersLoading,
    characterSyncInfo: charEnrichment.characterSyncInfo,
    details,
    matchingDetails,
    episodeList,
    episodePrep,
    activeSubtitleUrl,
    ...torrent,
    ...kinopoiskMirrors,
    runSearch,
    loadRecommendations,
    inspectItem,
    ensureMatchingDetailsForSnapshot,
    getCachedVideos,
    setCachedVideos,
    fetchEpisodeVideos,
    getCachedSubtitles,
    fetchEpisodeSubtitles,
    ...episodeOpen,
    getAdjacentEpisode,
    pullCharactersForCurrentProject: charEnrichment.pullCharactersForCurrentProject,
    enrichMissingCharacterAvatars: charEnrichment.enrichMissingCharacterAvatars,
  };
});
