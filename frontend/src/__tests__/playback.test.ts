import { createApp, nextTick } from 'vue';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ProjectSnapshotDTO } from '../api/client';
import VideoMonitor from '../components/VideoMonitor.vue';
import { useProjectStore } from '../stores/project';
import { useRoomStore } from '../stores/room';
import { useTransportStore } from '../stores/transport';

function makeSnapshot(): ProjectSnapshotDTO {
  return {
    project: {
      id: 'proj-play',
      slug: 'play',
      folder_name: 'play_1',
      title_ru: 'Тест плеера',
      title_en: 'Player Test',
      fps_num: 24000,
      fps_den: 1001,
      duration_ms: 1416000,
      created_at: 1000,
      updated_at: 1000,
    },
    media_assets: [
      {
        id: 'media-1',
        project_id: 'proj-play',
        kind: 'original_video',
        rel_path: 'media/clip.mp4',
        codec_info_json: '{}',
        audio_track_index: 0,
        duration_ms: 4958,
        sample_rate: 48000,
        created_at: 1000,
      },
    ],
    actors: [],
    characters: [],
    cues: [],
    audio_tracks: [],
    subtitle_styles: [],
    render_jobs: [],
    fonts: [],
  };
}

interface MockVideoController {
  setState: (patch: { currentTime?: number; duration?: number; paused?: boolean; ended?: boolean; readyState?: number }) => void;
  playSpy: ReturnType<typeof vi.fn>;
  pauseSpy: ReturnType<typeof vi.fn>;
  setPlayBehavior: (fn: () => Promise<void>) => void;
}

function installMockVideo(video: HTMLVideoElement, initialDuration = 4.958): MockVideoController {
  let _currentTime = 0;
  let _duration = initialDuration;
  let _paused = true;
  let _ended = false;
  let _readyState = 4;

  let playBehavior = async (): Promise<void> => {
    _paused = false;
    _ended = false;
    video.dispatchEvent(new Event('play'));
    video.dispatchEvent(new Event('playing'));
  };

  const playSpy = vi.fn(() => playBehavior());
  const pauseSpy = vi.fn(() => {
    if (!_paused) {
      _paused = true;
      video.dispatchEvent(new Event('pause'));
    }
  });

  Object.defineProperty(video, 'currentTime', {
    configurable: true,
    get: () => _currentTime,
    set: (val: number) => {
      _currentTime = Math.max(0, Number.isFinite(_duration) && _duration > 0 ? Math.min(val, _duration) : val);
      if (_currentTime < _duration) {
        _ended = false;
      }
    },
  });
  Object.defineProperty(video, 'duration', {
    configurable: true,
    get: () => _duration,
  });
  Object.defineProperty(video, 'paused', {
    configurable: true,
    get: () => _paused,
  });
  Object.defineProperty(video, 'ended', {
    configurable: true,
    get: () => _ended,
  });
  Object.defineProperty(video, 'readyState', {
    configurable: true,
    get: () => _readyState,
  });
  Object.defineProperty(video, 'play', {
    configurable: true,
    value: playSpy,
  });
  Object.defineProperty(video, 'pause', {
    configurable: true,
    value: pauseSpy,
  });
  Object.defineProperty(video, 'load', {
    configurable: true,
    value: vi.fn(),
  });

  return {
    setState(patch) {
      if (patch.currentTime !== undefined) _currentTime = patch.currentTime;
      if (patch.duration !== undefined) _duration = patch.duration;
      if (patch.paused !== undefined) _paused = patch.paused;
      if (patch.ended !== undefined) _ended = patch.ended;
      if (patch.readyState !== undefined) _readyState = patch.readyState;
    },
    playSpy,
    pauseSpy,
    setPlayBehavior(fn) {
      playBehavior = fn;
    },
  };
}

function mountMonitor(connected = true) {
  const pinia = createPinia();
  setActivePinia(pinia);
  const projectStore = useProjectStore();
  const roomStore = useRoomStore();
  const transport = useTransportStore();

  projectStore.applySnapshot(makeSnapshot());
  projectStore.resolveDefaultVideoSource();
  roomStore.connected = connected;
  roomStore.role = 'host';

  const sendTransportSpy = vi.spyOn(roomStore.client, 'sendTransport').mockImplementation(() => {});
  const sendBufferingSpy = vi.spyOn(roomStore.client, 'sendBuffering').mockImplementation(() => {});

  const mountEl = document.createElement('div');
  document.body.appendChild(mountEl);
  const app = createApp(VideoMonitor);
  app.use(pinia);
  app.mount(mountEl);

  const video = mountEl.querySelector('video');
  if (!video) {
    throw new Error('Expected <video> element inside VideoMonitor');
  }
  const ctrl = installMockVideo(video, 4.958);

  return {
    app,
    mountEl,
    video,
    ctrl,
    projectStore,
    roomStore,
    transport,
    sendTransportSpy,
    sendBufferingSpy,
  };
}

describe('VideoMonitor playback and room sync regressions', () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    document.body.innerHTML = '';
  });

  it('calls video.play() synchronously inside Play click when room is connected and updates button state', async () => {
    const ctx = mountMonitor(true);
    await nextTick();

    const playBtn = ctx.mountEl.querySelector('button[title="Воспроизведение (Space)"]') as HTMLButtonElement | null;
    expect(playBtn).not.toBeNull();

    playBtn!.click();

    expect(ctx.ctrl.playSpy).toHaveBeenCalledTimes(1);
    expect(ctx.sendTransportSpy).toHaveBeenCalledWith({ action: 'play', mediaSec: 0 });
    await nextTick();

    expect(ctx.transport.playing).toBe(true);
    expect(ctx.mountEl.querySelector('button[title="Пауза (Space)"]')).not.toBeNull();

    ctx.app.unmount();
  });

  it('rewinds to 0 and plays when Play is clicked at EOF (ended === true)', async () => {
    const ctx = mountMonitor(true);
    ctx.video.dispatchEvent(new Event('loadedmetadata'));
    ctx.ctrl.setState({ currentTime: 4.958, paused: true, ended: true });
    ctx.roomStore.autoplayBlocked = true;
    await nextTick();

    const playBtn = ctx.mountEl.querySelector('button[title="Воспроизведение (Space)"]') as HTMLButtonElement;
    playBtn.click();
    await nextTick();

    expect(ctx.video.currentTime).toBe(0);
    expect(ctx.roomStore.autoplayBlocked).toBe(false);
    expect(ctx.ctrl.playSpy).toHaveBeenCalledTimes(1);
    expect(ctx.sendTransportSpy).toHaveBeenCalledWith({ action: 'play', mediaSec: 0 });

    ctx.app.unmount();
  });

  it('stops cleanly on ended without looping seeks or re-playing on subsequent drift ticks', async () => {
    const ctx = mountMonitor(true);
    ctx.video.dispatchEvent(new Event('loadedmetadata'));
    ctx.roomStore.anchor = {
      ...ctx.roomStore.anchor,
      revision: 2,
      state: 'playing',
      anchorMediaSec: 0,
      anchorServerUtcMs: ctx.roomStore.client.serverNowMs(),
    };
    await nextTick();

    ctx.ctrl.playSpy.mockClear();
    ctx.sendTransportSpy.mockClear();

    // Simulate natural end of video
    ctx.ctrl.setState({ currentTime: 4.958, paused: true, ended: true });
    ctx.video.dispatchEvent(new Event('ended'));
    await nextTick();

    expect(ctx.transport.playing).toBe(false);
    expect(ctx.sendTransportSpy).toHaveBeenCalledWith({ action: 'pause', mediaSec: 4.958 });

    // Even if server anchor echo arrives or drift ticks run, do not restart playback at EOF
    ctx.roomStore.anchor = {
      ...ctx.roomStore.anchor,
      revision: 3,
      state: 'paused',
      anchorMediaSec: 4.958,
      anchorServerUtcMs: ctx.roomStore.client.serverNowMs(),
    };
    await nextTick();
    vi.advanceTimersByTime(1200);
    await nextTick();

    expect(ctx.ctrl.playSpy).not.toHaveBeenCalled();

    ctx.app.unmount();
  });

  it('ignores AbortError for autoplayBlocked, sets autoplayBlocked on NotAllowedError, and clears on Play click', async () => {
    const ctx = mountMonitor(true);
    await nextTick();

    const abortErr = Object.assign(new Error('The play() request was interrupted'), { name: 'AbortError' });
    ctx.ctrl.setPlayBehavior(() => Promise.reject(abortErr));

    const playBtn = ctx.mountEl.querySelector('button[title="Воспроизведение (Space)"]') as HTMLButtonElement;
    playBtn.click();
    await Promise.resolve();
    await Promise.resolve();
    await nextTick();
    expect(ctx.roomStore.autoplayBlocked).toBe(false);

    const notAllowedErr = Object.assign(new Error('Autoplay prevented'), { name: 'NotAllowedError' });
    ctx.ctrl.setPlayBehavior(() => Promise.reject(notAllowedErr));

    ctx.roomStore.anchor = {
      ...ctx.roomStore.anchor,
      revision: 10,
      state: 'playing',
      anchorMediaSec: 0,
      anchorServerUtcMs: ctx.roomStore.client.serverNowMs(),
    };
    await nextTick();
    await Promise.resolve();
    await Promise.resolve();
    await nextTick();
    expect(ctx.roomStore.autoplayBlocked).toBe(true);

    // Clicking Play clears autoplayBlocked and starts playback synchronously
    ctx.ctrl.setPlayBehavior(async () => {
      ctx.ctrl.setState({ paused: false, ended: false });
      ctx.video.dispatchEvent(new Event('play'));
    });
    playBtn.click();
    expect(ctx.roomStore.autoplayBlocked).toBe(false);
    expect(ctx.ctrl.playSpy).toHaveBeenCalled();

    ctx.app.unmount();
  });

  it('does not pause on small future NTP clock jitter (15 ms), but holds during 2400 ms pre-roll', async () => {
    const ctx = mountMonitor(true);
    ctx.video.dispatchEvent(new Event('loadedmetadata'));
    ctx.ctrl.setState({ paused: false, currentTime: 1.0 });
    await nextTick();

    ctx.ctrl.pauseSpy.mockClear();

    // Small 15 ms NTP clock offset should NOT pause active playback
    ctx.roomStore.anchor = {
      ...ctx.roomStore.anchor,
      revision: 4,
      state: 'playing',
      anchorMediaSec: 1.0,
      anchorServerUtcMs: ctx.roomStore.client.serverNowMs() + 15,
    };
    await nextTick();
    expect(ctx.ctrl.pauseSpy).not.toHaveBeenCalled();

    // Genuine 2400 ms Ready-Barrier pre-roll MUST hold paused until countdown finishes
    ctx.roomStore.anchor = {
      ...ctx.roomStore.anchor,
      revision: 5,
      state: 'playing',
      anchorMediaSec: 1.0,
      anchorServerUtcMs: ctx.roomStore.client.serverNowMs() + 2400,
    };
    await nextTick();
    expect(ctx.ctrl.pauseSpy).toHaveBeenCalledTimes(1);

    ctx.app.unmount();
  });

  it('uses actual media duration (4.958s) on loadedmetadata without clamping short clips to 10s', async () => {
    const ctx = mountMonitor(false);
    ctx.video.dispatchEvent(new Event('loadedmetadata'));
    await nextTick();

    expect(ctx.projectStore.durationSec).toBeCloseTo(4.958, 3);
    expect(ctx.mountEl.textContent).toContain('00:04.958');
    expect(ctx.mountEl.textContent).not.toContain('00:10.000');

    ctx.app.unmount();
  });
});
