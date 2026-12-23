# frontend

## Purpose

Vue 3 + TypeScript + Vite 8 + Tailwind CSS v4 frontend package, OpenAPI type generation boundary, and real-time AudioWorklet asset embedded into the Go binary.

## Ownership

- Owns `package.json`, `tsconfig.json`, `vite.config.ts`, `index.html`, `pnpm-workspace.yaml`, `.oxlintrc.json`, `.oxfmtrc.json`, `knip.json`, `playwright.config.ts`, `scripts/check-bundle.mjs`, `e2e/studio.spec.ts`, generated `openapi.json`, and `public/worklets/double-ender-processor.js` (sole static worklet asset; no separate `public/AGENTS.md`).
- Delegates application code to [src/AGENTS.md](src/AGENTS.md).

## Local Contracts

- **Build & dev (`vite.config.ts`, `package.json`)**: `vue()` + `@tailwindcss/vite` (Tailwind v4; no `tailwind.config.*`), ES workers, `optimizeDeps: { exclude: ['jassub'], include: ['jassub > throughput'] }`, and Vite 8 `build.rolldownOptions.output.codeSplitting` splitting `vendor-vue` and `vendor-icons` while keeping `hls.js` and `jassub` dynamically split. Dev server (`127.0.0.1:5173`) sets `Cross-Origin-Opener-Policy: same-origin` and `Cross-Origin-Embedder-Policy: credentialless`, and proxies `/api`, `/ws`, and `/openapi.json` -> `127.0.0.1:8080`.
- **OpenAPI workflow**: `openapi.json` is dumped from the Go backend (`mise run openapi`); `pnpm run gen:api` generates `src/api/schema.d.ts` (never hand-edit).
- **HTML & fonts (`index.html`)**: `<html lang="ru" class="dark">`, `<meta name="viewport" content="width=device-width, initial-scale=1.0, viewport-fit=cover" />`, loads Google Fonts (`JetBrains Mono`, `Manrope`, `Montserrat`, `Oswald`, `PT Serif`, `Plus Jakarta Sans`, `Rubik`), mounts `/src/main.ts` on `#app`.
- **AudioWorklet (`public/worklets/double-ender-processor.js`)**: registers `'double-ender-processor'` capturing mono Float32 PCM in `chunkDurationSec` (default `2s`) chunks transferred zero-copy (`pcmBuffer` `ArrayBuffer`). Inbound messages: `start`, `stop` (flushes partial chunk + emits `{ type: 'stopped' }`). Outbound messages: `{ type: 'chunk', seqNo, sampleRate, channels: 1, sampleCount, exactSampleOffset, ctxTimeSec, isFinal, pcmBuffer }` and `{ type: 'meter', rms, capturing }` throttled every 18 render quanta (~20.8 Hz @ 48 kHz).
- **Embedding**: `mise run build:frontend` / `./start.sh --build` copies `frontend/dist/.` into `backend/cmd/dubdesk/dist/`.

## Work Guidance

- Use `pnpm` (`pnpm-lock.yaml`, `--frozen-lockfile`).
- Preserve `COOP`/`COEP` headers and `jassub` `optimizeDeps` exclusions so WASM/SharedArrayBuffer/AudioWorklet run reliably.

## Verification

- `cd frontend && pnpm run typecheck` (`vue-tsc --noEmit`)
- `cd frontend && pnpm run lint && pnpm run fmt:check && pnpm run knip` (`oxlint`, `oxfmt`, `knip`)
- `cd frontend && pnpm run test` (`vitest run`, `happy-dom`, 10 suites / 75 tests)
- `cd frontend && pnpm run test:coverage` (`vitest run --coverage`, V8 coverage)
- `cd frontend && pnpm run build && pnpm run check:bundle`
- `mise run test:e2e` (Playwright Chromium smoke suite in `e2e/studio.spec.ts` against `./backend/dist/dubdesk`)

## Child DOX Index

- [src/AGENTS.md](src/AGENTS.md) — Application entrypoint, API client, room sync engine, styles, utils, tests, and indexes for `audio/`, `stores/`, and `components/`.
