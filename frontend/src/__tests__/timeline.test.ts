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
