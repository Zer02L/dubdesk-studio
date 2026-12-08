# План А: Бэкенд на Go (`CGO_ENABLED=0`)

> Этот план описывает серверную часть на **Go**. Общая архитектура, структура папки проекта на диске, схема SQLite, фронтенд на Vue 3, протокол синхронизации комнат, медиа-пайплайн и 15 общих подводных камней вынесены в [00-shared-architecture-and-pitfalls.md](./00-shared-architecture-and-pitfalls.md). Альтернативный стек: [02-backend-dotnet.md](./02-backend-dotnet.md). Сравнение: [README.md](./README.md).

**Ключевая ставка Go-варианта:** единый кроссплатформенный статический бинарь **~18–25 МБ** (со встроенным фронтендом через `//go:embed`), ~25–40 МБ RAM в простое, элементарная кросс-компиляция под Linux/Windows/macOS с одной машины, чистая отмена пайпов `FFmpeg` через `context.Context` и возможность в будущем встроить голосовой WebRTC-чат (`pion/webrtc`) прямо внутрь сервера.

---

## 1. Выбор стека и обоснование пакетов (Go 1.24+, `CGO_ENABLED=0`)

| Компонент | Выбранный пакет / инструмент | Зачем выбран и почему именно он |
|---|---|---|
| **HTTP роутинг + OpenAPI** | `github.com/go-chi/chi/v5` + `github.com/danielgtaylor/huma/v2` | `chi` даёт лёгкий стандартный `http.Handler` (удобно для Range-стриминга и `http.ServeContent`), а `huma/v2` автоматически генерирует OpenAPI 3.1 для автогенерации TypeScript-клиента во Vue (`openapi-typescript`). |
| **WebSocket-комнаты** | `github.com/coder/websocket` | Поддерживает `context.Context`, аккуратное закрытие, `Ping`/`Pong` и параллельные чтение/запись (в связке с одной writer-горутиной на клиента); активно поддерживается вместо архивированного `gorilla/websocket`. |
| **SQLite (pure Go)** | `modernc.org/sqlite` + `sqlc` + `pressly/goose/v3` | Полностью без CGo (не ломает кросс-компиляцию). `sqlc` генерирует строго типизированный Go-код из чистых `.sql` запросов; `goose` вшивает миграции в бинарь через `//go:embed`. |
| **IPC с `mpv` (Win/Unix)** | `net.Dial("unix", ...)` (stdlib) + `github.com/Microsoft/go-winio` | Нативный Unix domain socket на Linux/macOS и официальный чистый Go-драйвер Named Pipes (`\\.\pipe\...`) на Windows. |
| **Наблюдение за папкой DAW** | `github.com/fsnotify/fsnotify` | Кроссплатформенный watch на `reaper_watch/` (+ лёгкий таймер-дебаунсер для отсечения недописанных файлов). |
| **Кодировки старых субтитров** | `golang.org/x/text` + `golang.org/x/time/rate` | `x/text/encoding/charmap` и `unicode` декодируют старые русские `.srt`/`.ass` в `windows-1251` и UTF-16LE с BOM; `x/time/rate` даёт готовый Token Bucket для rate-limit Jikan/Shikimori. |
| **Дистрибуция UI** | Стандартный `embed` (`//go:embed`) | В релизе Vue `dist/` вшивается прямо в один бинарь; в разработке отключается флагом `--dev-proxy` на Vite dev-server. |
| **Голосовой чат (опц. фаза 2)** | `github.com/pion/webrtc/v4` | Полноценный pure-Go WebRTC движок, позволяющий встроить групповую голосовую связь прямо в хаб без Discord-бота. |

---

## 2. Структура каталогов `backend/` и границы пакетов

```text
dubdesk-studio-new/
├── frontend/                         # Vue 3 + TypeScript (см. 00-shared-architecture-and-pitfalls.md)
├── ai-worker/                        # Опциональный Python uv сервис (Demucs / WhisperX / DeepFilterNet)
└── backend/
    ├── cmd/
    │   └── dubdesk/
    │       ├── main.go               # CLI-флаги (--port, --data-dir, --dev-proxy), запуск сервера, graceful shutdown
    │       └── assets.go             # //go:embed dist (или dev-прокси на Vite)
    ├── internal/
    │   ├── api/                      # HTTP-ручки (Huma v2), Range-стриминг видео, загрузка чанков PUT
    │   ├── room/                     # WS Hub: комнаты, 5-шаговый NTP clock sync, ready-barrier записи
    │   ├── media/                    # ffprobe, автодетект GPU-энкодера, HLS-ремукс, 2-ступенчатый рендер
    │   ├── mpv/                      # Кроссплатформенный JSON IPC клиент (ipc_unix.go / ipc_windows.go)
    │   ├── proc/                     # Управление дочерними процессами (proc_unix.go / proc_windows.go)
    │   ├── audio/                    # Приём чанков Double-Ender, сборка WAV/Opus, генерация .peaks
    │   ├── subtitles/                # Парсер/генератор ASS, SRT, VTT, CSV + детекция кодировок
    │   ├── casting/                  # Нагрузка актёров, детектор конфликтов < 0.8 с, авто-баланс
    │   ├── export/                   # Генераторы .RPP (REAPER), .otio (DaVinci), stems.zip
    │   ├── catalog/                  # Интерфейс CatalogProvider + адаптеры (Shikimori, AniLibria, Jikan, OpenSubtitles)
    │   ├── ai/                       # HTTP-клиент к ai-worker + fallback, если воркер не запущен
    │   └── store/                    # SQLite (migrations/*.sql, queries/*.sql -> sqlc) + менеджер папок проектов
    ├── go.mod
    ├── sqlc.yaml
    └── Makefile                      # Сборка фронта + кросс-компиляция linux/windows/macos
```

**Границы зависимостей (строго однонаправленные):**

- `subtitles`, `casting`, `export` — чистые доменные пакеты без зависимостей от HTTP, БД или ОС.
- `store` владеет путями на диске и санитизацией слагов — ни один другой пакет не конструирует пути к `projects/...` вручную.
- `proc` инкапсулирует все системные различия запуска и принудительного завершения деревьев процессов (`ffmpeg`, `mpv`).

---

## 3. Ключевые интерфейсы и потоки данных

### 3.1. Основные интерфейсы

```go
// internal/mpv — единый контракт внешнего видеомонитора
type MpvBridge interface {
    Start(ctx context.Context, mediaPath string, subPath string) error
    Seek(ctx context.Context, posSec float64) error
    SetPaused(ctx context.Context, paused bool) error
    SetRate(ctx context.Context, rate float64) error
    ReloadSubtitles(ctx context.Context, subPath string) error
    Events() <-chan MpvEvent // отфильтрованные события (без эха собственных команд)
    Close() error
}

// internal/catalog — изолированный источник метаданных, видео или субтитров
type CatalogProvider interface {
    Name() string
    Search(ctx context.Context, q SearchQuery) ([]CatalogItem, error)
    Details(ctx context.Context, externalID string) (*CatalogDetails, error)
    Subtitles(ctx context.Context, q SubtitleQuery) ([]SubtitleTrack, error)
}

// internal/audio — краш-устойчивая сборка Double-Ender дорожек
type ChunkStore interface {
    PutChunk(ctx context.Context, key ChunkKey, meta ChunkMeta, pcm io.Reader) error
    FinalizeSession(ctx context.Context, sessionID string) ([]FinalizedStem, error)
}
```

### 3.2. Поток отмены `FFmpeg` и проксирования видео

- Каждый запуск `ffmpeg` получает `ctx, cancel := context.WithCancel(parentCtx)` и оборачивается в `proc.ExecGroup(ctx, "ffmpeg", args...)`.
- При `Seek` за пределы готовых HLS-сегментов предыдущий контекст мгновенно отменяется (`cancel()`), `proc` посылает `q\n` в `stdin` и через 300 мс (если процесс не вышел) убивает всю группу процессов.
- При финальном рендере `FFmpeg` пишет машиночитаемый прогресс (`-progress pipe:1`), который парсится построчно в горутине и рассылается в WS-комнату с троттлингом не чаще 4 раз/сек.

### 3.3. Модель конкурентности Room Hub

- Одна координирующая горутина на комнату (`select` по каналам `register`, `unregister`, `broadcast`, `clockAnchor`).
- На каждого подключённого участника выделяется **одна writer-горутина** и буферизованный исходящий канал `send chan []byte` (`cap = 64`). Это полностью исключает гонки записи в WebSocket и блокировку всей комнаты из-за одного тормозящего клиента.

---

## 4. Поэтапный план разработки (Этапы 0–6)

### Этап 0. Каркас, SQLite WAL и OpenAPI-контракт (3–4 дня)

- **Задачи:**
  - Инициализация `go.mod` (проверка `CGO_ENABLED=0`), настройка `modernc.org/sqlite` с двумя пулами (writer `MaxOpenConns=1`, reader `MaxOpenConns=4`) и `PRAGMA`.
  - Миграции `goose` для всех таблиц из [00-shared-architecture-and-pitfalls.md](./00-shared-architecture-and-pitfalls.md), генерация `sqlc`.
  - Настройка `chi` + `huma/v2` + режим `--dev-proxy` на Vite; генерация первых TS-типов во `frontend/`.
  - `internal/store`: менеджер папок проектов с санитизацией имён Windows/POSIX и атомарной записью файлов.
- **Definition of Done (DoD):** `go test ./...` проходит с `CGO_ENABLED=0`; создаётся/открывается проект на диске, генерируется `/openapi.json`, Vue-клиент получает список проектов по сгенерированному SDK.

### Этап 1. Всеядный плеер, `FFmpeg` ремукс, субтитры и таймлайн (5–7 дней)

- **Задачи:**
  - `internal/media`: `ffprobe` парсер потоков/FPS/вложений, автодетект аппаратного энкодера, извлечение встроенных `.ttf`/`.otf` из MKV, нарезка локальных HLS-сегментов (Tier 1 `-c copy` / Tier 2 транскод).
  - `internal/subtitles`: парсер и генератор `.ass` / `.srt` / `.vtt` / `.csv` с автодетектом `windows-1251` и UTF-16.
  - `internal/audio`: генератор бинарных `.peaks` mipmap-файлов и декодирование/конвертация в Opus-прокси.
  - Во `frontend/`: `<video>` + `hls.js` + `JASSUB` (с пробросом шрифтов) + Canvas 2D таймлайн без лимита 450 реплик.
- **DoD:** локальный 10-bit HEVC MKV с внешним/встроенным `.ass` и шрифтами плавно проигрывается и перематывается в браузере; таймлайн отрисовывает тестовый фильм на 2 000 реплик в 60 FPS.

### Этап 2. Кастинг, конфликты и модульный каталог (4–5 дней)

- **Задачи:**
  - `internal/casting`: перенос алгоритма нагрузки и детектора конфликтов `< 0.8 с` из [workload.ts](file:///home/zerg/Projects/web/dubdesk-studio/src/utils/workload.ts) + автобалансировка ролей.
  - `internal/catalog`: провайдеры Shikimori, AniLibria v1, Jikan, Cinemeta, OpenSubtitles с `x/time/rate` и персистентным кэшем `catalog_cache` в SQLite.
  - Отдельный слой плагинных адаптеров с таймаутами, чтобы падение стороннего зеркала не ломало поиск.
- **DoD:** поиск тайтлов и загрузка `RU`/`EN` субтитров работают с кэшированием и не получают `429` от Jikan/Shikimori; кастинг полностью покрыт table-driven тестами Go.

### Этап 3. Double-Ender Web-комната, NTP-синк и суфлёр (6–8 дней)

- **Задачи:**
  - `internal/room`: WebSocket Hub (`coder/websocket`), 5-пакетный NTP-замер, state-based якорь транспорта, Ready-Barrier перед стартом записи.
  - `internal/audio`: идемпотентный приём `PUT .../chunks/{seqNo}` на диск в `stems/session_<id>/chunks/`, сборка непрерывного 48 кГц WAV + Opus-прокси + `.peaks` при финализации.
  - Во `frontend/`: экран актёра (персональный телесуфлёр + **ADR Rythmo-Band**), `AudioWorklet` + буферизация чанков в OPFS/IndexedDB, мастер калибровки `device_latency_ms`.
- **DoD:** два браузера в разных вкладках/устройствах синхронно смотрят видео (дрейф `< 60 мс`), проходят Ready-Barrier, записывают голос в `AudioWorklet` (даже при обрыве сети на 5 сек чанки догружаются без потерь), готовые стемы сразу появляются на таймлайне с корректным офсетом.

### Этап 4. Встроенный 80/20 рендер и экспорт в DAW (4–5 дней)

- **Задачи:**
  - `internal/media`: фоновая очередь рендера полной серии (два этапа + `-filter_complex_script` + `sidechaincompress` автодакинг + `libass`), стрим прогресса в WS.
  - `internal/export`: генератор `.RPP` (с `0x01BBGGRR` цветами, точным `fps_num/fps_den`, регионами и Empty Items с `<NOTES>`), генератор `.otio` и `stems.zip`.
  - `fsnotify` наблюдатель папки `reaper_watch/` с debounce 400 мс.
- **DoD:** 24-минутный эпизод с 50+ дублями и M&E рендерится целиком без переполнения CLI Windows; сгенерированный `.rpp` открывается в REAPER с правильными цветами, относительными путями и таймингом без дрейфа.

### Этап 5. Внешний `mpv` монитор и интеграция `ai-worker` (4–5 дней)

- **Задачи:**
  - `internal/mpv`: `ipc_unix.go` + `ipc_windows.go` (с анти-петлёй 150 мс и расширенным буфером `bufio.Scanner`), вывод на 2-й экран из кнопки в UI.
  - `internal/ai`: клиент к локальному `ai-worker` (Demucs M&E, WhisperX выравнивание/диаризация, DeepFilterNet), аккуратная деградация UI при выключенном воркере.
  - (Опционально) Запасной импорт мультитреков из сторонних записей (WAV/OGG Craig Bot).
- **DoD:** клик в таймлайне перематывает `mpv` (и наоборот — без бесконечной петли); при запущенном `ai-worker` из оригинала извлекается чистая M&E-дорожка и автоматически ложится на таймлайн.

### Этап 6. Кроссплатформенная сборка и релиз-пайплайн (1–2 дня)

- **Задачи:**
  - Настройка `Makefile` и GitHub Actions: сборка `frontend/` → `//go:embed` → сборка бинарей под `linux/amd64`, `linux/arm64`, `windows/amd64`, `darwin/arm64`.
  - Проверка наличия `ffmpeg`/`ffprobe` при старте (дружелюбная диагностика в UI, если пользователь забыл поставить FFmpeg).
- **DoD:** с одной Linux-машины командой `make release` собираются рабочие однофайловые артефакты для Linux, Windows и macOS.

---

## 5. Кроссплатформенная сборка и dev-режим

Пример целевого `Makefile` в `backend/`:

```makefile
VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: dev-backend build-frontend release

dev-backend:
	CGO_ENABLED=0 go run ./cmd/dubdesk --dev-proxy http://localhost:5173

build-frontend:
	cd ../frontend && npm ci && npm run build
	rm -rf cmd/dubdesk/dist && cp -r ../frontend/dist cmd/dubdesk/dist

release: build-frontend
	CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/dubdesk-linux-amd64 ./cmd/dubdesk
	CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/dubdesk-linux-arm64 ./cmd/dubdesk
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/dubdesk-windows-amd64.exe ./cmd/dubdesk
	CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/dubdesk-darwin-arm64 ./cmd/dubdesk
```

---

## 6. 8 специфичных подводных камней Go и их решения

### 1. Незаметное протаскивание CGo-зависимости

- **Проблема:** добавление «удобной» библиотеки (например, `mattn/go-sqlite3`, обёртки над `libopus` или нативного аудиодекодера) незаметно включает требование CGo.
- **Почему сломается:** мгновенно падает кросс-компиляция `GOOS=windows` / `GOOS=darwin` с Linux-машины; в Docker/Linux-бинарнике появляется привязка к версии `glibc`.
- **Как закрываем:**
  - Всегда запускаем CI и тесты с жёстко заданным `CGO_ENABLED=0` (проверяем `go list -f '{{.CgoFiles}}' ./...` в CI-пайплайне).
  - Для SQLite используем только `modernc.org/sqlite`; для Opus/аудио — либо внешний `ffmpeg`, либо чистый Go/WASM на клиенте; для WebRTC (если добавим) — pure-Go `pion/webrtc`.

### 2. Ошибка `SQLITE_BUSY` в `modernc.org/sqlite` под конкурентной нагрузкой

- **Проблема:** при одновременной загрузке чанков от 4 актёров, сохранении метаданных пиков, обновлении кэша каталога и UI-запросах Go `database/sql` открывает несколько соединений к одному файлу SQLite.
- **Почему сломается:** без настройки WAL и разделения пулов `modernc.org/sqlite` при конкурентной записи двух горутин выбрасывает `database is locked (SQLITE_BUSY)`.
- **Как закрываем:**
  - При открытии БД прописываем `DSN` с параметрами: `?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)`.
  - Создаём **два `sql.DB` пула на один файл**: `writerDB.SetMaxOpenConns(1)` (сериализует все `INSERT/UPDATE/DELETE` на уровне Go без блокировок SQLite) и `readerDB.SetMaxOpenConns(4)` (параллельные быстрые чтения для UI и API).

### 3. Убийство дерева дочерних процессов `FFmpeg` на Linux vs Windows

- **Проблема:** `exec.CommandContext(ctx, "ffmpeg", ...)` при отмене `ctx` посылает `SIGKILL`/`TerminateProcess` только родительскому процессу; на Windows и при наличии обёрток дочерние процессы или пайпы могут остаться висеть. Кроме того, жёсткий `SIGKILL` недописанному `.mp4`/`.mkv` портит заголовок файла.
- **Почему сломается:** при частой перемотке и отмене задач на Windows накапливаются зомби-процессы, держащие файлы открытыми (`ERROR_SHARING_VIOLATION`).
- **Как закрываем:**
  - Выносим запуск процессов в `internal/proc` с платформенными файлами `proc_unix.go` (`SysProcAttr{Setpgid: true}` + `syscall.Kill(-pid, syscall.SIGKILL)`) и `proc_windows.go` (привязка процесса к **Windows Job Object** с флагом `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`).
  - При мягкой отмене сначала пишем `"q\n"` в `stdin` FFmpeg (он корректно закрывает файл за ~50–150 мс) и лишь по таймауту 500 мс бьём по группе процессов.

### 4. Deadlock и утечка памяти из-за медленного WebSocket-клиента

- **Проблема:** если в комнату рассылаются события (`SyncTransport`, прогресс рендера, индикаторы речи) напрямую в цикле `for _, client := range clients { client.conn.Write(...) }`, один зависший участник с плохим 3G/Wi-Fi блокирует всю комнату.
- **Почему сломается:** TCP-буфер медленного клиента забивается, `Write` висит до таймаута 30 сек, замораживая синхронизацию для остальных участников.
- **Как закрываем:**
  - В `internal/room` у каждого клиента есть свой канал `send chan []byte` (ёмкость `64`) и выделенная writer-горутина с `context.WithTimeout(ctx, 3*time.Second)` на каждую отправку.
  - Широковещательная рассылка делает неблокирующий `select { case client.send <- msg: default: hub.dropSlowClient(client) }`. Ни один клиент не может затормозить комнату.

### 5. Кроссплатформенный `mpv` IPC и переполнение буфера `bufio.Scanner`

- **Проблема:** стандартный `bufio.NewScanner` в Go имеет максимальный размер строки **64 КБ** (`bufio.MaxScanTokenSize`). Запрос `get_property track-list` на аниме-MKV с 15 дорожками и метаданными или длинный JSON-ответ превышает этот порог. Также на Windows `net.Dial("unix", ...)` не работает с Named Pipes `mpv`.
- **Почему сломается:** `scanner.Scan()` молча завершается с ошибкой `bufio.ErrTooLong`, и связь с `mpv` обрывается посреди сеанса.
- **Как закрываем:**
  - Платформенный транспорт: `ipc_unix.go` (`net.DialTimeout("unix", sockPath, ...)`) и `ipc_windows.go` (`winio.DialPipeContext(ctx, pipePath)`).
  - Вместо дефолтного `bufio.Scanner` увеличиваем буфер до **2 МБ** (`scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)`) или читаем через `bufio.Reader.ReadBytes('\n')`.

### 6. Разработка с `//go:embed` без пересборки фронтенда

- **Проблема:** директива `//go:embed dist` требует, чтобы папка `cmd/dubdesk/dist` физически существовала и содержала хотя бы один файл уже на этапе `go run` или `go test`, иначе компилятор Go падает с ошибкой.
- **Почему сломается:** при чистом `git clone` (до первого `npm run build`) не запускаются даже юнит-тесты бэкенда, а правка Vue-компонентов заставляет пересобирать фронтенд перед запуском Go.
- **Как закрываем:**
  - Кладём минимальный файл-заглушку `cmd/dubdesk/dist/.keep` в репозиторий (или разделяем через build tag `//go:build embed_ui` / `!embed_ui`).
  - В режиме разработки запускаем с `--dev-proxy http://localhost:5173` — встроенный `httputil.NewSingleHostReverseProxy` проксирует все не-`/api` и не-`/ws` запросы (включая HMR WebSocket Vite) прямо на `vite dev`.

### 7. Парсинг реальных `.ass` / `.srt` на чистом Go (запятые и кодировки)

- **Проблема:** в Go нет готовой индустриальной библиотеки уровня `pysubs2`/`Subtitle Edit`. В реальных фансабах встречаются два частых подвоха: (1) в строке `Dialogue: 0,0:01:02.10,0:01:05.00,Default,Spike,0,0,0,,Привет, мир!` текст после 9-й запятой сам содержит запятые; (2) старые русские `.srt`/`.ass` с сайтов субтитров часто сохранены в **`windows-1251`** или **`UTF-16 LE` с BOM**.
- **Почему сломается:** наивный `strings.Split(line, ",")` обрежет реплики на первой запятой, а `string(bytes)` превратит `windows-1251` в нечитаемые кракозябры ``.
- **Как закрываем:**
  - Для `.ass` парсим заголовки из строки `Format:` динамически и используем `strings.SplitN(rest, ",", len(cols))`, чтобы всё поле `Text` оставалось целым вместе с любыми запятыми.
  - Перед парсингом прогоняем байты через детектор BOM (`UTF-8` / `UTF-16 LE/BE`) + проверку `utf8.Valid(raw)`: если невалидный UTF-8 — автоматически конвертируем через `charmap.Windows1251.NewDecoder()` (с возможностью ручного переключения кодировки в UI). Покрываем golden-тестами на реальных файлах фансаба.

### 8. Встроенный WebRTC через `pion/webrtc` (фаза развития)

- **Проблема:** если во второй фазе вы замените Discord-бота встроенным голосовым чатом на `pion/webrtc`, между браузерами друзей в разных домашних сетях появляются симметричные NAT и строгие файрволы.
- **Почему сломается:** без публичного ICE/TURN-сервера локально поднятый хаб за роутером хоста может соединять не всех участников из интернета (один слышит, другой нет).
- **Как закрываем:**
  - Держим встроенный WebRTC строго как **опциональный модуль**, не блокирующий базовый Double-Ender: видео и запись `AudioWorklet` всегда работают через HTTPS/туннель, а для голосовой связи на этапе MVP достаточно параллельного созвона в Discord/Telegram или опционального подключения STUN/TURN (Tailscale/coturn) в конфигурации `pion/webrtc`.
