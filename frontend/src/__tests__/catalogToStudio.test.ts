import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import {
  apiClient,
  type CatalogItem,
  type OnlineVideoSource,
  type ProjectSnapshotDTO,
  type SubtitleStyle,
} from '../api/client';
import { useCatalogStore } from '../stores/catalog';
import { useProjectStore } from '../stores/project';
import { useRoomStore } from '../stores/room';
import { useTransportStore } from '../stores/transport';
import { buildClientASS } from '../utils/assClient';
import {
  normalizeSubtitleBgMode,
  normalizeSubtitleBottomOffset,
  normalizeSubtitleFontFamily,
} from '../utils/studioConstants';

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
    provider: 'yummyanime_tv',
    source_site: 'yummyanime.tv',
    source_label: 'yummyanime.tv (Оригинал, без субт.)',
    title: 'Episode 1',
    stream_url: 'https://kodik-cdn.com/ep1.m3u8',
    stream_type: 'hls',
    quality: '720p',
    proxy_required: true,
    has_russian_dub: false,
    has_subtitles: false,
    subtitle_mode: 'none',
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
    expect(projectStore.activeVideoUrl).toBe('https://kodik-cdn.com/ep1.m3u8');
    expect(projectStore.activeVideoKind).toBe('hls');
    expect(projectStore.activeVideoSourceSite).toBe('yummyanime.tv');
    expect(projectStore.activeVideoProxyRequired).toBe(true);
    expect(callOrder).toContain('attachUrl');
    expect(callOrder.indexOf('batchChars')).toBeGreaterThan(-1);
    expect(callOrder.indexOf('importSubs')).toBeGreaterThan(-1);
    expect(callOrder.indexOf('batchChars')).toBeLessThan(callOrder.indexOf('importSubs'));
  });

  it('does not fall back to AniLibria RU-dub HLS when original_only returns no sources', async () => {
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
    vi.spyOn(apiClient, 'POST').mockResolvedValue({ error: { detail: 'no subs' } } as never);

    await catalogStore.openItemInStudio(makeItem());

    expect(projectStore.activeVideoUrl).toBe('');
    expect(projectStore.catalogVideoSources).toHaveLength(0);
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

    vi.spyOn(apiClient, 'GET').mockImplementation(((
      url: string,
      opts?: { params?: { query?: Record<string, unknown> } }
    ) => {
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
              label: 'anisub.tv · E01 (1080p)',
              source_site: 'anisub.tv',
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
    expect(projectStore.activeVideoLabel).toBe('anisub.tv · E01 (1080p)');
    expect(projectStore.activeVideoSourceSite).toBe('anisub.tv');
    expect(projectStore.activeVideoProxyRequired).toBe(true);

    const src1 = makeSource({
      id: 's1',
      provider: 'anisubtv',
      source_site: 'anisub.tv',
      source_label: 'anisub.tv',
      stream_url: 'https://anisub.watchflix.tech/ep1.mp4',
      stream_type: 'mp4',
      proxy_required: true,
    });
    const src2 = makeSource({
      id: 's2',
      provider: 'kodik_yummy',
      source_site: 'old.yummyani.me',
      source_label: 'old.yummyani.me (Kodik)',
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
    expect(projectStore.activeVideoSourceSite).toBe('old.yummyani.me');
    expect(projectStore.activeVideoProxyRequired).toBe(false);
    expect(projectStore.tryNextCatalogVideoFallback()).toBeNull();
  });

  it('sends replace=true only when switching to a different title', async () => {
    const projectStore = useProjectStore();
    const catalogStore = useCatalogStore();

    const sameTitleSnap = makeSnapshot({
      project: {
        id: 'proj-test',
        slug: 'frieren',
        folder_name: 'frieren_1234',
        title_ru: 'Провожающая в последний путь Фрирен',
        title_en: "Frieren: Beyond Journey's End",
        fps_num: 24000,
        fps_den: 1001,
        duration_ms: 1440000,
        created_at: 1000,
        updated_at: 1000,
      },
      episode: {
        id: 'ep-1',
        project_id: 'proj-test',
        mal_id: 52991,
        anilibria_id: 0,
        anidb_id: 0,
        imdb_id: '',
        media_type: 'anime',
        season: 1,
        episode_num: 1,
        episode_title: 'Episode 1',
        poster_url: '',
      },
    });
    projectStore.applySnapshot(sameTitleSnap);

    const replaceFlags: boolean[] = [];
    vi.spyOn(apiClient, 'GET').mockImplementation((async (url: string) => {
      if (url === '/api/catalog/details') {
        return {
          data: {
            item: makeItem(),
            characters: [{ id: 'ch-1', name: 'Frieren', role: 'Main', gender: 'female', aliases: [] }],
            episodes: [{ number: 2, title: 'Ep 2', duration_sec: 1440 }],
          },
        };
      }
      if (url === '/api/catalog/videos') {
        return { data: { sources: [makeSource()], statuses: [] } };
      }
      if (url === '/api/catalog/characters/search') {
        return { data: { characters: [] } };
      }
      return { data: sameTitleSnap };
    }) as unknown as typeof apiClient.GET);

    vi.spyOn(apiClient, 'PATCH').mockResolvedValue({ data: sameTitleSnap } as never);
    vi.spyOn(apiClient, 'POST').mockImplementation((async (url: string, opts?: { body?: { replace?: boolean } }) => {
      if (url === '/api/projects/{id}/characters/batch') {
        replaceFlags.push(Boolean(opts?.body?.replace));
        return { data: { characters: [] } };
      }
      if (url === '/api/projects/{id}/media/attach-url') {
        return {
          data: {
            id: 'm1',
            project_id: 'proj-test',
            kind: 'online_stream',
            rel_path: 'https://anisub.watchflix.tech/ep1.mp4',
            codec_info_json: '{}',
            audio_track_index: 0,
            duration_ms: 1440000,
            sample_rate: 48000,
            created_at: 2000,
          },
        };
      }
      return { error: { detail: 'no subs' } };
    }) as unknown as typeof apiClient.POST);

    // Same title (MAL ID 52991) -> replace: false
    await catalogStore.openItemInStudio(makeItem(), { episodeNum: 2 });
    // Different title (MAL ID 1) -> replace: true
    await catalogStore.openItemInStudio(
      makeItem({ id: 'shikimori:1', mal_id: 1, title_en: 'Cowboy Bebop', title_ru: 'Ковбой Бибоп' }),
      { episodeNum: 1 }
    );

    expect(replaceFlags).toEqual([false, true]);
  });

  it('supports live previewSubtitleStyle override, style normalization, and actor color ASS export', () => {
    const projectStore = useProjectStore();
    projectStore.applySnapshot(makeSnapshot());

    const baseStyle: SubtitleStyle = {
      fontFamily: 'Manrope',
      fontSize: 28,
      fontWeight: 700,
      textColor: '#FFFFFF',
      letterSpacing: 0,
      lineHeight: 1.25,
      outlineEnabled: true,
      outlineColor: '#000000',
      outlineWidth: 2,
      shadowEnabled: true,
      shadowColor: '#000000',
      shadowOpacity: 0.75,
      shadowOffsetX: 0,
      shadowOffsetY: 2,
      shadowBlur: 4,
      bgMode: 'none',
      bgColor: '#000000',
      bgOpacity: 0.65,
      bgPaddingX: 12,
      bgPaddingY: 6,
      bgRadius: 6,
      bgBlur: 0,
      bottomOffset: 8,
      maxWidthPercent: 86,
      textAlign: 'center',
      showSpeakerName: false,
      speakerColorFromTrack: true,
      textColorFromActor: false,
      shadowColorFromActor: false,
      showSecondaryLang: false,
    };

    projectStore.setPreviewSubtitleStyle({
      ...baseStyle,
      fontSize: 36,
      bgMode: 'box',
    });

    expect(projectStore.activeSubtitleStyle?.fontSize).toBe(36);
    expect(projectStore.snapshot?.subtitle_styles).toEqual([]);

    expect(normalizeSubtitleBgMode('pill')).toBe('per-line');
    expect(normalizeSubtitleBgMode('bar')).toBe('box');
    expect(normalizeSubtitleFontFamily('Noto Sans')).toBe('Manrope');
    expect(normalizeSubtitleBottomOffset(48)).toBe(12);
    expect(normalizeSubtitleBottomOffset(15)).toBe(15);

    const ass = buildClientASS(
      'Demo',
      [
        {
          id: 'cue-1',
          project_id: 'proj-test',
          character_id: 'ch-1',
          start_ms: 1000,
          end_ms: 3500,
          text: 'Привет!',
          secondary_text: 'Hello!',
          status: 'pending',
          active_take_id: '',
          review_note: '',
          sort_order: 0,
          takes: [],
        },
      ],
      [
        {
          id: 'ch-1',
          project_id: 'proj-test',
          actor_id: 'act-1',
          name: 'Frieren',
          role: 'Main',
          gender: 'female',
          color_hex: '#10B981',
          note: '',
          muted: false,
          solo: false,
          avatar_url: '',
          aliases: [],
        },
      ],
      {
        ...baseStyle,
        textColorFromActor: true,
        showSecondaryLang: true,
      },
      [
        {
          id: 'act-1',
          project_id: 'proj-test',
          name: 'Актёр 1',
          voice_type: 'Сопрано',
          gender: 'female',
          color_hex: '#FF0088',
          device_latency_ms: 0,
          discord_user_id: '',
        },
      ]
    );

    expect(ass).toContain('{\\c&H8800FF&}Привет!');
    expect(ass).toContain('\\N{\\fs41\\c&HDDDDDD&}Hello!');
  });

  it('pulls anime characters via fallback search and upgrades subbed video to clean original after enrichment', async () => {
    const projectStore = useProjectStore();
    const catalogStore = useCatalogStore();

    projectStore.applySnapshot(makeSnapshot());

    const subbedSrc = makeSource({
      id: 'subbed-first',
      provider: 'otakujoy',
      source_site: 'otakujoy.fun',
      stream_url: 'https://cdnjoyka.ru/subbed.mp4',
      stream_type: 'mp4',
      has_subtitles: true,
      subtitle_mode: 'ru',
    });
    const cleanSrc = makeSource({
      id: 'clean-yummytv',
      provider: 'yummyanime_tv',
      source_site: 'yummyanime.tv',
      stream_url: 'https://kodik-cdn.com/clean.m3u8',
      stream_type: 'hls',
      has_subtitles: false,
      subtitle_mode: 'none',
    });

    const callOrder: string[] = [];
    const attachedBodies: Array<{ source_site?: string; url?: string }> = [];
    let videoCalls = 0;

    vi.spyOn(apiClient, 'GET').mockImplementation((async (url: string) => {
      if (url === '/api/catalog/details') {
        return {
          data: {
            item: makeItem({ title_romaji: 'Sousou no Frieren' }),
            characters: [],
            episodes: [{ number: 1, title: 'Эпизод 1', duration_sec: 1440 }],
          },
        };
      }
      if (url === '/api/catalog/videos') {
        videoCalls++;
        if (videoCalls === 1) {
          return { data: { sources: [subbedSrc], statuses: [] } };
        }
        return { data: { sources: [cleanSrc, subbedSrc], statuses: [] } };
      }
      if (url === '/api/catalog/characters/search') {
        callOrder.push('charSearchFallback');
        return {
          data: {
            characters: [
              { id: 'c1', name: 'Фрирен', role: 'Main', gender: 'female', source: 'Shikimori', aliases: ['Frieren'] },
              { id: 'c2', name: 'Химмель', role: 'Supporting', gender: 'male', source: 'AniList', aliases: ['Himmel'] },
            ],
          },
        };
      }
      if (url === '/api/projects/{id}/casting/workload') {
        return { data: { all_conflicts: [], workloads: [] } };
      }
      return { data: undefined };
    }) as unknown as typeof apiClient.GET);

    vi.spyOn(apiClient, 'PATCH').mockResolvedValue({ data: makeSnapshot() } as never);
    vi.spyOn(apiClient, 'POST').mockImplementation((async (url: string, opts?: { body?: Record<string, unknown> }) => {
      if (url === '/api/projects/{id}/media/attach-url') {
        attachedBodies.push((opts?.body || {}) as { source_site?: string; url?: string });
        return {
          data: {
            id: 'm1',
            project_id: 'proj-test',
            kind: 'online_stream',
            rel_path: String(opts?.body?.url || ''),
            codec_info_json: JSON.stringify({ source_site: opts?.body?.source_site }),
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
                id: 'ch1',
                project_id: 'proj-test',
                name: 'Фрирен',
                role: 'Main',
                gender: 'female',
                color_hex: '#3B82F6',
                muted: false,
                solo: false,
                note: '',
                aliases: ['Frieren'],
              },
              {
                id: 'ch2',
                project_id: 'proj-test',
                name: 'Химмель',
                role: 'Supporting',
                gender: 'male',
                color_hex: '#14B8A6',
                muted: false,
                solo: false,
                note: '',
                aliases: ['Himmel'],
              },
            ],
          },
        };
      }
      if (url === '/api/projects/{id}/catalog/import-best-subtitles') {
        callOrder.push('importSubs');
        return { data: { count: 10, snapshot: makeSnapshot() } };
      }
      return { error: { detail: 'none' } };
    }) as unknown as typeof apiClient.POST);

    await catalogStore.openItemInStudio(makeItem());

    expect(catalogStore.charactersLoading).toBe(false);
    expect(callOrder).toEqual(['charSearchFallback', 'batchChars', 'importSubs']);
    expect(projectStore.activeVideoUrl).toBe('https://kodik-cdn.com/clean.m3u8');
    expect(projectStore.activeVideoSourceSite).toBe('yummyanime.tv');
    expect(catalogStore.episodePrep?.videoStatus).toBe('clean');
    expect(catalogStore.episodePrep?.videoSourceSite).toBe('yummyanime.tv');
    expect(attachedBodies[attachedBodies.length - 1]).toMatchObject({
      url: 'https://kodik-cdn.com/clean.m3u8',
      source_site: 'yummyanime.tv',
    });
  });
});

describe('Episode-scoped character import', () => {
  it('keeps only characters mentioned in the current episode cues', async () => {
    const { filterCharactersByEpisodeCues } = await import('../stores/catalog');
    const chars = [
      { id: 'c1', name: 'Фрирен', aliases: ['Фрирен'], role: 'Main', source: 'AniDB' },
      { id: 'c2', name: 'Химмель', aliases: ['Химмель'], role: 'Main', source: 'AniDB' },
      { id: 'c3', name: 'Золвин', aliases: ['Золвин'], role: 'Supporting', source: 'AniDB' },
    ];
    const cues = [
      { text: 'Фрирен: ну что, Химмель, пойдём?', secondary_text: '' },
      { text: 'Химмель: конечно.', secondary_text: '' },
    ];
    expect(filterCharactersByEpisodeCues(chars, cues).map((c) => c.id)).toEqual(['c1', 'c2']);
    expect(filterCharactersByEpisodeCues(chars, [])).toHaveLength(3);
  });

  it('imports authoritative per-episode IMDb cast without cue filtering', async () => {
    setActivePinia(createPinia());
    const projectStore = useProjectStore();
    const catalogStore = useCatalogStore();
    const snap = makeSnapshot({
      episode: {
        id: 'ep-5',
        project_id: 'proj-test',
        mal_id: 0,
        anilibria_id: 0,
        anidb_id: 0,
        imdb_id: 'tt1234567',
        media_type: 'series',
        season: 1,
        episode_num: 5,
        episode_title: 'Episode 5',
        poster_url: '',
      },
      cues: [{ text: 'Текст серии без имён', secondary_text: '' }] as never,
    });
    projectStore.applySnapshot(snap);

    vi.spyOn(apiClient, 'GET').mockResolvedValue({
      data: {
        characters: [
          { id: 'guest-1', name: 'Гость SE05', role: 'Supporting', gender: 'female', aliases: [], source: 'TVmaze' },
          { id: 'guest-2', name: 'Гость SE05B', role: 'Supporting', gender: 'male', aliases: [], source: 'TVmaze' },
        ],
        source: 'imdb-cast-episode',
      },
    } as never);
    const batch = vi.spyOn(projectStore, 'batchCreateCharacters').mockResolvedValue([] as never);

    const added = await catalogStore.pullCharactersForCurrentProject();

    expect(batch).toHaveBeenCalledTimes(1);
    expect(batch.mock.calls[0][0].map((c) => c.name)).toEqual(['Гость SE05', 'Гость SE05B']);
    expect(added).toBeGreaterThanOrEqual(0);
  });

  it('falls back to main title cast when cue-text filtering finds zero matches', async () => {
    setActivePinia(createPinia());
    const projectStore = useProjectStore();
    const catalogStore = useCatalogStore();
    const snap = makeSnapshot({
      episode: {
        id: 'ep-1',
        project_id: 'proj-test',
        mal_id: 52991,
        anilibria_id: 0,
        anidb_id: 0,
        imdb_id: '',
        media_type: 'anime',
        season: 1,
        episode_num: 1,
        episode_title: 'Episode 1',
        poster_url: '',
      },
      cues: [{ text: 'Просто реплика без имён', secondary_text: '' }] as never,
    });
    projectStore.applySnapshot(snap);

    vi.spyOn(apiClient, 'GET').mockResolvedValue({
      data: {
        characters: [{ id: 'c1', name: 'Фрирен', role: 'Main', gender: 'female', aliases: [], source: 'Shikimori' }],
        source: 'shikimori',
      },
    } as never);
    const batch = vi.spyOn(projectStore, 'batchCreateCharacters').mockResolvedValue([] as never);

    await catalogStore.pullCharactersForCurrentProject();

    expect(batch).toHaveBeenCalledTimes(1);
    expect(batch.mock.calls[0][0].map((c) => c.name)).toEqual(['Фрирен']);
  });

  it('deduplicates by name/alias and prioritizes characters with avatars', async () => {
    const { dedupeAndRankCharacters } = await import('../stores/catalog');
    const chars = [
      { id: 'a', name: 'Фрирен', aliases: ['Frieren'], role: 'Supporting', avatar: '' },
      { id: 'b', name: 'Фрёрен', aliases: ['Frieren'], role: 'Main', avatar: 'https://img/frieren.jpg' },
      { id: 'c', name: 'Химмель', aliases: ['Himmel'], role: 'Supporting', avatar: '' },
    ];
    const out = dedupeAndRankCharacters(chars);
    expect(out).toHaveLength(2);
    expect(out[0].name).toBe('Фрирен');
    expect(out[0].avatar).toContain('frieren.jpg');
    expect(out[0].role).toBe('Main');
    expect(out[1].name).toBe('Химмель');
  });
});

describe('Episode-scoped casting', () => {
  it('excludes whole-title characters with no cues in the current episode', async () => {
    const { charactersInCurrentEpisode } = await import('../stores/project');
    const snap = makeSnapshot({
      characters: [
        {
          id: 'in',
          project_id: 'proj-test',
          name: 'В серии',
          role: 'Main',
          gender: 'neutral',
          color_hex: '#fff',
          muted: false,
          solo: false,
          note: '',
          aliases: [],
          avatar_url: '',
        },
        {
          id: 'out',
          project_id: 'proj-test',
          name: 'Вне серии',
          role: 'Supporting',
          gender: 'neutral',
          color_hex: '#000',
          muted: false,
          solo: false,
          note: '',
          aliases: [],
          avatar_url: '',
        },
      ],
      cues: [{ id: 'cue-1', character_id: 'in', text: 'Реплика', secondary_text: '' }] as never,
    });
    expect(charactersInCurrentEpisode(snap).map((ch) => ch.id)).toEqual(['in']);
  });

  it('matches Cyrillic character names to Latin cast portraits and localizes character roles', async () => {
    const { findIllustratedAvatarMatch } = await import('../stores/catalog/characterMatching');
    const { formatCharacterRole } = await import('../utils/studioConstants');

    const pool = [
      {
        id: '1',
        name: 'Qual',
        role: 'Supporting',
        gender: 'male',
        aliases: [],
        avatar: 'https://img/qual.jpg',
        source: 'AniList',
      },
      {
        id: '2',
        name: 'Himmel',
        role: 'Main',
        gender: 'male',
        aliases: [],
        avatar: 'https://img/himmel.jpg',
        source: 'AniList',
      },
      {
        id: '3',
        name: 'Stark',
        role: 'Main',
        gender: 'male',
        aliases: [],
        avatar: 'https://img/stark.jpg',
        source: 'AniList',
      },
    ];

    expect(findIllustratedAvatarMatch({ name: 'Кваль' }, pool)?.id).toBe('1');
    expect(findIllustratedAvatarMatch({ name: 'Химмель' }, pool)?.id).toBe('2');
    expect(findIllustratedAvatarMatch({ name: 'Штарк' }, pool)?.id).toBe('3');

    expect(formatCharacterRole('Main')).toBe('Главный');
    expect(formatCharacterRole('Supporting')).toBe('Второстепенный');
    expect(formatCharacterRole('Background')).toBe('Эпизодический');
  });
});

describe('Player episode switching helpers', () => {
  it('computes adjacent episodes across seasons and respects boundaries', async () => {
    const projectStore = useProjectStore();
    const catalogStore = useCatalogStore();

    projectStore.applySnapshot(
      makeSnapshot({
        episode: {
          id: 'ep-1',
          project_id: 'proj-test',
          mal_id: 52991,
          anilibria_id: 0,
          anidb_id: 0,
          imdb_id: '',
          media_type: 'anime',
          season: 1,
          episode_num: 1,
          episode_title: 'Ep 1',
          poster_url: '',
        },
      })
    );

    catalogStore.details = {
      item: makeItem({ episodes_count: 3 }),
      characters: [],
      episodes: [
        { season: 1, number: 1, title: 'Первая' },
        { season: 1, number: 2, title: 'Вторая' },
        { season: 2, number: 1, title: 'Новый сезон' },
      ],
    };

    expect(catalogStore.getAdjacentEpisode(-1)).toBeNull();
    expect(catalogStore.getAdjacentEpisode(1)).toEqual({ season: 1, number: 2, title: 'Вторая' });

    projectStore.applySnapshot(
      makeSnapshot({
        episode: {
          id: 'ep-2',
          project_id: 'proj-test',
          mal_id: 52991,
          anilibria_id: 0,
          anidb_id: 0,
          imdb_id: '',
          media_type: 'anime',
          season: 1,
          episode_num: 2,
          episode_title: 'Вторая',
          poster_url: '',
        },
      })
    );
    expect(catalogStore.getAdjacentEpisode(-1)).toEqual({ season: 1, number: 1, title: 'Первая' });
    expect(catalogStore.getAdjacentEpisode(1)).toEqual({ season: 2, number: 1, title: 'Новый сезон' });

    projectStore.applySnapshot(
      makeSnapshot({
        episode: {
          id: 'ep-s2',
          project_id: 'proj-test',
          mal_id: 52991,
          anilibria_id: 0,
          anidb_id: 0,
          imdb_id: '',
          media_type: 'anime',
          season: 2,
          episode_num: 1,
          episode_title: 'Новый сезон',
          poster_url: '',
        },
      })
    );
    expect(catalogStore.getAdjacentEpisode(-1)).toEqual({ season: 1, number: 2, title: 'Вторая' });
    expect(catalogStore.getAdjacentEpisode(1)).toBeNull();
  });

  it('falls back to snapshot metadata when catalog details are absent and hides for movies', async () => {
    const projectStore = useProjectStore();
    const catalogStore = useCatalogStore();

    catalogStore.details = null;
    projectStore.applySnapshot(
      makeSnapshot({
        episode: {
          id: 'ep-3',
          project_id: 'proj-test',
          mal_id: 52991,
          anilibria_id: 0,
          anidb_id: 0,
          imdb_id: '',
          media_type: 'anime',
          season: 1,
          episode_num: 3,
          episode_title: 'Ep 3',
          poster_url: '',
        },
      })
    );

    expect(catalogStore.getAdjacentEpisode(-1)).toEqual({ season: 1, number: 2, title: 'Серия 2' });
    expect(catalogStore.getAdjacentEpisode(1)).toEqual({ season: 1, number: 4, title: 'Серия 4' });

    projectStore.applySnapshot(
      makeSnapshot({
        episode: {
          id: 'ep-movie',
          project_id: 'proj-test',
          mal_id: 52991,
          anilibria_id: 0,
          anidb_id: 0,
          imdb_id: '',
          media_type: 'movie',
          season: 0,
          episode_num: 0,
          episode_title: 'Movie',
          poster_url: '',
        },
      })
    );
    expect(catalogStore.getAdjacentEpisode(-1)).toBeNull();
    expect(catalogStore.getAdjacentEpisode(1)).toBeNull();
  });
});

describe('Stale metadata reset and Cyrillic episode cue matching', () => {
  it('clears stale mal_id/anidb_id/imdb_id/anilibria_id when opening another title', async () => {
    setActivePinia(createPinia());
    const projectStore = useProjectStore();
    const catalogStore = useCatalogStore();

    projectStore.applySnapshot(
      makeSnapshot({
        episode: {
          id: 'ep-frieren',
          project_id: 'proj-test',
          mal_id: 52991,
          anilibria_id: 9500,
          anidb_id: 17617,
          imdb_id: 'tt22248376',
          media_type: 'anime',
          season: 1,
          episode_num: 1,
          episode_title: 'Ep 1',
          poster_url: 'https://img/old.jpg',
        },
      })
    );

    const updateMetaSpy = vi.spyOn(projectStore, 'updateProjectMeta').mockResolvedValue(undefined);
    vi.spyOn(projectStore, 'batchCreateCharacters').mockResolvedValue([] as never);
    vi.spyOn(projectStore, 'importBestSubtitles').mockResolvedValue({ count: 0 } as never);
    vi.spyOn(apiClient, 'GET').mockResolvedValue({ data: undefined, error: new Error('stub') } as never);

    const nextItem = makeItem({
      id: 'kitsu:49000',
      title_ru: 'Ночь дурака',
      title_en: 'Fool Night',
      mal_id: 0,
      imdb_id: '',
      anilibria_id: 0,
      anidb_id: 0,
      poster: '',
    });

    await catalogStore.openItemInStudio(nextItem, {
      season: 1,
      episodeNum: 4,
      existingDetails: {
        item: nextItem,
        characters: [{ id: 'c1', name: 'Ё Кунибэ', role: 'Main', aliases: [] }],
        episodes: [{ season: 1, number: 4, title: 'Серия 4' }],
      },
      preferredVideo: {
        id: 'v1',
        provider: 'test',
        source_label: 'Test',
        title: 'Fool Night - 04',
        stream_url: 'https://example.com/fn04.m3u8',
        stream_type: 'hls',
        quality: '1080p',
        is_original_audio: true,
        has_russian_dub: false,
        has_subtitles: false,
        proxy_required: false,
        score: 90,
      },
    });

    expect(updateMetaSpy).toHaveBeenCalledWith(
      expect.objectContaining({
        title_ru: 'Ночь дурака',
        mal_id: 0,
        imdb_id: '',
        anilibria_id: 0,
        anidb_id: 0,
        poster_url: '',
      })
    );
  });

  it('matches Cyrillic inflections, stress marks, and Polivanov/Hepburn spelling in episode cues', async () => {
    const { filterCharactersByEpisodeCues } = await import('../stores/catalog/characterMatching');
    const chars = [
      { id: 'c-kamiya', name: 'Тосиро Камия', role: 'Main', gender: 'male', aliases: [], source: 'AniDB' },
      { id: 'c-mine', name: 'Минэ Яцука', role: 'Supporting', gender: 'female', aliases: [], source: 'AniDB' },
      { id: 'c-akira', name: 'Акира Яцука', role: 'Supporting', gender: 'male', aliases: [], source: 'AniDB' },
    ];
    const cues = [{ text: 'Послушай, Тоширо, документы Камии уже у Минэ́.', secondary_text: '' }];
    expect(filterCharactersByEpisodeCues(chars, cues).map((c) => c.id)).toEqual(['c-kamiya', 'c-mine']);
  });

  it('skips generic speakers and passes skip_fanart=true during enrichMissingCharacterAvatars', async () => {
    setActivePinia(createPinia());
    const projectStore = useProjectStore();
    const catalogStore = useCatalogStore();

    projectStore.applySnapshot(
      makeSnapshot({
        episode: {
          id: 'ep-1',
          project_id: 'proj-test',
          mal_id: 52991,
          anilibria_id: 0,
          anidb_id: 0,
          imdb_id: '',
          media_type: 'anime',
          season: 1,
          episode_num: 1,
          episode_title: 'Ep 1',
          poster_url: '',
        },
        characters: [
          {
            id: 'c-gen',
            project_id: 'proj-test',
            name: 'Стражник 1',
            role: 'Supporting',
            gender: 'male',
            color_hex: '#111111',
            muted: false,
            solo: false,
            note: '',
            avatar_url: '',
            aliases: [],
          },
          {
            id: 'c-hero',
            project_id: 'proj-test',
            name: 'Frieren',
            role: 'Main',
            gender: 'female',
            color_hex: '#222222',
            muted: false,
            solo: false,
            note: '',
            avatar_url: '',
            aliases: [],
          },
        ],
      })
    );

    const queries: Array<Record<string, unknown>> = [];
    vi.spyOn(apiClient, 'GET').mockImplementation((async (
      _url: string,
      opts?: { params?: { query?: Record<string, unknown> } }
    ) => {
      if (opts?.params?.query) queries.push(opts.params.query);
      return { data: { characters: [] } };
    }) as unknown as typeof apiClient.GET);

    await catalogStore.enrichMissingCharacterAvatars();

    expect(queries.length).toBeGreaterThanOrEqual(2);
    expect(queries.every((q) => q.skip_fanart === true)).toBe(true);
    expect(queries.some((q) => String(q.q || '').includes('Стражник'))).toBe(false);
  });

  it('passes skip_check=true on openItemInStudio video discovery', async () => {
    setActivePinia(createPinia());
    const projectStore = useProjectStore();
    const catalogStore = useCatalogStore();
    projectStore.applySnapshot(makeSnapshot());

    const videoQueries: Array<Record<string, unknown>> = [];
    vi.spyOn(apiClient, 'GET').mockImplementation((async (
      url: string,
      opts?: { params?: { query?: Record<string, unknown> } }
    ) => {
      if (url === '/api/catalog/videos') {
        videoQueries.push(opts?.params?.query || {});
        return { data: { sources: [makeSource()], statuses: [] } };
      }
      if (url === '/api/catalog/details') {
        return {
          data: {
            item: makeItem(),
            characters: [{ id: 'ch-1', name: 'Frieren', role: 'Main', aliases: [] }],
            episodes: [{ number: 1, title: 'Ep 1' }],
          },
        };
      }
      return { data: undefined };
    }) as unknown as typeof apiClient.GET);
    vi.spyOn(projectStore, 'updateProjectMeta').mockResolvedValue(undefined);
    vi.spyOn(projectStore, 'batchCreateCharacters').mockResolvedValue([] as never);
    vi.spyOn(projectStore, 'importBestSubtitles').mockResolvedValue({ count: 0 } as never);
    vi.spyOn(projectStore, 'persistOnlineVideoSource').mockResolvedValue(undefined);

    await catalogStore.openItemInStudio(makeItem());
    expect(videoQueries.length).toBeGreaterThanOrEqual(1);
    expect(videoQueries[0].skip_check).toBe(true);
  });

  it('prefers YummyAnime original-audio streams by default across helpers and openItemInStudio', async () => {
    const { defaultVideoPriority, isYummyOriginalVideo, pickDefaultVideoIndex } =
      await import('../stores/catalog/mediaHelpers');

    const anisubClean = makeSource({
      id: 'anisub-clean',
      provider: 'anisubtv',
      source_site: 'anisub.tv',
      stream_url: 'https://anisub.watchflix.tech/ep1.mp4',
      stream_type: 'mp4',
      quality: '1080p',
      has_subtitles: false,
      subtitle_mode: 'none',
    });
    const yummySubbed = makeSource({
      id: 'yummy-sub',
      provider: 'ru_yummyanime',
      source_site: 'ru.yummyani.me',
      stream_url: 'https://old.tut-video.net/ep1.mpd',
      stream_type: 'hls',
      quality: '1080p',
      has_subtitles: true,
      subtitle_mode: 'ru',
    });
    const yummyClean = makeSource({
      id: 'yummy-clean',
      provider: 'yummyanime_tv',
      source_site: 'yummyanime.tv',
      stream_url: 'https://kodik-cdn.com/clean.m3u8',
      stream_type: 'hls',
      quality: '720p',
      has_subtitles: false,
      subtitle_mode: 'none',
    });
    const yummyUnavailable = makeSource({
      ...yummyClean,
      id: 'yummy-unavail',
      availability: 'unavailable',
    });

    expect(isYummyOriginalVideo(anisubClean)).toBe(false);
    expect(isYummyOriginalVideo(yummySubbed)).toBe(true);
    expect(defaultVideoPriority(yummyClean)).toBe(0);
    expect(defaultVideoPriority(yummySubbed)).toBe(1);
    expect(defaultVideoPriority(anisubClean)).toBe(2);
    expect(pickDefaultVideoIndex([anisubClean, yummySubbed])).toBe(1);
    expect(pickDefaultVideoIndex([yummySubbed, yummyClean])).toBe(1);
    expect(pickDefaultVideoIndex([yummyUnavailable, anisubClean, yummySubbed])).toBe(2);

    // 1. Picks YummyAnime original even when anisub.tv clean appears first.
    setActivePinia(createPinia());
    let projectStore = useProjectStore();
    let catalogStore = useCatalogStore();
    projectStore.applySnapshot(makeSnapshot());

    vi.spyOn(apiClient, 'GET').mockImplementation((async (url: string) => {
      if (url === '/api/catalog/videos') {
        return { data: { sources: [anisubClean, yummySubbed], statuses: [] } };
      }
      if (url === '/api/catalog/details') {
        return {
          data: {
            item: makeItem(),
            characters: [{ id: 'ch-1', name: 'Frieren', role: 'Main', aliases: [] }],
            episodes: [{ number: 1, title: 'Ep 1' }],
          },
        };
      }
      return { data: undefined };
    }) as unknown as typeof apiClient.GET);
    vi.spyOn(projectStore, 'updateProjectMeta').mockResolvedValue(undefined);
    vi.spyOn(projectStore, 'batchCreateCharacters').mockResolvedValue([] as never);
    vi.spyOn(projectStore, 'importBestSubtitles').mockResolvedValue({ count: 0 } as never);
    vi.spyOn(projectStore, 'persistOnlineVideoSource').mockImplementation(async (url, kind, label, proxy, _d, site) => {
      projectStore.setOnlineVideoSource(url, kind, label, proxy, site);
    });

    await catalogStore.openItemInStudio(makeItem());
    expect(projectStore.activeVideoUrl).toBe(yummySubbed.stream_url);
    expect(projectStore.activeVideoSourceSite).toBe('ru.yummyani.me');

    // 2. Upgrades initial anisub.tv clean to YummyAnime original (even with RU subs) after details enrichment.
    vi.restoreAllMocks();
    setActivePinia(createPinia());
    projectStore = useProjectStore();
    catalogStore = useCatalogStore();
    projectStore.applySnapshot(makeSnapshot());

    let upgradeVideoCalls = 0;
    vi.spyOn(apiClient, 'GET').mockImplementation((async (url: string) => {
      if (url === '/api/catalog/videos') {
        upgradeVideoCalls++;
        if (upgradeVideoCalls === 1) {
          return { data: { sources: [anisubClean], statuses: [] } };
        }
        return { data: { sources: [yummySubbed, anisubClean], statuses: [] } };
      }
      if (url === '/api/catalog/details') {
        return {
          data: {
            item: makeItem({ title_romaji: 'Sousou no Frieren' }),
            characters: [{ id: 'ch-1', name: 'Frieren', role: 'Main', aliases: [] }],
            episodes: [{ number: 1, title: 'Ep 1' }],
          },
        };
      }
      return { data: undefined };
    }) as unknown as typeof apiClient.GET);
    vi.spyOn(projectStore, 'updateProjectMeta').mockResolvedValue(undefined);
    vi.spyOn(projectStore, 'batchCreateCharacters').mockResolvedValue([] as never);
    vi.spyOn(projectStore, 'importBestSubtitles').mockResolvedValue({ count: 0 } as never);
    vi.spyOn(projectStore, 'persistOnlineVideoSource').mockImplementation(async (url, kind, label, proxy, _d, site) => {
      projectStore.setOnlineVideoSource(url, kind, label, proxy, site);
    });

    await catalogStore.openItemInStudio(makeItem());
    expect(upgradeVideoCalls).toBe(2);
    expect(projectStore.activeVideoUrl).toBe(yummySubbed.stream_url);
    expect(projectStore.activeVideoSourceSite).toBe('ru.yummyani.me');

    // 3. Does not downgrade YummyAnime original (RU subs) to anisub.tv clean and skips redundant re-fetch
    // when mal_id and title_ru were already known.
    vi.restoreAllMocks();
    setActivePinia(createPinia());
    projectStore = useProjectStore();
    catalogStore = useCatalogStore();
    projectStore.applySnapshot(makeSnapshot());

    let noDowngradeCalls = 0;
    vi.spyOn(apiClient, 'GET').mockImplementation((async (url: string) => {
      if (url === '/api/catalog/videos') {
        noDowngradeCalls++;
        if (noDowngradeCalls === 1) {
          return { data: { sources: [yummySubbed], statuses: [] } };
        }
        return { data: { sources: [anisubClean], statuses: [] } };
      }
      if (url === '/api/catalog/details') {
        return {
          data: {
            item: makeItem({ title_romaji: 'Sousou no Frieren' }),
            characters: [{ id: 'ch-1', name: 'Frieren', role: 'Main', aliases: [] }],
            episodes: [{ number: 1, title: 'Ep 1' }],
          },
        };
      }
      return { data: undefined };
    }) as unknown as typeof apiClient.GET);
    vi.spyOn(projectStore, 'updateProjectMeta').mockResolvedValue(undefined);
    vi.spyOn(projectStore, 'batchCreateCharacters').mockResolvedValue([] as never);
    vi.spyOn(projectStore, 'importBestSubtitles').mockResolvedValue({ count: 0 } as never);
    vi.spyOn(projectStore, 'persistOnlineVideoSource').mockImplementation(async (url, kind, label, proxy, _d, site) => {
      projectStore.setOnlineVideoSource(url, kind, label, proxy, site);
    });

    await catalogStore.openItemInStudio(makeItem());
    expect(noDowngradeCalls).toBe(1);
    expect(projectStore.activeVideoUrl).toBe(yummySubbed.stream_url);
    expect(projectStore.activeVideoSourceSite).toBe('ru.yummyani.me');
  });
});
