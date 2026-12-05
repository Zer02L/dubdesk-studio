import { defineStore } from 'pinia';
import { ref } from 'vue';
import {
  apiClient,
  normalizeCatalogDetails,
  normalizeCharacterSearchResponse,
  normalizeSearchResponse,
  normalizeVideosResponse,
  type CatalogDetails,
  type CatalogItem,
  type OnlineVideoSource,
  type ProviderStatus,
} from '../api/client';
import { formatVideoSourceSite, STUDIO_PALETTE } from '../utils/studioConstants';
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
  replaceCharacters?: boolean;
}

export interface EpisodePrepState {
  title: string;
  subtitle: string;
  mediaType: string;
  videoStatus: 'loading' | 'clean' | 'subbed' | 'dub' | 'none';
  videoLabel: string;
  videoSourceSite: string;
  subtitlesCount: number;
  charactersCount: number;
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
  const charactersLoading = ref(false);
  const details = ref<CatalogDetails | null>(null);
  const episodePrep = ref<EpisodePrepState | null>(null);

  let loadSeq = 0;
  let inspectSeq = 0;

  function isCleanOriginalVideo(src?: OnlineVideoSource | null): boolean {
    if (!src || !src.is_original_audio) return false;
    return !src.has_subtitles && (!src.subtitle_mode || src.subtitle_mode === 'none');
  }

  function classifyVideoStatus(src?: OnlineVideoSource | null): 'clean' | 'subbed' | 'dub' | 'none' {
    if (!src) return 'none';
    if (src.is_original_audio) {
      return isCleanOriginalVideo(src) ? 'clean' : 'subbed';
    }
    return 'dub';
  }

  function isDifferentProjectTitle(item: CatalogItem): boolean {
    const snap = projectStore.snapshot;
    if (!snap) return true;
    const ep = snap.episode;
    if (item.mal_id && ep?.mal_id) return item.mal_id !== ep.mal_id;
    if (item.imdb_id && ep?.imdb_id) return item.imdb_id !== ep.imdb_id;
    if (item.anilibria_id && ep?.anilibria_id) return item.anilibria_id !== ep.anilibria_id;
    const norm = (s?: string) => (s || '').trim().toLowerCase();
    const itemEn = norm(item.title_en);
    const itemRu = norm(item.title_ru);
    const curEn = norm(snap.project.title_en);
    const curRu = norm(snap.project.title_ru);
    if (itemEn && curEn && itemEn === curEn) return false;
    if (itemRu && curRu && itemRu === curRu) return false;
    return true;
  }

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
      source_site: 'anilibria.top',
      source_label: 'anilibria.top (AniLibria RU)',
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
    const site = formatVideoSourceSite(src.provider, src.source_site, src.stream_url) || src.source_label;
    return `${site} · ${epTag} (${src.quality || src.stream_type.toUpperCase()})`;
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

    const isMovie = item.type === 'movie';
    const season = isMovie ? 0 : (opts?.season ?? 1);
    const requestedEp = isMovie ? 0 : opts?.episodeNum;
    const epNum = isMovie ? 0 : (requestedEp ?? 1);
    const originalOnly = opts?.originalOnly ?? true;
    const epTag = isMovie ? 'Фильм' : `E${String(epNum).padStart(2, '0')}`;
    const displayTitle = item.title_ru || item.title_en;
    const shouldReplaceChars = opts?.replaceCharacters ?? isDifferentProjectTitle(item);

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
      const activeIdx = list.findIndex((s) => s.stream_url === v.stream_url);
      const site = formatVideoSourceSite(v.provider, v.source_site, v.stream_url);
      projectStore.setCatalogVideoSources(list, Math.max(0, activeIdx));
      void projectStore.persistOnlineVideoSource(
        v.stream_url,
        v.stream_type === 'hls' ? 'hls' : 'mp4',
        buildVideoLabel(v, epTag),
        v.proxy_required,
        v.duration_sec ? v.duration_sec * 1000 : undefined,
        site
      );
      videoAttached = true;
      activeSrc = v;
      projectStore.catalogLoading = false;
      projectStore.catalogLoadingStatus = '';
      if (opts.skipContentSync) {
        toastStore.success(`Видео загружено в плеер (${site || v.source_label})`);
        return;
      }
    } else if (opts?.directHlsUrl) {
      const fb = makeAniLibriaFallbackSource(item, opts.directHlsUrl, epNum || 1);
      projectStore.setCatalogVideoSources([fb], 0);
      void projectStore.persistOnlineVideoSource(
        opts.directHlsUrl,
        'hls',
        `anilibria.top · ${epTag}`,
        false,
        undefined,
        'anilibria.top'
      );
      videoAttached = true;
      activeSrc = fb;
      projectStore.catalogLoading = false;
      projectStore.catalogLoadingStatus = '';
    } else {
      projectStore.setOnlineVideoSource('', '', '', false, '');
      projectStore.setCatalogVideoSources([]);
      projectStore.catalogLoading = true;
      projectStore.catalogLoadingStatus = isMovie
        ? `Подключение «${displayTitle}»: поиск чистого оригинала...`
        : `Подключение «${displayTitle}» (S${String(season).padStart(2, '0')}${epTag}): поиск видеопотока...`;
    }

    episodePrep.value = {
      title: displayTitle,
      subtitle: isMovie ? 'Полнометражный фильм' : `S${String(season).padStart(2, '0')}${epTag}`,
      mediaType: item.type,
      videoStatus: videoAttached ? classifyVideoStatus(activeSrc) : 'loading',
      videoLabel: activeSrc ? buildVideoLabel(activeSrc, epTag) : 'Поиск чистого оригинала без вшитых сабов...',
      videoSourceSite: activeSrc
        ? formatVideoSourceSite(activeSrc.provider, activeSrc.source_site, activeSrc.stream_url)
        : '',
      subtitlesCount: 0,
      charactersCount: 0,
    };

    try {
      if (!projectStore.projectId) {
        await projectStore.ensureInitialProject();
        if (token !== loadSeq) return;
      }

      const canReuseDetails = Boolean(
        opts?.existingDetails &&
          opts.existingDetails.item.id === item.id &&
          opts.existingDetails.characters.length > 0
      );
      const detailsPromise = canReuseDetails
        ? Promise.resolve(opts!.existingDetails!)
        : fetchDetailsFor(item);

      const initialVideosPromise = videoAttached
        ? Promise.resolve<OnlineVideoSource[]>([])
        : fetchVideosFor(item, season, epNum, originalOnly).then((sources) => {
            if (token === loadSeq && !videoAttached && sources.length > 0) {
              const best = sources[0];
              const site = formatVideoSourceSite(best.provider, best.source_site, best.stream_url);
              projectStore.setCatalogVideoSources(sources, 0);
              void projectStore.persistOnlineVideoSource(
                best.stream_url,
                best.stream_type === 'hls' ? 'hls' : 'mp4',
                buildVideoLabel(best, epTag),
                best.proxy_required,
                best.duration_sec ? best.duration_sec * 1000 : undefined,
                site
              );
              videoAttached = true;
              activeSrc = best;
              projectStore.catalogLoading = false;
              projectStore.catalogLoadingStatus = '';
              if (episodePrep.value) {
                episodePrep.value.videoStatus = classifyVideoStatus(best);
                episodePrep.value.videoLabel = buildVideoLabel(best, epTag);
                episodePrep.value.videoSourceSite = site;
              }
            }
            return sources;
          });

      const resolvedDetails = await detailsPromise;
      if (token !== loadSeq) return;
      details.value = resolvedDetails;

      const resolvedItem = resolvedDetails.item;
      const resolvedIsMovie = resolvedItem.type === 'movie';
      const resolvedSeason = resolvedIsMovie ? 0 : Math.max(1, season);
      const resolvedEpNum = resolvedIsMovie
        ? 0
        : (requestedEp && requestedEp > 0 ? requestedEp : resolvedDetails.episodes[0]?.number ?? 1);
      const resolvedEpTag = resolvedIsMovie ? 'Фильм' : `E${String(resolvedEpNum).padStart(2, '0')}`;
      const epObj = resolvedIsMovie
        ? undefined
        : resolvedDetails.episodes.find(
            (e) => e.number === resolvedEpNum && (!e.season || e.season === resolvedSeason)
          ) || resolvedDetails.episodes.find((e) => e.number === resolvedEpNum);
      const resolvedTitle = resolvedItem.title_ru || resolvedItem.title_en;

      const aniLibriaFallback = epObj?.hls_url
        ? makeAniLibriaFallbackSource(resolvedItem, epObj.hls_url, resolvedEpNum || 1, epObj.duration_sec)
        : null;

      if (!opts?.preferredVideo && !opts?.directHlsUrl) {
        await initialVideosPromise;
        if (token !== loadSeq) return;

        const detailsEnriched =
          resolvedItem.title_en !== item.title_en ||
          resolvedItem.title_ru !== item.title_ru ||
          resolvedItem.title_romaji !== item.title_romaji ||
          resolvedItem.title_ja !== item.title_ja ||
          resolvedItem.mal_id !== item.mal_id ||
          resolvedItem.anilibria_id !== item.anilibria_id ||
          resolvedEpNum !== epNum;

        if (videoAttached) {
          if (!isCleanOriginalVideo(activeSrc) && detailsEnriched) {
            const upgraded = await fetchVideosFor(resolvedItem, resolvedSeason, resolvedEpNum, originalOnly);
            if (token !== loadSeq) return;
            if (upgraded.length > 0 && isCleanOriginalVideo(upgraded[0])) {
              const best = upgraded[0];
              const site = formatVideoSourceSite(best.provider, best.source_site, best.stream_url);
              const mergedList = aniLibriaFallback && !upgraded.some((s) => s.stream_url === aniLibriaFallback.stream_url)
                ? [...upgraded, aniLibriaFallback]
                : upgraded;
              projectStore.setCatalogVideoSources(mergedList, 0);
              void projectStore.persistOnlineVideoSource(
                best.stream_url,
                best.stream_type === 'hls' ? 'hls' : 'mp4',
                buildVideoLabel(best, resolvedEpTag),
                best.proxy_required,
                (best.duration_sec || epObj?.duration_sec || 0) * 1000 || undefined,
                site
              );
              activeSrc = best;
            }
          }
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

          if (detailsEnriched) {
            candidates = await fetchVideosFor(resolvedItem, resolvedSeason, resolvedEpNum, originalOnly);
            if (token !== loadSeq) return;
          }

          if (candidates.length === 0 && aniLibriaFallback) {
            candidates = [aniLibriaFallback];
          } else if (candidates.length === 0 && originalOnly) {
            candidates = await fetchVideosFor(resolvedItem, resolvedSeason, resolvedEpNum, false);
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
            const site = formatVideoSourceSite(best.provider, best.source_site, best.stream_url);
            void projectStore.persistOnlineVideoSource(
              best.stream_url,
              best.stream_type === 'hls' ? 'hls' : 'mp4',
              buildVideoLabel(best, resolvedEpTag),
              best.proxy_required,
              (best.duration_sec || epObj?.duration_sec || 0) * 1000 || undefined,
              site
            );
            videoAttached = true;
            activeSrc = best;
          }
          projectStore.catalogLoading = false;
          projectStore.catalogLoadingStatus = '';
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
        mal_id: resolvedItem.mal_id || undefined,
        imdb_id: resolvedItem.imdb_id || undefined,
        anilibria_id: resolvedItem.anilibria_id || undefined,
        anidb_id: resolvedItem.anidb_id || undefined,
        season: resolvedSeason,
        episode_num: resolvedEpNum,
        episode_title: resolvedIsMovie ? resolvedTitle : epObj?.title || `Серия ${resolvedEpNum}`,
        poster_url: resolvedItem.poster || undefined,
        media_type: normalizedMediaType,
      });
      if (token !== loadSeq) return;

      charactersLoading.value = true;
      try {
        let charsToImport = [...resolvedDetails.characters];
        const appendUniqueCast = (
          list: Array<{
            id: string;
            name: string;
            role?: string;
            gender?: string;
            aliases?: string[];
            avatar?: string;
          }>
        ) => {
          const seenNames = new Set(charsToImport.map((c) => c.name.trim().toLowerCase()));
          for (const g of list) {
            const key = g.name.trim().toLowerCase();
            if (!key || seenNames.has(key)) continue;
            seenNames.add(key);
            charsToImport.push({
              id: g.id,
              name: g.name,
              role: g.role || 'Supporting',
              gender: g.gender || '',
              aliases: g.aliases || [],
              avatar: g.avatar || '',
            });
          }
        };

        if (resolvedItem.type === 'series' && resolvedItem.imdb_id) {
          try {
            const { data: epCastData } = await apiClient.GET('/api/catalog/characters/search', {
              params: {
                query: {
                  imdb_id: resolvedItem.imdb_id,
                  season: resolvedSeason,
                  episode: resolvedEpNum,
                  type: 'series',
                  title: resolvedTitle,
                },
              },
            });
            if (token !== loadSeq) return;
            if (epCastData) {
              appendUniqueCast(normalizeCharacterSearchResponse(epCastData).characters);
            }
          } catch {
            // Non-fatal if per-episode guest cast lookup fails
          }
        }

        if (charsToImport.length === 0 || (normalizedMediaType === 'anime' && charsToImport.length < 3)) {
          try {
            const { data: fallbackCastData } = await apiClient.GET('/api/catalog/characters/search', {
              params: {
                query: {
                  mal_id: resolvedItem.mal_id || undefined,
                  anidb_id: resolvedItem.anidb_id || undefined,
                  imdb_id: resolvedItem.imdb_id || undefined,
                  season: resolvedSeason || undefined,
                  episode: resolvedEpNum || undefined,
                  type: normalizedMediaType,
                  title: resolvedItem.title_en || resolvedItem.title_ru,
                },
              },
            });
            if (token !== loadSeq) return;
            if (fallbackCastData) {
              appendUniqueCast(normalizeCharacterSearchResponse(fallbackCastData).characters);
            }
          } catch {
            // Non-fatal if fallback character lookup fails
          }
        }

        if (charsToImport.length > 0) {
          const baseLen = shouldReplaceChars ? 0 : (projectStore.snapshot?.characters.length || 0);
          try {
            await projectStore.batchCreateCharacters(
              charsToImport.map((ch, idx) => ({
                name: ch.name,
                role: ch.role || 'Supporting',
                gender: ch.gender || '',
                color_hex: STUDIO_PALETTE[(baseLen + idx) % STUDIO_PALETTE.length],
                avatar_url: ch.avatar || '',
                aliases: ch.aliases || [],
              })),
              shouldReplaceChars
            );
            if (episodePrep.value) {
              episodePrep.value.charactersCount = projectStore.snapshot?.characters.length || charsToImport.length;
            }
          } catch {
            // Non-fatal if character import fails
          }
          if (token !== loadSeq) return;
        }
      } finally {
        if (token === loadSeq) {
          charactersLoading.value = false;
        }
      }

      try {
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
        });
        if (token !== loadSeq) return;
        if (episodePrep.value) {
          episodePrep.value.subtitlesCount = subRes.count;
          episodePrep.value.charactersCount = projectStore.snapshot?.characters.length || episodePrep.value.charactersCount;
        }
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

  async function pullCharactersForCurrentProject(): Promise<number> {
    const snap = projectStore.snapshot;
    if (!snap) return 0;
    const ep = snap.episode;
    const title = snap.project.title_en || snap.project.title_ru || '';
    if (!ep?.mal_id && !ep?.anidb_id && !ep?.imdb_id && !title) {
      return 0;
    }
    charactersLoading.value = true;
    try {
      const { data, error } = await apiClient.GET('/api/catalog/characters/search', {
        params: {
          query: {
            mal_id: ep?.mal_id || undefined,
            anidb_id: ep?.anidb_id || undefined,
            imdb_id: ep?.imdb_id || undefined,
            season: ep?.season || undefined,
            episode: ep?.episode_num || undefined,
            type: ep?.media_type || undefined,
            title,
          },
        },
      });
      if (error || !data) {
        throw new Error('Не удалось загрузить персонажей из каталога');
      }
      const norm = normalizeCharacterSearchResponse(data);
      if (norm.characters.length === 0) {
        return 0;
      }
      const beforeCount = projectStore.snapshot?.characters.length || 0;
      const updated = await projectStore.batchCreateCharacters(
        norm.characters.map((ch, idx) => ({
          name: ch.name,
          role: ch.role || 'Supporting',
          gender: ch.gender || '',
          color_hex: STUDIO_PALETTE[(beforeCount + idx) % STUDIO_PALETTE.length],
          note: ch.note || ch.anime_title || '',
          avatar_url: ch.avatar || '',
          aliases: ch.aliases || [],
        })),
        false
      );
      if (episodePrep.value) {
        episodePrep.value.charactersCount = updated.length;
      }
      return Math.max(0, updated.length - beforeCount);
    } finally {
      charactersLoading.value = false;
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
    charactersLoading,
    details,
    episodePrep,
    runSearch,
    inspectItem,
    openItemInStudio,
    pullCharactersForCurrentProject,
  };
});
