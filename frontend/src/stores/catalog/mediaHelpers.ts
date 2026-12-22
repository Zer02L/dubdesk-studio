import type { CatalogItem, OnlineVideoSource, ProjectSnapshotDTO } from '../../api/client';
import { formatVideoSourceSite, isPriorityVideoSource } from '../../utils/studioConstants';

export function isCleanOriginalVideo(src?: OnlineVideoSource | null): boolean {
  if (!src || !src.is_original_audio) return false;
  return !src.has_subtitles && (!src.subtitle_mode || src.subtitle_mode === 'none');
}

export function isYummyOriginalVideo(src?: OnlineVideoSource | null): boolean {
  return Boolean(
    src && src.is_original_audio && !src.has_russian_dub && isPriorityVideoSource(src.provider, src.source_site)
  );
}

export function defaultVideoPriority(src?: OnlineVideoSource | null): number {
  if (!src || src.has_russian_dub || !src.is_original_audio) return 4;
  if (isYummyOriginalVideo(src)) {
    return isCleanOriginalVideo(src) ? 0 : 1;
  }
  return isCleanOriginalVideo(src) ? 2 : 3;
}

export function pickDefaultVideoIndex(sources: OnlineVideoSource[]): number {
  if (sources.length === 0) return -1;
  const pickFrom = (candidates: number[]): number => {
    let bestIdx = -1;
    let bestPrio = Number.POSITIVE_INFINITY;
    for (const i of candidates) {
      const prio = defaultVideoPriority(sources[i]);
      if (prio < bestPrio) {
        bestPrio = prio;
        bestIdx = i;
      }
    }
    return bestIdx;
  };
  const availableIndices: number[] = [];
  for (let i = 0; i < sources.length; i++) {
    if (sources[i].availability !== 'unavailable') {
      availableIndices.push(i);
    }
  }
  if (availableIndices.length > 0) {
    return pickFrom(availableIndices);
  }
  return pickFrom(sources.map((_, i) => i));
}

export function classifyVideoStatus(src?: OnlineVideoSource | null): 'clean' | 'subbed' | 'dub' | 'none' {
  if (!src) return 'none';
  if (src.is_original_audio) {
    return isCleanOriginalVideo(src) ? 'clean' : 'subbed';
  }
  return 'dub';
}

export function buildVideoLabel(src: OnlineVideoSource, epTag: string): string {
  const site = formatVideoSourceSite(src.provider, src.source_site, src.stream_url) || src.source_label;
  return `${site} · ${epTag} (${src.quality || src.stream_type.toUpperCase()})`;
}

export function isDifferentProjectTitle(item: CatalogItem, snap?: ProjectSnapshotDTO | null): boolean {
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

export function parseTorrentReleaseMeta(
  fileName: string,
  fallbackTitle: string
): { title: string; season: number; episode: number } {
  const raw = (fileName || fallbackTitle)
    .replace(/\.[a-z0-9]{2,4}$/i, '')
    .replace(/\[[^\]]*\]/g, ' ')
    .replace(/\([^)]*\)/g, ' ')
    .replace(/[._]+/g, ' ')
    .trim();
  let season = 1;
  let episode = 1;
  const seMatch = raw.match(/\bS(\d{1,2})E(\d{1,4})\b/i);
  if (seMatch) {
    season = Math.max(1, Number.parseInt(seMatch[1], 10) || 1);
    episode = Math.max(1, Number.parseInt(seMatch[2], 10) || 1);
  } else {
    const epMatch = raw.match(/(?:\s-\s|\bE|\bEP\s*)(\d{1,4})(?:\s|v\d|$)/i);
    if (epMatch) {
      episode = Math.max(1, Number.parseInt(epMatch[1], 10) || 1);
    }
  }
  const title = raw
    .replace(/\bS\d{1,2}E\d{1,4}\b.*$/i, '')
    .replace(/\s-\s\d{1,4}.*$/, '')
    .replace(/\b(?:1080p|720p|2160p|480p|WEB-?DL|BDRip|HEVC|x264|x265|10bit)\b.*$/i, '')
    .trim();
  return { title: title || fallbackTitle, season, episode };
}
