import { createApp, isReactive, nextTick } from 'vue';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { CueDTO, ProjectSnapshotDTO } from '../api/client';
import CueScriptPanel from '../components/CueScriptPanel.vue';
import VideoScrubber from '../components/video/VideoScrubber.vue';
import { useProjectStore } from '../stores/project';
import { useTransportStore } from '../stores/transport';
import { buildPrefixMaxEnd, filterVisibleCues, findActiveCue } from '../utils/timelineMath';

function makeCue(i: number, startMs = i * 1000, endMs = i * 1000 + 800): CueDTO {
  return {
    id: `cue-${i}`,
    project_id: 'p1',
    character_id: 'c1',
    start_ms: startMs,
    end_ms: endMs,
    text: `Line ${i}`,
    secondary_text: '',
    status: 'pending',
    active_take_id: '',
    review_note: '',
    sort_order: i,
    takes: [],
  };
}

function makeSnapshot(cues: CueDTO[]): ProjectSnapshotDTO {
  return {
    project: {
      id: 'p1',
      slug: 'test',
      folder_name: 'test_1',
      title_ru: 'Тест',
      title_en: 'Test',
      fps_num: 24000,
      fps_den: 1001,
      duration_ms: 1_500_000,
      created_at: 1000,
      updated_at: 1000,
    },
    media_assets: [],
    actors: [],
    characters: [
      {
        id: 'c1',
        project_id: 'p1',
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

function makePeaksBuffer(): ArrayBuffer {
  const buf = new ArrayBuffer(40);
  new Uint8Array(buf).set([68, 68, 80, 75]);
  const view = new DataView(buf);
  view.setUint16(4, 1, true);
  view.setUint16(6, 1, true);
  view.setUint32(8, 48000, true);
  view.setUint32(12, 256, true);
  view.setUint32(16, 0, true);
  view.setUint32(20, 256, true);
  view.setUint32(24, 2, true);
  view.setUint32(28, 0, true);
  return buf;
}

describe('Timeline virtualization windowing', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    document.body.innerHTML = '';
  });

  it('filters 3,000 cues down to only the visible time range', () => {
    const cues: CueDTO[] = Array.from({ length: 3000 }, (_, i) => makeCue(i));

    const visible = filterVisibleCues(cues, 1500_000, 1510_000);
    expect(visible.length).toBeGreaterThan(8);
    expect(visible.length).toBeLessThan(15);
    expect(visible[0].id).toBe('cue-1500');
  });

  it('finds active cue in O(log N) even when an earlier cue overlaps long intervals', () => {
    const cues: CueDTO[] = [
      makeCue(0, 0, 1000),
      makeCue(1, 500, 10_000),
      makeCue(2, 2000, 2500),
      makeCue(3, 12000, 13000),
    ];
    const prefix = buildPrefixMaxEnd(cues);
    expect(findActiveCue(cues, 7000, prefix)?.id).toBe('cue-1');
    expect(findActiveCue(cues, 11000, prefix)).toBeNull();
    expect(findActiveCue(cues, 12500, prefix)?.id).toBe('cue-3');
  });

  it('virtualizes CueScriptPanel DOM for 1,500 cues and updates active cue highlight', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    const transport = useTransportStore();
    const cues = Array.from({ length: 1500 }, (_, i) => makeCue(i));
    projectStore.applySnapshot(makeSnapshot(cues));

    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
    const app = createApp(CueScriptPanel);
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    const cards = mountEl.querySelectorAll('[data-cue-id]');
    expect(cards.length).toBeGreaterThan(0);
    expect(cards.length).toBeLessThan(60);

    transport.setTime(2.2); // inside cue-2 [2000..2800]
    await nextTick();
    const activeCard = mountEl.querySelector('[data-cue-id="cue-2"]');
    expect(activeCard?.className).toContain('border-teal/50');

    app.unmount();
  });

  it('renders VideoScrubber cue markers on a single canvas without per-cue buttons', async () => {
    const cues = Array.from({ length: 1500 }, (_, i) => makeCue(i));
    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);

    const app = createApp(VideoScrubber, {
      currentTimeSec: 12,
      durationSec: 1500,
      cues,
      characters: [
        {
          id: 'c1',
          project_id: 'p1',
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
      selectedCueId: null,
      loopCueId: null,
    });
    app.mount(mountEl);
    await nextTick();

    expect(mountEl.querySelectorAll('button').length).toBe(0);
    expect(mountEl.querySelectorAll('canvas').length).toBe(1);

    app.unmount();
  });

  it('marks decoded peaksCache entries raw so Vue skips deep proxy wrapping', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    const snap = makeSnapshot([]);
    snap.audio_tracks = [
      {
        id: 'tr-1',
        project_id: 'p1',
        actor_id: '',
        source: 'upload',
        name: 'Stem',
        wav_rel_path: 'stems/tr1.wav',
        opus_rel_path: '',
        peaks_rel_path: 'peaks/tr1.peaks',
        start_ms: 0,
        offset_ms: 0,
        volume: 1,
        muted: false,
        solo: false,
        color_hex: '#14B8A6',
        duration_ms: 1000,
        created_at: 1000,
      },
    ];
    projectStore.applySnapshot(snap);

    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({
        ok: true,
        arrayBuffer: async () => makePeaksBuffer(),
      })
    );

    await projectStore.loadAllPeaks();
    const peak = projectStore.peaksCache['peaks/tr1.peaks'];
    expect(peak).toBeDefined();
    expect(isReactive(peak)).toBe(false);
    expect(isReactive(peak.levels)).toBe(false);
  });

  it('loads peaks with bounded concurrency (cap 4) and deduplicates concurrent loadAllPeaks calls', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    const snap = makeSnapshot([]);
    snap.audio_tracks = Array.from({ length: 6 }, (_, i) => ({
      id: `tr-${i}`,
      project_id: 'p1',
      actor_id: '',
      source: 'upload',
      name: `Stem ${i}`,
      wav_rel_path: `stems/tr${i}.wav`,
      opus_rel_path: '',
      peaks_rel_path: `peaks/tr${i}.peaks`,
      start_ms: 0,
      offset_ms: 0,
      volume: 1,
      muted: false,
      solo: false,
      color_hex: '#14B8A6',
      duration_ms: 1000,
      created_at: 1000,
    }));
    projectStore.applySnapshot(snap);

    let active = 0;
    let maxActive = 0;
    let totalCalls = 0;

    vi.stubGlobal(
      'fetch',
      vi.fn().mockImplementation(async () => {
        totalCalls += 1;
        active += 1;
        if (active > maxActive) maxActive = active;
        await Promise.resolve();
        active -= 1;
        return {
          ok: true,
          arrayBuffer: async () => makePeaksBuffer(),
        };
      })
    );

    await Promise.all([projectStore.loadAllPeaks(), projectStore.loadAllPeaks()]);

    expect(totalCalls).toBe(6);
    expect(maxActive).toBeGreaterThan(1);
    expect(maxActive).toBeLessThanOrEqual(4);
    for (let i = 0; i < 6; i += 1) {
      const peak = projectStore.peaksCache[`peaks/tr${i}.peaks`];
      expect(peak).toBeDefined();
      expect(isReactive(peak)).toBe(false);
    }
  });
});

describe('Unassigned timeline lanes, vertical drag reassign, and fullscreen shortcut', () => {
  it('routes unassigned cues to UNASSIGNED_LANE_ID during drawing and hit-testing', async () => {
    const { drawTimelineCanvas, hitTestTimelineCue, UNASSIGNED_LANE_ID } =
      await import('../components/timeline/timelineRenderer');
    const drawCalls: Array<{ fn: string; args: unknown[] }> = [];
    const mockCtx = {
      fillStyle: '',
      strokeStyle: '',
      lineWidth: 1,
      font: '',
      globalAlpha: 1,
      save: () => {},
      restore: () => {},
      scale: () => {},
      setTransform: () => {},
      rect: () => {},
      clip: () => {},
      clearRect: () => {},
      setLineDash: () => {},
      strokeRect: () => {},
      beginPath: () => {},
      moveTo: () => {},
      lineTo: () => {},
      stroke: () => {},
      fillRect: (...args: unknown[]) => drawCalls.push({ fn: 'fillRect', args }),
      fillText: (...args: unknown[]) => drawCalls.push({ fn: 'fillText', args }),
    };
    const canvas = {
      width: 0,
      height: 0,
      style: { width: '', height: '' },
      getContext: () => mockCtx,
    } as unknown as HTMLCanvasElement;

    const lanes = [
      {
        id: 'actor-1',
        label: 'Актёр 1',
        sub: 'baritone',
        color: '#84CC16',
        muted: false,
        solo: false,
        kind: 'actor' as const,
      },
      {
        id: UNASSIGNED_LANE_ID,
        label: 'Без актёра',
        sub: 'Назначьте в Кастинге',
        color: '#64748B',
        muted: false,
        solo: false,
        kind: 'unassigned' as const,
      },
    ];
    const sortedCues = [
      {
        id: 'cue-free',
        project_id: 'p1',
        character_id: 'char-no-actor',
        start_ms: 1000,
        end_ms: 4000,
        text: 'Реплика без актёра',
        secondary_text: '',
        status: 'pending' as const,
        active_take_id: '',
        review_note: '',
        sort_order: 0,
        takes: [],
      },
    ];

    drawTimelineCanvas(canvas, 800, 160, {
      mode: 'actors',
      lanes,
      sortedCues,
      charToActor: new Map([['char-no-actor', '']]),
      audioTracks: [],
      peaksCache: {},
      hasSnapshot: true,
      selectedCueId: null,
      currentTimeSec: 0,
      zoomPxPerSec: 40,
      scrollStartSec: 0,
      showWaveform: false,
      dragState: null,
    });

    expect(drawCalls.some((c) => c.fn === 'fillText' && c.args[0] === 'Реплика без актёра')).toBe(true);
    const hit = hitTestTimelineCue(176 + 80, 24 + 38 + 15, {
      mode: 'actors',
      lanes,
      sortedCues,
      charToActor: new Map([['char-no-actor', '']]),
      hasSnapshot: true,
      zoomPxPerSec: 40,
      scrollStartSec: 0,
    });
    expect(hit?.cue.id).toBe('cue-free');
  });

  it('shows Без актёра lane & Автоподбор button in actors mode and reassigns cue on vertical drag', async () => {
    const { createApp, nextTick } = await import('vue');
    const { createPinia, setActivePinia } = await import('pinia');
    const { vi } = await import('vitest');
    const { useProjectStore } = await import('../stores/project');
    const { default: CanvasTimeline } = await import('../components/CanvasTimeline.vue');

    vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => {
      cb(0);
      return 1;
    });
    const ctxStub = {
      fillStyle: '',
      strokeStyle: '',
      lineWidth: 1,
      font: '',
      globalAlpha: 1,
      save: () => {},
      restore: () => {},
      scale: () => {},
      setTransform: () => {},
      rect: () => {},
      clip: () => {},
      clearRect: () => {},
      setLineDash: () => {},
      strokeRect: () => {},
      beginPath: () => {},
      moveTo: () => {},
      lineTo: () => {},
      stroke: () => {},
      fillRect: () => {},
      fillText: () => {},
    };
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(ctxStub as never);

    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    projectStore.applySnapshot({
      project: {
        id: 'proj-tl',
        slug: 'tl',
        folder_name: 'tl_1',
        title_ru: 'Блич',
        title_en: 'Bleach',
        fps_num: 24000,
        fps_den: 1001,
        duration_ms: 120_000,
        created_at: 1000,
        updated_at: 1000,
      },
      media_assets: [],
      actors: [
        {
          id: 'actor-1',
          project_id: 'proj-tl',
          name: 'Актёр 1',
          voice_type: 'tenor',
          color_hex: '#84CC16',
          device_latency_ms: 0,
          discord_user_id: '',
        },
      ],
      characters: [
        {
          id: 'char-1',
          project_id: 'proj-tl',
          actor_id: '',
          name: 'Ичиго',
          role: 'Main',
          gender: 'male',
          color_hex: '#3B82F6',
          muted: false,
          solo: false,
          note: '',
          avatar_url: '',
          aliases: [],
        },
        {
          id: 'char-2',
          project_id: 'proj-tl',
          actor_id: '',
          name: 'Рукия',
          role: 'Main',
          gender: 'female',
          color_hex: '#EC4899',
          muted: false,
          solo: false,
          note: '',
          avatar_url: '',
          aliases: [],
        },
      ],
      cues: [
        {
          id: 'cue-1',
          project_id: 'proj-tl',
          character_id: 'char-1',
          start_ms: 0,
          end_ms: 5000,
          text: 'Реплика Ичиго',
          secondary_text: '',
          status: 'pending',
          active_take_id: '',
          review_note: '',
          sort_order: 0,
          takes: [],
        },
      ],
      audio_tracks: [],
      subtitle_styles: [],
      render_jobs: [],
      fonts: [],
    });

    const updateCueSpy = vi.spyOn(projectStore, 'updateCue').mockResolvedValue(undefined);

    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
    const app = createApp(CanvasTimeline);
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    const autoBtn = mountEl.querySelector('[data-testid="timeline-autobalance-btn"]') as HTMLButtonElement | null;
    expect(autoBtn).not.toBeNull();
    expect(autoBtn!.textContent).toContain('Автоподбор (1)');

    const canvas = mountEl.querySelector('canvas') as HTMLCanvasElement;
    Object.defineProperty(canvas, 'clientWidth', { configurable: true, value: 800 });
    canvas.getBoundingClientRect = () =>
      ({
        left: 0,
        top: 0,
        width: 800,
        height: 152,
        right: 800,
        bottom: 152,
        x: 0,
        y: 0,
        toJSON: () => ({}),
      }) as DOMRect;
    canvas.setPointerCapture = () => {};
    canvas.hasPointerCapture = () => false;
    canvas.releasePointerCapture = () => {};

    // Drag vertically from lane 0 (Ичиго, y=42) to lane 1 (Рукия, y=80)
    canvas.dispatchEvent(new MouseEvent('pointerdown', { clientX: 220, clientY: 42, bubbles: true }));
    canvas.dispatchEvent(new MouseEvent('pointermove', { clientX: 220, clientY: 80, bubbles: true }));
    canvas.dispatchEvent(new MouseEvent('pointerup', { clientX: 220, clientY: 80, bubbles: true }));
    await nextTick();

    expect(updateCueSpy).toHaveBeenCalledWith('cue-1', expect.objectContaining({ character_id: 'char-2' }));

    app.unmount();
    mountEl.remove();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('offers switch-to-characters shortcut in FullscreenTimelineOverlay when only unassigned actor lane exists', async () => {
    const { createApp, nextTick } = await import('vue');
    const { default: FullscreenTimelineOverlay } = await import('../components/video/FullscreenTimelineOverlay.vue');

    const modes: string[] = [];
    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
    const app = createApp(FullscreenTimelineOverlay, {
      mode: 'actors',
      currentTimeSec: 0,
      durationSec: 60,
      cues: [
        {
          id: 'cue-1',
          project_id: 'p1',
          character_id: 'c1',
          start_ms: 1000,
          end_ms: 3000,
          text: 'Банкай!',
          secondary_text: '',
          status: 'pending',
          active_take_id: '',
          review_note: '',
          sort_order: 0,
          takes: [],
        },
      ],
      characters: [
        {
          id: 'c1',
          project_id: 'p1',
          actor_id: '',
          name: 'Ичиго',
          role: 'Main',
          gender: 'male',
          color_hex: '#3B82F6',
          muted: false,
          solo: false,
          note: '',
          avatar_url: '',
          aliases: [],
        },
      ],
      actors: [],
      selectedCueId: null,
      loopCueId: null,
      externalHoverSec: null,
      'onUpdate:mode': (m: string) => modes.push(m),
    });
    app.mount(mountEl);
    await nextTick();

    const switchBtn = mountEl.querySelector(
      '[data-testid="fullscreen-switch-to-characters"]'
    ) as HTMLButtonElement | null;
    expect(switchBtn).not.toBeNull();
    switchBtn!.click();
    await nextTick();

    expect(modes).toEqual(['characters']);
    app.unmount();
    mountEl.remove();
  });
});
