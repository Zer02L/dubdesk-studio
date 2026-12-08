import { createApp, nextTick } from 'vue';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { apiClient, type CueDTO, type ProjectSnapshotDTO } from '../api/client';
import CatalogView from '../components/CatalogView.vue';
import EpisodeDetailsPane from '../components/catalog/EpisodeDetailsPane.vue';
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

  it('switches CatalogView mobile master-detail pane on inspect and returns on back click', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const catalogStore = useCatalogStore();
    catalogStore.hasSearched = true;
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
    vi.spyOn(catalogStore, 'inspectItem').mockResolvedValue();

    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
    const app = createApp(CatalogView);
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    const itemBtn = mountEl.querySelector(
      'button[title="Открыть серии, потоки и персонажей"]'
    ) as HTMLButtonElement | null;
    expect(itemBtn).not.toBeNull();

    const listPane = itemBtn?.closest('.lg\\:col-span-4');
    const detailsPane = mountEl.querySelector('.lg\\:col-span-8');
    expect(listPane?.className).toContain('flex');
    expect(detailsPane?.className).toContain('hidden');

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
    expect(detailsPane?.className).toContain('hidden');
    expect(detailsPane?.className).toContain('lg:col-span-8');

    app.unmount();
  });

  it('remembers selected title and episode across CatalogView remounts until returning to catalog via button', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const catalogStore = useCatalogStore();
    catalogStore.hasSearched = true;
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
});
