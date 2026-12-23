import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createPinia, setActivePinia } from 'pinia';
import { apiClient, type KPMirrorItem, type ProjectSnapshotDTO } from '../api/client';
import { useCatalogStore } from '../stores/catalog';
import { useProjectStore } from '../stores/project';

const mirrorItem: KPMirrorItem = {
  id: '5450038',
  title: 'Матрица',
  title_en: 'The Matrix',
  year: 1999,
  type: 'movie',
  mirror: 'kinokino.win',
  url: 'https://kinokino.win/film/5450038/',
  source: 'popular',
};

const snapshot: ProjectSnapshotDTO = {
  project: {
    id: 'proj-kp',
    slug: 'kp-test',
    folder_name: 'kp_test_123',
    title_ru: 'Тест',
    title_en: 'Test',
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
};

describe('Kinopoisk mirrors catalog function', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('searches mirrors, resolves clean original streams + subtitle files, and sends them to the studio', async () => {
    const catalog = useCatalogStore();
    const project = useProjectStore();
    project.applySnapshot(snapshot);
    const persistSpy = vi.spyOn(project, 'persistOnlineVideoSource').mockResolvedValue();

    vi.spyOn(apiClient, 'GET').mockImplementation((async (url: string) => {
      if (url === '/api/catalog/kinopoisk/search') {
        return {
          data: {
            mirrors: ['kinokino.win', 'ggpoisk.ru', 'kinopoisk.cx', 'kinopoisk.vip'],
            items: [mirrorItem],
            statuses: [{ provider: 'kinokino.win', ok: true, cached: false, latency_ms: 12, count: 1 }],
          },
        };
      }
      if (url === '/api/catalog/kinopoisk/streams') {
        return {
          data: {
            sources: [
              {
                id: 'kp-5450038-Collaps-0',
                title: 'Матрица',
                provider: 'kinopoisk_mirror',
                source_site: 'kinokino.win',
                source_label: 'Collaps · Оригинальный',
                stream_url: 'https://cdn.kp.test/movie/master.m3u8',
                stream_type: 'hls',
                quality: '1080p',
                audio_type: 'original',
                subtitle_mode: 'none',
                is_original_audio: true,
                has_russian_dub: false,
                has_subtitles: true,
                proxy_required: true,
                score: 280,
                tracks: [],
              },
            ],
            subtitles: [
              {
                id: 'kp-sub-1',
                lang: 'ru',
                lang_label: 'Русский (RU)',
                url: 'https://cdn.kp.test/movie/ru.vtt',
                filename: 'Матрица · CollapsVTT',
                source: 'kinopoisk_mirror',
                format: 'VTT',
              },
            ],
            players: [
              {
                type: 'Collaps',
                translation: 'Оригинальный',
                embed_url: 'https://api.datavex.ws/embed/movie/1',
                source_site: 'kinokino.win',
              },
            ],
            statuses: [],
          },
        };
      }
      return { data: undefined };
    }) as unknown as typeof apiClient.GET);

    await catalog.searchKinopoiskMirrors('Матрица');
    expect(catalog.kpItems).toHaveLength(1);
    expect(catalog.kpMirrors).toContain('kinopoisk.vip');
    expect(catalog.kpStatuses[0]?.ok).toBe(true);

    await catalog.inspectKinopoiskMirror(mirrorItem);
    expect(catalog.kpStreams).toHaveLength(1);
    expect(catalog.kpStreams[0].proxied_url).toBe(
      '/api/proxy/media?url=https%3A%2F%2Fcdn.kp.test%2Fmovie%2Fmaster.m3u8&mode=stream'
    );
    expect(catalog.kpStreams[0].is_original_audio).toBe(true);
    expect(catalog.kpSubtitles[0].lang).toBe('ru');

    await catalog.playKinopoiskMirrorSource(catalog.kpStreams[0]);
    expect(persistSpy).toHaveBeenCalledWith(
      catalog.kpStreams[0].proxied_url,
      'hls',
      'Collaps · Оригинальный',
      true,
      undefined,
      'kinokino.win'
    );
    expect(project.catalogVideoSources).toHaveLength(1);
  });

  it('imports a mirror subtitle file through the allowlisted import endpoint', async () => {
    const catalog = useCatalogStore();
    const project = useProjectStore();
    project.applySnapshot(snapshot);
    const importSpy = vi.spyOn(project, 'importSubtitlesFromUrl').mockResolvedValue(true);

    vi.spyOn(apiClient, 'GET').mockResolvedValue({ data: undefined } as never);
    await catalog.importKinopoiskMirrorSubtitles({
      id: 'kp-sub-1',
      lang: 'ru',
      lang_label: 'Русский (RU)',
      url: 'https://cdn.kp.test/movie/ru.vtt',
      filename: 'ru.vtt',
      source: 'kinopoisk_mirror',
      format: 'VTT',
    });
    expect(importSpy).toHaveBeenCalledWith('https://cdn.kp.test/movie/ru.vtt', false);
  });
});
