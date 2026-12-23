import { existsSync, readdirSync } from 'node:fs';
import { homedir, tmpdir } from 'node:os';
import { join } from 'node:path';
import { defineConfig } from '@playwright/test';

const E2E_PORT = 18088;
const E2E_BASE_URL = `http://127.0.0.1:${E2E_PORT}`;
const E2E_DATA_DIR = join(tmpdir(), 'dubdesk-e2e-data');

function findNixChromium(): string | undefined {
  if (!existsSync('/nix/store')) return undefined;
  for (const entry of readdirSync('/nix/store')) {
    if (!entry.includes('chromium') || entry.includes('-sandbox') || entry.includes('-unwrapped')) {
      continue;
    }
    const candidate = join('/nix/store', entry, 'bin', 'chromium');
    if (existsSync(candidate)) {
      return candidate;
    }
  }
  return undefined;
}

function resolveChromiumExecutable(): string | undefined {
  const explicit = process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH?.trim();
  if (explicit) return explicit;

  const cacheRoot = process.env.PLAYWRIGHT_BROWSERS_PATH || join(homedir(), '.cache', 'ms-playwright');
  if (existsSync(cacheRoot)) {
    const hasManaged = readdirSync(cacheRoot).some((d) => d.startsWith('chromium'));
    if (hasManaged) return undefined;
  }

  return findNixChromium();
}

export default defineConfig({
  testDir: './e2e',
  timeout: 45_000,
  expect: {
    timeout: 15_000,
  },
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: 'list',
  use: {
    baseURL: E2E_BASE_URL,
    trace: 'retain-on-failure',
    permissions: ['microphone'],
    launchOptions: {
      executablePath: resolveChromiumExecutable(),
      args: [
        '--use-fake-ui-for-media-stream',
        '--use-fake-device-for-media-stream',
        '--autoplay-policy=no-user-gesture-required',
      ],
    },
  },
  webServer: {
    command: `node -e "require('node:fs').rmSync(process.argv[1], { recursive: true, force: true })" "${E2E_DATA_DIR}" && ../backend/dist/dubdesk --addr 127.0.0.1:${E2E_PORT} --data-dir "${E2E_DATA_DIR}"`,
    url: `${E2E_BASE_URL}/api/system/health`,
    reuseExistingServer: false,
    timeout: 60_000,
  },
});
