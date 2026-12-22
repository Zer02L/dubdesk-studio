import { createApp, nextTick } from 'vue';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ProjectSnapshotDTO } from '../api/client';
import VideoMonitor from '../components/VideoMonitor.vue';
import { selectPreferredHlsLevel } from '../components/video/useVideoEngines';
import { useProjectStore } from '../stores/project';
import { useRoomStore } from '../stores/room';
import { useTransportStore } from '../stores/transport';
import {
  formatVideoSourceSite,
  isPriorityVideoSource,
  streamAvailabilityBadge,
  VIDEO_PROVIDER_SITE_MAP,
} from '../utils/studioConstants';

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
  setState: (patch: {
    currentTime?: number;
    duration?: number;
    paused?: boolean;
    ended?: boolean;
    readyState?: number;
  }) => void;
  playSpy: ReturnType<typeof vi.fn>;
  pauseSpy: ReturnType<typeof vi.fn>;
  setPlayBehavior: (fn: () => Promise<void>) => void;
}

function installMockVideo(video: HTMLVideoElement, initialDuration = 4.958): MockVideoController {
  let curTime = 0;
  let curDuration = initialDuration;
  let isPaused = true;
  let isEnded = false;
  let curReadyState = 4;

  let playBehavior = async (): Promise<void> => {
    isPaused = false;
    isEnded = false;
    video.dispatchEvent(new Event('play'));
    video.dispatchEvent(new Event('playing'));
  };

  const playSpy = vi.fn<() => Promise<void>>(() => playBehavior());
  const pauseSpy = vi.fn<() => void>(() => {
    if (!isPaused) {
      isPaused = true;
      video.dispatchEvent(new Event('pause'));
    }
  });

  Object.defineProperty(video, 'currentTime', {
    configurable: true,
    get: () => curTime,
    set: (val: number) => {
      curTime = Math.max(0, Number.isFinite(curDuration) && curDuration > 0 ? Math.min(val, curDuration) : val);
      if (curTime < curDuration) {
        isEnded = false;
      }
    },
  });
  Object.defineProperty(video, 'duration', {
    configurable: true,
    get: () => curDuration,
  });
  Object.defineProperty(video, 'paused', {
    configurable: true,
    get: () => isPaused,
  });
  Object.defineProperty(video, 'ended', {
    configurable: true,
    get: () => isEnded,
  });
  Object.defineProperty(video, 'readyState', {
    configurable: true,
    get: () => curReadyState,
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
    value: vi.fn<() => void>(),
  });

  return {
    setState(patch) {
      if (patch.currentTime !== undefined) curTime = patch.currentTime;
      if (patch.duration !== undefined) curDuration = patch.duration;
      if (patch.paused !== undefined) isPaused = patch.paused;
      if (patch.ended !== undefined) isEnded = patch.ended;
      if (patch.readyState !== undefined) curReadyState = patch.readyState;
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

  it('applies a pre-mount transport.requestSeek target when video loadedmetadata fires', async () => {
    const ctx = mountMonitor(false);
    // Simulate seek requested from another tab (e.g. CastingPanel conflict marker) before VideoMonitor mounted
    ctx.transport.requestSeek(2.5);
    expect(ctx.transport.currentTimeSec).toBe(2.5);

    ctx.video.dispatchEvent(new Event('loadedmetadata'));
    await nextTick();

    expect(ctx.video.currentTime).toBeCloseTo(2.5, 2);
    expect(ctx.transport.currentTimeSec).toBeCloseTo(2.5, 2);

    ctx.app.unmount();
  });

  it('selectPreferredHlsLevel picks >=720p highest level and falls back to 480p only for old anime', () => {
    const hd = selectPreferredHlsLevel([
      { height: 360, bitrate: 400_000 },
      { height: 480, bitrate: 800_000 },
      { height: 720, bitrate: 1_800_000 },
      { height: 1080, bitrate: 3_400_000 },
    ]);
    expect(hd).toEqual({ bestLevel: 3, minBitrate: 1_800_000, qualifyingCount: 2 });

    const oldAnime = selectPreferredHlsLevel([
      { height: 240, bitrate: 300_000 },
      { height: 360, bitrate: 500_000 },
      { height: 480, bitrate: 900_000 },
    ]);
    expect(oldAnime).toEqual({ bestLevel: 2, minBitrate: 900_000, qualifyingCount: 1 });

    const cinema = selectPreferredHlsLevel([
      { width: 640, height: 480, bitrate: 900_000 },
      { width: 1920, height: 804, bitrate: 3_000_000 },
    ]);
    expect(cinema).toEqual({ bestLevel: 1, minBitrate: 3_000_000, qualifyingCount: 1 });

    expect(selectPreferredHlsLevel([{ bitrate: 1_500_000 }])).toEqual({
      bestLevel: -1,
      minBitrate: 0,
      qualifyingCount: 0,
    });
  });

  it('maps YummyAnime and its official mirrors as priority video sources', () => {
    expect(VIDEO_PROVIDER_SITE_MAP.ru_yummyanime).toBe('ru.yummyani.me');
    expect(formatVideoSourceSite('ru_yummyanime')).toBe('ru.yummyani.me');
    expect(isPriorityVideoSource('ru_yummyanime')).toBe(true);
    expect(isPriorityVideoSource('yummyanime_tv')).toBe(true);
    expect(isPriorityVideoSource('kodik_yummy')).toBe(true);
    expect(isPriorityVideoSource(undefined, 'ru.yummyani.me')).toBe(true);
    expect(isPriorityVideoSource(undefined, 'old.yummyani.me')).toBe(true);
    expect(isPriorityVideoSource(undefined, 'yummyanime.tv')).toBe(true);
    expect(isPriorityVideoSource(undefined, 'api.yani.tv')).toBe(true);
    expect(isPriorityVideoSource('anisubtv', 'anisub.tv')).toBe(false);
    expect(isPriorityVideoSource('nyaa_torrserve', 'nyaa.si')).toBe(false);
  });

  it('formats stream availability indicators for available, unavailable and unknown states', () => {
    expect(streamAvailabilityBadge({ availability: 'available' })).toMatchObject({
      label: 'Доступен',
    });
    expect(streamAvailabilityBadge({ availability: 'unavailable', availability_error: 'HTTP 404' })).toMatchObject({
      label: 'Недоступен · HTTP 404',
    });
    expect(streamAvailabilityBadge({ availability: 'unavailable' })).toMatchObject({
      label: 'Недоступен',
    });
    expect(streamAvailabilityBadge({})).toMatchObject({
      label: 'Не проверен',
    });
  });

  it('renders episode switcher in MonitorHeaderBar and steps to next/previous episode', async () => {
    const { useCatalogStore } = await import('../stores/catalog');
    const ctx = mountMonitor(false);
    const catalogStore = useCatalogStore();

    const base = makeSnapshot();
    ctx.projectStore.applySnapshot({
      ...base,
      episode: {
        id: 'ep-1',
        project_id: 'proj-play',
        mal_id: 52991,
        anilibria_id: 0,
        anidb_id: 0,
        imdb_id: '',
        media_type: 'anime',
        season: 1,
        episode_num: 1,
        episode_title: 'Начало',
        poster_url: '',
      },
    });
    catalogStore.details = {
      item: {
        id: 'shikimori:52991',
        provider: 'shikimori',
        type: 'anime',
        title_en: 'Player Test',
        title_ru: 'Тест плеера',
        mal_id: 52991,
        score_sources: [],
      },
      characters: [],
      episodes: [
        { season: 1, number: 1, title: 'Начало' },
        { season: 1, number: 2, title: 'Продолжение' },
      ],
    };
    await nextTick();

    const prevBtn = ctx.mountEl.querySelector('button[aria-label="Предыдущая серия"]') as HTMLButtonElement | null;
    const nextBtn = ctx.mountEl.querySelector('button[aria-label="Следующая серия"]') as HTMLButtonElement | null;
    expect(prevBtn).not.toBeNull();
    expect(nextBtn).not.toBeNull();
    expect(prevBtn?.disabled).toBe(true);
    expect(nextBtn?.disabled).toBe(false);
    expect(ctx.mountEl.textContent).toContain('S01E01');

    const stepSpy = vi.spyOn(catalogStore, 'stepEpisode').mockResolvedValue(true);
    nextBtn?.click();
    await nextTick();
    expect(stepSpy).toHaveBeenCalledWith(1);

    // Movie projects hide episode switcher
    ctx.projectStore.applySnapshot({
      ...base,
      episode: {
        id: 'ep-mov',
        project_id: 'proj-play',
        mal_id: 52991,
        anilibria_id: 0,
        anidb_id: 0,
        imdb_id: '',
        media_type: 'movie',
        season: 0,
        episode_num: 0,
        episode_title: 'Фильм',
        poster_url: '',
      },
    });
    await nextTick();
    expect(ctx.mountEl.querySelector('button[aria-label="Следующая серия"]')).toBeNull();

    ctx.app.unmount();
  });

  it('auto-hides player HUD after inactivity during playback and wakes on pointermove, keydown, hover, or popover', async () => {
    const ctx = mountMonitor(false);
    await nextTick();

    const topHud = ctx.mountEl.querySelector('[data-testid="player-top-hud"]') as HTMLElement;
    const bottomHud = ctx.mountEl.querySelector('[data-testid="player-bottom-hud"]') as HTMLElement;
    expect(topHud.className).toContain('opacity-100');

    // While paused, HUD stays visible indefinitely
    vi.advanceTimersByTime(5000);
    await nextTick();
    expect(topHud.className).toContain('opacity-100');

    // Start playing -> after 2500ms idle HUD hides and cursor hides
    ctx.ctrl.setState({ paused: false });
    ctx.video.dispatchEvent(new Event('play'));
    await nextTick();
    vi.advanceTimersByTime(2500);
    await nextTick();
    expect(topHud.className).toContain('opacity-0');
    expect(bottomHud.className).toContain('opacity-0');
    expect(ctx.video.className).toContain('cursor-none');

    // Pointer move wakes HUD immediately
    ctx.mountEl.firstElementChild!.dispatchEvent(
      new MouseEvent('pointermove', { bubbles: true, clientX: 120, clientY: 120 })
    );
    await nextTick();
    expect(topHud.className).toContain('opacity-100');
    expect(ctx.video.className).not.toContain('cursor-none');

    // Idle hides again, then keydown wakes
    vi.advanceTimersByTime(2500);
    await nextTick();
    expect(topHud.className).toContain('opacity-0');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight' }));
    await nextTick();
    expect(topHud.className).toContain('opacity-100');

    // Hovering bottom HUD keeps controls visible
    bottomHud.dispatchEvent(new Event('pointerenter'));
    vi.advanceTimersByTime(4000);
    await nextTick();
    expect(topHud.className).toContain('opacity-100');

    // Leaving hover lets it hide again
    bottomHud.dispatchEvent(new Event('pointerleave'));
    vi.advanceTimersByTime(2500);
    await nextTick();
    expect(topHud.className).toContain('opacity-0');

    ctx.app.unmount();
  });

  it('opens upgraded EpisodeSwitcher popover with season tabs, grid view, and manual jump', async () => {
    const { useCatalogStore } = await import('../stores/catalog');
    const ctx = mountMonitor(false);
    const catalogStore = useCatalogStore();

    const base = makeSnapshot();
    ctx.projectStore.applySnapshot({
      ...base,
      episode: {
        id: 'ep-1',
        project_id: 'proj-play',
        mal_id: 52991,
        anilibria_id: 0,
        anidb_id: 0,
        imdb_id: '',
        media_type: 'anime',
        season: 1,
        episode_num: 1,
        episode_title: 'Начало',
        poster_url: '',
      },
    });
    catalogStore.details = {
      item: {
        id: 'shikimori:52991',
        provider: 'shikimori',
        type: 'anime',
        title_en: 'Player Test',
        title_ru: 'Тест плеера',
        mal_id: 52991,
        score_sources: [],
      },
      characters: [],
      episodes: [
        { season: 1, number: 1, title: 'S1E1' },
        { season: 1, number: 2, title: 'S1E2' },
        { season: 2, number: 1, title: 'S2E1' },
      ],
    };
    await nextTick();

    const epTrigger = ctx.mountEl.querySelector('button[aria-label="Выбрать серию"]') as HTMLButtonElement;
    epTrigger.click();
    await nextTick();

    const popover = ctx.mountEl.querySelector('[data-testid="episode-switcher-popover"]') as HTMLElement;
    expect(popover).not.toBeNull();
    expect(popover.textContent).toContain('Сезон 1');
    expect(popover.textContent).toContain('Сезон 2');

    // Manual jump to S2E1 calls switchToEpisode(2, 1)
    const switchSpy = vi.spyOn(catalogStore, 'switchToEpisode').mockResolvedValue(true);
    const seasonInput = popover.querySelector('input[aria-label="Номер сезона"]') as HTMLInputElement;
    const episodeInput = popover.querySelector('input[aria-label="Номер серии"]') as HTMLInputElement;
    seasonInput.value = '2';
    seasonInput.dispatchEvent(new Event('input'));
    episodeInput.value = '1';
    episodeInput.dispatchEvent(new Event('input'));
    popover.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }));
    await nextTick();

    expect(switchSpy).toHaveBeenCalledWith(2, 1);
    ctx.app.unmount();
  });

  it('opens in-stage VideoSourcePopover and SubtitleSourcePopover mutually exclusively', async () => {
    const { apiClient } = await import('../api/client');
    const getSpy = vi.spyOn(apiClient, 'GET').mockImplementation((async (url: string) => {
      if (url === '/api/catalog/videos') {
        return {
          data: {
            sources: [
              {
                id: 'v1',
                provider: 'ru_yummyanime',
                source_site: 'ru.yummyani.me',
                source_label: 'ru.yummyani.me',
                title: 'Ep 1',
                stream_url: 'https://ru.yummyani.me/ep1.m3u8',
                stream_type: 'hls',
                quality: '1080p',
                is_original_audio: true,
                has_russian_dub: false,
                has_subtitles: false,
                subtitle_mode: 'none',
                proxy_required: true,
                score: 300,
              },
            ],
            statuses: [],
          },
        };
      }
      if (url === '/api/catalog/subtitles') {
        return {
          data: {
            tracks: [
              {
                id: 's1',
                lang: 'ru',
                lang_label: 'RU',
                url: 'https://smotret-anime.co/1.ass',
                filename: 'Ep1.ass',
                source: 'Anime365 · ASS',
                format: 'ASS',
              },
            ],
            statuses: [],
          },
        };
      }
      return { data: undefined };
    }) as unknown as typeof apiClient.GET);

    const ctx = mountMonitor(false);
    await nextTick();

    const videoBtn = ctx.mountEl.querySelector('button[aria-label="Выбор источника видео"]') as HTMLButtonElement;
    const subBtn = ctx.mountEl.querySelector('button[aria-label="Выбор источника субтитров"]') as HTMLButtonElement;

    videoBtn.click();
    await nextTick();
    await Promise.resolve();
    await nextTick();
    expect(ctx.mountEl.querySelector('[data-testid="video-source-popover"]')).not.toBeNull();
    expect(ctx.mountEl.querySelector('[data-testid="subtitle-source-popover"]')).toBeNull();

    // Switching to subtitle popover closes video popover
    subBtn.click();
    await nextTick();
    await Promise.resolve();
    await nextTick();
    expect(ctx.mountEl.querySelector('[data-testid="video-source-popover"]')).toBeNull();
    expect(ctx.mountEl.querySelector('[data-testid="subtitle-source-popover"]')).not.toBeNull();
    expect(getSpy).toHaveBeenCalledWith('/api/catalog/subtitles', expect.anything());

    ctx.app.unmount();
  });

  it('builds FHD-to-480p quality state for variant, adaptive HLS, and local video modes', async () => {
    const { buildPlayerQualityState } = await import('../components/video/playerQuality');

    const variantState = buildPlayerQualityState({
      activeUrl: 'https://old.tut-video.net/1080.mpd',
      activeKind: 'hls',
      activeQualities: [
        { quality: '360p', height: 360, stream_url: 'https://old.tut-video.net/360.mpd' },
        { quality: '480p', height: 480, stream_url: 'https://old.tut-video.net/480.mpd' },
        { quality: '720p', height: 720, stream_url: 'https://old.tut-video.net/720.mpd' },
        { quality: '1080p', height: 1080, stream_url: 'https://old.tut-video.net/1080.mpd' },
      ],
      activeSourceQuality: '1080p',
      hlsLevels: [],
      selectedHlsLevel: -1,
      activeHlsHeight: 0,
      isLocalProjectVideo: false,
      localHlsHeight: 0,
      sourceVideoHeight: 0,
    });
    expect(variantState.options.map((o) => `${o.label}:${o.badge}`)).toEqual(['1080p:FHD', '720p:HD', '480p:SD']);
    expect(variantState.triggerLabel).toBe('1080p');

    const hlsState = buildPlayerQualityState({
      activeUrl: 'https://cdn.example/master.m3u8',
      activeKind: 'hls',
      activeQualities: [],
      activeSourceQuality: '',
      hlsLevels: [
        { index: 0, height: 1080, width: 1920, bitrate: 3_500_000, label: '1080p' },
        { index: 1, height: 720, width: 1280, bitrate: 1_800_000, label: '720p' },
        { index: 2, height: 480, width: 854, bitrate: 900_000, label: '480p' },
      ],
      selectedHlsLevel: -1,
      activeHlsHeight: 1080,
      isLocalProjectVideo: false,
      localHlsHeight: 0,
      sourceVideoHeight: 0,
    });
    expect(hlsState.options.map((o) => o.label)).toEqual(['Авто', '1080p', '720p', '480p']);
    expect(hlsState.activeId).toBe('hls:auto');
    expect(hlsState.triggerLabel).toBe('1080p');

    const localState = buildPlayerQualityState({
      activeUrl: '/api/projects/proj-1/media/hls/playlist.m3u8',
      activeKind: 'hls',
      activeQualities: [],
      activeSourceQuality: '',
      hlsLevels: [],
      selectedHlsLevel: -1,
      activeHlsHeight: 0,
      isLocalProjectVideo: true,
      localHlsHeight: 720,
      sourceVideoHeight: 1080,
    });
    expect(localState.options.map((o) => `${o.label}:${o.badge}`)).toEqual(['1080p:FHD', '720p:HD', '480p:SD']);
    expect(localState.activeId).toBe('local:720');
    expect(localState.triggerLabel).toBe('720p');
  });

  it('switches Aksor/YummyAnime quality from 1080p to 480p via QualityPopover while preserving playback time', async () => {
    const ctx = mountMonitor(false);
    const qualities = [
      {
        quality: '1080p',
        height: 1080,
        stream_url: 'https://old.tut-video.net/1080.mpd',
        stream_type: 'hls',
        codec: 'DASH→HLS',
      },
      {
        quality: '720p',
        height: 720,
        stream_url: 'https://old.tut-video.net/720.mpd',
        stream_type: 'hls',
        codec: 'DASH→HLS',
      },
      {
        quality: '480p',
        height: 480,
        stream_url: 'https://old.tut-video.net/480.mpd',
        stream_type: 'hls',
        codec: 'DASH→HLS',
      },
    ];
    ctx.projectStore.setOnlineVideoSource(
      'https://old.tut-video.net/1080.mpd',
      'hls',
      'ru.yummyani.me · E01 (1080p)',
      true,
      'ru.yummyani.me',
      qualities
    );
    const persistSpy = vi
      .spyOn(ctx.projectStore, 'persistOnlineVideoSource')
      .mockImplementation(async (url, kind, label, proxy, _dur, site, q) => {
        ctx.projectStore.setOnlineVideoSource(url, kind, label, proxy, site, q);
      });
    ctx.transport.setPlaying(true);
    Object.defineProperty(ctx.video, 'currentTime', { value: 42.5, writable: true, configurable: true });
    await nextTick();

    const trigger = ctx.mountEl.querySelector('button[aria-label="Выбор качества видео"]') as HTMLButtonElement;
    expect(trigger).not.toBeNull();
    expect(trigger.textContent).toContain('1080p');

    trigger.click();
    await nextTick();

    const popover = ctx.mountEl.querySelector('[data-testid="video-quality-popover"]') as HTMLElement;
    expect(popover).not.toBeNull();
    expect(popover.textContent).toContain('1080p');
    expect(popover.textContent).toContain('FHD');
    expect(popover.textContent).toContain('720p');
    expect(popover.textContent).toContain('HD');
    expect(popover.textContent).toContain('480p');
    expect(popover.textContent).toContain('SD');

    // Bottom HUD stays visible while quality popover is open even after idle timeout
    const bottomHud = ctx.mountEl.querySelector('[data-testid="player-bottom-hud"]') as HTMLElement;
    expect(bottomHud.className).toContain('opacity-100');

    const btn480 = [...popover.querySelectorAll('button')].find((b) => b.textContent?.includes('480p'))!;
    btn480.click();
    await nextTick();

    expect(persistSpy).toHaveBeenCalledWith(
      'https://old.tut-video.net/480.mpd',
      'hls',
      'ru.yummyani.me · E01 (480p)',
      true,
      undefined,
      'ru.yummyani.me',
      qualities
    );
    expect(ctx.projectStore.activeVideoUrl).toBe('https://old.tut-video.net/480.mpd');
    expect(ctx.mountEl.querySelector('[data-testid="video-quality-popover"]')).toBeNull();

    // When new metadata arrives, playback position is preserved
    Object.defineProperty(ctx.video, 'duration', { value: 1440, configurable: true });
    Object.defineProperty(ctx.video, 'currentTime', { value: 0, writable: true, configurable: true });
    ctx.video.dispatchEvent(new Event('loadedmetadata'));
    await nextTick();
    expect(ctx.video.currentTime).toBeCloseTo(42.5, 1);

    ctx.app.unmount();
  });
});
