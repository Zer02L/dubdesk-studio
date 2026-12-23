import type { CatalogDetails, CatalogItem, OnlineVideoSource, ProjectSnapshotDTO } from '../../api/client';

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
  subtitleStatus?: 'loading' | 'ready' | 'none';
  subtitleLang?: string;
  subtitlesCount: number;
  charactersCount: number;
}

export interface SortedCatalogEpisode {
  season: number;
  number: number;
  title: string;
}

export function isDetailsMatchingSnapshot(det: CatalogDetails | null, snap: ProjectSnapshotDTO | null): boolean {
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

export function computeAdjacentEpisode(
  snap: ProjectSnapshotDTO | null,
  list: SortedCatalogEpisode[],
  delta: -1 | 1
): SortedCatalogEpisode | null {
  if (!snap || snap.episode?.media_type === 'movie') return null;

  const curSeason = snap.episode?.season || 1;
  const curEp = snap.episode?.episode_num || 1;

  if (list.length > 0) {
    let idx = list.findIndex((e) => e.season === curSeason && e.number === curEp);
    if (idx === -1) {
      idx = list.findIndex((e) => e.number === curEp);
    }
    if (idx !== -1) {
      return list[idx + delta] || null;
    }
    if (delta === 1) {
      const nextInList = list.find((e) => e.season > curSeason || (e.season === curSeason && e.number > curEp));
      return nextInList || { season: curSeason, number: curEp + 1, title: `Серия ${curEp + 1}` };
    }
    const prevCandidates = list.filter((e) => e.season < curSeason || (e.season === curSeason && e.number < curEp));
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

export function mergeScoreSources(
  base: CatalogItem['score_sources'] | undefined,
  extra: CatalogItem['score_sources'] | undefined
): NonNullable<CatalogItem['score_sources']> {
  const merged = [...(base || [])];
  if (!extra || extra.length === 0) return merged;
  const seen = new Set(merged.map((s) => s.source.toLowerCase()));
  for (const s of extra) {
    if (!seen.has(s.source.toLowerCase())) {
      seen.add(s.source.toLowerCase());
      merged.push(s);
    }
  }
  return merged;
}
