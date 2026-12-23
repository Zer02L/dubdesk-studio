import createClient from 'openapi-fetch';
import type { components, paths } from './schema';
import type { PendingChunkMeta } from '../audio/chunkBuffer';

export const apiClient = createClient<paths>({ baseUrl: '' });

type NonNullArrays<T> = {
  [K in keyof T]: null extends T[K]
    ? NonNullable<T[K]> extends Array<infer U>
      ? NonNullArrays<U>[]
      : T[K]
    : T[K] extends Array<infer U>
      ? NonNullArrays<U>[]
      : T[K] extends object
        ? NonNullArrays<T[K]>
        : T[K];
};

export type ProjectDTO = components['schemas']['ProjectDTO'];
export type ProjectSnapshotDTO = NonNullArrays<components['schemas']['ProjectSnapshotDTO']>;
export type ActorDTO = components['schemas']['ActorDTO'];
export type CharacterDTO = NonNullArrays<components['schemas']['CharacterDTO']>;
export type CueDTO = NonNullArrays<components['schemas']['CueDTO']>;
export type CueTakeDTO = components['schemas']['CueTakeDTO'];
export type ProviderStatus = components['schemas']['ProviderStatus'];
export type AudioTrackDTO = components['schemas']['AudioTrackDTO'];
export type SubtitleStyle = components['schemas']['SubtitleStyle'];
export type SubtitleStyleRecordDTO = components['schemas']['SubtitleStyleRecordDTO'];
export type SubtitleSourceMetrics = components['schemas']['SubtitleSourceMetrics'];
export type MediaAssetDTO = components['schemas']['MediaAssetDTO'];
export type RenderJobDTO = components['schemas']['RenderJobDTO'];
export type WorkloadReport = NonNullArrays<components['schemas']['WorkloadReport']>;
export type ActorConflict = components['schemas']['ActorConflict'];
export type ActorWorkload = NonNullArrays<components['schemas']['ActorWorkload']>;
export type SystemHealth = NonNullArrays<components['schemas']['SystemHealthOutputBody']>;
export type CatalogItem = NonNullArrays<components['schemas']['CatalogItem']>;
export type CatalogDetails = NonNullArrays<components['schemas']['CatalogDetails']>;
export type SeasonWindow = components['schemas']['SeasonWindow'];
export type RecommendationsResponse = NonNullArrays<components['schemas']['RecommendationsResponse']>;
export type SubtitleTrack = components['schemas']['SubtitleTrack'];
export type SearchResponse = NonNullArrays<components['schemas']['SearchResponse']>;
export type SubtitlesResponse = NonNullArrays<components['schemas']['SubtitlesResponse']>;
export type OnlineVideoSource = NonNullArrays<components['schemas']['OnlineVideoSource']>;
export type VideoQualityVariant = components['schemas']['VideoQualityVariant'];
export type VideosResponse = NonNullArrays<components['schemas']['VideosResponse']>;
export type OnlineAudioTrack = components['schemas']['OnlineAudioTrack'];
export type AudioTracksResponse = NonNullArrays<components['schemas']['AudioTracksResponse']>;
export type CharacterSearchResult = NonNullArrays<components['schemas']['CharacterSearchResult']>;
export type CharacterSearchResponse = NonNullArrays<components['schemas']['CharacterSearchResponse']>;
export type KPMirrorItem = components['schemas']['KPMirrorItem'];
export type KPMirrorPlayerOption = components['schemas']['KPMirrorPlayerOption'];
export type KPMirrorSearchResponse = NonNullArrays<components['schemas']['KPMirrorSearchResponse']>;
export type KPMirrorStreamResponse = NonNullArrays<components['schemas']['KPMirrorStreamResponse']>;
export type AIJobStatus = components['schemas']['JobStatus'];

export function normalizeCharacterDTO(c: components['schemas']['CharacterDTO']): CharacterDTO {
  return { ...c, aliases: c.aliases || [] };
}

export function normalizeSnapshot(raw: components['schemas']['ProjectSnapshotDTO']): ProjectSnapshotDTO {
  return {
    ...raw,
    actors: raw.actors || [],
    audio_tracks: raw.audio_tracks || [],
    characters: (raw.characters || []).map(normalizeCharacterDTO),
    cues: (raw.cues || []).map((c) => ({ ...c, takes: c.takes || [] })),
    fonts: raw.fonts || [],
    media_assets: raw.media_assets || [],
    render_jobs: raw.render_jobs || [],
    subtitle_styles: raw.subtitle_styles || [],
  };
}

export function normalizeWorkload(raw: components['schemas']['WorkloadReport']): WorkloadReport {
  return {
    ...raw,
    all_conflicts: raw.all_conflicts || [],
    workloads: (raw.workloads || []).map((w) => ({
      ...w,
      characters: (w.characters || []).map((c) => ({ ...c, aliases: c.aliases || [] })),
      conflicts: w.conflicts || [],
    })),
  };
}

export function normalizeCatalogItem(raw: components['schemas']['CatalogItem']): CatalogItem {
  return {
    ...raw,
    score_sources: raw.score_sources || [],
  };
}

export function normalizeCatalogDetails(raw: components['schemas']['CatalogDetails']): CatalogDetails {
  return {
    ...raw,
    item: normalizeCatalogItem(raw.item),
    characters: (raw.characters || []).map((c) => ({ ...c, aliases: c.aliases || [] })),
    episodes: raw.episodes || [],
  };
}

export function normalizeSearchResponse(raw: components['schemas']['SearchResponse']): SearchResponse {
  return {
    items: (raw.items || []).map(normalizeCatalogItem),
    statuses: raw.statuses || [],
  };
}

export function normalizeRecommendationsResponse(
  raw: components['schemas']['RecommendationsResponse']
): RecommendationsResponse {
  return {
    seasons: raw.seasons || [],
    items: (raw.items || []).map(normalizeCatalogItem),
    status: raw.status,
  };
}

export function normalizeSubtitlesResponse(raw: components['schemas']['SubtitlesResponse']): SubtitlesResponse {
  return {
    tracks: raw.tracks || [],
    statuses: raw.statuses || [],
  };
}

export function normalizeVideosResponse(raw: components['schemas']['VideosResponse']): VideosResponse {
  return {
    sources: (raw.sources || []).map((s) => ({ ...s, tracks: s.tracks || [], qualities: s.qualities || [] })),
    statuses: raw.statuses || [],
  };
}

export function normalizeAudioTracksResponse(raw: components['schemas']['AudioTracksResponse']): AudioTracksResponse {
  return {
    tracks: raw.tracks || [],
    statuses: raw.statuses || [],
  };
}

export function normalizeCharacterSearchResponse(
  raw: components['schemas']['CharacterSearchResponse']
): CharacterSearchResponse {
  return {
    ...raw,
    characters: (raw.characters || []).map((c) => ({ ...c, aliases: c.aliases || [], avatars: c.avatars || [] })),
  };
}

export function normalizeKPMirrorSearchResponse(
  raw: components['schemas']['KPMirrorSearchResponse']
): KPMirrorSearchResponse {
  return {
    mirrors: raw.mirrors || [],
    items: raw.items || [],
    statuses: raw.statuses || [],
  };
}

export function normalizeKPMirrorStreamResponse(
  raw: components['schemas']['KPMirrorStreamResponse']
): KPMirrorStreamResponse {
  return {
    sources: (raw.sources || []).map((s) => ({ ...s, tracks: s.tracks || [], qualities: s.qualities || [] })),
    subtitles: raw.subtitles || [],
    players: raw.players || [],
    statuses: raw.statuses || [],
  };
}

export function proxiedImageUrl(rawUrl?: string): string {
  if (!rawUrl) return '';
  if (rawUrl.startsWith('/')) return rawUrl;
  return `/api/proxy/image?url=${encodeURIComponent(rawUrl)}`;
}

export function proxiedMediaUrl(rawUrl?: string, mode: 'stream' | 'audio' = 'stream'): string {
  if (!rawUrl) return '';
  if (rawUrl.startsWith('/') || rawUrl.startsWith('blob:')) return rawUrl;
  return `/api/proxy/media?url=${encodeURIComponent(rawUrl)}&mode=${mode}`;
}

export function audioStreamUrl(projectId: string, relPath: string): string {
  return `/api/projects/${encodeURIComponent(projectId)}/audio/stream?path=${encodeURIComponent(relPath)}`;
}

export function peaksUrl(projectId: string, relPath: string): string {
  return `/api/projects/${encodeURIComponent(projectId)}/peaks?path=${encodeURIComponent(relPath)}`;
}

export function fontFileUrl(projectId: string, filename: string): string {
  return `/api/projects/${encodeURIComponent(projectId)}/fonts/${encodeURIComponent(filename)}`;
}

export function exportDownloadUrl(projectId: string, kind: 'rpp' | 'otio' | 'stems.zip'): string {
  return `/api/projects/${encodeURIComponent(projectId)}/export/${kind}`;
}

export function subtitleExportUrl(
  projectId: string,
  format: 'ass' | 'srt' | 'vtt' | 'csv',
  includeSpeaker = true
): string {
  return `/api/projects/${encodeURIComponent(projectId)}/subtitles/export?format=${format}&includeSpeaker=${includeSpeaker ? 'true' : 'false'}`;
}

export function characterVoiceSampleUrl(projectId: string, charId: string, index = 0, cacheBust?: string): string {
  const qs = new URLSearchParams({ index: String(index) });
  if (cacheBust) qs.set('v', cacheBust);
  return `/api/projects/${encodeURIComponent(projectId)}/characters/${encodeURIComponent(charId)}/voice-sample?${qs.toString()}`;
}

export async function uploadChunkBinary(meta: PendingChunkMeta, pcm: ArrayBuffer): Promise<void> {
  const qs = new URLSearchParams({
    sampleRate: String(meta.sampleRate),
    channels: String(meta.channels),
    exactSampleOffset: String(meta.exactSampleOffset),
    mediaPositionAtChunkMs: String(meta.mediaPositionAtChunkMs),
    serverUtcEstimatedMs: String(meta.serverUtcEstimatedMs),
    deviceLatencyMs: String(meta.deviceLatencyMs),
    sampleCount: String(meta.sampleCount),
  });
  const url = `/api/sessions/${encodeURIComponent(meta.sessionId)}/participants/${encodeURIComponent(meta.actorId)}/chunks/${meta.seqNo}?${qs.toString()}`;
  const res = await fetch(url, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/octet-stream' },
    body: pcm,
  });
  if (!res.ok) {
    throw new Error(`Chunk upload HTTP ${res.status}`);
  }
}

export async function uploadSubtitlesMultipart(
  projectId: string,
  file: File,
  encoding = 'auto',
  mode: 'replace' | 'secondary' = 'replace'
): Promise<{ format: string; encoding: string; count: number; snapshot: ProjectSnapshotDTO }> {
  const fd = new FormData();
  fd.append('file', file);
  fd.append('encoding', encoding);
  fd.append('mode', mode);
  const res = await fetch(`/api/projects/${encodeURIComponent(projectId)}/subtitles/import`, {
    method: 'POST',
    body: fd,
  });
  if (!res.ok) {
    throw new Error(await res.text());
  }
  const parsed = (await res.json()) as {
    format: string;
    encoding: string;
    count: number;
    snapshot: components['schemas']['ProjectSnapshotDTO'];
  };
  return { ...parsed, snapshot: normalizeSnapshot(parsed.snapshot) };
}

export async function uploadMediaMultipart(projectId: string, file: File): Promise<unknown> {
  const fd = new FormData();
  fd.append('file', file);
  const res = await fetch(`/api/projects/${encodeURIComponent(projectId)}/media/upload`, {
    method: 'POST',
    body: fd,
  });
  if (!res.ok) {
    throw new Error(await res.text());
  }
  return await res.json();
}

export async function uploadAudioTrackMultipart(
  projectId: string,
  file: File,
  opts: { actorId?: string; name?: string; startMs?: number; source?: string }
): Promise<AudioTrackDTO> {
  const fd = new FormData();
  fd.append('file', file);
  if (opts.actorId) fd.append('actor_id', opts.actorId);
  if (opts.name) fd.append('name', opts.name);
  if (opts.startMs != null) fd.append('start_ms', String(opts.startMs));
  if (opts.source) fd.append('source', opts.source);
  const res = await fetch(`/api/projects/${encodeURIComponent(projectId)}/audio/import`, {
    method: 'POST',
    body: fd,
  });
  if (!res.ok) {
    throw new Error(await res.text());
  }
  return (await res.json()) as AudioTrackDTO;
}

export async function uploadCueTakeMultipart(
  cueId: string,
  file: Blob | File,
  opts: { actorId?: string; startOffsetMs?: number; filename?: string } = {}
): Promise<CueDTO> {
  const fd = new FormData();
  const fname = opts.filename || (file instanceof File ? file.name : 'take.webm');
  fd.append('file', file, fname);
  if (opts.actorId) fd.append('actor_id', opts.actorId);
  if (opts.startOffsetMs != null) fd.append('start_offset_ms', String(opts.startOffsetMs));
  const res = await fetch(`/api/cues/${encodeURIComponent(cueId)}/takes`, {
    method: 'POST',
    body: fd,
  });
  if (!res.ok) {
    throw new Error(await res.text());
  }
  const raw = (await res.json()) as components['schemas']['CueDTO'];
  return { ...raw, takes: raw.takes || [] };
}

export async function sendDiscordWebhookMultipart(opts: {
  webhookUrl: string;
  imageBlob: Blob;
  filename: string;
  content?: string;
  username?: string;
}): Promise<{ ok: boolean }> {
  const fd = new FormData();
  fd.append('webhook_url', opts.webhookUrl.trim());
  const file =
    opts.imageBlob instanceof File
      ? opts.imageBlob
      : new File([opts.imageBlob], opts.filename, { type: opts.imageBlob.type || 'image/png' });
  fd.append('file', file, opts.filename);
  if (opts.content?.trim()) fd.append('content', opts.content.trim());
  if (opts.username?.trim()) fd.append('username', opts.username.trim());
  const res = await fetch('/api/integrations/discord/webhook', {
    method: 'POST',
    body: fd,
  });
  if (!res.ok) {
    const raw = await res.text();
    let msg = '';
    try {
      const parsed = JSON.parse(raw) as { error?: string };
      msg = parsed.error || '';
    } catch {
      msg = raw.trim();
    }
    throw new Error(msg || 'Не удалось отправить в Discord');
  }
  const data = (await res.json()) as { ok?: boolean };
  return { ok: Boolean(data.ok) };
}
