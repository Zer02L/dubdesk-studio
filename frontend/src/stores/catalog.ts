import { defineStore } from 'pinia';
import { computed, ref } from 'vue';
import {
  apiClient,
  normalizeCatalogDetails,
  normalizeCharacterSearchResponse,
  type CharacterSearchResult,
  normalizeSearchResponse,
  normalizeVideosResponse,
  type CatalogDetails,
  type CatalogItem,
  type OnlineVideoSource,
  type ProjectSnapshotDTO,
  type ProviderStatus,
} from '../api/client';
import { formatVideoSourceSite, resolveStreamKind, STUDIO_PALETTE } from '../utils/studioConstants';
import {
  dedupeAndRankCharacters,
  EPISODE_CAST_SOURCES,
  filterCharactersByEpisodeCues,
  findIllustratedAvatarMatch,
  hasCyrillic,
  normalizeCharacterKey,
  transliterateRuToLat,
} from './catalog/characterMatching';
import {
  buildVideoLabel,
  classifyVideoStatus,
  isCleanOriginalVideo,
  isDifferentProjectTitle,
} from './catalog/mediaHelpers';
import {
  useTorrentCatalog,
  type TorrentSearchItem,
  type TorrentVideoFile,
} from './catalog/useTorrentCatalog';
import { useProjectStore } from './project';
import { useRoomStore } from './room';
import { useToastStore } from './toast';
import { useTransportStore } from './transport';

export {
  dedupeAndRankCharacters,
  EPISODE_CAST_SOURCES,
  filterCharactersByEpisodeCues,
  normalizeCharacterKey,
  type TorrentSearchItem,
  type TorrentVideoFile,
};

export interface OpenInStudioOptions {
  season?: number;
  episodeNum?: number;
  existingDetails?: CatalogDetails | null;
  preferredVideo?: OnlineVideoSource | null;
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

export interface SortedCatalogEpisode {
  season: number;
  number: number;
  title: string;
}

export function isDetailsMatchingSnapshot(
  det: CatalogDetails | null,
  snap: ProjectSnapshotDTO | null
): boolean {
  if (!det || !snap) return false;
  const ep = snap.episode;
  const item = det.item;
  if (ep?.mal_id && item.mal_id) return ep.mal_id === item.mal_id;
  if (ep?.anilibria_id && item.anilibria_id) return ep.anilibria_id === item.anilibria_id;
  if (ep?.anidb_id && item.anidb_id) return ep.anidb_id === item.anidb_id;
  if (ep?.imdb_id && item.imdb_id) return ep.imdb_id === item.imdb_id;

  const snapEn = (snap.project.title_en || '').trim().toLowerCase();
  const snapRu = (snap.project.title_ru || '').trim().toLowerCase();
  const itemEn = (item.title_en || '').trim().toLowerCase();
  const itemRu = (item.title_ru || '').trim().toLowerCase();
  if (snapEn && itemEn && snapEn === itemEn) return true;
  if (snapRu && itemRu && snapRu === itemRu) return true;
  return false;
}

export function buildCatalogItemFromSnapshot(snap: ProjectSnapshotDTO | null): CatalogItem | null {
  if (!snap || snap.episode?.media_type === 'movie') return null;
  const ep = snap.episode;
  const proj = snap.project;
  if (!ep && !proj.title_en && !proj.title_ru) return null;

  const mediaType =
    ep?.media_type || (ep?.mal_id || ep?.anilibria_id || ep?.anidb_id ? 'anime' : ep?.imdb_id ? 'series' : 'anime');
  const provider = ep?.anilibria_id
    ? 'anilibria'
    : ep?.mal_id
      ? 'shikimori'
      : ep?.imdb_id
        ? 'cinemeta'
        : ep?.anidb_id
          ? 'anidb'
          : mediaType === 'series'
            ? 'cinemeta'
            : 'shikimori';
  const id = ep?.anilibria_id
    ? String(ep.anilibria_id)
    : ep?.mal_id
      ? String(ep.mal_id)
      : ep?.imdb_id
        ? ep.imdb_id
        : ep?.anidb_id
          ? String(ep.anidb_id)
          : '';

  return {
    id,
    provider,
    type: mediaType,
    title_en: proj.title_en || proj.title_ru || '',
    title_ru: proj.title_ru || proj.title_en || '',
    mal_id: ep?.mal_id || undefined,
    imdb_id: ep?.imdb_id || undefined,
    anilibria_id: ep?.anilibria_id || undefined,
    anidb_id: ep?.anidb_id || undefined,
    poster: ep?.poster_url || undefined,
    score_sources: [],
  };
}

export function getSortedCatalogEpisodes(det: CatalogDetails | null): SortedCatalogEpisode[] {
  if (!det || det.item.type === 'movie') return [];
  if (det.episodes.length > 0) {
    const seen = new Set<string>();
    const list: SortedCatalogEpisode[] = [];
    for (const ep of det.episodes) {
      if (!ep.number || ep.number < 1) continue;
      const season = ep.season && ep.season > 0 ? ep.season : 1;
      const key = `${season}:${ep.number}`;
      if (seen.has(key)) continue;
      seen.add(key);
      list.push({
        season,
        number: ep.number,
        title: ep.title || `Серия ${ep.number}`,
      });
    }
    return list.sort((a, b) => (a.season !== b.season ? a.season - b.season : a.number - b.number));
  }
  const total = det.item.episodes_count ?? 0;
  if (total > 0) {
    return Array.from({ length: total }, (_, idx) => ({
      season: 1,
      number: idx + 1,
      title: `Серия ${idx + 1}`,
    }));
  }
  return [];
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

  const selectedId = ref<string | null>(null);
  const catalogPane = ref<'list' | 'details'>('list');
  const selectedSeason = ref(1);
  const selectedEpisode = ref(1);
  const detailsLoading = ref(false);
  const charactersLoading = ref(false);
  const details = ref<CatalogDetails | null>(null);
  const episodePrep = ref<EpisodePrepState | null>(null);

  let loadSeq = 0;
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
    return normalizeVideosResponse(data).sources.filter((s) => !s.has_russian_dub);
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
      if (item.score_sources && item.score_sources.length > 0) {
        const merged = [...(det.item.score_sources || [])];
        const seen = new Set(merged.map((s) => s.source.toLowerCase()));
        for (const s of item.score_sources) {
          if (!seen.has(s.source.toLowerCase())) {
            seen.add(s.source.toLowerCase());
            merged.push(s);
          }
        }
        det.item.score_sources = merged;
      }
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
      const activeIdx = list.findIndex((s) => s.stream_url === v.stream_url);
      const site = formatVideoSourceSite(v.provider, v.source_site, v.stream_url);
      projectStore.setCatalogVideoSources(list, Math.max(0, activeIdx));
      void projectStore.persistOnlineVideoSource(
        v.stream_url,
        resolveStreamKind(v.stream_type),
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
                resolveStreamKind(best.stream_type),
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

      if (!opts?.preferredVideo) {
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
              projectStore.setCatalogVideoSources(upgraded, 0);
              void projectStore.persistOnlineVideoSource(
                best.stream_url,
                resolveStreamKind(best.stream_type),
                buildVideoLabel(best, resolvedEpTag),
                best.proxy_required,
                (best.duration_sec || epObj?.duration_sec || 0) * 1000 || undefined,
                site
              );
              activeSrc = best;
            }
          }
        } else {
          projectStore.catalogLoadingStatus = `Подбор потока для «${resolvedTitle}» (${resolvedEpTag})...`;
          let candidates: OnlineVideoSource[] = [];

          if (detailsEnriched) {
            candidates = await fetchVideosFor(resolvedItem, resolvedSeason, resolvedEpNum, originalOnly);
            if (token !== loadSeq) return;
          }

          projectStore.setCatalogVideoSources(candidates, 0);
          if (candidates.length > 0) {
            const best = candidates[0];
            const site = formatVideoSourceSite(best.provider, best.source_site, best.stream_url);
            void projectStore.persistOnlineVideoSource(
              best.stream_url,
              resolveStreamKind(best.stream_type),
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

        charsToImport = dedupeAndRankCharacters(charsToImport);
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

  const attemptedAvatarEnrich = new Set<string>();
  let avatarEnrichRunning = false;

  async function enrichMissingCharacterAvatars(): Promise<number> {
    if (avatarEnrichRunning) return 0;
    const snap = projectStore.snapshot;
    if (!snap) return 0;
    const ep = snap.episode;
    const title = snap.project.title_en || snap.project.title_ru || '';
    if (!ep?.mal_id && !ep?.anidb_id && !ep?.imdb_id && !title) {
      return 0;
    }

    const epCharIds = new Set(snap.cues.map((c) => c.character_id).filter(Boolean));
    const missing = snap.characters.filter(
      (ch) =>
        !ch.avatar_url &&
        (epCharIds.size === 0 || epCharIds.has(ch.id)) &&
        !attemptedAvatarEnrich.has(`${snap.project.id}:${ch.id}`)
    );
    if (missing.length === 0) return 0;

    avatarEnrichRunning = true;
    try {
      const updates: Array<{ id: string; avatar: string }> = [];
      let castPool: CharacterSearchResult[] = [];
      try {
        const { data } = await apiClient.GET('/api/catalog/characters/search', {
          params: {
            query: {
              mal_id: ep?.mal_id || undefined,
              anidb_id: ep?.anidb_id || undefined,
              imdb_id: ep?.imdb_id || undefined,
              season: ep?.season || undefined,
              episode: ep?.episode_num || undefined,
              type: ep?.media_type || undefined,
              title: title || undefined,
            },
          },
        });
        if (data) {
          castPool = normalizeCharacterSearchResponse(data).characters;
        }
      } catch {
        // Continue to per-character name lookup if cast fetch fails
      }

      const stillMissing: typeof missing = [];
      for (const ch of missing) {
        const match = findIllustratedAvatarMatch(ch, castPool);
        if (match?.avatar) {
          attemptedAvatarEnrich.add(`${snap.project.id}:${ch.id}`);
          updates.push({ id: ch.id, avatar: match.avatar });
        } else {
          stillMissing.push(ch);
        }
      }

      const toQuery = stillMissing.slice(0, 12);
      for (const ch of toQuery) {
        attemptedAvatarEnrich.add(`${snap.project.id}:${ch.id}`);
      }
      for (let i = 0; i < toQuery.length; i += 4) {
        const batch = toQuery.slice(i, i + 4);
        await Promise.all(
          batch.map(async (ch) => {
            const rawQ = ch.name.replace(/[()[\]]/g, ' ').replace(/\s+/g, ' ').trim();
            const latinAlias = (ch.aliases || []).find((a) => /^[a-z0-9 .,'’-]{2,}$/i.test(a.trim()));
            const q = latinAlias?.trim() || (hasCyrillic(rawQ) ? transliterateRuToLat(rawQ) : rawQ);
            if (q.length < 2) return;
            try {
              const { data } = await apiClient.GET('/api/catalog/characters/search', {
                params: {
                  query: {
                    q,
                    mal_id: ep?.mal_id || undefined,
                    anidb_id: ep?.anidb_id || undefined,
                    type: ep?.media_type || undefined,
                  },
                },
              });
              if (!data) return;
              const results = normalizeCharacterSearchResponse(data).characters;
              const match = findIllustratedAvatarMatch(ch, results);
              if (match?.avatar) {
                updates.push({ id: ch.id, avatar: match.avatar });
              }
            } catch {
              // Non-fatal
            }
          })
        );
      }

      if (updates.length === 0) return 0;
      await Promise.all(
        updates.map((u) =>
          apiClient.PATCH('/api/characters/{charId}', {
            params: { path: { charId: u.id } },
            body: { avatar_url: u.avatar },
          })
        )
      );
      await projectStore.refreshProjectSnapshot();
      return updates.length;
    } finally {
      avatarEnrichRunning = false;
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
      // AniDB appearance lists and TVmaze guest casts are authoritative for the
      // requested episode; other sources are whole-title casts and are narrowed
      // by matching character names against this episode's cues (with fallback to
      // the main title cast when cues do not mention character names).
      let rawCandidates = EPISODE_CAST_SOURCES.has(norm.source || '')
        ? norm.characters
        : filterCharactersByEpisodeCues(norm.characters, projectStore.snapshot?.cues || []);
      let usedWholeCastFallback = false;
      if (rawCandidates.length === 0 && norm.characters.length > 0) {
        rawCandidates = norm.characters;
        usedWholeCastFallback = true;
      }
      const candidates = dedupeAndRankCharacters(rawCandidates).slice(
        0,
        usedWholeCastFallback ? 24 : rawCandidates.length
      );
      if (candidates.length === 0) {
        toastStore.info('Персонажи для этого проекта не найдены в базах');
        return 0;
      }
      if (usedWholeCastFallback) {
        toastStore.info('По тексту реплик совпадений нет — загружен основной каст тайтла');
      }
      const beforeCount = projectStore.snapshot?.characters.length || 0;
      const updated = await projectStore.batchCreateCharacters(
        candidates.map((ch, idx) => ({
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
      await enrichMissingCharacterAvatars();
      return Math.max(0, updated.length - beforeCount);
    } finally {
      charactersLoading.value = false;
    }
  }

  const matchingDetails = computed(() =>
    isDetailsMatchingSnapshot(details.value, projectStore.snapshot) ? details.value : null
  );

  const episodeList = computed(() => getSortedCatalogEpisodes(matchingDetails.value));

  function getAdjacentEpisode(delta: -1 | 1): SortedCatalogEpisode | null {
    const snap = projectStore.snapshot;
    if (!snap || snap.episode?.media_type === 'movie') return null;

    const curSeason = snap.episode?.season || 1;
    const curEp = snap.episode?.episode_num || 1;
    const list = episodeList.value;

    if (list.length > 0) {
      let idx = list.findIndex((e) => e.season === curSeason && e.number === curEp);
      if (idx === -1) {
        idx = list.findIndex((e) => e.number === curEp);
      }
      if (idx !== -1) {
        return list[idx + delta] || null;
      }
      if (delta === 1) {
        const nextInList = list.find(
          (e) => e.season > curSeason || (e.season === curSeason && e.number > curEp)
        );
        return nextInList || { season: curSeason, number: curEp + 1, title: `Серия ${curEp + 1}` };
      }
      const prevCandidates = list.filter(
        (e) => e.season < curSeason || (e.season === curSeason && e.number < curEp)
      );
      if (prevCandidates.length > 0) {
        return prevCandidates[prevCandidates.length - 1];
      }
      return curEp > 1 ? { season: curSeason, number: curEp - 1, title: `Серия ${curEp - 1}` } : null;
    }

    if (delta === -1) {
      return curEp > 1 ? { season: curSeason, number: curEp - 1, title: `Серия ${curEp - 1}` } : null;
    }
    return { season: curSeason, number: curEp + 1, title: `Серия ${curEp + 1}` };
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

  const torrent = useTorrentCatalog({
    projectStore,
    toastStore,
    getDetailsItem: () => details.value?.item,
  });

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
    charactersLoading,
    details,
    matchingDetails,
    episodeList,
    episodePrep,
    ...torrent,
    runSearch,
    inspectItem,
    openItemInStudio,
    getAdjacentEpisode,
    switchToEpisode,
    stepEpisode,
    pullCharactersForCurrentProject,
    enrichMissingCharacterAvatars,
  };
});
