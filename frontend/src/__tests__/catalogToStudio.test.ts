import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { apiClient, type CatalogItem, type OnlineVideoSource, type ProjectSnapshotDTO } from '../api/client';
import { useCatalogStore } from '../stores/catalog';
import { useProjectStore } from '../stores/project';
import { useRoomStore } from '../stores/room';
import { useTransportStore } from '../stores/transport';

function makeSnapshot(overrides: Partial<ProjectSnapshotDTO> = {}): ProjectSnapshotDTO {
  return {
    project: {
      id: 'proj-test',
      slug: 'test',
      folder_name: 'test_123456',
      title_ru: 'Демо',
      title_en: 'Demo',
      fps_num: 24000,
      fps_den: 1001,
      duration_ms: 75000,
      created_at: 1000,
      updated_at: 1000,
    },
    media_assets: [],
    actors: [],
    characters: [],
    cues: [],
    audio_tracks: [],
    subtitle_styles: [],
    render_jobs: [],
    fonts: [],
    ...overrides,
  };
}

function makeItem(overrides: Partial<CatalogItem> = {}): CatalogItem {
  return {
    id: 'shikimori:52991',
    provider: 'shikimori',
    mal_id: 52991,
    title_en: "Frieren: Beyond Journey's End",
    title_ru: 'Провожающая в последний путь Фрирен',
    type: 'anime',
    episodes_count: 28,
    ...overrides,
  };
}

function makeSource(overrides: Partial<OnlineVideoSource> = {}): OnlineVideoSource {
  return {
    id: 'src-1',
    provider: 'anisubtv',
    source_label: 'AniSub.tv',
    title: 'Episode 1',
    stream_url: 'https://anisub.watchflix.tech/ep1.mp4',
    stream_type: 'mp4',
    quality: '1080p',
    proxy_required: true,
    has_russian_dub: false,
    has_subtitles: true,
    is_original_audio: true,
    score: 294,
    duration_sec: 1440,
    tracks: [],
    ...overrides,
  };
}

describe('Catalog -> Studio player immediate transfer', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('clears stale video, resets transport, fetches details+videos in parallel, persists URL, and imports chars before subs', async () => {
    const projectStore = useProjectStore();
    const transport = useTransportStore();
    const roomStore = useRoomStore();
    const catalogStore = useCatalogStore();

    projectStore.applySnapshot(makeSnapshot());
    projectStore.setOnlineVideoSource('https://old.example/video.mp4', 'mp4', 'Old', false);
    projectStore.selectedCueId = 'old-cue';
    transport.setPlaying(true);
    transport.setTime(42);
    transport.toggleLoopCue('old-cue');

    roomStore.connected = true;
    const sendTransportSpy = vi.spyOn(roomStore.client, 'sendTransport').mockImplementation(() => {});

    const callOrder: string[] = [];
    const initialSnap = makeSnapshot();

    vi.spyOn(apiClient, 'GET').mockImplementation((async (url: string) => {
      if (url === '/api/catalog/details') {
        callOrder.push('details');
        return {
          data: {
            item: makeItem({ imdb_id: 'tt22248376' }),
            characters: [{ id: 'ch-1', name: 'Frieren', role: 'Main', gender: 'female', aliases: [] }],
            episodes: [{ number: 1, title: 'The Journey Begins', duration_sec: 1450 }],
          },
        };
      }
      if (url === '/api/catalog/videos') {
        callOrder.push('videos');
        return {
          data: {
            sources: [makeSource()],
            statuses: [],
          },
        };
      }
      if (url === '/api/projects/{id}/casting/workload') {
        return { data: { all_conflicts: [], workloads: [] } };
      }
      return { data: undefined };
    }) as unknown as typeof apiClient.GET);

    vi.spyOn(apiClient, 'PATCH').mockImplementation((async () => {
      callOrder.push('updateMeta');
      return { data: initialSnap };
    }) as unknown as typeof apiClient.PATCH);

    vi.spyOn(apiClient, 'POST').mockImplementation((async (url: string) => {
      if (url === '/api/projects/{id}/media/attach-url') {
        callOrder.push('attachUrl');
        return {
          data: {
            id: 'media-1',
            project_id: 'proj-test',
            kind: 'online_stream',
            rel_path: 'https://anisub.watchflix.tech/ep1.mp4',
            codec_info_json: JSON.stringify({
              kind: 'mp4',
              label: 'AniSub.tv · E01 (1080p)',
              proxy_required: true,
            }),
            audio_track_index: 0,
            duration_ms: 1440000,
            sample_rate: 48000,
            created_at: 2000,
          },
        };
      }
      if (url === '/api/projects/{id}/characters/batch') {
        callOrder.push('batchChars');
        return {
          data: {
            characters: [
              {
                id: 'char-1',
                project_id: 'proj-test',
                name: 'Frieren',
                role: 'Main',
                gender: 'female',
                color_hex: '#3B82F6',
                muted: false,
                solo: false,
                note: '',
                aliases: [],
              },
            ],
          },
        };
      }
      if (url === '/api/projects/{id}/catalog/import-best-subtitles') {
        callOrder.push('importSubs');
        return {
          data: {
            primary_lang: 'ru',
            secondary_lang: 'en',
            count: 25,
            snapshot: initialSnap,
          },
        };
      }
      return { data: undefined };
    }) as unknown as typeof apiClient.POST);

    const promise = catalogStore.openItemInStudio(makeItem());

    // Immediately upon invocation, stale state and transport are reset
    expect(projectStore.activeVideoUrl).toBe('');
    expect(projectStore.catalogLoading).toBe(true);
    expect(transport.playing).toBe(false);
    expect(transport.currentTimeSec).toBe(0);
    expect(transport.loopCueId).toBeNull();
    expect(projectStore.selectedCueId).toBeNull();
    expect(sendTransportSpy).toHaveBeenCalledWith({ action: 'pause', mediaSec: 0 });

    await promise;

    expect(projectStore.catalogLoading).toBe(false);
    expect(projectStore.activeVideoUrl).toBe('https://anisub.watchflix.tech/ep1.mp4');
    expect(projectStore.activeVideoKind).toBe('mp4');
    expect(projectStore.activeVideoProxyRequired).toBe(true);
    expect(callOrder).toContain('attachUrl');
    expect(callOrder.indexOf('batchChars')).toBeGreaterThan(-1);
    expect(callOrder.indexOf('importSubs')).toBeGreaterThan(-1);
    expect(callOrder.indexOf('batchChars')).toBeLessThan(callOrder.indexOf('importSubs'));
  });

  it('falls back to AniLibria HLS from episode details when original_only returns no sources', async () => {
    const projectStore = useProjectStore();
    const catalogStore = useCatalogStore();

    projectStore.applySnapshot(makeSnapshot());

    vi.spyOn(apiClient, 'GET').mockImplementation((async (url: string) => {
      if (url === '/api/catalog/details') {
        return {
          data: {
            item: makeItem({ anilibria_id: 9500 }),
            characters: [],
            episodes: [
              {
                number: 1,
                title: 'Конец путешествия',
                duration_sec: 1440,
                hls_url: 'https://cache.libria.fun/videos/ep1/1080p.m3u8',
              },
            ],
          },
        };
      }
      if (url === '/api/catalog/videos') {
        return { data: { sources: [], statuses: [] } };
      }
      if (url === '/api/projects/{id}/casting/workload') {
        return { data: { all_conflicts: [], workloads: [] } };
      }
      return { data: undefined };
    }) as unknown as typeof apiClient.GET);

    vi.spyOn(apiClient, 'PATCH').mockResolvedValue({ data: makeSnapshot() } as never);
    vi.spyOn(apiClient, 'POST').mockImplementation((async (url: string) => {
      if (url === '/api/projects/{id}/media/attach-url') {
        return {
          data: {
            id: 'media-al',
            project_id: 'proj-test',
            kind: 'online_stream',
            rel_path: 'https://cache.libria.fun/videos/ep1/1080p.m3u8',
            codec_info_json: '{}',
            audio_track_index: 0,
            duration_ms: 1440000,
            sample_rate: 48000,
            created_at: 3000,
          },
        };
      }
      return { error: { detail: 'no subs' } };
    }) as unknown as typeof apiClient.POST);

    await catalogStore.openItemInStudio(makeItem());

    expect(projectStore.activeVideoUrl).toBe('https://cache.libria.fun/videos/ep1/1080p.m3u8');
    expect(projectStore.activeVideoKind).toBe('hls');
    expect(projectStore.catalogVideoSources).toHaveLength(1);
    expect(projectStore.catalogLoading).toBe(false);
  });

  it('cancels stale in-flight selection when user clicks a second anime immediately', async () => {
    const projectStore = useProjectStore();
    const catalogStore = useCatalogStore();

    projectStore.applySnapshot(makeSnapshot());

    const itemA = makeItem({ id: 'shikimori:1', mal_id: 1, title_en: 'Anime A', title_ru: 'Аниме А' });
    const itemB = makeItem({ id: 'shikimori:2', mal_id: 2, title_en: 'Anime B', title_ru: 'Аниме Б' });

    let resolveADetails!: (val: unknown) => void;
    let resolveAVideos!: (val: unknown) => void;

    vi.spyOn(apiClient, 'GET').mockImplementation(((url: string, opts?: { params?: { query?: Record<string, unknown> } }) => {
      const q = opts?.params?.query || {};
      if (url === '/api/catalog/details') {
        if (q.id === '1') {
          return new Promise((res) => {
            resolveADetails = res;
          });
        }
        return Promise.resolve({
          data: { item: itemB, characters: [], episodes: [{ number: 1, duration_sec: 1400 }] },
        });
      }
      if (url === '/api/catalog/videos') {
        if (q.mal_id === 1) {
          return new Promise((res) => {
            resolveAVideos = res;
          });
        }
        return Promise.resolve({
          data: {
            sources: [makeSource({ id: 'src-b', stream_url: 'https://cdn.example/b.mp4' })],
            statuses: [],
          },
        });
      }
      if (url === '/api/projects/{id}/casting/workload') {
        return Promise.resolve({ data: { all_conflicts: [], workloads: [] } });
      }
      return Promise.resolve({ data: undefined });
    }) as unknown as typeof apiClient.GET);

    vi.spyOn(apiClient, 'PATCH').mockResolvedValue({ data: makeSnapshot() } as never);
    vi.spyOn(apiClient, 'POST').mockImplementation((async (url: string) => {
      if (url === '/api/projects/{id}/media/attach-url') {
        return {
          data: {
            id: 'media-b',
            project_id: 'proj-test',
            kind: 'online_stream',
            rel_path: 'https://cdn.example/b.mp4',
            codec_info_json: '{}',
            audio_track_index: 0,
            duration_ms: 1400000,
            sample_rate: 48000,
            created_at: 4000,
          },
        };
      }
      return { error: { detail: 'no subs' } };
    }) as unknown as typeof apiClient.POST);

    const pA = catalogStore.openItemInStudio(itemA);
    const pB = catalogStore.openItemInStudio(itemB);

    await pB;
    expect(projectStore.activeVideoUrl).toBe('https://cdn.example/b.mp4');

    // Now resolve slow itemA responses — must NOT overwrite itemB!
    resolveAVideos({
      data: {
        sources: [makeSource({ id: 'src-a', stream_url: 'https://cdn.example/a.mp4' })],
        statuses: [],
      },
    });
    resolveADetails({
      data: { item: itemA, characters: [], episodes: [{ number: 1, duration_sec: 1400 }] },
    });
    await pA;

    expect(projectStore.activeVideoUrl).toBe('https://cdn.example/b.mp4');
    expect(catalogStore.selectedId).toBe('shikimori:2');
  });

  it('restores persisted online_stream metadata and switches fallback sources cleanly', () => {
    const projectStore = useProjectStore();
    vi.spyOn(apiClient, 'POST').mockResolvedValue({ data: undefined } as never);

    projectStore.applySnapshot(
      makeSnapshot({
        media_assets: [
          {
            id: 'media-latest',
            project_id: 'proj-test',
            kind: 'online_stream',
            rel_path: 'https://anisub.watchflix.tech/ep1.mp4',
            codec_info_json: JSON.stringify({
              kind: 'mp4',
              label: 'AniSub.tv · E01 (1080p)',
              proxy_required: true,
            }),
            audio_track_index: 0,
            duration_ms: 1440000,
            sample_rate: 48000,
            created_at: 5000,
          },
        ],
      })
    );

    projectStore.resolveDefaultVideoSource();
    expect(projectStore.activeVideoUrl).toBe('https://anisub.watchflix.tech/ep1.mp4');
    expect(projectStore.activeVideoKind).toBe('mp4');
    expect(projectStore.activeVideoLabel).toBe('AniSub.tv · E01 (1080p)');
    expect(projectStore.activeVideoProxyRequired).toBe(true);

    const src1 = makeSource({
      id: 's1',
      source_label: 'AniSub.tv',
      stream_url: 'https://anisub.watchflix.tech/ep1.mp4',
      stream_type: 'mp4',
      proxy_required: true,
    });
    const src2 = makeSource({
      id: 's2',
      source_label: 'Kodik HLS',
      stream_url: 'https://kodik-cdn.com/master.m3u8',
      stream_type: 'hls',
      quality: '720p',
      proxy_required: false,
    });

    projectStore.setCatalogVideoSources([src1, src2], 0);
    const next = projectStore.tryNextCatalogVideoFallback();
    expect(next?.id).toBe('s2');
    expect(projectStore.activeVideoUrl).toBe('https://kodik-cdn.com/master.m3u8');
    expect(projectStore.activeVideoKind).toBe('hls');
    expect(projectStore.activeVideoProxyRequired).toBe(false);
    expect(projectStore.tryNextCatalogVideoFallback()).toBeNull();
  });
});
