import { createPinia, setActivePinia } from 'pinia';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createApp, nextTick } from 'vue';
import { apiClient, type CueDTO, type ProjectSnapshotDTO, type SubtitleStyle } from '../api/client';
import SubtitleStylerPanel from '../components/SubtitleStylerPanel.vue';
import SubtitleOverlay from '../components/video/SubtitleOverlay.vue';
import { useProjectStore } from '../stores/project';
import { useTransportStore } from '../stores/transport';
import { analyzeSubtitleFramePixels, resolveOriginalVideoSubtitleMatch } from '../utils/videoSubtitleMatcher';

function makeBaseStyle(overrides: Partial<SubtitleStyle> = {}): SubtitleStyle {
  return {
    fontFamily: 'Montserrat',
    fontSize: 31,
    fontWeight: 700,
    letterSpacing: 0.3,
    lineHeight: 1.35,
    textColor: '#deddda',
    textColorFromActor: true,
    textAlign: 'center',
    bottomOffset: 9,
    maxWidthPercent: 78,
    showSpeakerName: false,
    speakerColorFromTrack: false,
    showSecondaryLang: false,
    outlineEnabled: true,
    outlineWidth: 2,
    outlineColor: '#0D0F13',
    shadowEnabled: false,
    shadowColor: '#000000',
    shadowColorFromActor: false,
    shadowOpacity: 0.9,
    shadowOffsetX: 0,
    shadowOffsetY: 2,
    shadowBlur: 4,
    bgMode: 'box',
    bgColor: '#000000',
    bgOpacity: 0.9,
    bgPaddingX: 12,
    bgPaddingY: 6,
    bgRadius: 4,
    bgBlur: 0,
    ...overrides,
  };
}

function makeSnapshot(style: SubtitleStyle): ProjectSnapshotDTO {
  return {
    project: {
      id: 'proj-1',
      slug: 'frieren',
      folder_name: 'frieren',
      title_ru: 'Фрирен',
      title_en: 'Sousou no Frieren',
      fps_num: 24,
      fps_den: 1,
      duration_ms: 1470000,
      created_at: 0,
      updated_at: 0,
    },
    media_assets: [],
    actors: [],
    characters: [],
    cues: [],
    audio_tracks: [],
    subtitle_styles: [
      {
        id: 'style-1',
        project_id: 'proj-1',
        name: 'По умолчанию',
        is_active: true,
        is_builtin: true,
        style,
      },
    ],
    render_jobs: [],
    fonts: [],
  };
}

function paintOutlinedTextBand(
  buf: Uint8ClampedArray,
  width: number,
  height: number,
  yTop: number,
  yBottom: number,
  xStart: number,
  xEnd: number
): void {
  const setPx = (x: number, y: number, r: number, g: number, b: number) => {
    if (x < 0 || x >= width || y < 0 || y >= height) return;
    const idx = (y * width + x) * 4;
    buf[idx] = r;
    buf[idx + 1] = g;
    buf[idx + 2] = b;
    buf[idx + 3] = 255;
  };
  for (let y = yTop; y <= yBottom; y++) {
    for (let x = xStart; x <= xEnd; x += 14) {
      for (let ox = -1; ox <= 4; ox++) {
        setPx(x + ox, y, 8, 8, 8);
      }
      for (let ox = 0; ox <= 2; ox++) {
        setPx(x + ox, y, 250, 250, 250);
      }
    }
  }
}

describe('videoSubtitleMatcher', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    document.body.innerHTML = '';
  });

  it('detects two outlined white subtitle lines in a 640x360 frame', () => {
    const w = 640;
    const h = 360;
    const buf = new Uint8ClampedArray(w * h * 4);
    for (let i = 0; i < buf.length; i += 4) {
      buf[i] = 35;
      buf[i + 1] = 45;
      buf[i + 2] = 60;
      buf[i + 3] = 255;
    }

    // Two lines ~18px tall (54px at 1080p), pitch 24px, bottom at y=341 (~5% from bottom).
    paintOutlinedTextBand(buf, w, h, 299, 316, 150, 490);
    paintOutlinedTextBand(buf, w, h, 323, 340, 170, 470);

    const detected = analyzeSubtitleFramePixels(buf, w, h, { bgMode: 'none' });
    expect(detected).not.toBeNull();
    expect(detected?.source).toBe('video-frame');
    expect(detected?.detectedLines).toBe(2);
    expect(detected?.bottomOffset).toBeGreaterThanOrEqual(3.5);
    expect(detected?.bottomOffset).toBeLessThanOrEqual(7);
    expect(detected?.fontSize).toBeGreaterThanOrEqual(31);
    expect(detected?.fontSize).toBeLessThanOrEqual(39);
    expect(detected?.lineHeight).toBeGreaterThanOrEqual(1.08);
    expect(detected?.lineHeight).toBeLessThanOrEqual(1.55);
  });

  it('returns null on a bright uniform frame without outlined subtitle strokes', () => {
    const w = 640;
    const h = 360;
    const buf = new Uint8ClampedArray(w * h * 4);
    for (let i = 0; i < buf.length; i += 4) {
      buf[i] = 245;
      buf[i + 1] = 245;
      buf[i + 2] = 245;
      buf[i + 3] = 255;
    }
    expect(analyzeSubtitleFramePixels(buf, w, h)).toBeNull();
  });

  it('resolves priority video-frame -> ass-header -> preset-fallback', () => {
    const frameHit = {
      source: 'video-frame' as const,
      fontSize: 38,
      bottomOffset: 4.5,
      lineHeight: 1.18,
      confidence: 0.92,
    };
    const assMetrics = {
      play_res_y: 1080,
      font_size: 66,
      margin_v: 60,
      bottom_offset: 5.5,
      dubdesk_size: 37,
      line_height: 1.22,
    };
    expect(resolveOriginalVideoSubtitleMatch({ detected: frameHit, assMetrics })).toEqual(frameHit);

    const fromASS = resolveOriginalVideoSubtitleMatch({
      detected: null,
      assMetrics,
      currentStyle: makeBaseStyle({ bgMode: 'box', bgPaddingY: 6 }),
    });
    expect(fromASS.source).toBe('ass-header');
    expect(fromASS.fontSize).toBe(37);
    expect(fromASS.bottomOffset).toBe(5);

    const fallback = resolveOriginalVideoSubtitleMatch({ detected: null, assMetrics: null });
    expect(fallback.source).toBe('preset-fallback');
    expect(fallback.fontSize).toBe(36);
    expect(fallback.bottomOffset).toBe(5);
  });

  it('pins SubtitleOverlay to video frame and skips HUD lift when matchOriginalVideo is true', async () => {
    const cue: CueDTO = {
      id: 'cue-1',
      project_id: 'proj-1',
      character_id: '',
      start_ms: 0,
      end_ms: 2000,
      text: 'Если не ошибаюсь, вы, демоны,\nназываете его «Зольтрааком».',
      secondary_text: '',
      status: 'pending',
      active_take_id: '',
      review_note: '',
      sort_order: 0,
      takes: [],
    };

    const mountPinned = document.createElement('div');
    document.body.appendChild(mountPinned);
    const pinnedApp = createApp(SubtitleOverlay, {
      cue,
      characters: [],
      actors: [],
      styleSpec: makeBaseStyle({ matchOriginalVideo: true, bottomOffset: 5 }),
      visible: true,
      stageWidth: 1000,
      stageHeight: 800,
      videoAspect: 16 / 9,
      controlsLiftPx: 72,
    });
    pinnedApp.mount(mountPinned);
    await nextTick();

    const pinnedBottom = Number.parseFloat((mountPinned.firstElementChild as HTMLElement).style.bottom);
    // 1000 / (16/9) = 562.5 => letterboxY = (800 - 562.5) / 2 = 118.75; 5% of 562.5 = 28.125 => 146.9px.
    expect(pinnedBottom).toBeCloseTo(146.9, 1);

    const mountFree = document.createElement('div');
    document.body.appendChild(mountFree);
    const freeApp = createApp(SubtitleOverlay, {
      cue,
      characters: [],
      actors: [],
      styleSpec: makeBaseStyle({ matchOriginalVideo: false, bottomOffset: 5 }),
      visible: true,
      stageWidth: 1000,
      stageHeight: 800,
      videoAspect: 16 / 9,
      controlsLiftPx: 72,
    });
    freeApp.mount(mountFree);
    await nextTick();

    const freeBottom = Number.parseFloat((mountFree.firstElementChild as HTMLElement).style.bottom);
    expect(freeBottom).toBeCloseTo(146.9 + 72, 1);

    pinnedApp.unmount();
    freeApp.unmount();
  });

  it('applies matched video subtitle metrics when clicking «Подогнать по кадру» in SubtitleStylerPanel', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    const transport = useTransportStore();
    projectStore.applySnapshot(makeSnapshot(makeBaseStyle()));

    const patchSpy = vi.spyOn(apiClient, 'PATCH').mockResolvedValue({
      data: {
        id: 'style-1',
        project_id: 'proj-1',
        name: 'По умолчанию',
        is_active: true,
        is_builtin: true,
        style: makeBaseStyle({
          matchOriginalVideo: true,
          fontSize: 38,
          bottomOffset: 4.5,
          lineHeight: 1.18,
          maxWidthPercent: 86,
        }),
      },
      response: new Response(null, { status: 200 }),
    } as never);
    const measureSpy = vi.fn<typeof transport.requestMeasureVideoSubtitles>().mockReturnValue({
      source: 'video-frame',
      fontSize: 38,
      bottomOffset: 4.5,
      lineHeight: 1.18,
      maxWidthPercent: 86,
      detectedLines: 2,
      confidence: 0.92,
    });
    vi.spyOn(transport, 'requestMeasureVideoSubtitles').mockImplementation(measureSpy);

    const mount = document.createElement('div');
    document.body.appendChild(mount);
    const app = createApp(SubtitleStylerPanel);
    app.use(pinia);
    app.mount(mount);
    await nextTick();

    const btn = mount.querySelector('[data-testid="match-original-video-btn"]') as HTMLButtonElement | null;
    expect(btn).not.toBeNull();
    btn?.click();
    await nextTick();

    expect(measureSpy).toHaveBeenCalledTimes(1);
    expect(projectStore.activeSubtitleStyle?.matchOriginalVideo).toBe(true);
    expect(projectStore.activeSubtitleStyle?.fontSize).toBe(38);
    expect(projectStore.activeSubtitleStyle?.bottomOffset).toBe(4.5);
    expect(projectStore.activeSubtitleStyle?.lineHeight).toBe(1.18);
    expect(projectStore.activeSubtitleStyle?.maxWidthPercent).toBe(86);

    app.unmount();
    await nextTick();
    expect(patchSpy).toHaveBeenCalledTimes(1);
  });
});
