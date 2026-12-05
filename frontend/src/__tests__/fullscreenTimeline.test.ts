import { createApp, nextTick } from 'vue';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ProjectSnapshotDTO } from '../api/client';
import VideoMonitor from '../components/VideoMonitor.vue';
import { useProjectStore } from '../stores/project';
import { useTransportStore } from '../stores/transport';

function makeSnapshot(withUnassignedCue = false): ProjectSnapshotDTO {
  const cues = [
    {
      id: 'cue-1',
      project_id: 'proj-fs',
      character_id: 'char-1',
      start_ms: 10_000,
      end_ms: 25_000,
      text: 'Первая реплика',
      secondary_text: '',
      status: 'pending' as const,
      active_take_id: '',
      review_note: '',
      sort_order: 0,
      takes: [],
    },
    {
      id: 'cue-2',
      project_id: 'proj-fs',
      character_id: 'char-2',
      start_ms: 30_000,
      end_ms: 45_000,
      text: 'Вторая реплика',
      secondary_text: '',
      status: 'pending' as const,
      active_take_id: '',
      review_note: '',
      sort_order: 1,
      takes: [],
    },
    {
      id: 'cue-3',
      project_id: 'proj-fs',
      character_id: 'char-3',
      start_ms: 50_000,
      end_ms: 60_000,
      text: 'Третья реплика',
      secondary_text: '',
      status: 'pending' as const,
      active_take_id: '',
      review_note: '',
      sort_order: 2,
      takes: [],
    },
  ];
  if (withUnassignedCue) {
    cues.push({
      id: 'cue-unassigned',
      project_id: 'proj-fs',
      character_id: 'char-unassigned',
      start_ms: 70_000,
      end_ms: 80_000,
      text: 'Без актёра реплика',
      secondary_text: '',
      status: 'pending' as const,
      active_take_id: '',
      review_note: '',
      sort_order: 3,
      takes: [],
    });
  }

  return {
    project: {
      id: 'proj-fs',
      slug: 'fs',
      folder_name: 'fs_1',
      title_ru: 'Полноэкранный тест',
      title_en: 'Fullscreen Test',
      fps_num: 24000,
      fps_den: 1001,
      duration_ms: 300_000,
      created_at: 1000,
      updated_at: 1000,
    },
    media_assets: [],
    actors: [
      {
        id: 'actor-1',
        project_id: 'proj-fs',
        name: 'Денис',
        voice_type: 'baritone',
        color_hex: '#84CC16',
        device_latency_ms: 0,
        discord_user_id: '',
      },
      {
        id: 'actor-2',
        project_id: 'proj-fs',
        name: 'Глеб',
        voice_type: 'tenor',
        color_hex: '#06B6D4',
        device_latency_ms: 0,
        discord_user_id: '',
      },
      {
        id: 'actor-idle',
        project_id: 'proj-fs',
        name: 'Свободный актёр',
        voice_type: 'alto',
        color_hex: '#F59E0B',
        device_latency_ms: 0,
        discord_user_id: '',
      },
    ],
    characters: [
      {
        id: 'char-1',
        project_id: 'proj-fs',
        actor_id: 'actor-1',
        name: 'Спайк',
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
        project_id: 'proj-fs',
        actor_id: 'actor-2',
        name: 'Джет',
        role: 'Main',
        gender: 'male',
        color_hex: '#14B8A6',
        muted: false,
        solo: false,
        note: '',
        avatar_url: '',
        aliases: [],
      },
      {
        id: 'char-3',
        project_id: 'proj-fs',
        actor_id: 'actor-1',
        name: 'Эд',
        role: 'Supporting',
        gender: 'female',
        color_hex: '#EC4899',
        muted: false,
        solo: false,
        note: '',
        avatar_url: '',
        aliases: [],
      },
      {
        id: 'char-unassigned',
        project_id: 'proj-fs',
        actor_id: '',
        name: 'Диктор',
        role: 'Minor',
        gender: 'neutral',
        color_hex: '#A855F7',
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

function setMockFullscreen(active: boolean): void {
  Object.defineProperty(document, 'fullscreenElement', {
    configurable: true,
    value: active ? document.body : null,
  });
  document.dispatchEvent(new Event('fullscreenchange'));
}

function mountMonitor(withUnassignedCue = false) {
  const pinia = createPinia();
  setActivePinia(pinia);
  const projectStore = useProjectStore();
  const transport = useTransportStore();

  projectStore.applySnapshot(makeSnapshot(withUnassignedCue));

  const mountEl = document.createElement('div');
  document.body.appendChild(mountEl);
  const app = createApp(VideoMonitor);
  app.use(pinia);
  app.mount(mountEl);

  const scrubberTrack = mountEl.querySelector('[aria-label^="Шкала видео"]') as HTMLElement | null;
  const scrubberWrap = scrubberTrack?.parentElement?.parentElement as HTMLElement | null;
  if (!scrubberWrap) {
    throw new Error('Expected scrubber wrapper inside VideoMonitor');
  }

  return { app, mountEl, scrubberWrap, projectStore, transport };
}

describe('Fullscreen hover multi-lane timeline overlay', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    setMockFullscreen(false);
  });

  afterEach(() => {
    setMockFullscreen(false);
    vi.useRealTimers();
    vi.restoreAllMocks();
    document.body.innerHTML = '';
  });

  it('does not open when hovering scrubber outside fullscreen mode', async () => {
    const ctx = mountMonitor();
    await nextTick();

    ctx.scrubberWrap.dispatchEvent(new Event('pointerenter'));
    await nextTick();

    expect(ctx.mountEl.querySelector('[data-testid="fullscreen-timeline-overlay"]')).toBeNull();
    ctx.app.unmount();
  });

  it('opens in actors mode by default in fullscreen, omits zero-cue actors, and shows unassigned lane when needed', async () => {
    const ctx = mountMonitor(true);
    setMockFullscreen(true);
    await nextTick();

    ctx.scrubberWrap.dispatchEvent(new Event('pointerenter'));
    await nextTick();

    const overlay = ctx.mountEl.querySelector('[data-testid="fullscreen-timeline-overlay"]') as HTMLElement | null;
    expect(overlay).not.toBeNull();
    expect(overlay!.textContent).toContain('Таймлайн актёров (3)');
    expect(overlay!.textContent).toContain('Денис');
    expect(overlay!.textContent).toContain('Глеб');
    expect(overlay!.textContent).toContain('Без актёра');
    expect(overlay!.textContent).not.toContain('Свободный актёр');

    ctx.app.unmount();
  });

  it('toggles to characters mode and preserves the selected mode across hover leave/re-enter', async () => {
    const ctx = mountMonitor(false);
    setMockFullscreen(true);
    await nextTick();

    ctx.scrubberWrap.dispatchEvent(new Event('pointerenter'));
    await nextTick();

    let overlay = ctx.mountEl.querySelector('[data-testid="fullscreen-timeline-overlay"]') as HTMLElement;
    expect(overlay.textContent).toContain('Таймлайн актёров (2)');

    const charsBtn = Array.from(overlay.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('По персонажам')
    );
    expect(charsBtn).toBeDefined();
    charsBtn!.click();
    await nextTick();

    expect(overlay.textContent).toContain('Таймлайн персонажей (3)');
    expect(overlay.textContent).toContain('Спайк');
    expect(overlay.textContent).toContain('Джет');
    expect(overlay.textContent).toContain('Эд');
    expect(overlay.textContent).not.toContain('Диктор');

    // Leave and wait past hide delay + leave transition, then re-enter
    ctx.scrubberWrap.dispatchEvent(new Event('pointerleave'));
    await vi.advanceTimersByTimeAsync(200);
    await nextTick();
    const leavingOverlay = ctx.mountEl.querySelector('[data-testid="fullscreen-timeline-overlay"]');
    if (leavingOverlay) {
      leavingOverlay.dispatchEvent(new Event('transitionend'));
      await nextTick();
    }
    expect(ctx.mountEl.querySelector('[data-testid="fullscreen-timeline-overlay"]')).toBeNull();

    ctx.scrubberWrap.dispatchEvent(new Event('pointerenter'));
    await nextTick();
    overlay = ctx.mountEl.querySelector('[data-testid="fullscreen-timeline-overlay"]') as HTMLElement;
    expect(overlay).not.toBeNull();
    expect(overlay.textContent).toContain('Таймлайн персонажей (3)');

    ctx.app.unmount();
  });

  it('formats centisecond timecode badge and selects cue + seeks when clicking a lane', async () => {
    const ctx = mountMonitor(false);
    ctx.transport.setTime(129.61);
    setMockFullscreen(true);
    await nextTick();

    ctx.scrubberWrap.dispatchEvent(new Event('pointerenter'));
    await nextTick();

    const badge = ctx.mountEl.querySelector('[data-testid="fullscreen-timeline-timecode"]');
    expect(badge?.textContent?.trim()).toBe('02:09.61');

    const overlay = ctx.mountEl.querySelector('[data-testid="fullscreen-timeline-overlay"]') as HTMLElement;
    const canvas = overlay.querySelector('canvas') as HTMLCanvasElement;
    const surface = canvas.parentElement as HTMLElement;
    expect(surface).not.toBeNull();

    surface.getBoundingClientRect = () =>
      ({
        left: 0,
        top: 0,
        right: 600,
        bottom: 52,
        width: 600,
        height: 52,
        x: 0,
        y: 0,
        toJSON: () => ({}),
      }) as DOMRect;

    // Duration is 300s; cue-1 (Денис, lane 0) is 10s..25s => x = 35px hits 17.5s
    surface.dispatchEvent(
      new MouseEvent('pointerdown', { bubbles: true, clientX: 35, clientY: 10 }) as PointerEvent
    );
    surface.dispatchEvent(
      new MouseEvent('pointerup', { bubbles: true, clientX: 35, clientY: 10 }) as PointerEvent
    );
    await nextTick();

    expect(ctx.projectStore.selectedCueId).toBe('cue-1');
    expect(ctx.transport.currentTimeSec).toBeCloseTo(10, 1);

    ctx.app.unmount();
  });

  it('closes immediately when exiting fullscreen mode', async () => {
    const ctx = mountMonitor(false);
    setMockFullscreen(true);
    await nextTick();

    ctx.scrubberWrap.dispatchEvent(new Event('pointerenter'));
    await nextTick();
    expect(ctx.mountEl.querySelector('[data-testid="fullscreen-timeline-overlay"]')).not.toBeNull();

    setMockFullscreen(false);
    await nextTick();
    expect(ctx.mountEl.querySelector('[data-testid="fullscreen-timeline-overlay"]')).toBeNull();

    ctx.app.unmount();
  });
});
