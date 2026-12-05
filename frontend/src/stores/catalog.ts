import { defineStore } from 'pinia';
import { ref } from 'vue';
import {
  apiClient,
  normalizeCatalogDetails,
  normalizeSearchResponse,
  normalizeVideosResponse,
  type CatalogDetails,
  type CatalogItem,
  type OnlineVideoSource,
  type ProviderStatus,
} from '../api/client';
import { STUDIO_PALETTE } from '../utils/studioConstants';
import { useProjectStore } from './project';
import { useRoomStore } from './room';
import { useToastStore } from './toast';
import { useTransportStore } from './transport';

export interface OpenInStudioOptions {
  season?: number;
  episodeNum?: number;
  existingDetails?: CatalogDetails | null;
  preferredVideo?: OnlineVideoSource | null;
  directHlsUrl?: string;
  knownSources?: OnlineVideoSource[];
  originalOnly?: boolean;
  skipContentSync?: boolean;
}

export const useCatalogStore = defineStore('catalog', () => {
  const projectStore = useProjectStore();
  const roomStore = useRoomStore();
  const toastStore = useToastStore();
  const transport = useTransportStore();

  const query = ref('Cowboy Bebop');
  const mediaType = ref<'all' | 'anime' | 'series' | 'movie'>('all');
  const searching = ref(false);
  const hasSearched = ref(false);
  const items = ref<CatalogItem[]>([]);
  const statuses = ref<ProviderStatus[]>([]);

  const selectedId = ref<string | null>(null);
  const detailsLoading = ref(false);
  const details = ref<CatalogDetails | null>(null);

  let loadSeq = 0;
  let inspectSeq = 0;

  async function fetchDetailsFor(item: CatalogItem): Promise<CatalogDetails> {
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

  async function fetchVideosFor(
    target: CatalogItem,
    season: number,
    episode: number,
    originalOnly: boolean
  ): Promise<OnlineVideoSource[]> {
    const { data, error } = await apiClient.GET('/api/catalog/videos', {
      params: {
        query: {
          title: target.title_en || target.title_ru,
          title_en: target.title_en,
          title_ru: target.title_ru,
          imdb_id: target.imdb_id,
          mal_id: target.mal_id,
          anilibria_id: target.anilibria_id,
          season,
          episode,
          type: target.type,
          original_only: originalOnly,
        },
      },
    });
    if (error || !data) {
      return [];
    }
    return normalizeVideosResponse(data).sources;
  }

  function makeAniLibriaFallbackSource(
    target: CatalogItem,
    hlsUrl: string,
    epNum: number,
    durationSec?: number
  ): OnlineVideoSource {
    return {
      id: `anilibria-direct-${target.anilibria_id || target.id}-e${epNum}`,
      provider: 'anilibria',
      source_label: 'AniLibria HLS',
      title: `${target.title_ru || target.title_en} · E${String(epNum).padStart(2, '0')}`,
      stream_url: hlsUrl,
      stream_type: 'hls',
      quality: 'HLS',
      proxy_required: false,
      has_russian_dub: true,
      has_subtitles: false,
      is_original_audio: false,
      score: 120,
      duration_sec: durationSec || 0,
      tracks: [],
    };
  }

  function buildVideoLabel(src: OnlineVideoSource, epTag: string): string {
    return `${src.source_label} · ${epTag} (${src.quality || src.stream_type.toUpperCase()})`;
  }

  async function runSearch(): Promise<void> {
    searching.value = true;
    try {
      const { data, error } = await apiClient.GET('/api/catalog/search', {
        params: {
          query: {
            q: query.value.trim(),
            type: mediaType.value,
            limit: 16,
          },
        },
      });
      if (error || !data) {
        toastStore.error('Не удалось выполнить поиск по каталогу');
        return;
      }
      const norm = normalizeSearchResponse(data);
      items.value = norm.items;
      statuses.value = norm.statuses;
      hasSearched.value = true;
    } finally {
      searching.value = false;
    }
  }

  async function inspectItem(item: CatalogItem): Promise<void> {
    const token = ++inspectSeq;
    selectedId.value = item.id;
    detailsLoading.value = true;
    try {
      const det = await fetchDetailsFor(item);
      if (token !== inspectSeq) return;
      details.value = det;
    } finally {
      if (token === inspectSeq) {
        detailsLoading.value = false;
      }
    }
  }

  async function openItemInStudio(item: CatalogItem, opts?: OpenInStudioOptions): Promise<void> {
    const token = ++loadSeq;
    selectedId.value = item.id;

    const season = opts?.season ?? 1;
    const requestedEp = opts?.episodeNum;
    const epNum = requestedEp ?? 1;
    const originalOnly = opts?.originalOnly ?? true;
    const epTag = `E${String(epNum).padStart(2, '0')}`;
    const displayTitle = item.title_ru || item.title_en;

    transport.setPlaying(false);
    transport.setTime(0);
    transport.toggleLoopCue(null);
    if (roomStore.connected) {
      roomStore.client.sendTransport({ action: 'pause', mediaSec: 0 });
    }
    projectStore.selectedCueId = null;

    let videoAttached = false;

    if (opts?.preferredVideo) {
      const v = opts.preferredVideo;
      const list = opts.knownSources?.length ? opts.knownSources : [v];
      const activeIdx = list.findIndex((s) => s.stream_url === v.stream_url);
      projectStore.setCatalogVideoSources(list, Math.max(0, activeIdx));
      void projectStore.persistOnlineVideoSource(
        v.stream_url,
        v.stream_type === 'hls' ? 'hls' : 'mp4',
        buildVideoLabel(v, epTag),
        v.proxy_required,
        v.duration_sec ? v.duration_sec * 1000 : undefined
      );
      videoAttached = true;
      projectStore.catalogLoading = false;
      projectStore.catalogLoadingStatus = '';
      if (opts.skipContentSync) {
        toastStore.success(`Видео загружено в плеер (${v.source_label})`);
        return;
      }
    } else if (opts?.directHlsUrl) {
      const fb = makeAniLibriaFallbackSource(item, opts.directHlsUrl, epNum);
      projectStore.setCatalogVideoSources([fb], 0);
      void projectStore.persistOnlineVideoSource(
        opts.directHlsUrl,
        'hls',
        `AniLibria HLS · ${epTag}`,
        false
      );
      videoAttached = true;
      projectStore.catalogLoading = false;
      projectStore.catalogLoadingStatus = '';
    } else {
      projectStore.setOnlineVideoSource('', '', '', false);
      projectStore.setCatalogVideoSources([]);
      projectStore.catalogLoading = true;
      projectStore.catalogLoadingStatus = `Подключение «${displayTitle}» (S${String(season).padStart(2, '0')}${epTag}): поиск видеопотока...`;
    }

    try {
      if (!projectStore.projectId) {
        await projectStore.ensureInitialProject();
        if (token !== loadSeq) return;
      }

      const detailsPromise =
        opts?.existingDetails && opts.existingDetails.item.id === item.id
          ? Promise.resolve(opts.existingDetails)
          : fetchDetailsFor(item);

      const initialVideosPromise = videoAttached
        ? Promise.resolve<OnlineVideoSource[]>([])
        : fetchVideosFor(item, season, epNum, originalOnly).then((sources) => {
            if (token === loadSeq && !videoAttached && sources.length > 0) {
              const best = sources[0];
              projectStore.setCatalogVideoSources(sources, 0);
              void projectStore.persistOnlineVideoSource(
                best.stream_url,
                best.stream_type === 'hls' ? 'hls' : 'mp4',
                buildVideoLabel(best, epTag),
                best.proxy_required,
                best.duration_sec ? best.duration_sec * 1000 : undefined
              );
              videoAttached = true;
              projectStore.catalogLoading = false;
              projectStore.catalogLoadingStatus = '';
            }
            return sources;
          });

      const resolvedDetails = await detailsPromise;
      if (token !== loadSeq) return;
      details.value = resolvedDetails;

      const resolvedItem = resolvedDetails.item;
      const resolvedEpNum = requestedEp ?? resolvedDetails.episodes[0]?.number ?? 1;
      const resolvedEpTag = `E${String(resolvedEpNum).padStart(2, '0')}`;
      const epObj = resolvedDetails.episodes.find((e) => e.number === resolvedEpNum);
      const resolvedTitle = resolvedItem.title_ru || resolvedItem.title_en;

      const aniLibriaFallback = epObj?.hls_url
        ? makeAniLibriaFallbackSource(resolvedItem, epObj.hls_url, resolvedEpNum, epObj.duration_sec)
        : null;

      if (!opts?.preferredVideo && !opts?.directHlsUrl) {
        await initialVideosPromise;
        if (token !== loadSeq) return;

        if (videoAttached) {
          if (
            aniLibriaFallback &&
            !projectStore.catalogVideoSources.some((s) => s.stream_url === aniLibriaFallback.stream_url)
          ) {
            projectStore.setCatalogVideoSources(
              [...projectStore.catalogVideoSources, aniLibriaFallback],
              projectStore.catalogVideoCursor
            );
          }
        } else {
          projectStore.catalogLoadingStatus = `Подбор потока для «${resolvedTitle}» (${resolvedEpTag})...`;
          let candidates: OnlineVideoSource[] = [];

          const detailsEnriched =
            resolvedItem.title_en !== item.title_en ||
            resolvedItem.title_ru !== item.title_ru ||
            resolvedItem.mal_id !== item.mal_id ||
            resolvedItem.anilibria_id !== item.anilibria_id ||
            resolvedEpNum !== epNum;

          if (detailsEnriched) {
            candidates = await fetchVideosFor(resolvedItem, season, resolvedEpNum, originalOnly);
            if (token !== loadSeq) return;
          }

          if (candidates.length === 0 && aniLibriaFallback) {
            candidates = [aniLibriaFallback];
          } else if (candidates.length === 0 && originalOnly) {
            candidates = await fetchVideosFor(resolvedItem, season, resolvedEpNum, false);
            if (token !== loadSeq) return;
          }

          if (
            aniLibriaFallback &&
            !candidates.some((s) => s.stream_url === aniLibriaFallback.stream_url)
          ) {
            candidates = [...candidates, aniLibriaFallback];
          }

          projectStore.setCatalogVideoSources(candidates, 0);
          if (candidates.length > 0) {
            const best = candidates[0];
            void projectStore.persistOnlineVideoSource(
              best.stream_url,
              best.stream_type === 'hls' ? 'hls' : 'mp4',
              buildVideoLabel(best, resolvedEpTag),
              best.proxy_required,
              (best.duration_sec || epObj?.duration_sec || 0) * 1000 || undefined
            );
            videoAttached = true;
          }
          projectStore.catalogLoading = false;
          projectStore.catalogLoadingStatus = '';
        }
      }

      if (videoAttached) {
        toastStore.success(`«${resolvedTitle}» · ${resolvedEpTag} загружено в плеер студии`);
      } else {
        toastStore.info(
          `«${resolvedTitle}» · ${resolvedEpTag} открыто в студии, но поток не найден — выберите в «Онлайн-потоки» или URL`
        );
      }

      await projectStore.updateProjectMeta({
        title_ru: resolvedTitle,
        title_en: resolvedItem.title_en,
        duration_ms: epObj?.duration_sec ? epObj.duration_sec * 1000 : undefined,
        mal_id: resolvedItem.mal_id || undefined,
        imdb_id: resolvedItem.imdb_id || undefined,
        anilibria_id: resolvedItem.anilibria_id || undefined,
        anidb_id: resolvedItem.anidb_id || undefined,
        season,
        episode_num: resolvedEpNum,
        episode_title: epObj?.title || `Серия ${resolvedEpNum}`,
        poster_url: resolvedItem.poster || undefined,
      });
      if (token !== loadSeq) return;

      if (resolvedDetails.characters.length > 0) {
        const baseLen = projectStore.snapshot?.characters.length || 0;
        try {
          await projectStore.batchCreateCharacters(
            resolvedDetails.characters.map((ch, idx) => ({
              name: ch.name,
              role: ch.role || 'Supporting',
              gender: ch.gender || '',
              color_hex: STUDIO_PALETTE[(baseLen + idx) % STUDIO_PALETTE.length],
              avatar_url: ch.avatar || '',
              aliases: ch.aliases || [],
            }))
          );
        } catch {
          // Non-fatal if character import fails
        }
        if (token !== loadSeq) return;
      }

      try {
        await projectStore.importBestSubtitles({
          title: resolvedItem.title_en || resolvedItem.title_ru,
          title_en: resolvedItem.title_en,
          title_ru: resolvedItem.title_ru,
          imdb_id: resolvedItem.imdb_id,
          mal_id: resolvedItem.mal_id,
          anilibria_id: resolvedItem.anilibria_id,
          season,
          episode: resolvedEpNum,
        });
      } catch {
        // Optional if no external subs found for rare episodes
      }
    } finally {
      if (token === loadSeq) {
        projectStore.catalogLoading = false;
        projectStore.catalogLoadingStatus = '';
      }
    }
  }

  return {
    query,
    mediaType,
    searching,
    hasSearched,
    items,
    statuses,
    selectedId,
    detailsLoading,
    details,
    runSearch,
    inspectItem,
    openItemInStudio,
  };
});
