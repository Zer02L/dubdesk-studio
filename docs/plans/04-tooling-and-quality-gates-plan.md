# План развития инструментария и контроля качества кода DubDesk Studio

Этот документ фиксирует пошаговый план модернизации контура разработки, статического анализа, тестирования и CI для **DubDesk Studio** (`backend/` на Go 1.27 + SQLite/`sqlc` + FFmpeg/`mpv`, `frontend/` на Vue 3 + Vite 8 + `AudioWorklet`/OPFS/`JASSUB`, `ai-worker/` на Python FastAPI, `start.sh` и DOX-документация `AGENTS.md`/`docs/`).

**Цель документа:** выстроить быстрый, воспроизводимый (локально, в `nix develop`, через `mise` и в GitHub Actions) и низкозатратный контур контроля качества для всего стека, опираясь на нативные Rust/Go-инструменты с миллисекундным временем отклика и вынося тяжёлые E2E/медиа-проверки в изолированные этапы.

---

## 1. Текущее состояние и эмпирический аудит среды

> [!NOTE]
> Данные ниже получены фактическим осмотром конфигурации ([mise.toml](../../mise.toml), [.github/workflows/ci.yml](../../.github/workflows/ci.yml), [backend/.golangci.yml](../../backend/.golangci.yml), [frontend/package.json](../../frontend/package.json), [flake.nix](../../flake.nix), [ai-worker/pyproject.toml](../../ai-worker/pyproject.toml)) и пробными прогонами инструментов на текущем дереве исходников.

| Слой / Область | Что уже настроено и работает | Выявленные пробелы и подтверждённые находки |
| --- | --- | --- |
| **Go backend** ([backend/AGENTS.md](../../backend/AGENTS.md)) | `golangci-lint 2.15.0` (**408 мс**, 0 issues); `lint:cgo` (`CGO_ENABLED=0`); `govulncheck 1.9.0`; `sqlc 1.31.1`; `air 1.67.5`; тесты по всем 13 тестовым пакетам + 3 бенчмарка в [audio_test.go](../../backend/internal/audio/audio_test.go#L306-L358) | 1. [backend/.golangci.yml](../../backend/.golangci.yml) содержит 6 строк (`default: standard` без `bodyclose`, `noctx`, `gosec`, `sqlclosecheck`, `rowserrcheck`, `errorlint`, `contextcheck`).<br>2. Инварианты слоёв из [backend/internal/AGENTS.md](../../backend/internal/AGENTS.md) проверяются только вручную.<br>3. Нет `check:codegen` на дрейф `sqlc` и `openapi.json` / `schema.d.ts`.<br>4. Пробный `CGO_ENABLED=1 go test -race -count=1 ./...` прошёл 12/13 тестовых пакетов (`store/sqlc` без тестов) и **выявил реальный data race** в [proc_test.go](../../backend/internal/proc/proc_test.go#L21-L38) (`bytes.Buffer` читается через `stdout.String()` параллельно с записью `os/exec`).<br>5. Прямые вызовы `exec.CommandContext` есть помимо `proc` в [env.go](../../backend/internal/media/env.go), [probe.go](../../backend/internal/media/probe.go), [fonts.go](../../backend/internal/media/fonts.go), [chunks.go](../../backend/internal/audio/chunks.go), [audio_io.go](../../backend/internal/api/audio_io.go), [cue_takes.go](../../backend/internal/api/cue_takes.go), [proxy.go](../../backend/internal/api/proxy.go) и [media_classifier.go](../../backend/internal/catalog/providers/media_classifier.go) — правила для `go-arch-lint`/`ast-grep` должны отделять долгие процессы (`proc.Supervisor`) от коротких утилитарных запусков с контекстом.<br>6. Отсутствуют `testing.F` fuzz-тесты и `benchstat`. |
| **Frontend** ([frontend/AGENTS.md](../../frontend/AGENTS.md)) | `vue-tsc --noEmit`; `vitest run` (`happy-dom`, 8 наборов / 51 тест); Vite 8 + Rolldown с code-splitting | 1. **0 линтеров и 0 форматтеров** в [frontend/package.json](../../frontend/package.json).<br>2. Пробный `oxlint 1.95.0` (`--vue-plugin --vitest-plugin --promise-plugin --import-plugin -D correctness -W suspicious -W perf`) проверил **93 файла (200 правил) за 48 мс** и сразу нашёл **18 ошибок и 72 предупреждения** (включая `unicorn/no-new-array` в [CueScriptPanel.vue](../../frontend/src/components/CueScriptPanel.vue#L70) и [timelineMath.ts](../../frontend/src/utils/timelineMath.ts#L57), `eslint/no-shadow` в [catalogToStudio.test.ts](../../frontend/src/__tests__/catalogToStudio.test.ts#L867), `vitest/require-mock-type-parameters` в [responsiveAndUi.test.ts](../../frontend/src/__tests__/responsiveAndUi.test.ts#L70-L76)).<br>3. Нет покрытия (`coverage`), `pnpm audit`, поиска мёртвого кода, контроля бюджета бандла.<br>4. `happy-dom` не проверяет `AudioWorklet`, `SharedArrayBuffer`/COOP+COEP, `OPFS`, `JASSUB` WASM, Canvas 2D и 2-tab WebSocket sync. |
| **Python `ai-worker`** ([ai-worker/AGENTS.md](../../ai-worker/AGENTS.md)) | `uv 0.13.10` и `ruff 0.17.4` установлены в системе | 1. Секция `Verification` пуста, тестов нет, в CI не проверяется.<br>2. Пробный `ruff check` на [app.py](../../ai-worker/app.py) нашёл **8 замечаний** (включая неиспользуемый `import subprocess` на строке 14 и `S110`/`BLE001` на строках 35, 47, 142, 181, 203).<br>3. Нет статической проверки типов (`ty`) и контрактных тестов JSON-схемы, парной к [client.go](../../backend/internal/ai/client.go). |
| **Shell, CI, Hooks, DOX** ([AGENTS.md](../../AGENTS.md)) | `lychee v0.24.2` (**21 мс**, 10 ссылок, 0 ошибок); `actionlint 1.7.12` (0 ошибок на [ci.yml](../../.github/workflows/ci.yml)); `betterleaks 1.10.0` (5.87 с, 0 утечек); `rumdl 0.3.2` (**18 мс** на `docs/` + `AGENTS.md`, 503 из 661 замечания — `MD013` длина строки) | 1. `.git/hooks/` пустой (`lefthook` установлен в кэше `mise`, но не активирован).<br>2. [start.sh](../../start.sh) (340 строк bash) не проверяется `shellcheck`/`shfmt`.<br>3. Инструменты `go-arch-lint`, `lefthook`, `ast-grep`, `betterleaks`, `actionlint`, `lychee`, `rumdl`, `typos` есть в кэше `mise`, но отсутствуют в [mise.toml](../../mise.toml).<br>4. В локальном `PATH` отсутствуют `ffmpeg`, `ffprobe` (есть только в [flake.nix](../../flake.nix)), `sqlite3`, `jq`, `shellcheck`, `shfmt`, `benchstat`, `playwright`/Chromium; а `sqlc`, `govulncheck`, `air` не подключены как shims в дефолтный `PATH`. |

---

## 2. Оптимизированный стек инструментов

Принцип отбора: один нативный бинарь на роль (преимущественно Rust или Go), минимальное дублирование проверок и жёсткое разделение на **мгновенные локальные гейты** и **тяжёлые интеграционные прогоны**.

| Категория | Выбранный инструмент | Источник (`mise` / `pnpm` / `nix`) | Скорость / Профиль | Что заменяет и почему выбран |
| --- | --- | --- | --- | --- |
| **Среда и оркестрация** | `mise` + `flake.nix` | `mise.toml`, `flake.nix`, `jdx/mise-action@v2` | Единый контракт локально и в CI | Держит единые версии Go/Node/`pnpm`/линтеров в `mise.toml` и системные бинари (`ffmpeg`, `sqlite3`, `jq`) в `flake.nix`. |
| **Frontend Lint** | `oxlint` | `aqua:oxc-project/oxc/oxlint` | **~48 мс** на 93 файла | Заменяет тяжёлый ESLint + `typescript-eslint` + `eslint-plugin-vue`; имеет встроенные плагины `vue`, `vitest`, `promise`, `import`, `typescript`, `unicorn` и формат вывода `-f agent`. Типизацию шаблонов `.vue` закрывает существующий `vue-tsc`. |
| **Frontend Format** | `oxfmt` | `aqua:oxc-project/oxc/oxfmt` (или `npm:oxfmt`) | Миллисекундный Rust-форматтер | Совместим с Prettier, форматирует `.vue` SFC (`<script>`, `<template>`, `<style>`), `.ts`, `.css`, `.json` без Node-оверхеда (резервный вариант — локальный `prettier 3.9.10` при редком расхождении на краевом `.vue`). |
| **Frontend Audit / Coverage / Dead Code** | `@vitest/coverage-v8`, `pnpm audit`, `knip` | `pnpm` devDeps / встроенный `pnpm` | V8 native, `knip` по запросу/CI | Нативное покрытие без Istanbul, контроль уязвимостей JS-зависимостей и поиск неиспользуемых экспортов/компонентов после дробления UI. |
| **Go Lint & Security** | `golangci-lint` v2 + `govulncheck` | Уже в `mise.toml` | **~400 мс** (`golangci-lint`) | Расширяем конфигурацию [backend/.golangci.yml](../../backend/.golangci.yml) без лишних бинарей: `bodyclose`, `noctx`, `errorlint`, `gosec`, `nilerr`, `sqlclosecheck`, `rowserrcheck`, `contextcheck`, `gocritic`, `exhaustive`, `unconvert`, `prealloc`. |
| **Go Архитектура слоёв** | `go-arch-lint` | `github:fe3dback/go-arch-lint` | <1 с | Заменяет ручной ревью-контроль правил из [backend/internal/AGENTS.md](../../backend/internal/AGENTS.md) (чистые `subtitles`/`casting`/`export`, границы `store` и `proc`). |
| **Go Concurrency, Fuzz & Bench** | `go test -race`, `testing.F`, `benchstat` | Go stdlib + `go:golang.org/x/perf/cmd/benchstat` | `-race` отдельной задачей (~30–40 с) | Ловит data race без нарушения `CGO_ENABLED=0` в сборке и `lint:cgo`; fuzzing на seed-корпусе работает в обычном `go test`; `benchstat` сравнивает замеры до/после. |
| **Структурные инварианты** | `ast-grep` | `aqua:ast-grep/ast-grep` | Миллисекунды (Rust) | Кросс-языковые AST-правила под контракты DubDesk (Go + TS/Vue): контроль прямых `exec.Command`, `v-html`, ненормализованных DTO. |
| **Python `ai-worker`** | `uv` + `ruff` + `ty` + `pytest`/`httpx` | `aqua:astral-sh/ruff`, `aqua:astral-sh/ty`, `uv` dev-group | <200 мс (`ruff` + `ty`) | Rust-связка `ruff` (lint + format вместо `flake8`/`black`/`isort`/`bandit`) + `ty` (вместо `mypy`/`pyright`) + мокированные `TestClient`-тесты без установки `torch`/CUDA. |
| **Git Hooks** | `lefthook` | `aqua:evilmartians/lefthook` | **<1.5 с** на `pre-commit` | Одиночный Go-бинарь с параллельным запуском по `{staged_files}` — заменяет Husky + `lint-staged` и Python `pre-commit`. |
| **Shell, CI, Секреты, Доки** | `shellcheck`, `shfmt`, `actionlint`, `betterleaks`, `lychee`, `rumdl`, `typos` | `mise` (`aqua:*` / `github:*`) | **20–50 мс** на утилиту (`betterleaks` ~6 с на весь репо, `<0.2 с` `--staged`) | Защита [start.sh](../../start.sh), workflow-файлов, секретов в коммитах, битых ссылок в DOX (`--offline`) и синтаксиса Markdown; `typos` — опционально в CI/PR. |
| **Медиа, E2E и DevEx** | `ffmpeg`/`ffprobe`, `@playwright/test` + Chromium, `sqlite3`, `jq` | `flake.nix`, `pnpm`, CI | Изолированный job | Синтетические `lavfi`-тесты (`0` байт бинарников в git), проверка реальных браузерных API (`AudioWorklet`, COOP/COEP, OPFS, JASSUB, WS sync) и быстрая диагностика SQLite/JSON. |

### Эшелонированная архитектура проверок

```mermaid
flowchart LR
    Commit["pre-commit (lefthook, <1.5s)"] --> Fast["mise run check:fast (<15s)"]
    Fast --> Full["mise run check / CI verify (<45s)"]
    Full --> E2E["CI e2e & media (isolated)"]
    E2E --> Release["CI release (multi-arch binaries)"]
```

---

## 3. Дорожная карта и матрица ROI

| Фаза / Приоритет | Задачи | Целевой результат | Трудоёмкость / Риск |
| --- | --- | --- | --- |
| **Фаза 1 (P0)** — Быстрые гейты целостности | **1.1** `check:codegen` (`sqlc` + OpenAPI drift)<br>**1.2** Фикс race в `proc_test.go` + `test:race`<br>**1.3** Расширение [backend/.golangci.yml](../../backend/.golangci.yml)<br>**1.4** `shellcheck`, `shfmt`, `actionlint`, `betterleaks` | Исключён дрейф SQL/API-схем; гонки ловятся автоматически при сохранённом `CGO_ENABLED=0` в релизе; закрыты баги ресурсов/SQL/контекста, bash и CI | Низкая / Низкий |
| **Фаза 2 (P1)** — Качество фронтенда и `ai-worker` | **2.1** `oxlint` + `oxfmt` и разбор текущих 18 ошибок<br>**2.2** `@vitest/coverage-v8`, `pnpm audit`, `knip`, бюджет бандла<br>**2.3** `ruff` + `ty` + `pytest`/`TestClient` для `ai-worker` | Все 93 файла фронтенда и [app.py](../../ai-worker/app.py) под единым быстрым линт-/формат-гейтом; контрактные тесты `ai-worker` без GPU | Низкая–средняя / Низкий |
| **Фаза 3 (P1)** — Архитектура, DOX-гигиена и хуки | **3.1** `.go-arch-lint.yml` + правила `ast-grep`<br>**3.2** `lint:docs` (`lychee --offline` + `rumdl`)<br>**3.3** `lefthook.yml` (`pre-commit` / `pre-push`)<br>**3.4** Go fuzz-таргеты (`testing.F`) + `benchstat` | Границы слоёв из [backend/internal/AGENTS.md](../../backend/internal/AGENTS.md) и ссылки DOX проверяются автоматически; локальные хуки `<1.5 с` | Средняя / Низкий |
| **Фаза 4 (P2)** — Реальная медиа- и браузерная верификация | **4.1** `ffmpeg` + `sqlite3` + `jq` в среде и синтетические тесты в `media_test.go` / `audio_test.go`<br>**4.2** Playwright smoke E2E против собранного бинарника | Реальный прогон `Probe`, fMP4 HLS proxy, 2-stage render, `COOP`/`COEP`, `AudioWorklet` Double-Ender, OPFS, JASSUB и 2-tab sync | Средняя–высокая / Средний |

---

## 4. Детальный план реализации

### Фаза 1 (P0): Быстрые гейты целостности и безопасности

#### Задача 1.1. Проверка дрейфа кодогенерации (`check:codegen`)

- **Файлы:** [mise.toml](../../mise.toml), [.github/workflows/ci.yml](../../.github/workflows/ci.yml), генерируемые артефакты [backend/internal/store/sqlc/](../../backend/internal/store/sqlc/), [frontend/openapi.json](../../frontend/openapi.json), [frontend/src/api/schema.d.ts](../../frontend/src/api/schema.d.ts).
- **Шаги:**
  1. Добавить задачу `[tasks."check:codegen"]` в [mise.toml](../../mise.toml), выполняющую `mise run sqlc`, `mise run openapi` и `git diff --exit-code -- backend/internal/store/sqlc frontend/openapi.json frontend/src/api/schema.d.ts`.
  2. Подключить `check:codegen` в `depends` задачи `check` (и в job `verify` в CI).
- **Подводные камни и компромиссы:** локально перед запуском `check:codegen` рабочее дерево для этих путей должно быть чистым (при намеренной правке SQL/Huma разработчик сначала запускает `mise run sqlc` / `mise run openapi`); порядок ключей и схем в `--dump-openapi` должен оставаться детерминированным между ОС и версиями Go/Node.
- **Проверка и критерий приёмки:** `mise run check:codegen` возвращает код `0` на чистом дереве и падает с ненулевым кодом, если поменять `.sql`-запрос или Huma DTO без перегенерации.

#### Задача 1.2. Детектор гонок (`test:race`) и исправление гонки в `proc_test.go`

- **Файлы:** [backend/internal/proc/proc_test.go](../../backend/internal/proc/proc_test.go#L21-L38), [mise.toml](../../mise.toml), [.github/workflows/ci.yml](../../.github/workflows/ci.yml).
- **Шаги:**
  1. В [proc_test.go](../../backend/internal/proc/proc_test.go#L21-L38) заменить незащищённый `var stdout bytes.Buffer` на потокобезопасную обёртку `syncBuffer` с `sync.Mutex` для `Write` и `String`, так как дочерний процесс пишет в `Stdout` из внутренней горутины `os/exec` одновременно с циклом опроса в тесте.
  2. Добавить в [mise.toml](../../mise.toml) задачу `[tasks."test:race"]` с командой `cd backend && CGO_ENABLED=1 go test -race -count=1 ./...`.
  3. Добавить `test:race` в [ci.yml](../../.github/workflows/ci.yml) отдельным шагом после `lint:cgo`.
- **Подводные камни и компромиссы:** флаг `-race` требует CGo только для самого раннера детектора гонок (компилятор `gcc` в локальной среде уже есть, на `ubuntu-latest` тоже). Это **не нарушает** Zero-CGo инвариант продукта: `[env] CGO_ENABLED = "0"`, `lint:cgo`, `build` и `release` остаются строго `CGO_ENABLED=0`. На прогоне без `-race` гонка в `proc_test.go` не была видна.
- **Проверка и критерий приёмки:** `mise run test:race` проходит **13/13** тестовых пакетов Go без предупреждений `WARNING: DATA RACE`, при этом `mise run lint:cgo` продолжает проходить.

#### Задача 1.3. Расширение `backend/.golangci.yml`

- **Файлы:** [backend/.golangci.yml](../../backend/.golangci.yml), [backend/AGENTS.md](../../backend/AGENTS.md).
- **Шаги:**
  1. Расширить секцию `linters` в [backend/.golangci.yml](../../backend/.golangci.yml) (golangci-lint v2), добавив к `default: standard` набор практических линтеров:
     - ресурсы/SQL/HTTP: `bodyclose`, `noctx`, `sqlclosecheck`, `rowserrcheck`;
     - ошибки/контекст/корректность: `errorlint`, `nilerr`, `contextcheck`, `exhaustive`, `unconvert`;
     - безопасность и стиль: `gosec`, `gocritic`, `prealloc`.
  2. В `exclusions.rules` настроить мягкие исключения для `*_test.go` (снизить шум `gosec`, `bodyclose` в тестовых серверах при необходимости) и документированные `#nosec` с объяснением только там, где поведение осознанно (`ProjectFS.Resolve` + работа с файлами, запуск локального сервера).
- **Подводные камни и компромиссы:** включение `exhaustive` и `gosec` на существующей базе (~20 тыс. строк Go) при первом прогоне даст порцию замечаний — лучше включать пачкой в рамках отдельного PR с исправлением или явным разбором, избегая массового подавления правил.
- **Проверка и критерий приёмки:** `mise run lint:backend` завершается с `0 issues` за ~0.5–1.5 с.

#### Задача 1.4. Проверка Shell, GitHub Actions и секретов (`shellcheck`, `shfmt`, `actionlint`, `betterleaks`)

- **Файлы:** [start.sh](../../start.sh), [.github/workflows/ci.yml](../../.github/workflows/ci.yml), [mise.toml](../../mise.toml).
- **Шаги:**
  1. Добавить в `[tools]` файла [mise.toml](../../mise.toml): `shellcheck`, `shfmt`, `actionlint = "1.7.12"`, `betterleaks = "1.10.0"`.
  2. Добавить задачи `lint:shell` (`shellcheck start.sh && shfmt -d -i 2 -ci start.sh`), `lint:ci` (`actionlint`) и `lint:secrets` (`betterleaks dir . --no-banner`).
  3. Подключить их в `check:fast` / `ci.yml`.
- **Подводные камни и компромиссы:** `betterleaks dir .` сканирует ~1.5 ГБ (включая `node_modules`/`.dubdesk-data`/артефакты сборки) за ~5.9 с — для скорости стоит добавить `.betterleaksignore` / конфиг исключений для gitignored-каталогов (`frontend/node_modules`, `.dubdesk-data`, `backend/dist`), а на `pre-commit` использовать `betterleaks protect --staged`.
- **Проверка и критерий приёмки:** `mise run lint:shell`, `mise run lint:ci`, `mise run lint:secrets` возвращают код `0`.

---

### Фаза 2 (P1): Контур качества фронтенда и `ai-worker`

#### Задача 2.1. Линтинг и форматирование фронтенда (`oxlint` + `oxfmt`)

- **Файлы:** [frontend/package.json](../../frontend/package.json), [frontend/vite.config.ts](../../frontend/vite.config.ts), [frontend/public/worklets/double-ender-processor.js](../../frontend/public/worklets/double-ender-processor.js), новые конфиги `frontend/.oxlintrc.json` и `frontend/.oxfmtrc.json`, [mise.toml](../../mise.toml), исправляемые файлы вроде [CueScriptPanel.vue](../../frontend/src/components/CueScriptPanel.vue#L70), [timelineMath.ts](../../frontend/src/utils/timelineMath.ts#L57), [catalogToStudio.test.ts](../../frontend/src/__tests__/catalogToStudio.test.ts#L867), [responsiveAndUi.test.ts](../../frontend/src/__tests__/responsiveAndUi.test.ts#L70-L76).
- **Шаги:**
  1. Закрепить `oxlint` и `oxfmt` в [mise.toml](../../mise.toml) (и/или как devDependencies в [frontend/package.json](../../frontend/package.json) через `pnpm`), добавить скрипты `"lint"`, `"fmt:check"`, `"fmt"` в `frontend/package.json` и задачи `lint:frontend` / `fmt:frontend` в `mise.toml`.
  2. Создать `frontend/.oxlintrc.json`:
     - включить плагины `vue`, `vitest`, `promise`, `import`, `typescript`, `unicorn`;
     - исключить `src/api/schema.d.ts`, `dist/`, `node_modules/`;
     - задать глобалы для `public/worklets/double-ender-processor.js` (`AudioWorkletProcessor`, `registerProcessor`, `sampleRate`, `currentFrame`, `currentTime`) через `overrides`.
  3. Устранить уже выявленные 18 ошибок `oxlint` (замена `new Array(n)` на `Array.from` или настройка правила для preallocated numeric buffers, устранение `no-shadow` в `catalogToStudio.test.ts`, типизация `vi.fn<...>()` в тестах) и разобрать критичные из 72 предупреждений.
  4. Настроить `frontend/.oxfmtrc.json` под стиль кодовой базы (2 пробела, одинарные кавычки, `;`) и выполнить одноразовое приведение форматирования отдельным чистым коммитом, чтобы не смешивать его с функциональными правками.
- **Подводные камни и компромиссы:** `oxlint` анализирует `<script>`/`<script setup>` в `.vue`, но не заменяет полноценную проверку выражений в `<template>` — её продолжает закрывать `vue-tsc --noEmit` (`pnpm run typecheck`). Если на сложном шаблоне `.vue` у `oxfmt` обнаружатся несовместимости, в `package.json` допустимо временно откатиться на `prettier` (уже проверенный стандарт для Vue) без изменения пайплайна.
- **Проверка и критерий приёмки:** `cd frontend && pnpm run lint && pnpm run fmt:check && pnpm run typecheck` завершается с `0` ошибок; `oxlint` отрабатывает `< 200 мс`.

#### Задача 2.2. Покрытие тестами, аудит зависимостей, поиск мёртвого кода и бюджет бандла

- **Файлы:** [frontend/package.json](../../frontend/package.json), [frontend/vite.config.ts](../../frontend/vite.config.ts), новый `frontend/knip.json`, [mise.toml](../../mise.toml).
- **Шаги:**
  1. Добавить `@vitest/coverage-v8` в `devDependencies` и скрипт `"test:coverage": "vitest run --coverage"`.
  2. Добавить `knip` с конфигом `frontend/knip.json` (точки входа: `src/main.ts`, `vite.config.ts`, `public/worklets/double-ender-processor.js`) для отлова мёртвых файлов, неиспользуемых экспортов и забытых пакетов.
  3. Добавить `mise run audit:frontend` (`cd frontend && pnpm audit --prod --audit-level=high`).
  4. Добавить лёгкую проверку бюджета бандла (`check:bundle`) после `pnpm run build`: проверять, что `dist/assets/index-*.js` укладывается в порог (например `<= 350 КБ` gzip), а `hls.js` и `jassub` лежат в отдельных lazy-чанках, а не в основном entry-бандле (продолжение критерия из [03-performance-optimization-plan.md](03-performance-optimization-plan.md#L320-L325)).
- **Подводные камни и компромиссы:** `pnpm audit` ходит в сеть, поэтому его нельзя включать в `pre-commit` или `check:fast` — только в полный `check` и сетевой CI.
- **Проверка и критерий приёмки:** `pnpm run test:coverage` генерирует отчёт V8, `knip` не даёт ложных срабатываний на lazy-компонентах `defineAsyncComponent`, `check:bundle` подтверждает изоляцию `hls.js`/`jassub`.

#### Задача 2.3. Контур качества для Python `ai-worker` (`ruff` + `ty` + `pytest`)

- **Файлы:** [ai-worker/pyproject.toml](../../ai-worker/pyproject.toml), [ai-worker/app.py](../../ai-worker/app.py), [ai-worker/AGENTS.md](../../ai-worker/AGENTS.md), новый `ai-worker/tests/test_app.py`, [backend/internal/ai/client.go](../../backend/internal/ai/client.go), [mise.toml](../../mise.toml), [.github/workflows/ci.yml](../../.github/workflows/ci.yml).
- **Шаги:**
  1. Добавить в [ai-worker/pyproject.toml](../../ai-worker/pyproject.toml) секцию `[dependency-groups] dev = ["pytest>=8.3", "httpx>=0.28"]` (чтобы тесты ставились через `uv sync --group dev` **без** `demucs`/`whisperx`/`deepfilternet`/PyTorch) и секции `[tool.ruff]` / `[tool.ruff.lint]`.
  2. Исправить найденные `ruff` проблемы в [ai-worker/app.py](../../ai-worker/app.py): удалить неиспользуемый `import subprocess` (строка 14), заменить глухие `except Exception: pass` в `detect_device()`/`free_vram()` на точечный перехват `(ImportError, RuntimeError)` с логированием, явно документировать catch-all в фоновых задачах или перехватывать ожидаемые исключения.
  3. Написать `ai-worker/tests/test_app.py` на базе `fastapi.testclient.TestClient`:
     - мокирование `shutil.which`, `detect_device` и `asyncio.create_subprocess_exec`;
     - проверка `GET /health`, `POST /jobs/demucs`, `POST /jobs/whisperx`, `POST /jobs/denoise`, `GET /jobs/{job_id}`, `404`, обработки ненулевого exit code подпроцесса, сериализации через `gpu_semaphore`;
     - проверка JSON-полей ответа против структур `HealthStatus` и `JobStatus` из [client.go](../../backend/internal/ai/client.go#L15-L33).
  4. Добавить задачу `check:ai` в [mise.toml](../../mise.toml) (`ruff check`, `ruff format --check`, `ty check`, `uv run --group dev pytest`) и заполнить секцию `## Verification` в [ai-worker/AGENTS.md](../../ai-worker/AGENTS.md#L29).
- **Подводные камни и компромиссы:** `ty` — молодой инструмент (хотя от команды `ruff`), поэтому его стоит настроить локально в `ai-worker` и при единичных несовместимостях с динамическими декораторами FastAPI аккуратно аннотировать типы вместо `# type: ignore`.
- **Проверка и критерий приёмки:** `mise run check:ai` проходит без GPU/PyTorch в среде, все тесты `pytest` зелёные, `ruff` и `ty` дают 0 ошибок.

---

### Фаза 3 (P1): Архитектурная защита, DOX-гигиена, хуки и fuzzing

#### Задача 3.1. Машинный контроль границ слоёв (`go-arch-lint` + `ast-grep`)

- **Файлы:** новый `backend/.go-arch-lint.yml`, новый `sgconfig.yml` + `rules/*.yml`, [backend/internal/AGENTS.md](../../backend/internal/AGENTS.md), [mise.toml](../../mise.toml).
- **Шаги:**
  1. Описать в `backend/.go-arch-lint.yml` компоненты `internal/*` строго по графу из [backend/internal/AGENTS.md](../../backend/internal/AGENTS.md#L15-L18):
     - чистые доменные пакеты (`subtitles`, `casting`, `export`): запрещены зависимости на `api`, `store`, `room`, `media`, `mpv`, `proc`, `catalog`, `ai` и `net/http` / `database/sql`;
     - листовые инфраструктуры (`proc`, `store`, `room`, `ai`): не зависят от `api`, `media`, `catalog`;
     - `media` и `mpv` могут зависеть от `proc`, но не от `api`/`store`/`room`;
     - `audio` может зависеть только от `store`;
     - `catalog` → `store`, `catalog/providers` → `catalog`, `subtitles`.
  2. Добавить 3–4 точечных правила `ast-grep` в `rules/`:
     - Go: предупреждать/запрещать `exec.Command(...)` без контекста (в пользу `proc.Supervisor` или `exec.CommandContext` с таймаутом);
     - Vue: запрещать `v-html` без явного комментария-обоснования;
     - TS: отслеживать обход нормализации ответов в `frontend/src/api/`.
  3. Добавить задачи `lint:arch` и `lint:ast` в [mise.toml](../../mise.toml).
- **Подводные камни и компромиссы:** сейчас короткие вызовы `ffmpeg`/`ffprobe` используют `exec.CommandContext` напрямую вне `proc` (см. аудит в разделе 1) — правило `go-arch-lint` контролирует **импорт пакета `proc`**, а `ast-grep` должен разрешать `exec.CommandContext` с контекстом и ловить именно неконтролируемый `exec.Command` (или требовать миграцию долгих процессов на `proc.Supervisor`).
- **Проверка и критерий приёмки:** `mise run lint:arch` и `mise run lint:ast` проходят на чистом репо; тестовое добавление импорта `internal/store` в `internal/export` немедленно отклоняется `go-arch-lint`.

#### Задача 3.2. Валидация DOX-документации и ссылок (`lychee` + `rumdl`)

- **Файлы:** новый `.rumdl.toml`, новый `.lychee.toml`, [mise.toml](../../mise.toml), все `AGENTS.md` и `docs/**/*.md`.
- **Шаги:**
  1. Добавить `lychee` и `rumdl` в `[tools]` файла [mise.toml](../../mise.toml).
  2. Создать `.rumdl.toml` с отключением шумовых правил для DOX/русскоязычных таблиц (как минимум `MD013` длина строки — она составила 76.1% замечаний при пробном прогоне, и при необходимости `MD033` для GitHub Alerts/якорей).
  3. Добавить задачу `lint:docs`:
     - `lychee --offline --no-progress AGENTS.md backend/**/*.md frontend/**/*.md ai-worker/**/*.md docs/**/*.md` (проверка локальных файловых ссылок и индексов Child DOX);
     - `rumdl check AGENTS.md docs/ backend/AGENTS.md frontend/AGENTS.md ai-worker/AGENTS.md`.
- **Подводные камни и компромиссы:** онлайн-проверка внешних URL через `lychee` нестабильна из-за сетевых таймаутов и rate-limit, поэтому в `lint:docs` и CI использовать строго `--offline`.
- **Проверка и критерий приёмки:** `mise run lint:docs` отрабатывает <0.2 с с `0 Errors`.

#### Задача 3.3. Быстрые локальные git-хуки (`lefthook`)

- **Файлы:** новый `lefthook.yml`, [mise.toml](../../mise.toml).
- **Шаги:**
  1. Добавить `lefthook` в `[tools]` и шаг `lefthook install` в задачу `setup` файла [mise.toml](../../mise.toml).
  2. Настроить `lefthook.yml`:
     - `pre-commit` (`parallel: true`, только `{staged_files}`):
       - `oxlint` + `oxfmt --check` на `frontend/**/*.{ts,vue,js,css}`;
       - `gofmt -l` (и/или `golangci-lint` по изменённым пакетам) на `backend/**/*.go`;
       - `ruff check` + `ruff format --check` на `ai-worker/**/*.py`;
       - `shellcheck` на `start.sh`;
       - `betterleaks protect --staged`;
       - `lychee --offline` на `*.md`.
     - `pre-push`: `mise run check:fast`.
- **Подводные камни и компромиссы:** хуки не должны тормозить коммит (>1.5–2 с) или падать в среде без активированных shims `mise`, поэтому команды в `lefthook.yml` вызывать через `mise exec -- ...` или с явным fallback.
- **Проверка и критерий приёмки:** `git commit` с намеренной ошибкой в `.ts`/`.py`/`.md` блокируется за <1.5 с, валидный коммит проходит мгновенно.

#### Задача 3.4. Go Fuzzing (`testing.F`) и сравнение бенчмарков (`benchstat`)

- **Файлы:** [backend/internal/subtitles/subtitles_test.go](../../backend/internal/subtitles/subtitles_test.go), [backend/internal/api/proxy_test.go](../../backend/internal/api/proxy_test.go), [backend/internal/store/store_test.go](../../backend/internal/store/store_test.go), [mise.toml](../../mise.toml).
- **Шаги:**
  1. Добавить три fuzz-функции в существующие консолидированные тест-файлы (соблюдая правило одного `<pkg>_test.go` на пакет из [backend/AGENTS.md](../../backend/AGENTS.md#L22)):
     - `FuzzParseSubtitles` в [subtitles_test.go](../../backend/internal/subtitles/subtitles_test.go) — инвариант «нет паники на произвольных байтах ASS/SRT/VTT/SBV/CSV»;
     - `FuzzRewriteHLSAndDASH` в [proxy_test.go](../../backend/internal/api/proxy_test.go) — разбор и переписывание M3U8/MPD без паники и обхода прокси;
     - `FuzzValidateRelPathAndSlug` в [store_test.go](../../backend/internal/store/store_test.go) — проверка отсутствия traversal (`..`, `\`, `:`, NUL-байтов).
  2. Добавить задачу `mise run fuzz` (краткий 10–15 с прогон каждого таргета) и инструмент `go:golang.org/x/perf/cmd/benchstat` с задачей `bench:audio`.
- **Подводные камни и компромиссы:** seed-корпус `f.Add(...)` внутри `testing.F` запускается автоматически как обычный юнит-тест при каждом `go test ./...` — это даёт постоянную регрессионную защиту без потери скорости CI.
- **Проверка и критерий приёмки:** `mise run test:backend` прогоняет seed-корпус fuzz-тестов за миллисекунды; `mise run fuzz` проходит без найденных паник.

---

### Фаза 4 (P2): Реальная медиа- и браузерная верификация

#### Задача 4.1. `ffmpeg`, `sqlite3`, `jq` в среде и синтетические интеграционные тесты медиа

- **Файлы:** [flake.nix](../../flake.nix), [mise.toml](../../mise.toml), [.github/workflows/ci.yml](../../.github/workflows/ci.yml), [backend/internal/media/media_test.go](../../backend/internal/media/media_test.go), [backend/internal/audio/audio_test.go](../../backend/internal/audio/audio_test.go).
- **Шаги:**
  1. Добавить `sqlite` и `jq` в [flake.nix](../../flake.nix) рядом с уже объявленным `ffmpeg` (и в `ubuntu-latest` CI-раннер через `apt-get` / `nix` / `mise`).
  2. В существующие [media_test.go](../../backend/internal/media/media_test.go) и [audio_test.go](../../backend/internal/audio/audio_test.go) (не создавая отдельных `*_integration_test.go`, согласно [backend/AGENTS.md](../../backend/AGENTS.md#L22)) добавить синтетические тесты:
     - генерация 2-сек тестового MP4/MKV/WAV через `ffmpeg -f lavfi -i testsrc2=duration=2:size=320x180:rate=24 -f lavfi -i sine=frequency=440:duration=2`;
     - сквозная проверка `Probe`, извлечения шрифта/аудио, fMP4 HLS proxy, 2-stage `RenderQueue` и финализации Double-Ender в WAV/Opus + `.peaks`.
  3. Ввести флаг среды `DUBDESK_REQUIRE_FFMPEG=1` (включать в CI): при установленном флаге отсутствие `ffmpeg` должно **валить** тест, а не тихо пропускать его через `t.Skip`.
- **Подводные камни и компромиссы:** завязка на системный `ffmpeg` удлинит прогон `media`/`audio` на 2–4 с и может отличаться кодеками между окружениями — использовать только встроенные фильтры `lavfi` (`testsrc2`, `sine`) и стандартные кодеки (`libx264`/`mpeg4`, `aac`, `pcm_s16le`, `libopus`).
- **Проверка и критерий приёмки:** в окружении с `ffmpeg` `DUBDESK_REQUIRE_FFMPEG=1 mise run test:backend` проходит 100% медиа-тестов; в минимальном окружении без `DUBDESK_REQUIRE_FFMPEG` тесты деградируют с явным `t.Skip`.

#### Задача 4.2. Изолированный Playwright E2E-контур против собранного бинарника

- **Файлы:** [frontend/package.json](../../frontend/package.json), новый `frontend/playwright.config.ts`, новый `frontend/e2e/studio.spec.ts`, [mise.toml](../../mise.toml), [.github/workflows/ci.yml](../../.github/workflows/ci.yml).
- **Шаги:**
  1. Добавить `@playwright/test` в `frontend` `devDependencies` (только Chromium: `chromium --headless=new` с флагами `--use-fake-ui-for-media-stream --use-fake-device-for-media-stream`).
  2. Настроить `webServer` в `playwright.config.ts` на запуск реального собранного бинарника `./backend/dist/dubdesk` со свежим временным `--data-dir` на отдельном порту.
  3. Покрыть в `frontend/e2e/studio.spec.ts` критические сценарии, которые не проверяет `happy-dom`:
     - заголовки `Cross-Origin-Opener-Policy: same-origin` / `Cross-Origin-Embedder-Policy: credentialless` и `window.crossOriginIsolated === true`;
     - поток `Catalog -> Casting -> Studio` + импорт `.ass` и рендер `CanvasTimeline` / `JASSUB` без `console.error` / `pageerror`;
     - запись Double-Ender (`AudioWorklet` `double-ender-processor.js` + `OPFS` + загрузка чанков и финализация на бэкенд);
     - синхронизация двух вкладок по WebSocket (NTP-офсет, Ready-Barrier, play/pause/seek).
  4. Вынести `test:e2e` в отдельный job `e2e` в [ci.yml](../../.github/workflows/ci.yml), не блокирующий быстрый `mise run check:fast`.
- **Подводные камни и компромиссы:** установка браузеров Playwright весит несколько сотен мегабайт и нестабильна при сетевых сбоях, поэтому локально её нужно запускать только в Nix/обычной среде с кэшированным Chromium, а не при каждом коммите.
- **Проверка и критерий приёмки:** `mise run test:e2e` (с собранным `dubdesk`) проходит весь smoke-сценарий без ошибок консоли и зависших процессов.

---

## 5. Бюджет скорости и целевая структура команд

| Уровень | Команда | Целевое время | Что входит |
| --- | --- | --- | --- |
| **Pre-commit** | `lefthook run pre-commit` | **< 1.5 с** | `oxlint`, `oxfmt --check`, `gofmt`, `ruff`, `shellcheck`, `betterleaks protect --staged`, `lychee --offline` по staged-файлам |
| **Быстрый локальный гейт** | `mise run check:fast` | **< 15 с** | `lint:cgo`, `lint:backend`, `lint:arch`, `lint:ast`, `lint:frontend`, `fmt:frontend`, `vue-tsc`, `test:backend` (с кэшем / без race), `test:frontend`, `check:codegen`, `lint:shell`, `lint:ci`, `lint:docs`, `check:ai` |
| **Полный гейт / Pre-merge** | `mise run check` | **< 45 с** | `check:fast` + `test:race` (`CGO_ENABLED=1`) + `vuln` (`govulncheck`) + `audit:frontend` + `lint:secrets` + `check:bundle` |
| **Тяжёлый CI / Релиз** | `CI e2e` & `mise run release` | 1–3 мин в CI | Синтетические `ffmpeg`-тесты (`DUBDESK_REQUIRE_FFMPEG=1`), Playwright Chromium E2E, `typos`, сборка 4 таргетов в `backend/dist/` |

---

## 6. Осознанно не включено (чтобы избежать оверхеда)

- **ESLint + `eslint-plugin-vue` + Prettier** в роли основного фронтенд-линтера: избыточно медленный Node-стек при наличии `oxlint` (48 мс) + `oxfmt` + `vue-tsc`.
- **Husky + `lint-staged` и Python `pre-commit`**: требуют Node/Python-окружения на каждый `git commit`; одиночный Go-бинарь `lefthook` быстрее и не конфликтует с `mise`.
- **`mypy` / `pyright` / `black` / `flake8` / `bandit` в `ai-worker`**: полностью перекрываются связкой `ruff` + `ty` (оба на Rust).
- **SonarQube, мутационное тестирование и запуск реальных нейросетей (`demucs`/`whisperx`/`deepfilternet`) в CI**: несоразмерный вес и время прогона для локально-сетевого проекта; достаточно контрактных `pytest`-тестов с моками подпроцессов.
