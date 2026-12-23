import { createPinia, setActivePinia } from 'pinia';
import { createApp, nextTick } from 'vue';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ProjectSnapshotDTO } from '../api/client';
import RoleAssignmentList from '../components/casting/RoleAssignmentList.vue';
import { useProjectStore } from '../stores/project';
import { useSystemStore } from '../stores/system';

function makeSnapshot(overrides: Partial<ProjectSnapshotDTO> = {}): ProjectSnapshotDTO {
  return {
    project: {
      id: 'proj-vs',
      slug: 'voice-test',
      folder_name: 'voice_test',
      title_ru: 'Тест голосов',
      title_en: 'Voice Test',
      fps_num: 24000,
      fps_den: 1001,
      duration_ms: 60000,
      created_at: 1,
      updated_at: 1,
    },
    media_assets: [
      {
        id: 'vid-1',
        project_id: 'proj-vs',
        kind: 'original_video',
        rel_path: 'media/source.mp4',
        codec_info_json: '{}',
        audio_track_index: 0,
        duration_ms: 60000,
        sample_rate: 48000,
        created_at: 10,
      },
    ],
    actors: [
      {
        id: 'act-1',
        project_id: 'proj-vs',
        name: 'Алексей',
        voice_type: 'Баритон',
        gender: 'male',
        color_hex: '#3B82F6',
        device_latency_ms: 0,
        discord_user_id: '',
      },
    ],
    characters: [
      {
        id: 'ch-1',
        project_id: 'proj-vs',
        name: 'Спайк',
        role: 'Main',
        gender: 'male',
        actor_id: 'act-1',
        color_hex: '#3B82F6',
        muted: false,
        solo: false,
        note: '',
        avatar_url: '',
        aliases: [],
      },
      {
        id: 'ch-2',
        project_id: 'proj-vs',
        name: 'Джет',
        role: 'Supporting',
        gender: 'male',
        actor_id: '',
        color_hex: '#F59E0B',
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
        project_id: 'proj-vs',
        character_id: 'ch-1',
        start_ms: 2000,
        end_ms: 5200,
        text: 'Первая реплика Спайка',
        secondary_text: '',
        status: 'pending',
        active_take_id: '',
        review_note: '',
        sort_order: 0,
        takes: [],
      },
      {
        id: 'cue-2',
        project_id: 'proj-vs',
        character_id: 'ch-1',
        start_ms: 20000,
        end_ms: 23500,
        text: 'Вторая реплика Спайка',
        secondary_text: '',
        status: 'pending',
        active_take_id: '',
        review_note: '',
        sort_order: 1,
        takes: [],
      },
      {
        id: 'cue-3',
        project_id: 'proj-vs',
        character_id: 'ch-2',
        start_ms: 30000,
        end_ms: 33200,
        text: 'Реплика Джета',
        secondary_text: '',
        status: 'pending',
        active_take_id: '',
        review_note: '',
        sort_order: 2,
        takes: [],
      },
    ],
    audio_tracks: [],
    subtitle_styles: [],
    render_jobs: [],
    fonts: [],
    ...overrides,
  };
}

function makeAudioResponse(meta: { index: number; total: number; cueId: string; startMs: number; durMs: number }) {
  return new Response(new Uint8Array([0, 1, 2, 3, 4]), {
    status: 200,
    headers: {
      'Content-Type': 'audio/mp4',
      'X-Voice-Sample-Index': String(meta.index),
      'X-Voice-Sample-Total': String(meta.total),
      'X-Voice-Sample-Cue-Id': meta.cueId,
      'X-Voice-Sample-Start-Ms': String(meta.startMs),
      'X-Voice-Sample-Duration-Ms': String(meta.durMs),
    },
  });
}

async function flushAsync(): Promise<void> {
  await Promise.resolve();
  await Promise.resolve();
  await nextTick();
  await new Promise((r) => setTimeout(r, 0));
  await nextTick();
}

describe('RoleAssignmentList voice samples', () => {
  let blobSeq = 0;
  let createObjectURLMock: ReturnType<typeof vi.fn>;
  let revokeObjectURLMock: ReturnType<typeof vi.fn>;
  let playSpy: ReturnType<typeof vi.spyOn>;
  let pauseSpy: ReturnType<typeof vi.spyOn>;
  let mountEl: HTMLDivElement;

  beforeEach(() => {
    blobSeq = 0;
    createObjectURLMock = vi.fn<typeof URL.createObjectURL>(() => `blob:voice-${++blobSeq}`);
    revokeObjectURLMock = vi.fn<typeof URL.revokeObjectURL>();
    vi.stubGlobal(
      'URL',
      Object.assign(URL, { createObjectURL: createObjectURLMock, revokeObjectURL: revokeObjectURLMock })
    );
    playSpy = vi.spyOn(HTMLAudioElement.prototype, 'play').mockResolvedValue(undefined);
    pauseSpy = vi.spyOn(HTMLAudioElement.prototype, 'pause').mockImplementation(() => {});
    mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
  });

  afterEach(() => {
    mountEl.remove();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('plays sample, cycles candidates, reuses blob cache, and displays spoken cue text', async () => {
    const fetchMock = vi.fn<typeof fetch>(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.includes('index=1')) {
        return makeAudioResponse({ index: 1, total: 2, cueId: 'cue-2', startMs: 20000, durMs: 3800 });
      }
      return makeAudioResponse({ index: 0, total: 2, cueId: 'cue-1', startMs: 2000, durMs: 3500 });
    });
    vi.stubGlobal('fetch', fetchMock);

    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    projectStore.applySnapshot(makeSnapshot());

    const app = createApp(RoleAssignmentList);
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    const playBtn = mountEl.querySelector('[data-testid="voice-sample-play"]') as HTMLButtonElement | null;
    expect(playBtn).not.toBeNull();
    expect(playBtn!.disabled).toBe(false);

    playBtn!.click();
    await flushAsync();

    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(String(fetchMock.mock.calls[0][0])).toContain('/api/projects/proj-vs/characters/ch-1/voice-sample?index=0');
    expect(playSpy).toHaveBeenCalledTimes(1);

    const nowPlaying = mountEl.querySelector('[data-testid="voice-sample-now-playing"]');
    expect(nowPlaying).not.toBeNull();
    expect(nowPlaying!.textContent).toContain('Спайк');
    expect(nowPlaying!.textContent).toContain('Первая реплика Спайка');
    expect(nowPlaying!.textContent).toContain('1/2');

    // Cycle to next candidate (index=1)
    const nextBtn = mountEl.querySelector('[data-testid="voice-sample-next"]') as HTMLButtonElement | null;
    expect(nextBtn).not.toBeNull();
    nextBtn!.click();
    await flushAsync();

    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(String(fetchMock.mock.calls[1][0])).toContain('index=1');
    expect(mountEl.querySelector('[data-testid="voice-sample-now-playing"]')?.textContent).toContain(
      'Вторая реплика Спайка'
    );
    expect(mountEl.querySelector('[data-testid="voice-sample-now-playing"]')?.textContent).toContain('2/2');

    // Stop then replay index=1 -> blob cache hit, no extra fetch
    playBtn!.click();
    await nextTick();
    expect(pauseSpy).toHaveBeenCalled();

    playBtn!.click();
    await flushAsync();
    expect(fetchMock).toHaveBeenCalledTimes(2);

    app.unmount();
    expect(revokeObjectURLMock).toHaveBeenCalled();
  });

  it('invalidates blob cache when video asset changes or cues shift', async () => {
    const fetchMock = vi.fn<typeof fetch>(async () =>
      makeAudioResponse({ index: 0, total: 2, cueId: 'cue-1', startMs: 2000, durMs: 3500 })
    );
    vi.stubGlobal('fetch', fetchMock);

    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    projectStore.applySnapshot(makeSnapshot());

    const app = createApp(RoleAssignmentList);
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    const playBtn = mountEl.querySelector('[data-testid="voice-sample-play"]') as HTMLButtonElement;
    playBtn.click();
    await flushAsync();
    expect(fetchMock).toHaveBeenCalledTimes(1);

    // Replace video asset -> revokes blob URLs and clears cache
    projectStore.applySnapshot(
      makeSnapshot({
        media_assets: [
          {
            id: 'vid-2',
            project_id: 'proj-vs',
            kind: 'original_video',
            rel_path: 'media/source_new.mp4',
            codec_info_json: '{}',
            audio_track_index: 0,
            duration_ms: 60000,
            sample_rate: 48000,
            created_at: 20,
          },
        ],
      })
    );
    await nextTick();
    expect(revokeObjectURLMock).toHaveBeenCalledTimes(1);

    playBtn.click();
    await flushAsync();
    expect(fetchMock).toHaveBeenCalledTimes(2);

    // Shift cues -> invalidates again
    const shifted = makeSnapshot();
    shifted.media_assets[0].id = 'vid-2';
    shifted.media_assets[0].created_at = 20;
    shifted.cues[0].start_ms = 2500;
    projectStore.applySnapshot(shifted);
    await nextTick();
    expect(revokeObjectURLMock).toHaveBeenCalledTimes(2);

    app.unmount();
  });

  it('disables play button with Russian tooltip when video or FFmpeg is unavailable', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    const systemStore = useSystemStore();

    projectStore.applySnapshot(makeSnapshot({ media_assets: [] }));
    const app = createApp(RoleAssignmentList);
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    const playBtn = mountEl.querySelector('[data-testid="voice-sample-play"]') as HTMLButtonElement;
    expect(playBtn.disabled).toBe(true);
    expect(playBtn.title).toContain('Сначала выберите или загрузите видео серии');

    projectStore.applySnapshot(makeSnapshot());
    systemStore.health = {
      version: 'dev',
      status: 'ok',
      data_dir: '/tmp',
      listen_addr: '127.0.0.1:8080',
      lan_urls: [],
      tls_enabled: false,
      ffmpeg: {
        available: false,
        ffmpeg_path: '',
        ffprobe_path: '',
        hw_encoder: '',
        source: '',
        version: '',
        install_hint: '',
      },
      ai_worker: { available: false, url: 'http://127.0.0.1:8787', models: [] },
    };
    await nextTick();
    expect(playBtn.disabled).toBe(true);
    expect(playBtn.title).toContain('FFmpeg не найден');

    app.unmount();
  });

  it('prefetches speaking characters in batch mode and supports cancel', async () => {
    let resolveFirst: ((r: Response) => void) | null = null;
    const fetchMock = vi.fn<typeof fetch>(
      (_input: RequestInfo | URL, init?: RequestInit) =>
        new Promise<Response>((resolve, reject) => {
          init?.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')));
          if (!resolveFirst) {
            resolveFirst = resolve;
          }
        })
    );
    vi.stubGlobal('fetch', fetchMock);

    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    projectStore.applySnapshot(makeSnapshot());

    const app = createApp(RoleAssignmentList);
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    const toolsBtn = mountEl.querySelector('[data-testid="role-tools-btn"]') as HTMLButtonElement;
    toolsBtn.click();
    await nextTick();

    const prepItem = Array.from(mountEl.querySelectorAll('[data-testid="role-tools-menu"] button')).find((b) =>
      b.textContent?.includes('Подготовить примеры голосов')
    ) as HTMLButtonElement | undefined;
    expect(prepItem).toBeDefined();
    prepItem!.click();
    await nextTick();

    const banner = mountEl.querySelector('[data-testid="voice-sample-batch-banner"]');
    expect(banner).not.toBeNull();
    expect(banner!.textContent).toContain('0/2');
    expect(fetchMock).toHaveBeenCalledTimes(2);

    const stopBtn = banner!.querySelector('button') as HTMLButtonElement;
    stopBtn.click();
    await flushAsync();
    expect(mountEl.querySelector('[data-testid="voice-sample-batch-banner"]')).toBeNull();

    app.unmount();
  });

  it('shows warning banner and disables play when subtitles are unattributed legacy round-robin', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    projectStore.applySnapshot(
      makeSnapshot({
        subtitles_unattributed: true,
        subtitles_legacy_guessed: true,
      })
    );

    const app = createApp(RoleAssignmentList);
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    const banner = mountEl.querySelector('[data-testid="voice-samples-unattributed-banner"]');
    expect(banner).not.toBeNull();
    expect(banner!.textContent).toContain('нет имён персонажей');
    expect(banner!.textContent).toContain('приблизительными');

    const playBtn = mountEl.querySelector('[data-testid="voice-sample-play"]') as HTMLButtonElement;
    expect(playBtn.disabled).toBe(true);
    expect(playBtn.title).toContain('нет имён персонажей');

    app.unmount();
  });
});
