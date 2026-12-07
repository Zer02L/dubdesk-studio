import { defineStore } from 'pinia';
import { ref } from 'vue';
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
  knownSources?: OnlineVideoSource[];
  originalOnly?: boolean;
  skipContentSync?: boolean;
  replaceCharacters?: boolean;
}

/**
 * Backend sources that already resolved the requested S/E (AniDB appearance
 * list, TVmaze episode guest cast). Their casts must not be narrowed further by
 * cue text — guest characters may not have spoken lines yet.
 */
export const EPISODE_CAST_SOURCES = new Set(['anime-cast-episode', 'imdb-cast-episode']);

export function normalizeCharacterKey(value?: string | null): string {
  return (value || '')
    .toLocaleLowerCase('ru')
    .replace(/ё/g, 'е')
    .replace(/[^\p{L}\p{N}]+/gu, ' ')
    .trim();
}

function mergeCharacterAliases(a: string[] = [], b: string[] = []): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const alias of [...a, ...b]) {
    const key = normalizeCharacterKey(alias);
    if (!key || seen.has(key)) continue;
    seen.add(key);
    out.push(alias);
  }
  return out;
}

/**
 * Collapses name/alias duplicates across providers, keeps the illustrated
 * variant and its aliases, then puts characters with avatars first (Main roles
 * next). Provider relevance is preserved for candidates of equal quality.
 */
export function dedupeAndRankCharacters<
  T extends { name: string; native_name?: string; aliases?: string[]; avatar?: string; role?: string }
>(chars: T[]): T[] {
  const seen = new Map<string, number>();
  const out: T[] = [];
  for (const ch of chars) {
    const keys = [ch.name, ch.native_name, ...(ch.aliases || [])].map(normalizeCharacterKey).filter(Boolean);
    let target: number | undefined;
    for (const key of keys) {
      const idx = seen.get(key);
      if (idx !== undefined) {
        target = idx;
        break;
      }
    }
    if (target === undefined) {
      target = out.length;
      out.push({ ...ch, aliases: mergeCharacterAliases(ch.aliases) });
    } else {
      const prev = out[target];
      const aliases = mergeCharacterAliases(prev.aliases, ch.aliases);
      const illustrated = !prev.avatar && !!ch.avatar;
      const mainRole = prev.role !== 'Main' && ch.role === 'Main';
      out[target] = {
        ...(illustrated ? ch : prev),
        name: prev.name,
        role: mainRole ? 'Main' : prev.role || ch.role,
        avatar: prev.avatar || ch.avatar,
        aliases,
      };
    }
    const merged = out[target];
    for (const key of [merged.name, merged.native_name, ...(merged.aliases || [])].map(normalizeCharacterKey).filter(Boolean)) {
      seen.set(key, target);
    }
  }
  return out.sort((a, b) => {
    const byAvatar = Number(!!b.avatar) - Number(!!a.avatar);
    if (byAvatar) return byAvatar;
    return Number(b.role === 'Main') - Number(a.role === 'Main');
  });
}

/**
 * Fallback for whole-title casts: keep only characters whose name or alias is
 * mentioned in the current episode's cues.
 */
export function filterCharactersByEpisodeCues(
  chars: CharacterSearchResult[],
  cues: Array<{ text?: string; secondary_text?: string }>
): CharacterSearchResult[] {
  if (cues.length === 0) return chars;
  const haystack = cues
    .map((cue) => `${cue.text || ''} ${cue.secondary_text || ''}`)
    .join(' ')
    .toLocaleLowerCase('ru');
  if (!haystack.trim()) return chars;
  return chars.filter((ch) => {
    const names = [ch.name, ch.native_name, ...(ch.aliases || [])].filter(
      (name): name is string => Boolean(name && name.trim())
    );
    return names.some((name) => {
      const value = name.trim().toLocaleLowerCase('ru');
      if (value.length >= 3 && haystack.includes(value)) return true;
      return value
        .split(/[^\p{L}\p{N}]+/u)
        .filter((token) => token.length >= 5)
        .some((token) => haystack.includes(token));
    });
  });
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

  const query = ref('');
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
  let searchSeq = 0;
  const searchCache = new Map<string, { items: CatalogItem[]; statuses: ProviderStatus[]; expiresAt: number }>();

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
    return normalizeVideosResponse(data).sources.filter((s) => !s.has_russian_dub);
  }

  function buildVideoLabel(src: OnlineVideoSource, epTag: string): string {
    const site = formatVideoSourceSite(src.provider, src.source_site, src.stream_url) || src.source_label;
    return `${site} · ${epTag} (${src.quality || src.stream_type.toUpperCase()})`;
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
    selectedId.value = item.id;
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
                best.stream_type === 'hls' ? 'hls' : 'mp4',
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

  const attemptedAvatarEnrich = new Set<string>();
  let avatarEnrichRunning = false;

  function charTokens(raw: string): string[] {
    return raw
      .toLocaleLowerCase('ru')
      .replace(/ё/g, 'е')
      .replace(/[^\p{L}\p{N}]+/gu, ' ')
      .trim()
      .split(/\s+/)
      .filter((t) => t.length >= 3);
  }

  function findIllustratedAvatarMatch(
    target: { name: string; aliases?: string[] },
    pool: CharacterSearchResult[]
  ): CharacterSearchResult | null {
    const targetNames = [target.name, ...(target.aliases || [])].filter((s) => s.trim().length > 0);
    const targetKeys = new Set(targetNames.map((n) => normalizeCharacterKey(n)).filter(Boolean));
    const targetSorted = new Set(
      targetNames.map((n) => charTokens(n).sort().join('|')).filter((k) => k.includes('|'))
    );
    const targetTokenSet = new Set(targetNames.flatMap((n) => charTokens(n)));

    let best: CharacterSearchResult | null = null;
    let bestScore = 0;

    for (const cand of pool) {
      if (!cand.avatar) continue;
      const candNames = [cand.name, cand.native_name || '', ...(cand.aliases || [])].filter(
        (s) => s.trim().length > 0
      );
      for (const cn of candNames) {
        if (targetKeys.has(normalizeCharacterKey(cn))) return cand;
        const sorted = charTokens(cn).sort().join('|');
        if (sorted.includes('|') && targetSorted.has(sorted)) return cand;
      }
      const candTokens = new Set(candNames.flatMap((n) => charTokens(n)));
      let overlap = 0;
      let hasLongToken = false;
      for (const tok of targetTokenSet) {
        if (candTokens.has(tok)) {
          overlap++;
          if (tok.length >= 4) hasLongToken = true;
        }
      }
      const score = overlap >= 2 || (overlap === 1 && hasLongToken) ? overlap : 0;
      if (score > bestScore) {
        bestScore = score;
        best = cand;
      }
    }
    return best;
  }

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

    for (const ch of missing) {
      attemptedAvatarEnrich.add(`${snap.project.id}:${ch.id}`);
    }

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
          updates.push({ id: ch.id, avatar: match.avatar });
        } else {
          stillMissing.push(ch);
        }
      }

      const toQuery = stillMissing.slice(0, 6);
      for (let i = 0; i < toQuery.length; i += 2) {
        const batch = toQuery.slice(i, i + 2);
        await Promise.all(
          batch.map(async (ch) => {
            const q = ch.name.replace(/[()[\]]/g, ' ').replace(/\s+/g, ' ').trim();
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
      // by matching character names against this episode's cues.
      const candidates = dedupeAndRankCharacters(
        EPISODE_CAST_SOURCES.has(norm.source || '')
          ? norm.characters
          : filterCharactersByEpisodeCues(norm.characters, projectStore.snapshot?.cues || [])
      );
      if (candidates.length === 0) {
        toastStore.info('По репликам текущей серии персонажи не найдены');
        return 0;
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
    enrichMissingCharacterAvatars,
  };
});
