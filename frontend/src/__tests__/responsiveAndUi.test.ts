import { createApp, nextTick } from 'vue';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { apiClient, type CueDTO, type ProjectSnapshotDTO } from '../api/client';
import CatalogView from '../components/CatalogView.vue';
import EditorWorkspace from '../components/EditorWorkspace.vue';
import ActorWorkloadPanel from '../components/casting/ActorWorkloadPanel.vue';
import RoleAssignmentList from '../components/casting/RoleAssignmentList.vue';
import EpisodeDetailsPane from '../components/catalog/EpisodeDetailsPane.vue';
import SubtitleOverlay from '../components/video/SubtitleOverlay.vue';
import {
  drawTimelineCanvas,
  getTimelineLabelWidth,
  type TimelineRenderState,
} from '../components/timeline/timelineRenderer';
import BaseModal from '../components/ui/BaseModal.vue';
import { useCatalogStore } from '../stores/catalog';
import { useProjectStore } from '../stores/project';

function makeSnapshot(cues: CueDTO[] = []): ProjectSnapshotDTO {
  return {
    project: {
      id: 'proj-1',
      slug: 'test',
      folder_name: 'test_1',
      title_ru: 'Тест',
      title_en: 'Test',
      fps_num: 24000,
      fps_den: 1001,
      duration_ms: 90_000,
      created_at: 1000,
      updated_at: 1000,
    },
    media_assets: [],
    actors: [],
    characters: [
      {
        id: 'char-1',
        project_id: 'proj-1',
        name: 'Spike',
        role: 'Main',
        gender: 'male',
        color_hex: '#F59E0B',
        muted: false,
        solo: false,
        note: '',
        avatar_url: '',
        aliases: [],
      },
    ],
    cues,
    audio_tracks: [],
    subtitle_styles: [],
    render_jobs: [],
    fonts: [],
  };
}

describe('Responsive timeline, modal, catalog master-detail & cue CRUD regressions', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
  });

  afterEach(() => {
    vi.restoreAllMocks();
    document.body.innerHTML = '';
  });

  it('scales timeline lane label width across mobile/tablet/desktop and draws narrow canvas at >=280px', () => {
    expect(getTimelineLabelWidth(375)).toBe(104);
    expect(getTimelineLabelWidth(640)).toBe(132);
    expect(getTimelineLabelWidth(1280)).toBe(176);

    const fillRect = vi.fn<(x: number, y: number, w: number, h: number) => void>();
    const fakeCtx = {
      setTransform: vi.fn<() => void>(),
      fillRect,
      beginPath: vi.fn<() => void>(),
      moveTo: vi.fn<(x: number, y: number) => void>(),
      lineTo: vi.fn<(x: number, y: number) => void>(),
      stroke: vi.fn<() => void>(),
      fillText: vi.fn<(text: string, x: number, y: number) => void>(),
      save: vi.fn<() => void>(),
      rect: vi.fn<(x: number, y: number, w: number, h: number) => void>(),
      clip: vi.fn<() => void>(),
      restore: vi.fn<() => void>(),
      strokeRect: vi.fn<(x: number, y: number, w: number, h: number) => void>(),
      fillStyle: '',
      strokeStyle: '',
      font: '',
      lineWidth: 1,
      globalAlpha: 1,
    } as unknown as CanvasRenderingContext2D;

    const canvas = {
      width: 0,
      height: 0,
      style: { width: '', height: '' },
      getContext: () => fakeCtx,
    } as unknown as HTMLCanvasElement;

    const state: TimelineRenderState = {
      mode: 'characters',
      lanes: [
        {
          id: 'char-1',
          label: 'Spike Spiegel Long Name',
          sub: 'Не назначен',
          color: '#F59E0B',
          muted: false,
          solo: false,
          kind: 'char',
        },
      ],
      sortedCues: [],
      charToActor: new Map(),
      audioTracks: [],
      peaksCache: {},
      hasSnapshot: true,
      selectedCueId: null,
      currentTimeSec: 0,
      zoomPxPerSec: 36,
      scrollStartSec: 0,
      showWaveform: true,
      dragState: null,
    };

    drawTimelineCanvas(canvas, 360, 152, state);
    expect(canvas.style.width).toBe('360px');
    expect(fillRect).toHaveBeenCalledWith(0, 24, 104, 128);
  });

  it('creates, duplicates, and deletes cues while preserving active video stream', async () => {
    const projectStore = useProjectStore();
    const initialCue: CueDTO = {
      id: 'cue-1',
      project_id: 'proj-1',
      character_id: 'char-1',
      start_ms: 1000,
      end_ms: 2500,
      text: 'Привет',
      secondary_text: 'Hello',
      status: 'pending',
      active_take_id: '',
      review_note: '',
      sort_order: 1,
      takes: [],
    };
    projectStore.applySnapshot(makeSnapshot([initialCue]));
    projectStore.setOnlineVideoSource('https://cdn.example/video.m3u8', 'hls', 'Test Stream', false);

    let cuesState: CueDTO[] = [initialCue];
    let createdCounter = 1;

    vi.spyOn(apiClient, 'POST').mockImplementation((async (
      _path: string,
      opts?: { body?: Record<string, unknown> }
    ) => {
      createdCounter += 1;
      const body = opts?.body || {};
      const newCue: CueDTO = {
        id: `cue-${createdCounter}`,
        project_id: 'proj-1',
        character_id: String(body.character_id || 'char-1'),
        start_ms: Number(body.start_ms ?? 0),
        end_ms: Number(body.end_ms ?? 2500),
        text: String(body.text || 'Новая реплика'),
        secondary_text: typeof body.secondary_text === 'string' ? body.secondary_text : '',
        status: 'pending',
        active_take_id: '',
        review_note: '',
        sort_order: createdCounter,
        takes: [],
      };
      cuesState = [...cuesState, newCue];
      return { data: newCue } as never;
    }) as never);

    vi.spyOn(apiClient, 'DELETE').mockImplementation((async (
      _path: string,
      opts?: { params?: { path?: { cueId?: string } } }
    ) => {
      const targetId = opts?.params?.path?.cueId;
      cuesState = cuesState.filter((c) => c.id !== targetId);
      return { data: { deleted: true } } as never;
    }) as never);

    vi.spyOn(apiClient, 'GET').mockImplementation((async (path: string) => {
      if (path === '/api/projects/{id}') {
        return { data: makeSnapshot(cuesState) } as never;
      }
      return { data: { workloads: [], all_conflicts: [] } } as never;
    }) as never);

    const created = await projectStore.createCueAt(4200);
    expect(created?.id).toBe('cue-2');
    expect(projectStore.selectedCueId).toBe('cue-2');
    expect(projectStore.activeVideoUrl).toBe('https://cdn.example/video.m3u8');

    const dup = await projectStore.duplicateCue('cue-1');
    expect(dup?.id).toBe('cue-3');
    expect(dup?.start_ms).toBe(2600);
    expect(dup?.text).toBe('Привет');
    expect(projectStore.activeVideoUrl).toBe('https://cdn.example/video.m3u8');

    const deleted = await projectStore.deleteCue('cue-3');
    expect(deleted).toBe(true);
    expect(projectStore.selectedCueId).toBeNull();
    expect(projectStore.snapshot?.cues.map((c) => c.id)).toEqual(['cue-1', 'cue-2']);
    expect(projectStore.activeVideoUrl).toBe('https://cdn.example/video.m3u8');
  });

  it('renders BaseModal with dialog semantics and closes on Escape and backdrop click', async () => {
    const onClose = vi.fn<() => void>();
    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);

    const app = createApp(BaseModal, {
      open: true,
      title: 'Тестовое окно',
      onClose,
    });
    app.mount(mountEl);
    await nextTick();

    const dialog = document.body.querySelector('[role="dialog"]');
    expect(dialog).not.toBeNull();
    expect(dialog?.getAttribute('aria-modal')).toBe('true');

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    expect(onClose).toHaveBeenCalledTimes(1);

    const backdrop = dialog?.parentElement;
    backdrop?.dispatchEvent(new MouseEvent('click', { bubbles: false }));
    expect(onClose).toHaveBeenCalledTimes(2);

    app.unmount();
  });

  it('switches CatalogView full-width list and details panes on inspect and returns on back click', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const catalogStore = useCatalogStore();
    catalogStore.hasSearched = true;
    catalogStore.recommendationsLoaded = true;
    catalogStore.items = [
      {
        id: 'shikimori:1',
        provider: 'shikimori',
        mal_id: 1,
        title_en: 'Cowboy Bebop',
        title_ru: 'Ковбой Бибоп',
        type: 'anime',
        episodes_count: 26,
      },
    ];
    catalogStore.statuses = [
      { provider: 'shikimori', ok: true, cached: false, latency_ms: 120, count: 1 },
      { provider: 'jikan', ok: false, cached: false, latency_ms: 500, count: 0 },
    ];
    vi.spyOn(catalogStore, 'inspectItem').mockResolvedValue();

    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
    const app = createApp(CatalogView);
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    const listPane = mountEl.querySelector('[data-testid="catalog-list-pane"]');
    const detailsPane = mountEl.querySelector('[data-testid="catalog-details-pane"]');
    expect(listPane?.className).toContain('lg:col-span-12');
    expect(detailsPane?.className).toContain('hidden');
    expect(mountEl.textContent).not.toContain('shikimori · 1');
    expect(mountEl.textContent).not.toContain('jikan · 0');

    const itemBtn = mountEl.querySelector(
      'button[title="Открыть серии, потоки и персонажей"]'
    ) as HTMLButtonElement | null;
    expect(itemBtn).not.toBeNull();

    itemBtn?.click();
    await nextTick();
    expect(listPane?.className).toContain('hidden');
    expect(detailsPane?.className).toContain('flex');
    expect(detailsPane?.className).toContain('lg:col-span-12');

    const backBtn = Array.from(mountEl.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('К общему каталогу')
    );
    expect(backBtn).toBeTruthy();
    backBtn?.click();
    await nextTick();
    expect(listPane?.className).toContain('flex');
    expect(listPane?.className).toContain('lg:col-span-12');
    expect(detailsPane?.className).toContain('hidden');

    app.unmount();
  });

  it('loads seasonal recommendations ribbon, filters by season pill, and opens title details on click', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const catalogStore = useCatalogStore();
    catalogStore.hasSearched = true;
    vi.spyOn(apiClient, 'GET').mockImplementation((async (path: string) => {
      if (path === '/api/catalog/recommendations') {
        return {
          data: {
            seasons: [
              { key: 'summer_2026', label: 'Лето 2026', year: 2026, name: 'summer' },
              { key: 'spring_2026', label: 'Весна 2026', year: 2026, name: 'spring' },
              { key: 'winter_2026', label: 'Зима 2026', year: 2026, name: 'winter' },
            ],
            items: [
              {
                id: 'shikimori:61316',
                provider: 'shikimori',
                mal_id: 61316,
                title_en: 'Re:Zero 4',
                title_ru: 'Re:Zero 4',
                type: 'anime',
                episodes_count: 19,
                score: '9.04',
                season_key: 'spring_2026',
                season_label: 'Весна 2026',
              },
              {
                id: 'shikimori:59978',
                provider: 'shikimori',
                mal_id: 59978,
                title_en: 'Frieren 2',
                title_ru: 'Фрирен 2',
                type: 'anime',
                episodes_count: 10,
                score: '8.83',
                season_key: 'winter_2026',
                season_label: 'Зима 2026',
              },
            ],
            status: { provider: 'recommendations', ok: true, cached: false, latency_ms: 40, count: 2 },
          },
          error: undefined,
        };
      }
      return { data: undefined, error: undefined };
    }) as typeof apiClient.GET);
    const inspectSpy = vi.spyOn(catalogStore, 'inspectItem').mockResolvedValue();

    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
    const app = createApp(CatalogView);
    app.use(pinia);
    app.mount(mountEl);

    await vi.waitFor(() => {
      expect(mountEl.querySelectorAll('[data-testid="recommendation-card"]').length).toBe(2);
    });

    const winterBtn = Array.from(mountEl.querySelectorAll('button')).find((b) => b.textContent?.includes('Зима 2026'));
    expect(winterBtn).toBeTruthy();
    winterBtn?.click();
    await nextTick();
    expect(mountEl.querySelectorAll('[data-testid="recommendation-card"]').length).toBe(1);
    expect(mountEl.querySelector('[data-testid="recommendation-card"]')?.textContent).toContain('Фрирен 2');

    (mountEl.querySelector('[data-testid="recommendation-card"]') as HTMLButtonElement).click();
    await nextTick();
    expect(inspectSpy).toHaveBeenCalledTimes(1);
    expect(catalogStore.catalogPane).toBe('details');

    app.unmount();
  });

  it('remembers selected title and episode across CatalogView remounts until returning to catalog via button', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const catalogStore = useCatalogStore();
    catalogStore.hasSearched = true;
    catalogStore.recommendationsLoaded = true;
    const item = {
      id: 'shikimori:1',
      provider: 'shikimori',
      mal_id: 1,
      title_en: 'Cowboy Bebop',
      title_ru: 'Ковбой Бибоп',
      type: 'anime',
      episodes_count: 26,
    };
    catalogStore.items = [item];
    catalogStore.selectedId = item.id;
    catalogStore.details = {
      item,
      episodes: Array.from({ length: 10 }, (_, idx) => ({
        season: 1,
        number: idx + 1,
        title: `Episode ${idx + 1}`,
      })),
      characters: [],
    };
    catalogStore.catalogPane = 'details';
    catalogStore.selectedSeason = 1;
    catalogStore.selectedEpisode = 6;

    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
    const app1 = createApp(CatalogView);
    app1.use(pinia);
    app1.mount(mountEl);
    await nextTick();

    const epSelect1 = mountEl.querySelector('select[aria-label="Серия"]') as HTMLSelectElement | null;
    expect(epSelect1?.value).toBe('6');
    app1.unmount();

    // Remount CatalogView (simulating return from Роли/Плеер)
    const mountEl2 = document.createElement('div');
    document.body.appendChild(mountEl2);
    const app2 = createApp(CatalogView);
    app2.use(pinia);
    app2.mount(mountEl2);
    await nextTick();

    const epSelect2 = mountEl2.querySelector('select[aria-label="Серия"]') as HTMLSelectElement | null;
    expect(epSelect2?.value).toBe('6');
    expect(catalogStore.catalogPane).toBe('details');

    const backBtn = Array.from(mountEl2.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('К общему каталогу')
    );
    expect(backBtn).toBeTruthy();
    backBtn?.click();
    await nextTick();
    expect(catalogStore.catalogPane).toBe('list');

    app2.unmount();
  });

  it('constrains season and episode selectors in EpisodeDetailsPane to real catalog data', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);

    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
    const app = createApp(EpisodeDetailsPane, {
      loading: false,
      details: {
        item: {
          id: 'tvmaze:10',
          provider: 'tvmaze',
          title_en: 'Test Show',
          title_ru: 'Тест Сериал',
          type: 'series',
        },
        episodes: [
          { season: 1, number: 1, title: 'S1E1' },
          { season: 1, number: 2, title: 'S1E2' },
          { season: 1, number: 3, title: 'S1E3' },
          { season: 2, number: 1, title: 'S2E1' },
          { season: 2, number: 2, title: 'S2E2' },
        ],
        characters: [],
      },
    });
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    const seasonSelect = mountEl.querySelector('select[aria-label="Сезон"]') as HTMLSelectElement | null;
    const episodeSelect = mountEl.querySelector('select[aria-label="Серия"]') as HTMLSelectElement | null;
    expect(seasonSelect).not.toBeNull();
    expect(episodeSelect).not.toBeNull();
    expect(Array.from(seasonSelect!.options).map((o) => o.value)).toEqual(['1', '2']);
    expect(Array.from(episodeSelect!.options).map((o) => o.value)).toEqual(['1', '2', '3']);

    // Switching to season 2 updates episode options to [1, 2]
    seasonSelect!.value = '2';
    seasonSelect!.dispatchEvent(new Event('change'));
    await nextTick();
    expect(Array.from(episodeSelect!.options).map((o) => o.value)).toEqual(['1', '2']);

    app.unmount();
  });

  it('falls back to episodes_count range when episode list is empty, and number input only when count is absent', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);

    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
    const appWithCount = createApp(EpisodeDetailsPane, {
      loading: false,
      details: {
        item: {
          id: 'shikimori:99',
          provider: 'shikimori',
          title_en: 'Count Only',
          type: 'anime',
          episodes_count: 4,
        },
        episodes: [],
        characters: [],
      },
    });
    appWithCount.use(pinia);
    appWithCount.mount(mountEl);
    await nextTick();

    const epSelect = mountEl.querySelector('select[aria-label="Серия"]') as HTMLSelectElement | null;
    expect(mountEl.querySelector('select[aria-label="Сезон"]')).toBeNull();
    expect(epSelect).not.toBeNull();
    expect(Array.from(epSelect!.options).map((o) => o.value)).toEqual(['1', '2', '3', '4']);
    appWithCount.unmount();

    const mountFallback = document.createElement('div');
    document.body.appendChild(mountFallback);
    const appNoCount = createApp(EpisodeDetailsPane, {
      loading: false,
      details: {
        item: {
          id: 'shikimori:100',
          provider: 'shikimori',
          title_en: 'Unknown Count',
          type: 'anime',
        },
        episodes: [],
        characters: [],
      },
    });
    appNoCount.use(pinia);
    appNoCount.mount(mountFallback);
    await nextTick();

    expect(mountFallback.querySelector('select[aria-label="Серия"]')).toBeNull();
    expect(mountFallback.querySelector('input[aria-label="Серия"]')).not.toBeNull();
    appNoCount.unmount();
  });

  it('shows visual character sync status indicator for empty, loading, actual, and stale episode cast', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    const catalogStore = useCatalogStore();

    const snap = makeSnapshot([]);
    snap.characters = [];
    snap.episode = {
      id: 'ep-1',
      project_id: 'proj-1',
      season: 1,
      episode_num: 3,
      episode_title: 'Ep 3',
      media_type: 'anime',
      mal_id: 1,
      imdb_id: '',
      anidb_id: 0,
      anilibria_id: 0,
      poster_url: '',
    };
    projectStore.applySnapshot(snap);

    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
    const app = createApp(RoleAssignmentList);
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    const getIndicator = () => mountEl.querySelector('[data-testid="characters-sync-indicator"]');
    expect(getIndicator()?.getAttribute('data-sync-state')).toBe('empty');
    expect(getIndicator()?.textContent).toContain('Не подтянуты');

    catalogStore.charactersLoading = true;
    await nextTick();
    expect(getIndicator()?.getAttribute('data-sync-state')).toBe('loading');
    expect(getIndicator()?.textContent).toContain('Подтягиваются');

    catalogStore.charactersLoading = false;
    snap.characters = [
      {
        id: 'ch-1',
        project_id: 'proj-1',
        name: 'Ферн',
        role: 'Main',
        gender: 'female',
        color_hex: '#F59E0B',
        avatar_url: 'https://example.com/fern.jpg',
        aliases: [],
        muted: false,
        solo: false,
        note: '',
      },
    ];
    snap.cues = [
      {
        id: 'cue-1',
        project_id: 'proj-1',
        character_id: 'ch-1',
        start_ms: 0,
        end_ms: 1500,
        text: 'Привет',
        secondary_text: '',
        status: 'pending',
        active_take_id: '',
        review_note: '',
        sort_order: 0,
        takes: [],
      },
    ];
    catalogStore.characterSyncInfo = {
      episodeKey: 'proj-1:anime:1:3',
      projectId: 'proj-1',
      state: 'synced-episode',
      source: 'anime-cast-episode',
    };
    projectStore.applySnapshot({ ...snap });
    await nextTick();

    expect(getIndicator()?.getAttribute('data-sync-state')).toBe('actual');
    expect(getIndicator()?.textContent).toContain('Актуальны · S01E03');

    // Switching to another episode without re-syncing marks characters as stale
    snap.episode = { ...snap.episode, episode_num: 4, episode_title: 'Ep 4' };
    projectStore.applySnapshot({ ...snap });
    await nextTick();

    expect(getIndicator()?.getAttribute('data-sync-state')).toBe('stale');
    expect(getIndicator()?.textContent).toContain('Не для S01E04');

    app.unmount();
  });

  it('scales SubtitleOverlay typography, padding, and border radius with player stage size', async () => {
    const cue: CueDTO = {
      id: 'cue-1',
      project_id: 'proj-1',
      character_id: 'ch-1',
      start_ms: 0,
      end_ms: 2000,
      text: 'Тестовая реплика',
      secondary_text: '',
      status: 'pending',
      active_take_id: '',
      review_note: '',
      sort_order: 0,
      takes: [],
    };
    const styleSpec = {
      fontFamily: 'Manrope',
      fontSize: 28,
      fontWeight: 600,
      letterSpacing: 1,
      lineHeight: 1.3,
      textColor: '#FFFFFF',
      textColorFromActor: false,
      textAlign: 'center' as const,
      maxWidthPercent: 84,
      outlineEnabled: true,
      outlineColor: '#000000',
      outlineWidth: 2,
      shadowEnabled: true,
      shadowColor: '#000000',
      shadowOpacity: 0.9,
      shadowOffsetX: 0,
      shadowOffsetY: 2,
      shadowBlur: 4,
      bgMode: 'box' as const,
      bgColor: '#0B0D12',
      bgOpacity: 0.72,
      bgBlur: 2,
      bgRadius: 6,
      bgPaddingX: 14,
      bgPaddingY: 6,
      showSpeakerName: true,
      speakerColorFromTrack: true,
      shadowColorFromActor: false,
      showSecondaryLang: false,
      bottomOffset: 8,
    };

    const mountSmall = document.createElement('div');
    document.body.appendChild(mountSmall);
    const smallApp = createApp(SubtitleOverlay, {
      cue,
      characters: [],
      actors: [],
      styleSpec,
      visible: true,
      stageWidth: 400,
      stageHeight: 225,
      videoAspect: 16 / 9,
    });
    smallApp.mount(mountSmall);
    await nextTick();

    const smallBox = mountSmall.firstElementChild?.firstElementChild as HTMLElement | null;
    const smallFontPx = Number.parseFloat(smallBox?.style.fontSize || '0');
    const smallRadiusPx = Number.parseFloat(smallBox?.style.borderRadius || '0');

    const mountLarge = document.createElement('div');
    document.body.appendChild(mountLarge);
    const largeApp = createApp(SubtitleOverlay, {
      cue,
      characters: [],
      actors: [],
      styleSpec,
      visible: true,
      stageWidth: 1920,
      stageHeight: 1080,
      videoAspect: 16 / 9,
    });
    largeApp.mount(mountLarge);
    await nextTick();

    const largeBox = mountLarge.firstElementChild?.firstElementChild as HTMLElement | null;
    const largeFontPx = Number.parseFloat(largeBox?.style.fontSize || '0');
    const largeRadiusPx = Number.parseFloat(largeBox?.style.borderRadius || '0');

    expect(smallFontPx).toBeGreaterThanOrEqual(10);
    expect(largeFontPx).toBeGreaterThan(smallFontPx * 3);
    expect(largeRadiusPx).toBeGreaterThan(smallRadiusPx * 3);

    smallApp.unmount();
    largeApp.unmount();
  });

  it('keeps add-actor form visible when actors exist and after submitting a new actor', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    const snap = makeSnapshot([]);
    snap.actors = [
      {
        id: 'act-1',
        project_id: 'proj-1',
        name: 'Иван',
        voice_type: 'Тенор · универсальный',
        gender: 'male',
        color_hex: '#F59E0B',
        device_latency_ms: 0,
        discord_user_id: '',
      },
    ];
    projectStore.applySnapshot(snap);

    const postSpy = vi.spyOn(apiClient, 'POST').mockResolvedValue({
      data: {
        id: 'act-2',
        project_id: 'proj-1',
        name: 'Мария',
        voice_type: 'Тенор · универсальный',
        gender: 'female',
        color_hex: '#14B8A6',
        device_latency_ms: 0,
        discord_user_id: '',
      },
    } as never);
    vi.spyOn(projectStore, 'refreshProjectSnapshot').mockResolvedValue();

    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
    const app = createApp(ActorWorkloadPanel);
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    const form = mountEl.querySelector('[data-testid="add-actor-form"]') as HTMLFormElement | null;
    expect(form).not.toBeNull();

    const input = form!.querySelector('input[type="text"]') as HTMLInputElement;
    input.value = 'Мария';
    input.dispatchEvent(new Event('input'));
    form!.dispatchEvent(new Event('submit', { cancelable: true }));
    await nextTick();
    await Promise.resolve();
    await nextTick();

    expect(postSpy).toHaveBeenCalledTimes(1);
    expect(mountEl.querySelector('[data-testid="add-actor-form"]')).not.toBeNull();
    expect(input.value).toBe('');

    app.unmount();
  });

  it('renders character cards and keeps add-role form open after submitting a new role', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    projectStore.applySnapshot(makeSnapshot([]));

    const postSpy = vi.spyOn(apiClient, 'POST').mockResolvedValue({
      data: {
        id: 'char-2',
        project_id: 'proj-1',
        name: 'Faye',
        role: 'Main',
        gender: 'female',
        color_hex: '#14B8A6',
        muted: false,
        solo: false,
        note: '',
        avatar_url: '',
        aliases: [],
      },
    } as never);
    vi.spyOn(projectStore, 'refreshProjectSnapshot').mockResolvedValue();

    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
    const app = createApp(RoleAssignmentList);
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    expect(mountEl.querySelectorAll('[data-testid="character-card"]').length).toBe(1);

    const addRoleBtn = Array.from(mountEl.querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Роль');
    expect(addRoleBtn).toBeDefined();
    addRoleBtn!.click();
    await nextTick();

    const form = mountEl.querySelector('[data-testid="add-role-form"]') as HTMLFormElement | null;
    expect(form).not.toBeNull();

    const input = form!.querySelector('input[placeholder="Имя персонажа..."]') as HTMLInputElement;
    input.value = 'Faye';
    input.dispatchEvent(new Event('input'));
    form!.dispatchEvent(new Event('submit', { cancelable: true }));
    await nextTick();
    await Promise.resolve();
    await nextTick();

    expect(postSpy).toHaveBeenCalledTimes(1);
    expect(mountEl.querySelector('[data-testid="add-role-form"]')).not.toBeNull();
    expect(input.value).toBe('');

    app.unmount();
  });

  it('opens EditorWorkspace in simplified mode by default and switches to montage mode', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    projectStore.applySnapshot(makeSnapshot([]));
    vi.spyOn(apiClient, 'GET').mockResolvedValue({ data: { tracks: [], statuses: [] } } as never);

    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
    const app = createApp(EditorWorkspace);
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    expect(mountEl.querySelector('button[aria-label="Упрощённый режим"]')).not.toBeNull();
    expect(mountEl.textContent).not.toContain('Сценарий');
    expect(mountEl.textContent).not.toContain('Syncplay');
    expect(mountEl.querySelector('button[aria-label="Предыдущая реплика"]')).toBeNull();

    const styleBtn = mountEl.querySelector('button[aria-label="Настроить субтитры"]') as HTMLButtonElement | null;
    expect(styleBtn).not.toBeNull();
    styleBtn!.click();
    await nextTick();
    expect(mountEl.querySelector('[role="dialog"][aria-label="Настройка субтитров"]')).not.toBeNull();

    const closeStyleBtn = mountEl.querySelector(
      'button[aria-label="Закрыть настройку субтитров"]'
    ) as HTMLButtonElement | null;
    closeStyleBtn!.click();
    await nextTick();

    const montageBtn = mountEl.querySelector('button[aria-label="Режим монтажа"]') as HTMLButtonElement | null;
    expect(montageBtn).not.toBeNull();
    montageBtn!.click();
    await nextTick();

    expect(mountEl.textContent).toContain('Сценарий');
    expect(mountEl.querySelector('button[aria-label="Предыдущая реплика"]')).not.toBeNull();

    app.unmount();
  });

  it('opens RoleAssignmentList secondary tools popover and closes on Escape or action click', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    projectStore.applySnapshot(makeSnapshot([]));

    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
    const app = createApp(RoleAssignmentList);
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    const toolsBtn = mountEl.querySelector('[data-testid="role-tools-btn"]') as HTMLButtonElement | null;
    expect(toolsBtn).not.toBeNull();
    expect(mountEl.querySelector('[data-testid="role-tools-menu"]')).toBeNull();

    toolsBtn!.click();
    await nextTick();

    const menu = mountEl.querySelector('[data-testid="role-tools-menu"]');
    expect(menu).not.toBeNull();
    expect(menu!.textContent).toContain('Перераспределить всех');
    expect(menu!.textContent).toContain('Авто-пол');
    expect(menu!.textContent).toContain('Обновить каст серии');
    expect(menu!.textContent).toContain('Поиск персонажей вручную');

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await nextTick();
    expect(mountEl.querySelector('[data-testid="role-tools-menu"]')).toBeNull();

    toolsBtn!.click();
    await nextTick();
    const searchItem = Array.from(mountEl.querySelectorAll('[data-testid="role-tools-menu"] button')).find((b) =>
      b.textContent?.includes('Поиск персонажей вручную')
    ) as HTMLButtonElement | undefined;
    expect(searchItem).toBeDefined();
    searchItem!.click();
    await nextTick();
    expect(mountEl.querySelector('[data-testid="role-tools-menu"]')).toBeNull();

    app.unmount();
  });
});
