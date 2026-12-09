import { defineStore } from 'pinia';
import { computed, ref } from 'vue';
import {
  apiClient,
  normalizeCatalogDetails,
  normalizeSearchResponse,
  type CatalogDetails,
  type CatalogItem,
  type ProviderStatus,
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

  const selectedId = ref<string | null>(null);
  const catalogPane = ref<'list' | 'details'>('list');
  const selectedSeason = ref(1);
  const selectedEpisode = ref(1);
  const detailsLoading = ref(false);
  const details = ref<CatalogDetails | null>(null);
  const episodePrep = ref<EpisodePrepState | null>(null);

  let inspectSeq = 0;
  let searchSeq = 0;
  const searchCache = new Map<string, { items: CatalogItem[]; statuses: ProviderStatus[]; expiresAt: number }>();

  async function fetchDetailsFor(item: CatalogItem): Promise<CatalogDetails> {
    if (!item.id || !item.provider) {
      return { item, characters: [], episodes: [] };
    }
    const extId = item.id.includes(':') ? item.id.split(':').slice(1).join(':') : item.id;
    const { data, error } = await apiClient.GET('/api/catalog/details', {
      params: {
        query: {
          provider: item.provider,
          id: item.provider === 'cinemeta' ? item.id : extId,
        },
      },
    });
    if (error || !data) {
      return { item, characters: [], episodes: [] };
    }
    return normalizeCatalogDetails(data);
  }

  async function runSearch(): Promise<void> {
    const q = query.value.trim();
    const t = mediaType.value;
    const cacheKey = `${q.toLowerCase()}|${q === '' && t === 'all' ? 'anime' : t}`;
    const cached = searchCache.get(cacheKey);
    if (cached && cached.expiresAt > Date.now()) {
      items.value = cached.items;
      statuses.value = cached.statuses;
      hasSearched.value = true;
      return;
    }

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
          expiresAt: Date.now() + 5 * 60_000,
        });
      }
    } finally {
      if (token === searchSeq) {
        searching.value = false;
      }
    }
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
    getAdjacentEpisode,
    fetchDetailsFor,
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
    selectedId,
    catalogPane,
    selectedSeason,
    selectedEpisode,
    detailsLoading,
    charactersLoading: charEnrichment.charactersLoading,
    characterSyncInfo: charEnrichment.characterSyncInfo,
    details,
    matchingDetails,
    episodeList,
    episodePrep,
    ...torrent,
    ...kinopoiskMirrors,
    runSearch,
    inspectItem,
    ...episodeOpen,
    getAdjacentEpisode,
    pullCharactersForCurrentProject: charEnrichment.pullCharactersForCurrentProject,
    enrichMissingCharacterAvatars: charEnrichment.enrichMissingCharacterAvatars,
  };
});
