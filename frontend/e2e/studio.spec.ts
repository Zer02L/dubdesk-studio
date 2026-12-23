import { expect, test, type Page } from '@playwright/test';

interface ProjectSnapshotLike {
  project: { id: string };
  actors: Array<{ id: string; name: string }>;
  audio_tracks: Array<{ id: string; source: string; wav_rel_path: string; peaks_rel_path: string }>;
  cues: Array<{ id: string; text: string }>;
}

const SAMPLE_ASS = `[Script Info]
Title: E2E Smoke Test
ScriptType: v4.00+
PlayResX: 1920
PlayResY: 1080

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
Style: Default,Arial,48,&H00FFFFFF,&H000000FF,&H00000000,&H64000000,0,0,0,0,100,100,0,0,1,2,1,2,30,30,40,1

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:00.50,0:00:02.50,Default,Spike,0,0,0,,Тестовая реплика E2E
Dialogue: 0,0:00:03.00,0:00:05.00,Default,Jet,0,0,0,,Вторая реплика на таймлайне
`;

function collectRuntimeErrors(page: Page): string[] {
  const errors: string[] = [];
  page.on('pageerror', (err) => {
    errors.push(`pageerror: ${err.message}`);
  });
  page.on('console', (msg) => {
    if (msg.type() === 'error') {
      errors.push(`console.error: ${msg.text()}`);
    }
  });
  return errors;
}

async function stubExternalCatalog(page: Page): Promise<void> {
  await page.route('**/api/catalog/search*', async (route) => {
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ items: [], statuses: [] }),
    });
  });
  await page.route('**/api/catalog/recommendations*', async (route) => {
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        seasons: [],
        items: [],
        status: { provider: 'recommendations', ok: true, cached: false, latency_ms: 0, count: 0 },
      }),
    });
  });
}

test.describe('DubDesk Studio binary E2E smoke', () => {
  test('serves COOP/COEP headers and exposes crossOriginIsolated + SharedArrayBuffer', async ({ page }) => {
    await stubExternalCatalog(page);
    const errors = collectRuntimeErrors(page);

    const response = await page.goto('/');
    expect(response).not.toBeNull();
    expect(response?.status()).toBe(200);

    const headers = response?.headers() ?? {};
    expect(headers['cross-origin-opener-policy']).toBe('same-origin');
    expect(headers['cross-origin-embedder-policy']).toBe('credentialless');

    const caps = await page.evaluate(() => ({
      isolated: window.crossOriginIsolated,
      hasSAB: typeof SharedArrayBuffer === 'function',
    }));
    expect(caps.isolated).toBe(true);
    expect(caps.hasSAB).toBe(true);
    expect(errors).toEqual([]);
  });

  test('navigates Catalog -> Casting -> Studio, imports .ass, and renders CanvasTimeline cleanly', async ({ page }) => {
    await stubExternalCatalog(page);
    const errors = collectRuntimeErrors(page);

    const demoResp = await page.request.post('/api/projects/demo');
    expect(demoResp.ok()).toBe(true);

    await page.goto('/');
    await expect(page.getByRole('button', { name: /Роли/ })).toBeVisible();

    await page.getByRole('button', { name: /Роли/ }).click();
    await expect(page.getByText('Актёры и нагрузка')).toBeVisible();

    await page.getByRole('button', { name: /Плеер/ }).click();
    await expect(page.getByText('Сценарий')).not.toBeVisible();
    await expect(page.getByRole('button', { name: 'Режим монтажа' })).toBeVisible();
    await page.getByRole('button', { name: 'Режим монтажа' }).click();
    await expect(page.getByText('Сценарий')).toBeVisible();

    await page
      .locator('input[accept*=".ass"]')
      .first()
      .setInputFiles({
        name: 'smoke.ass',
        mimeType: 'text/plain',
        buffer: Buffer.from(SAMPLE_ASS, 'utf8'),
      });

    await expect(page.getByText('Тестовая реплика E2E')).toBeVisible();

    const timelineCanvas = page.locator('canvas').last();
    await expect(timelineCanvas).toBeVisible();
    const box = await timelineCanvas.boundingBox();
    expect(box).not.toBeNull();
    expect((box?.width ?? 0) > 100).toBe(true);
    expect((box?.height ?? 0) > 40).toBe(true);
    expect(errors).toEqual([]);
  });

  test('captures Double-Ender AudioWorklet + OPFS recording and finalizes WAV + peaks stem', async ({ page }) => {
    const errors = collectRuntimeErrors(page);

    const demoResp = await page.request.post('/api/projects/demo');
    expect(demoResp.ok()).toBe(true);
    const demoSnap = (await demoResp.json()) as ProjectSnapshotLike;
    expect(demoSnap.actors.length).toBeGreaterThan(0);
    const actorId = demoSnap.actors[0].id;
    const projectId = demoSnap.project.id;

    await page.goto(`/?project=${encodeURIComponent(projectId)}&tab=room`);
    await page.getByLabel('Профиль актёра').selectOption(actorId);
    await page.getByRole('button', { name: 'Войти в студию' }).click();

    const startBtn = page.getByRole('button', { name: 'Запись с текущей позиции (Ready-Barrier)' });
    await expect(startBtn).toBeVisible();
    await expect(page.getByText('Нет доступа к микрофону')).toHaveCount(0);

    await startBtn.click();
    const stopBtn = page.getByRole('button', { name: 'Стоп и собрать стемы' });
    await expect(stopBtn).toBeVisible({ timeout: 10_000 });

    // Record > 2.4s so DoubleEnderProcessor flushes at least one 2s chunk + partial final tail
    await page.waitForTimeout(2800);
    await stopBtn.click();
    await expect(startBtn).toBeVisible({ timeout: 15_000 });

    await expect
      .poll(
        async () => {
          const snapRes = await page.request.get(`/api/projects/${encodeURIComponent(projectId)}`);
          if (!snapRes.ok()) return false;
          const snap = (await snapRes.json()) as ProjectSnapshotLike;
          return snap.audio_tracks.some(
            (t) => t.source === 'double_ender' && t.wav_rel_path.endsWith('.wav') && t.peaks_rel_path.endsWith('.peaks')
          );
        },
        { timeout: 15_000 }
      )
      .toBe(true);

    expect(errors).toEqual([]);
  });

  test('synchronizes two room tabs over WebSocket (presence and transport seek)', async ({ context }) => {
    const createResp = await context.request.post('/api/projects', {
      data: { title_ru: 'E2E Sync Test', title_en: 'E2E Sync Test' },
    });
    expect(createResp.ok()).toBe(true);
    const createdSnap = (await createResp.json()) as ProjectSnapshotLike;
    const projectId = createdSnap.project.id;

    const hostPage = await context.newPage();
    const actorPage = await context.newPage();
    const hostErrors = collectRuntimeErrors(hostPage);
    const actorErrors = collectRuntimeErrors(actorPage);

    await hostPage.goto(`/?project=${encodeURIComponent(projectId)}&tab=room`);
    await hostPage.getByLabel('Ваше имя в комнате').fill('Режиссёр-1');
    await hostPage.getByRole('button', { name: 'Войти в студию' }).click();

    await actorPage.goto(`/?project=${encodeURIComponent(projectId)}&tab=room`);
    await actorPage.getByLabel('Ваше имя в комнате').fill('Актёр-2');
    await actorPage.getByLabel('Роль в комнате').selectOption('actor');
    await actorPage.getByRole('button', { name: 'Войти в студию' }).click();

    await expect(hostPage.getByText('Участники комнаты (2)')).toBeVisible();
    await expect(actorPage.getByText('Участники комнаты (2)')).toBeVisible();

    await hostPage.getByRole('button', { name: 'Вперёд 2 секунды' }).click();
    await expect(actorPage.getByText('00:02.000').first()).toBeVisible({ timeout: 10_000 });

    expect(hostErrors).toEqual([]);
    expect(actorErrors).toEqual([]);
    await actorPage.close();
    await hostPage.close();
  });
});
