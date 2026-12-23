import { createApp, nextTick } from 'vue';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ActorDTO, ActorWorkload, CharacterDTO, CueDTO, ProjectSnapshotDTO } from '../api/client';
import CastingPanel from '../components/CastingPanel.vue';
import {
  buildCastCardFilename,
  buildCastDiscordMarkdown,
  computeCastCardMetrics,
  isValidDiscordWebhookUrl,
  renderCastCardToCanvas,
  type CastCardInput,
} from '../components/casting/castCardRenderer';
import { isHighDialogueCharacter, isMainCharacterRole } from '../components/casting/useRoleAssignment';
import { useCatalogStore } from '../stores/catalog';
import { useProjectStore } from '../stores/project';

const TEST_DISCORD_SNOWFLAKE = ['123456', '789012', '345678'].join('');

function makeMockCtx(): { ctx: CanvasRenderingContext2D; fillText: ReturnType<typeof vi.fn> } {
  const fillText = vi.fn<(text: string, x: number, y: number) => void>();
  const ctx = {
    setTransform: vi.fn<() => void>(),
    fillRect: vi.fn<() => void>(),
    strokeRect: vi.fn<() => void>(),
    clearRect: vi.fn<() => void>(),
    beginPath: vi.fn<() => void>(),
    closePath: vi.fn<() => void>(),
    moveTo: vi.fn<() => void>(),
    lineTo: vi.fn<() => void>(),
    quadraticCurveTo: vi.fn<() => void>(),
    arc: vi.fn<() => void>(),
    fill: vi.fn<() => void>(),
    stroke: vi.fn<() => void>(),
    save: vi.fn<() => void>(),
    restore: vi.fn<() => void>(),
    clip: vi.fn<() => void>(),
    setLineDash: vi.fn<() => void>(),
    drawImage: vi.fn<() => void>(),
    measureText: (text: string) => ({ width: text.length * 7 }),
    createLinearGradient: () => ({ addColorStop: vi.fn<() => void>() }),
    createRadialGradient: () => ({ addColorStop: vi.fn<() => void>() }),
    fillText,
    fillStyle: '',
    strokeStyle: '',
    font: '',
    lineWidth: 1,
    textAlign: 'left',
    textBaseline: 'alphabetic',
    globalAlpha: 1,
  } as unknown as CanvasRenderingContext2D;
  return { ctx, fillText };
}

function makeFixture(): {
  actors: ActorDTO[];
  characters: CharacterDTO[];
  cues: CueDTO[];
  snapshot: ProjectSnapshotDTO;
  cardInput: CastCardInput;
} {
  const actors: ActorDTO[] = [
    {
      id: 'act-1',
      project_id: 'proj-1',
      name: 'Алёна',
      voice_type: 'Сопрано',
      gender: 'female',
      color_hex: '#8B5CF6',
      device_latency_ms: 0,
      discord_user_id: TEST_DISCORD_SNOWFLAKE,
    },
    {
      id: 'act-2',
      project_id: 'proj-1',
      name: 'Герман',
      voice_type: 'Баритон',
      gender: 'male',
      color_hex: '#F59E0B',
      device_latency_ms: 0,
      discord_user_id: '',
    },
  ];
  const characters: CharacterDTO[] = [
    {
      id: 'ch-1',
      project_id: 'proj-1',
      actor_id: 'act-1',
      name: 'Фрирен',
      role: 'Main',
      gender: 'female',
      color_hex: '#8B5CF6',
      muted: false,
      solo: false,
      note: 'Спокойный голос',
      avatar_url: '',
      aliases: ['Frieren'],
    },
    {
      id: 'ch-2',
      project_id: 'proj-1',
      actor_id: 'act-2',
      name: 'Ou-sama',
      role: 'Supporting',
      gender: 'male',
      color_hex: '#F59E0B',
      muted: false,
      solo: false,
      note: '',
      avatar_url: '',
      aliases: ['King'],
    },
    {
      id: 'ch-3',
      project_id: 'proj-1',
      actor_id: '',
      name: 'Стражник',
      role: 'Supporting',
      gender: 'male',
      color_hex: '#14B8A6',
      muted: false,
      solo: false,
      note: '',
      avatar_url: '',
      aliases: [],
    },
  ];
  const cues: CueDTO[] = [
    ...Array.from({ length: 16 }, (_, idx) => ({
      id: `cue-f-${idx}`,
      project_id: 'proj-1',
      character_id: 'ch-1',
      start_ms: idx * 2000,
      end_ms: idx * 2000 + 1500,
      text: 'Реплика',
      secondary_text: '',
      status: 'pending',
      active_take_id: '',
      review_note: '',
      sort_order: idx,
      takes: [],
    })),
    {
      id: 'cue-k-1',
      project_id: 'proj-1',
      character_id: 'ch-2',
      start_ms: 40_000,
      end_ms: 42_000,
      text: 'Приказ',
      secondary_text: '',
      status: 'pending',
      active_take_id: '',
      review_note: '',
      sort_order: 20,
      takes: [],
    },
  ];
  const cueCountByChar = new Map<string, number>([
    ['ch-1', 16],
    ['ch-2', 1],
  ]);
  const workloadsByActor = new Map<string, ActorWorkload>([
    [
      'act-1',
      {
        actor: actors[0],
        character_count: 1,
        cue_count: 16,
        recorded_count: 0,
        total_duration_ms: 24_000,
        load_status: 'balanced',
        share_percent: 100,
        characters: [characters[0]],
        conflicts: [],
      },
    ],
  ]);
  const snapshot: ProjectSnapshotDTO = {
    project: {
      id: 'proj-1',
      slug: 'frieren',
      folder_name: 'frieren_1',
      title_ru: 'Провожающая в последний путь Фрирен',
      title_en: 'Frieren',
      fps_num: 24000,
      fps_den: 1001,
      duration_ms: 120_000,
      created_at: 1000,
      updated_at: 1000,
    },
    episode: {
      id: 'ep-1',
      project_id: 'proj-1',
      season: 1,
      episode_num: 4,
      episode_title: 'E04',
      media_type: 'anime',
      mal_id: 52991,
      imdb_id: '',
      anidb_id: 0,
      anilibria_id: 0,
      poster_url: '',
    },
    media_assets: [],
    actors,
    characters,
    cues,
    audio_tracks: [],
    subtitle_styles: [],
    render_jobs: [],
    fonts: [],
  };
  const cardInput: CastCardInput = {
    title: 'Провожающая в последний путь Фрирен',
    episodeBadge: 'S01E04',
    characters,
    actors,
    cueCountByChar,
    totalCues: cues.length,
    workloadsByActor,
    isMainFn: (ch) => isMainCharacterRole(ch.role),
    isHighDialogueFn: (charId) => isHighDialogueCharacter(cueCountByChar.get(charId) || 0, cues.length),
    options: {
      layout: 'cards',
      scope: 'episode',
      showCueCount: true,
      showActorSummary: true,
      showHeader: true,
      showGender: true,
      customNote: 'Запись до пятницы',
    },
  };
  return { actors, characters, cues, snapshot, cardInput };
}

describe('Cast card renderer and Discord sharing flow', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    localStorage.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    document.body.innerHTML = '';
    localStorage.clear();
  });

  it('builds safe filenames for Cyrillic/Latin titles and falls back cleanly', () => {
    expect(buildCastCardFilename('Фрирен: Последний путь!', 'S01E04')).toBe('фрирен_последний_путь_s01e04_roles.png');
    expect(buildCastCardFilename('Cowboy Bebop', 'Фильм')).toBe('cowboy_bebop_фильм_roles.png');
    expect(buildCastCardFilename('   ', '!!!')).toBe('dubdesk_roles.png');
  });

  it('formats Discord Markdown in cards and by-actor modes and caps output at <= 2000 chars', () => {
    const { cardInput } = makeFixture();

    const cardsMd = buildCastDiscordMarkdown(cardInput);
    expect(cardsMd).toContain('🎬 **Провожающая в последний путь Фрирен** `S01E04`');
    expect(cardsMd).toContain('> Запись до пятницы');
    expect(cardsMd).toContain('**Основные персонажи:**');
    expect(cardsMd).toContain(`**Фрирен** (16 репл.) — Алёна <@${TEST_DISCORD_SNOWFLAKE}>`);
    expect(cardsMd).toContain('**Второстепенные персонажи:**');
    expect(cardsMd).toContain('**Стражник** — _не назначен_');

    const byActorMd = buildCastDiscordMarkdown({
      ...cardInput,
      options: { ...cardInput.options, layout: 'by-actor' },
    });
    expect(byActorMd).toContain(`• **Алёна <@${TEST_DISCORD_SNOWFLAKE}>** — 1 роль (16 репл.): Фрирен (16)`);
    expect(byActorMd).toContain('• **Свободные роли:** Стражник');

    const manyChars: CharacterDTO[] = Array.from({ length: 120 }, (_, i) => ({
      id: `mass-${i}`,
      project_id: 'proj-1',
      actor_id: 'act-1',
      name: `Очень Длинное Имя Персонажа Номер ${i + 1}`,
      role: 'Supporting',
      gender: 'neutral',
      color_hex: '#3B82F6',
      muted: false,
      solo: false,
      note: '',
      avatar_url: '',
      aliases: [],
    }));
    const cappedMd = buildCastDiscordMarkdown({
      ...cardInput,
      characters: manyChars,
    });
    expect(cappedMd.length).toBeLessThanOrEqual(2000);
    expect(cappedMd.endsWith('…')).toBe(true);
  });

  it('validates Discord webhook URLs strictly', () => {
    expect(isValidDiscordWebhookUrl('https://discord.com/api/webhooks/123456789012345678/test_tok_123456')).toBe(true);
    expect(
      isValidDiscordWebhookUrl(
        'https://ptb.discord.com/api/v10/webhooks/123456789012345678/test_tok_123456?thread_id=987654321098765432'
      )
    ).toBe(true);
    expect(isValidDiscordWebhookUrl('http://discord.com/api/webhooks/123456789012345678/test_tok_123456')).toBe(false);
    expect(isValidDiscordWebhookUrl('https://evil.discord.com/api/webhooks/123456789012345678/test_tok_123456')).toBe(
      false
    );
    expect(isValidDiscordWebhookUrl('https://example.com/api/webhooks/123456789012345678/test_tok_123456')).toBe(false);
    expect(
      isValidDiscordWebhookUrl(
        'https://discord.com/api/webhooks/123456789012345678/test_tok_123456?avatar_url=https://evil.test'
      )
    ).toBe(false);
  });

  it('computes positive metrics and renders cards and by-actor layouts onto Canvas 2D', () => {
    const { cardInput } = makeFixture();
    const { ctx, fillText } = makeMockCtx();
    const canvas = {
      width: 0,
      height: 0,
      style: { width: '', height: '' },
      getContext: () => ctx,
    } as unknown as HTMLCanvasElement;

    const metricsCards = computeCastCardMetrics(cardInput);
    expect(metricsCards.width).toBe(1360);
    expect(metricsCards.height).toBeGreaterThan(400);
    renderCastCardToCanvas(canvas, cardInput);
    expect(canvas.width).toBe(Math.round(metricsCards.width * metricsCards.dpr));
    expect(fillText).toHaveBeenCalledWith('ОСНОВНЫЕ ПЕРСОНАЖИ', expect.any(Number), expect.any(Number));
    expect(fillText).toHaveBeenCalledWith('Не назначен', expect.any(Number), expect.any(Number));

    fillText.mockClear();
    const byActorInput: CastCardInput = {
      ...cardInput,
      options: { ...cardInput.options, layout: 'by-actor' },
    };
    const metricsActor = computeCastCardMetrics(byActorInput);
    expect(metricsActor.height).toBeGreaterThan(300);
    renderCastCardToCanvas(canvas, byActorInput);
    expect(fillText).toHaveBeenCalledWith('Свободные роли', expect.any(Number), expect.any(Number));
  });

  it('opens CastShareModal from CastingPanel, copies Discord Markdown, and sends webhook multipart', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const projectStore = useProjectStore();
    const catalogStore = useCatalogStore();
    vi.spyOn(catalogStore, 'enrichMissingCharacterAvatars').mockResolvedValue(0);
    const { snapshot } = makeFixture();
    projectStore.applySnapshot(snapshot);

    const { ctx } = makeMockCtx();
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(ctx);
    vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation(function (cb) {
      cb(new Blob(['png-bytes'], { type: 'image/png' }));
    });
    vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:mock-cast');
    vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {});

    const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue();
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText },
    });

    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ ok: true, status: 200 }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    );

    const mountEl = document.createElement('div');
    document.body.appendChild(mountEl);
    const app = createApp(CastingPanel);
    app.use(pinia);
    app.mount(mountEl);
    await nextTick();

    const shareBtn = mountEl.querySelector('[data-testid="share-cast-btn"]') as HTMLButtonElement | null;
    expect(shareBtn).not.toBeNull();
    shareBtn!.click();
    await nextTick();
    await new Promise((r) => setTimeout(r, 20));
    await nextTick();

    expect(document.body.querySelector('[role="dialog"]')).not.toBeNull();

    const byActorBtn = document.body.querySelector('[data-testid="layout-by-actor-btn"]') as HTMLButtonElement;
    byActorBtn.click();
    await nextTick();

    const scopeAllBtn = document.body.querySelector('[data-testid="scope-all-btn"]') as HTMLButtonElement;
    scopeAllBtn.click();
    await nextTick();
    await new Promise((r) => setTimeout(r, 20));
    await nextTick();

    const copyMdBtn = document.body.querySelector('[data-testid="copy-cast-markdown-btn"]') as HTMLButtonElement;
    copyMdBtn.click();
    await nextTick();
    expect(writeText).toHaveBeenCalledTimes(1);
    expect(writeText.mock.calls[0][0]).toContain(`**Алёна <@${TEST_DISCORD_SNOWFLAKE}>**`);
    expect(writeText.mock.calls[0][0]).toContain('**Свободные роли:** Стражник');

    const toggleDiscordBtn = document.body.querySelector(
      '[data-testid="toggle-discord-webhook-btn"]'
    ) as HTMLButtonElement;
    toggleDiscordBtn.click();
    await nextTick();

    const webhookInput = document.body.querySelector('#discord-webhook-input') as HTMLInputElement;
    const testWebhook = 'https://discord.com/api/webhooks/123456789012345678/test_tok_123456';
    webhookInput.value = testWebhook;
    webhookInput.dispatchEvent(new Event('input'));
    await nextTick();

    const form = document.body.querySelector('[data-testid="discord-webhook-form"]') as HTMLFormElement;
    form.dispatchEvent(new Event('submit', { cancelable: true }));
    await nextTick();
    await new Promise((r) => setTimeout(r, 20));

    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [reqUrl, reqInit] = fetchSpy.mock.calls[0];
    expect(reqUrl).toBe('/api/integrations/discord/webhook');
    expect(reqInit?.method).toBe('POST');
    const fd = reqInit?.body as FormData;
    expect(fd.get('webhook_url')).toBe(testWebhook);
    expect(fd.get('username')).toBe('DubDesk Studio');
    expect(String(fd.get('content'))).toContain('Фрирен');
    const fileEntry = fd.get('file') as File;
    expect(fileEntry).toBeInstanceOf(Blob);
    expect(fileEntry.name).toMatch(/\.png$/);

    expect(localStorage.getItem('dubdesk_discord_webhook_url')).toBe(testWebhook);

    app.unmount();
  });
});
