import type { ComputedRef, Ref } from 'vue';
import type { CatalogDetails, CatalogItem, OnlineVideoSource, ProviderStatus, SubtitleTrack } from '../../api/client';
import { formatVideoSourceSite, resolveStreamKind } from '../../utils/studioConstants';
import type { EpisodeSubtitlesParams, EpisodeVideosParams } from '../catalog';
import { charactersInCurrentEpisode, type useProjectStore } from '../project';
import type { useRoomStore } from '../room';
import type { useToastStore } from '../toast';
import type { useTransportStore } from '../transport';
import {
  buildCatalogItemFromSnapshot,
  type EpisodePrepState,
  type OpenInStudioOptions,
  type SortedCatalogEpisode,
} from './catalogHelpers';
import {
  buildVideoLabel,
  classifyVideoStatus,
  defaultVideoPriority,
  isDifferentProjectTitle,
  pickDefaultVideoIndex,
} from './mediaHelpers';
import type { SyncCharacterInput } from './useCharacterEnrichment';

type ProjectStore = ReturnType<typeof useProjectStore>;
type RoomStore = ReturnType<typeof useRoomStore>;
type ToastStore = ReturnType<typeof useToastStore>;
type TransportStore = ReturnType<typeof useTransportStore>;

export function useEpisodeOpen(deps: {
  projectStore: ProjectStore;
  roomStore: RoomStore;
  toastStore: ToastStore;
  transport: TransportStore;
  selectedId: Ref<string | null>;
  selectedSeason: Ref<number>;
  selectedEpisode: Ref<number>;
  details: Ref<CatalogDetails | null>;
  matchingDetails: ComputedRef<CatalogDetails | null>;
  episodePrep: Ref<EpisodePrepState | null>;
  activeSubtitleUrl?: Ref<string>;
  getAdjacentEpisode: (delta: -1 | 1) => SortedCatalogEpisode | null;
  fetchDetailsFor: (item: CatalogItem) => Promise<CatalogDetails>;
  fetchEpisodeVideos: (
    params: EpisodeVideosParams,
    opts?: { force?: boolean; skipCheck?: boolean }
  ) => Promise<{ sources: OnlineVideoSource[]; statuses: ProviderStatus[] }>;
  fetchEpisodeSubtitles: (
    params: EpisodeSubtitlesParams,
    opts?: { force?: boolean }
  ) => Promise<{ tracks: SubtitleTrack[]; statuses: ProviderStatus[] }>;
  syncEpisodeCharacters: (opts: {
    item: CatalogItem;
    season: number;
    epNum: number;
    resolvedTitle: string;
    normalizedMediaType: 'anime' | 'series' | 'movie';
    shouldReplaceChars: boolean;
    initialCharacters: SyncCharacterInput[];
    isStale: () => boolean;
  }) => Promise<void>;
  enrichMissingCharacterAvatars?: () => Promise<number>;
}) {
  const {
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
    syncEpisodeCharacters,
    enrichMissingCharacterAvatars,
  } = deps;

  let loadSeq = 0;
  let prefetchTimer: ReturnType<typeof setTimeout> | null = null;

  function clearPrefetchTimer(): void {
    if (prefetchTimer !== null) {
      clearTimeout(prefetchTimer);
      prefetchTimer = null;
    }
  }

  function scheduleNextEpisodePrefetch(item: CatalogItem, token: number): void {
    clearPrefetchTimer();
    if (item.type === 'movie') return;
    prefetchTimer = setTimeout(() => {
      prefetchTimer = null;
      if (token !== loadSeq) return;
      const next = getAdjacentEpisode(1);
      if (!next) return;
      void fetchEpisodeVideos(
        {
          title: item.title_en || item.title_ru,
          title_en: item.title_en,
          title_ru: item.title_ru,
          title_romaji: item.title_romaji,
          title_ja: item.title_ja,
          imdb_id: item.imdb_id,
          mal_id: item.mal_id,
          anilibria_id: item.anilibria_id,
          season: next.season,
          episode: next.number,
          type: item.type,
          original_only: true,
        },
        { skipCheck: true }
      ).catch(() => {});
      void fetchEpisodeSubtitles({
        title: item.title_en || item.title_ru,
        title_en: item.title_en,
        title_ru: item.title_ru,
        imdb_id: item.imdb_id,
        mal_id: item.mal_id,
        anilibria_id: item.anilibria_id,
        season: next.season,
        episode: next.number,
        type: item.type,
      }).catch(() => {});
    }, 3000);
  }

  async function fetchVideosFor(
    target: CatalogItem,
    season: number,
    episode: number,
    originalOnly: boolean,
    force = false
  ): Promise<OnlineVideoSource[]> {
    const res = await fetchEpisodeVideos(
      {
        title: target.title_en || target.title_ru,
        title_en: target.title_en,
        title_ru: target.title_ru,
        title_romaji: target.title_romaji,
        title_ja: target.title_ja,
        imdb_id: target.imdb_id,
        mal_id: target.mal_id,
        anilibria_id: target.anilibria_id,
        season,
        episode,
        type: target.type,
        original_only: originalOnly,
      },
      { force, skipCheck: true }
    );
    return res.sources;
  }

  function attachCatalogVideo(
    sources: OnlineVideoSource[],
    activeIdx: number,
    epTag: string,
    fallbackDurationSec = 0
  ): { src: OnlineVideoSource; site: string } {
    const src = sources[activeIdx];
    const site = formatVideoSourceSite(src.provider, src.source_site, src.stream_url);
    const durSec = src.duration_sec || fallbackDurationSec;
    projectStore.setCatalogVideoSources(sources, activeIdx);
    void projectStore.persistOnlineVideoSource(
      src.stream_url,
      resolveStreamKind(src.stream_type),
      buildVideoLabel(src, epTag),
      src.proxy_required,
      durSec > 0 ? durSec * 1000 : undefined,
      site,
      src.qualities
    );
    projectStore.catalogLoading = false;
    projectStore.catalogLoadingStatus = '';
    if (episodePrep.value) {
      episodePrep.value.videoStatus = classifyVideoStatus(src);
      episodePrep.value.videoLabel = buildVideoLabel(src, epTag);
      episodePrep.value.videoSourceSite = site;
    }
    return { src, site };
  }

  async function openItemInStudio(item: CatalogItem, opts?: OpenInStudioOptions): Promise<void> {
    clearPrefetchTimer();
    const token = ++loadSeq;
    const isStale = () => token !== loadSeq;
    selectedId.value = item.id;
    if (activeSubtitleUrl) {
      activeSubtitleUrl.value = '';
    }

    const isMovie = item.type === 'movie';
    const season = isMovie ? 0 : (opts?.season ?? 1);
    const requestedEp = isMovie ? 0 : opts?.episodeNum;
    const epNum = isMovie ? 0 : (requestedEp ?? 1);
    if (!isMovie) {
      selectedSeason.value = season;
      selectedEpisode.value = epNum;
    }
    const originalOnly = opts?.originalOnly ?? true;
    const epTag = isMovie ? 'Фильм' : `E${String(epNum).padStart(2, '0')}`;
    const displayTitle = item.title_ru || item.title_en;
    const shouldReplaceChars = opts?.replaceCharacters ?? isDifferentProjectTitle(item, projectStore.snapshot);

    transport.setPlaying(false);
    transport.setTime(0);
    transport.toggleLoopCue(null);
    if (roomStore.connected) {
      roomStore.client.sendTransport({ action: 'pause', mediaSec: 0 });
    }
    projectStore.selectedCueId = null;

    let videoAttached = false;
    let activeSrc: OnlineVideoSource | null = null;

    if (opts?.preferredVideo) {
      const v = opts.preferredVideo;
      const list = opts.knownSources?.length ? opts.knownSources : [v];
      const activeIdx = Math.max(
        0,
        list.findIndex((s) => s.stream_url === v.stream_url)
      );
      const attached = attachCatalogVideo(list, activeIdx, epTag);
      videoAttached = true;
      activeSrc = attached.src;
      if (opts.skipContentSync) {
        toastStore.success(`Видео загружено в плеер (${attached.site || v.source_label})`);
        return;
      }
    } else {
      projectStore.setOnlineVideoSource('', '', '', false, '');
      projectStore.setCatalogVideoSources([]);
      projectStore.catalogLoading = true;
      projectStore.catalogLoadingStatus = isMovie
        ? `Подключение «${displayTitle}»: поиск оригинального потока (YummyAnime)...`
        : `Подключение «${displayTitle}» (S${String(season).padStart(2, '0')}${epTag}): поиск оригинального потока (YummyAnime)...`;
    }

    episodePrep.value = {
      title: displayTitle,
      subtitle: isMovie ? 'Полнометражный фильм' : `S${String(season).padStart(2, '0')}${epTag}`,
      mediaType: item.type,
      videoStatus: videoAttached ? classifyVideoStatus(activeSrc) : 'loading',
      videoLabel: activeSrc ? buildVideoLabel(activeSrc, epTag) : 'Поиск оригинального потока (YummyAnime)...',
      videoSourceSite: activeSrc
        ? formatVideoSourceSite(activeSrc.provider, activeSrc.source_site, activeSrc.stream_url)
        : '',
      subtitleStatus: 'loading',
      subtitleLang: '',
      subtitlesCount: 0,
      charactersCount: 0,
    };

    try {
      if (!projectStore.projectId) {
        await projectStore.ensureInitialProject();
        if (isStale()) return;
      }

      const canReuseDetails = Boolean(
        opts?.existingDetails && opts.existingDetails.item.id === item.id && opts.existingDetails.characters.length > 0
      );
      const detailsPromise = canReuseDetails ? Promise.resolve(opts!.existingDetails!) : fetchDetailsFor(item);

      const initialVideosPromise = videoAttached
        ? Promise.resolve<OnlineVideoSource[]>([])
        : fetchVideosFor(item, season, epNum, originalOnly).then((sources) => {
            if (!isStale() && !videoAttached && sources.length > 0) {
              const bestIdx = pickDefaultVideoIndex(sources);
              if (bestIdx >= 0) {
                const attached = attachCatalogVideo(sources, bestIdx, epTag);
                videoAttached = true;
                activeSrc = attached.src;
              }
            }
            return sources;
          });

      const resolvedDetails = await detailsPromise;
      if (isStale()) return;
      details.value = resolvedDetails;

      const resolvedItem = resolvedDetails.item;
      const resolvedIsMovie = resolvedItem.type === 'movie';
      const resolvedSeason = resolvedIsMovie ? 0 : Math.max(1, season);
      const resolvedEpNum = resolvedIsMovie
        ? 0
        : requestedEp && requestedEp > 0
          ? requestedEp
          : (resolvedDetails.episodes[0]?.number ?? 1);
      const resolvedEpTag = resolvedIsMovie ? 'Фильм' : `E${String(resolvedEpNum).padStart(2, '0')}`;
      const epObj = resolvedIsMovie
        ? undefined
        : resolvedDetails.episodes.find(
            (e) => e.number === resolvedEpNum && (!e.season || e.season === resolvedSeason)
          ) || resolvedDetails.episodes.find((e) => e.number === resolvedEpNum);
      const resolvedTitle = resolvedItem.title_ru || resolvedItem.title_en;

      if (!opts?.preferredVideo) {
        await initialVideosPromise;
        if (isStale()) return;

        const detailsEnriched =
          resolvedItem.title_en !== item.title_en ||
          resolvedItem.title_ru !== item.title_ru ||
          resolvedItem.title_romaji !== item.title_romaji ||
          resolvedItem.title_ja !== item.title_ja ||
          resolvedItem.mal_id !== item.mal_id ||
          resolvedItem.anilibria_id !== item.anilibria_id ||
          resolvedEpNum !== epNum;

        if (videoAttached) {
          if (resolvedEpNum !== epNum) {
            const upgraded = await fetchVideosFor(resolvedItem, resolvedSeason, resolvedEpNum, originalOnly, true);
            if (isStale()) return;
            const bestIdx = pickDefaultVideoIndex(upgraded);
            if (bestIdx >= 0) {
              activeSrc = attachCatalogVideo(upgraded, bestIdx, resolvedEpTag, epObj?.duration_sec || 0).src;
            }
          } else if (detailsEnriched) {
            const currentPrio = defaultVideoPriority(activeSrc);
            const needsYummyUpgrade = currentPrio >= 2;
            const canUnlockCleanYummy =
              currentPrio === 1 &&
              ((!item.title_ru && Boolean(resolvedItem.title_ru)) || (!item.mal_id && Boolean(resolvedItem.mal_id)));
            if (needsYummyUpgrade || canUnlockCleanYummy) {
              const upgraded = await fetchVideosFor(resolvedItem, resolvedSeason, resolvedEpNum, originalOnly, true);
              if (isStale()) return;
              const bestIdx = pickDefaultVideoIndex(upgraded);
              if (bestIdx >= 0 && defaultVideoPriority(upgraded[bestIdx]) < currentPrio) {
                activeSrc = attachCatalogVideo(upgraded, bestIdx, resolvedEpTag, epObj?.duration_sec || 0).src;
              }
            }
          }
        } else {
          projectStore.catalogLoadingStatus = `Подбор потока для «${resolvedTitle}» (${resolvedEpTag})...`;
          let candidates: OnlineVideoSource[] = [];

          if (detailsEnriched) {
            candidates = await fetchVideosFor(resolvedItem, resolvedSeason, resolvedEpNum, originalOnly, true);
            if (isStale()) return;
          }

          const bestIdx = pickDefaultVideoIndex(candidates);
          if (bestIdx >= 0) {
            activeSrc = attachCatalogVideo(candidates, bestIdx, resolvedEpTag, epObj?.duration_sec || 0).src;
            videoAttached = true;
          } else {
            projectStore.setCatalogVideoSources([], 0);
            projectStore.catalogLoading = false;
            projectStore.catalogLoadingStatus = '';
          }
        }
      }

      if (episodePrep.value) {
        episodePrep.value.videoStatus = classifyVideoStatus(activeSrc);
        episodePrep.value.videoLabel = activeSrc
          ? buildVideoLabel(activeSrc, resolvedEpTag)
          : 'Поток не найден (выберите вручную)';
        episodePrep.value.videoSourceSite = activeSrc
          ? formatVideoSourceSite(activeSrc.provider, activeSrc.source_site, activeSrc.stream_url)
          : '';
      }

      if (videoAttached) {
        const siteNote = episodePrep.value?.videoSourceSite ? ` · ${episodePrep.value.videoSourceSite}` : '';
        toastStore.success(`«${resolvedTitle}» · ${resolvedEpTag} загружено${siteNote}`);
      } else {
        toastStore.info(
          `«${resolvedTitle}» · ${resolvedEpTag} открыто, но поток не найден — выберите в «Онлайн-потоки» или URL`
        );
      }

      const normalizedMediaType: 'anime' | 'series' | 'movie' =
        resolvedItem.type === 'series' || resolvedItem.type === 'movie' ? resolvedItem.type : 'anime';

      await projectStore.updateProjectMeta({
        title_ru: resolvedTitle,
        title_en: resolvedItem.title_en,
        duration_ms: epObj?.duration_sec ? epObj.duration_sec * 1000 : undefined,
        mal_id: resolvedItem.mal_id || 0,
        imdb_id: resolvedItem.imdb_id || '',
        anilibria_id: resolvedItem.anilibria_id || 0,
        anidb_id: resolvedItem.anidb_id || 0,
        season: resolvedSeason,
        episode_num: resolvedEpNum,
        episode_title: resolvedIsMovie ? resolvedTitle : epObj?.title || `Серия ${resolvedEpNum}`,
        poster_url: resolvedItem.poster || '',
        media_type: normalizedMediaType,
      });
      if (isStale()) return;

      await syncEpisodeCharacters({
        item: resolvedItem,
        season: resolvedSeason,
        epNum: resolvedEpNum,
        resolvedTitle,
        normalizedMediaType,
        shouldReplaceChars,
        initialCharacters: resolvedDetails.characters,
        isStale,
      });
      if (isStale()) return;

      try {
        const activeVideo = projectStore.catalogVideoSources[projectStore.catalogVideoCursor];
        const subRes = await projectStore.importBestSubtitles({
          title: resolvedItem.title_en || resolvedItem.title_ru,
          title_en: resolvedItem.title_en,
          title_ru: resolvedItem.title_ru,
          imdb_id: resolvedItem.imdb_id,
          type: resolvedItem.type,
          mal_id: resolvedItem.mal_id,
          anilibria_id: resolvedItem.anilibria_id,
          season: resolvedSeason,
          episode: resolvedEpNum,
          video_duration_ms: activeVideo?.duration_sec ? Math.round(activeVideo.duration_sec * 1000) : undefined,
          video_filename: activeVideo?.title || activeVideo?.stream_url || undefined,
        });
        if (isStale()) return;
        if (episodePrep.value) {
          episodePrep.value.subtitleStatus = subRes.count > 0 ? 'ready' : 'none';
          episodePrep.value.subtitleLang = subRes.primary_lang || '';
          episodePrep.value.subtitlesCount = subRes.count;
          const epChars = charactersInCurrentEpisode(projectStore.snapshot);
          episodePrep.value.charactersCount =
            epChars.length || projectStore.snapshot?.characters.length || episodePrep.value.charactersCount;
        }
        if (subRes.count > 0 && enrichMissingCharacterAvatars) {
          void enrichMissingCharacterAvatars();
        }
        if (!resolvedIsMovie && !isStale()) {
          scheduleNextEpisodePrefetch(resolvedItem, token);
        }
      } catch {
        if (episodePrep.value) {
          episodePrep.value.subtitleStatus = 'none';
          episodePrep.value.subtitleLang = '';
          episodePrep.value.subtitlesCount = 0;
        }
        toastStore.info('Субтитры с указанием персонажей (RU/EN) не найдены');
      }
    } finally {
      if (!isStale()) {
        projectStore.catalogLoading = false;
        projectStore.catalogLoadingStatus = '';
      }
    }
  }

  async function switchToEpisode(season: number, episodeNum: number): Promise<boolean> {
    const snap = projectStore.snapshot;
    if (!snap || snap.episode?.media_type === 'movie') return false;
    const targetItem = matchingDetails.value?.item || buildCatalogItemFromSnapshot(snap);
    if (!targetItem) return false;

    await openItemInStudio(targetItem, {
      season,
      episodeNum,
      existingDetails: matchingDetails.value,
      originalOnly: true,
    });
    return true;
  }

  async function stepEpisode(delta: -1 | 1): Promise<boolean> {
    const target = getAdjacentEpisode(delta);
    if (!target) return false;
    return switchToEpisode(target.season, target.number);
  }

  return {
    openItemInStudio,
    switchToEpisode,
    stepEpisode,
  };
}
