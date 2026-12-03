# План Б: Бэкенд на .NET 9/10 (`ASP.NET Core + SignalR`)

> Этот план описывает серверную часть на **.NET (C# 13+)**. Общая архитектура, структура папки проекта на диске, схема SQLite, фронтенд на Vue 3, протокол синхронизации комнат, медиа-пайплайн и 15 общих подводных камней вынесены в [00-shared-architecture-and-pitfalls.md](./00-shared-architecture-and-pitfalls.md). Альтернативный стек: [01-backend-go.md](./01-backend-go.md). Сравнение: [README.md](./README.md).

**Ключевая ставка .NET-варианта:** богатая типизированная доменная логика (LINQ, `records`, автогенерация OpenAPI), **SignalR из коробки** для комнат синхронизации, встроенный `mpv` IPC (без сторонних пакетов), высокоскоростная обработка аудио-буферов и `.peaks` в памяти на `Span<T>`, сильная работа с субтитрами (`ISubtitleEngine`) и прямой путь к нативному десктоп-клиенту (**Avalonia UI + `libmpv`**) на том же `DubDesk.Core`.

---

## 1. Выбор стека и обоснование пакетов (.NET 9 / .NET 10, C# 13+)

| Компонент | Выбранный пакет / технология | Зачем выбран и почему именно он |
|---|---|---|
| **HTTP API + OpenAPI** | `ASP.NET Core Minimal APIs` + `Microsoft.AspNetCore.OpenApi` | Высокопроизводительный Kestrel с нативным `Results.File(..., enableRangeProcessing: true)` для видео и встроенной генерацией OpenAPI 3.1 для TS-клиента Vue. |
| **Реалтайм-комнаты** | **SignalR** (+ опционально `MessagePack`) | Группы комнат (`Groups`), авто-реконнект, фолбэк WebSockets/SSE и строго типизированные RPC (`Hub<IStudioClient>`) без ручного велосипеда. |
| **БД и доступ к данным** | `Microsoft.Data.Sqlite` + **EF Core 9/10** *(или `Dapper` для AOT)* | Продуманные миграции, LINQ, WAL-перехватчик (`DbConnectionInterceptor`). Для строгой многопоточности используется через `IDbContextFactory<T>`. |
| **Управление `FFmpeg`** | **`CliWrap`** | Удобный асинхронный пайпинг потоков, мгновенная отмена по `CancellationToken`, чёткая обработка кодов выхода и `stdin`/`stdout`/`stderr` на всех ОС. |
| **Аудио, волны и очереди** | `System.IO.Pipelines` + `Channel<T>` + `Span<T>` / `TensorPrimitives` | Расчёт `.peaks` и склейка WAV-чанков на `Span<T>` без лишних аллокаций GC; `Channel<T>` организует бэкграунд-воркеры без внешних брокеров. |
| **Субтитры** | Абстракция `ISubtitleEngine` (чистый MIT-парсер + `Encoding.CodePages` **либо** `libse` при GPLv3) | `CodePagesEncodingProvider` решает `windows-1251` в старых субтитрах; интерфейс позволяет либо остаться в MIT, либо подключить движок *Subtitle Edit* (`libse`, 300+ форматов, но под GPLv3). |
| **Каталоги и сеть** | `IHttpClientFactory` + `Microsoft.Extensions.Http.Resilience` + `HybridCache` | Встроенные политики Polly (таймауты, ретраи на 429/502, circuit breaker) и rate-limiter (`System.Threading.RateLimiting`) для Jikan/Shikimori/OpenSubtitles. |
| **IPC `mpv` и watch-папка** | `Socket(AddressFamily.Unix)` + `NamedPipeClientStream` + `FileSystemWatcher` | Всё в стандартной библиотеке .NET на Linux, Windows и macOS без внешних нативных библиотек. |

---

## 2. Структура Solution (`DubDesk.sln`) и разделение слоёв

Чёткое отделение `DubDesk.Core` от HTTP/Kestrel позволяет позже подключить нативный интерфейс **Avalonia UI** как ещё один Host-проект поверх готового ядра.

```text
dubdesk-studio-new/
├── frontend/                                 # Vue 3 + TS + @microsoft/signalr + JASSUB + Canvas Timeline
├── ai-worker/                                # Опциональный Python uv сервис (Demucs / WhisperX / DeepFilterNet)
└── backend/
    ├── DubDesk.sln
    ├── Directory.Build.props                 # Nullable=enable, ImplicitUsings, общие анализаторы
    ├── src/
    │   ├── DubDesk.Core/                     # Чистая доменная логика (0 зависимостей от ASP.NET и ОС)
    │   │   ├── Domain/                       # Records: Project, Episode, Character, Actor, Cue, AudioTrack
    │   │   ├── Casting/                      # Балансировщик ролей и детектор конфликтов < 0.8 с
    │   │   ├── Subtitles/                    # ISubtitleEngine + MIT ASS/SRT/VTT парсер/генератор + CSV
    │   │   ├── Audio/                        # Span<T> генератор .peaks, потоковая сборка WAV-чанков
    │   │   ├── Export/                       # Билдеры .RPP (REAPER), .otio (DaVinci), stems.zip
    │   │   └── Storage/                      # Менеджер папок проекта + санитизация имён + относительные пути
    │   ├── DubDesk.Infrastructure/           # Ввод-вывод, БД, процессы, внешние API
    │   │   ├── Persistence/                  # StudioDbContext, миграции, WalPragmaInterceptor
    │   │   ├── Media/                        # FfprobeService, HlsRemuxService, RenderQueueWorker (CliWrap)
    │   │   ├── Mpv/                          # IMpvTransport (UnixSocket / NamedPipeClientStream)
    │   │   ├── Catalog/                      # IEnumerable<ICatalogProvider> + RateLimiter + SQLite кэш
    │   │   ├── Watchers/                     # ReaperWatchService (FileSystemWatcher + Channel debounce)
    │   │   └── Ai/                           # Типизированный HttpClient к ai-worker
    │   └── DubDesk.Host/                     # ASP.NET Core Minimal APIs + SignalR + статика wwwroot/
    │       ├── Endpoints/                    # Projects, Media (Range), Chunks (PUT), Catalog, Export
    │       ├── Hubs/                         # StudioRoomHub : Hub<IStudioClient>
    │       └── Program.cs                    # DI, OpenAPI, --dev-proxy к Vite, graceful shutdown
    └── tests/
        └── DubDesk.Core.Tests/               # xUnit: ASS/SRT (cp1251), конфликты, .RPP BGR, .otio FPS
```

*(Опциональное расширение в будущем — Этап 7: `src/DubDesk.Desktop/` на **Avalonia UI** с прямым рендером `libmpv` в `OpenGlControlBase`.)*

---

## 3. Ключевые контракты и потоки данных в .NET

### 3.1. Типизированный SignalR Hub и сервисные контракты

```csharp
// DubDesk.Host/Hubs — строгий контракт клиентских RPC
public interface IStudioClient
{
    Task PongClock(long t0, long t1ServerUtcMs, long t2ServerUtcMs);
    Task SyncTransport(TransportAnchor anchor);
    Task PrepareRecord(PrepareRecordCommand cmd);
    Task StartCountdown(CountdownCommand cmd);
    Task RenderProgress(RenderProgressEvent progress);
    Task PresenceUpdated(IReadOnlyList<RoomParticipantDto> participants);
}

// DubDesk.Core/Subtitles — изоляция движка субтитров (MIT vs GPLv3 libse)
public interface ISubtitleEngine
{
    SubtitleDocument Parse(ReadOnlySpan<byte> rawBytes, string? formatHint = null);
    string ExportAss(SubtitleDocument doc, SubtitleStyle style);
    string ExportSrt(SubtitleDocument doc, bool includeSpeakerPrefix);
}

// DubDesk.Infrastructure/Mpv — кроссплатформенный транспорт IPC
public interface IMpvTransport : IAsyncDisposable
{
    Task ConnectAsync(string endpoint, CancellationToken ct);
    Task SendCommandAsync(object[] args, CancellationToken ct);
    IAsyncEnumerable<MpvEvent> ReadEventsAsync(CancellationToken ct);
}
```

### 3.2. Потоки данных и разделение нагрузки
- **Разделение SignalR и тяжёлого I/O:** SignalR передаёт только лёгкие сигналы управления (`< 16 КБ`). Загрузка 2-секундных чанков из `AudioWorklet` (~384 КБ WAV) и отдача видео/аудио-потоков идут строго по обычным HTTP Minimal API (`Stream` → `FileStream`).
- **Очередь фоновых задач (`Channel<T>`):** рендер видео, генерация `.peaks`, нарезка HLS-сегментов и запросы к `ai-worker` складываются в bounded `Channel<JobRequest>` и исполняются через `BackgroundService`, публикуя прогресс в SignalR через `IHubContext<StudioRoomHub, IStudioClient>`.
- **Единый источник БД для воркеров:** все `BackgroundService`, Hub и эндпоинты берут короткоживущий контекст строго через `await using var db = await dbFactory.CreateDbContextAsync(ct)`.

---

## 4. Поэтапный план разработки (Этапы 0–6 + опц. Этап 7)

### Этап 0. Solution, EF Core WAL и контракт с Vue (3–4 дня)
- **Задачи:**
  - Создание `DubDesk.sln` (`Core`, `Infrastructure`, `Host`, `Core.Tests`).
  - Настройка `Microsoft.Data.Sqlite` + `IDbContextFactory<StudioDbContext>` + `WalPragmaInterceptor` (`journal_mode=WAL; busy_timeout=5000; foreign_keys=ON`).
  - Подключение `Microsoft.AspNetCore.OpenApi` → генерация TS-клиента для `frontend/`, подключение `@microsoft/signalr`.
  - Реализация `ProjectStorageService` (относительные пути, санитизация имён Windows, атомарная запись через `.tmp` + ретраи).
- **Definition of Done (DoD):** при старте `DubDesk.Host` база автоматически мигрирует; `dotnet test` зелёный; Vue в dev-режиме подключается к API и SignalR.

### Этап 1. Всеядный плеер, `ISubtitleEngine` и Canvas-таймлайн (4–6 дней)
- **Задачи:**
  - `Results.File(..., enableRangeProcessing: true)` для прямого видео + `CliWrap` FFmpeg сервис: `ffprobe`, извлечение шрифтов из MKV, нарезка локальных HLS-сегментов (Tier 1 `-c copy` / Tier 2 транскод с отменой по `HttpContext.RequestAborted`).
  - Реализация `ISubtitleEngine` (ASS/SRT/VTT/CSV + `CodePagesEncodingProvider` для `windows-1251`) с юнит-тестами.
  - `AudioPeakGenerator` на `Span<T>` (расчёт 3 уровней `.peaks` в памяти за миллисекунды) + кодирование Opus-прокси.
  - Интеграция `JASSUB` + Canvas 2D таймлайна во Vue.
- **DoD:** локальный MKV с 10-bit видео и встроенными шрифтами `.ass` играет и перематывается в браузере; файл `.peaks` для 24-минутного WAV строится за `< 150 мс`.

### Этап 2. Кастинг, конфликты и плагинные каталоги (3–4 дня)
- **Задачи:**
  - Перенос расчёта нагрузки и детектора конфликтов `< 0.8 с` из [workload.ts](file:///home/zerg/Projects/web/dubdesk-studio/src/utils/workload.ts) в `DubDesk.Core.Casting` + автобалансировка.
  - Регистрация `IEnumerable<ICatalogProvider>` в DI (Shikimori, AniLibria v1, Jikan, Cinemeta, OpenSubtitles) с `Microsoft.Extensions.Http.Resilience`, `PartitionedRateLimiter` и кэшем `catalog_cache`.
- **DoD:** каждый провайдер изолирован и имеет собственные таймауты/ретраи; поиск и загрузка `RU`/`EN` субтитров работают стабильно; кастинг покрыт `xUnit`.

### Этап 3. Double-Ender комната на SignalR и суфлёр (5–6 дней)
- **Задачи:**
  - `StudioRoomHub`: комнаты по `projectId`, `PingClock` для NTP-смещения, рассылка `TransportAnchor`, Ready-Barrier перед записью.
  - Потоковый приём чанков `PUT /api/sessions/{id}/participants/{actorId}/chunks/{seqNo}` с проверкой идемпотентности и фоновой сборкой WAV + Opus + `.peaks` через `Channel<T>`.
  - Во Vue: персональный экран актёра с **ADR Rythmo-Band**, `AudioWorklet` + локальный OPFS/IndexedDB буфер и калибровка `device_latency_ms`.
- **DoD:** синхронный просмотр нескольких браузеров (`drift < 60 мс`), групповая запись с Ready-Barrier и восстановлением после обрыва сети, автопостановка стемов на таймлайн.

### Этап 4. Встроенный 80/20 рендер и экспорт в DAW (4–5 дней)
- **Задачи:**
  - `RenderQueueWorker` (`BackgroundService` + `CliWrap`): двухступенчатый рендер `-filter_complex_script` + `sidechaincompress` + `libass` + пуш прогресса в SignalR.
  - `ReaperRppExporter` (с цветом `0x01BBGGRR`, точным `fps_num/fps_den`, регионами и Empty Items с `<NOTES>`), `OtioExporter` и `StemsZipExporter` в `DubDesk.Core`.
  - `ReaperWatchService` (`FileSystemWatcher` + `Channel` debounce 400 мс + проверка освобождения lock).
- **DoD:** полная серия рендерится без переполнения CLI Windows; `.rpp` и `.otio` открываются в REAPER/Resolve с относительными путями; сброс мастер-файла в `reaper_watch/` подхватывается проектом.

### Этап 5. Внешний `mpv` монитор и интеграция `ai-worker` (3–4 дня)
- **Задачи:**
  - `MpvIpcService` (`Socket(AddressFamily.Unix)` на Unix, `NamedPipeClientStream(..., PipeOptions.Asynchronous)` на Windows) с анти-петлёй 150 мс.
  - Типизированный `AiWorkerClient` для `ai-worker` (Demucs M&E, WhisperX, DeepFilterNet) с корректной проверкой доступности воркера.
- **DoD:** управление `mpv` с 2-го экрана синхронизировано с Vue без эхо-петель; задачи AI запускаются и отдают результат в проект, а при отключённом воркере UI корректно работает без ошибок.

### Этап 6. Кроссплатформенная публикация (1–2 дня)
- **Задачи:**
  - Сборка Vue в `DubDesk.Host/wwwroot/`.
  - Скрипты/CI `dotnet publish` под `linux-x64`, `linux-arm64`, `win-x64`, `osx-arm64`.
  - Стартовая диагностика окружения (`ffmpeg`/`ffprobe` в `PATH`, проверка прав записи в папку проектов).
- **DoD:** собираются рабочие self-contained однофайловые сборки для всех целевых платформ.

### *(Опционально — Этап 7)* Нативный десктоп на **Avalonia UI + встроенный `libmpv`** (после стабилизации MVP)
- **Задачи:** добавить проект `DubDesk.Desktop` (Avalonia UI), который переиспользует `DubDesk.Core` и `DubDesk.Infrastructure`, а для плеера использует `OpenGlControlBase` + `mpv_render_context` (единое окно на Linux Wayland, Windows и macOS без ремукса локальных 4K/10-bit файлов).

---

## 5. Кроссплатформенная публикация и dev-режим

Пример команд публикации из `backend/`:

```bash
# 1. Сборка фронтенда в wwwroot хоста
cd ../frontend && npm ci && npm run build
rm -rf ../backend/src/DubDesk.Host/wwwroot && cp -r dist ../backend/src/DubDesk.Host/wwwroot

# 2. Публикация самодостаточных однофайловых сборок (без тримминга для полной стабильности EF Core / SignalR)
cd ../backend
dotnet publish src/DubDesk.Host -c Release -r linux-x64  --self-contained -p:PublishSingleFile=true -p:IncludeNativeLibrariesForSelfExtract=true -o ./artifacts/linux-x64
dotnet publish src/DubDesk.Host -c Release -r win-x64    --self-contained -p:PublishSingleFile=true -p:IncludeNativeLibrariesForSelfExtract=true -o ./artifacts/win-x64
dotnet publish src/DubDesk.Host -c Release -r osx-arm64  --self-contained -p:PublishSingleFile=true -p:IncludeNativeLibrariesForSelfExtract=true -o ./artifacts/osx-arm64
```

*В режиме разработки:* запускать `dotnet watch --project src/DubDesk.Host -- --dev-proxy http://localhost:5173`, используя пакет `Yarp.ReverseProxy` (или встроенный прокси-мидлвар) для прозрачного проброса UI и Vite HMR WebSocket на фронт.

---

## 6. 8 специфичных подводных камней .NET и их решения

### 1. IL Trimming, NativeAOT и нативный `e_sqlite3` при `PublishSingleFile`
- **Проблема:** желание сжать бинарь с ~80 МБ до ~25 МБ через `PublishTrimmed=true` или `PublishAot=true` часто ломает в рантайме **EF Core**, рефлексивную сериализацию `System.Text.Json` и RPC-диспетчеризацию **SignalR**. Кроме того, `Microsoft.Data.Sqlite` использует нативную библиотеку `e_sqlite3` (`SQLitePCLRaw`), которая без специального флага может не распаковаться из single-file архива.
- **Почему сломается:** всё идеально работает в `dotnet run`, а собранный релизный `.exe` падает при старте на чужой машине с `MissingMethodException` или `DllNotFoundException: e_sqlite3`.
- **Как закрываем:**
  - Для single-file сборки обязательно ставим `-p:IncludeNativeLibrariesForSelfExtract=true`.
  - На этапе MVP **не включаем** `PublishTrimmed` и `PublishAot` (~75–90 МБ для локальной медиа-студии абсолютно приемлемо, а стабильность EF Core + SignalR гарантирована на 100%).
  - Если в будущем понадобится NativeAOT — сразу закладываем чистые DTO под `JsonSerializerContext` (source generators), а миграция с EF Core на `Dapper.AOT` изолирована внутри `DubDesk.Infrastructure/Persistence`.

### 2. Лимит размера сообщения SignalR (32 КБ по умолчанию)
- **Проблема:** `HubOptions.MaximumReceiveMessageSize` в ASP.NET Core SignalR по умолчанию равен **32 КБ** (при превышении сервер молча обрывает WebSocket-соединение клиента).
- **Почему сломается:** любая попытка отправить через SignalR-метод 2-секундный аудио-чанк (~384 КБ PCM), большой список из 2 000 реплик или массив пиков волны немедленно уронит соединение всей комнаты.
- **Как закрываем:**
  - **Жёсткое правило архитектуры:** SignalR используется **только для компактных управляющих событий** (`< 16 КБ`: NTP-пинг, якорь транспорта, статус готовности, прогресс).
  - Все аудио-чанки, файлы субтитров, `.peaks` и массовые импорты передаются исключительно через **потоковые HTTP Minimal API эндпоинты** (`PUT` / `GET` с `Stream`).

### 3. Буферизация Kestrel и висящие процессы `FFmpeg` при `Seek`
- **Проблема:** Kestrel и middleware могут буферизовать HTTP-ответ, а `CliWrap` при обычном `Kill` или отсутствии проброса токена отмены оставляет дочерние процессы `ffmpeg` работать до завершения файла после того, как пользователь перелистнул серию.
- **Почему сломается:** на Windows накапливаются висящие процессы `ffmpeg.exe`, которые держат файлы заблокированными и нагружают CPU/GPU на 100%.
- **Как закрываем:**
  - На потоковых эндпоинтах вызываем `HttpContext.Features.Get<IHttpResponseBodyFeature>()?.DisableBuffering()`.
  - Всегда передаём `HttpContext.RequestAborted` (связанный с `IHostApplicationLifetime.ApplicationStopping`) в `CliWrap.ExecuteAsync(..., gracefulCancellationToken, forcefulCancellationToken)`: сначала мягкое закрытие через `"q\n"` в `stdin`, и через 500 мс принудительное завершение.

### 4. Лицензионная ловушка `libse` (Subtitle Edit = GPLv3!)
- **Проблема:** `libse` (движок популярного *Subtitle Edit* на C#) — мощнейшая библиотека с поддержкой 300+ форматов субтитров, но она распространяется под лицензией **GPLv3**.
- **Почему сломается:** подключение NuGet/исходников `libse` юридически обязывает открывать весь код `dubdesk-studio-new` под GPLv3 (что закроет возможность коммерческих проприетарных плагинов или закрытой дистрибуции, если она планируется).
- **Как закрываем:**
  - Выносим работу с субтитрами за строгий интерфейс `ISubtitleEngine` в `DubDesk.Core`.
  - По умолчанию пишем чистый компактный **MIT-движок** под нужные нам форматы (`.ass`, `.srt`, `.vtt`, MicroDVD, `.csv`) с подключением `Encoding.RegisterProvider(CodePagesEncodingProvider.Instance)` для корректного чтения `windows-1251`.
  - Подключение `libse` оставляем осознанной опцией **только в том случае**, если вы сами выбираете для проекта лицензию GPLv3.

### 5. Дубликаты событий и блокировки `FileSystemWatcher`
- **Проблема:** при сохранении мастер-WAV из REAPER в `reaper_watch/` ОС (как Windows, так и Linux `inotify`) генерирует серию из 3–6 подряд идущих событий `Created` + `Changed` ещё в процессе записи файла.
- **Почему сломается:** обработчик пытается прочитать недописанный WAV или падает с `IOException: The process cannot access the file because it is being used by another process`.
- **Как закрываем:**
  - Наблюдаем только узкую папку `reaper_watch/` (`NotifyFilters.FileName | NotifyFilters.LastWrite | NotifyFilters.Size`).
  - События кидаем в `Channel<string>`, где фоновый воркер делает **debounce 400 мс** по пути файла, а перед открытием проверяет стабильность размера и доступность файла (`FileShare.Read` с 5 попытками через экспоненциальную паузу).

### 6. Конкурентность SQLite и время жизни `DbContext` в SignalR / `BackgroundService`
- **Проблема:** `DbContext` в EF Core **не потокобезопасен** и в обычных веб-приложениях регистрируется как `Scoped`. В SignalR-хабах и синглтонах `BackgroundService` долгоживущий `DbContext` вызывает утечки ChangeTracker и гонки, а при конкурентной записи с HTTP-потока прилетает `SQLite Error 5: 'database is locked'`.
- **Почему сломается:** одновременная запись статуса `render_jobs` из воркера и сохранение чанков от актёров роняет транзакции в рантайме.
- **Как закрываем:**
  - Регистрируем **только `AddDbContextFactory<StudioDbContext>()`** (никакого scoped `DbContext` в воркерах и хабах); каждый запрос/шаг открывает свой короткий контекст с `AsNoTracking()` для чтений.
  - Через `DbConnectionInterceptor` при каждом открытии соединения выполняем `PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA synchronous=NORMAL; PRAGMA foreign_keys=ON;` и при необходимости сериализуем тяжёлые записи через `SemaphoreSlim(1, 1)` или единый writer-channel.

### 7. Нюансы `NamedPipeClientStream` (Windows) и Unix `Socket` для `mpv` IPC
- **Проблема:** в .NET `new NamedPipeClientStream(".", pipeName, PipeDirection.InOut)` без флага `PipeOptions.Asynchronous` открывает канал в **синхронном** режиме даже при вызове `ReadAsync`/`WriteAsync`, блокируя потоки ThreadPool. На Linux/macOS `Socket(AddressFamily.Unix, SocketType.Stream, ProtocolType.Unspecified)` требует аккуратной обёртки `NetworkStream` для чтения JSON-строк.
- **Почему сломается:** при одновременном ожидании событий от `mpv` и отправке команд возможен взаимный deadlock чтения/записи на Windows Named Pipe.
- **Как закрываем:**
  - На Windows всегда передаём `PipeOptions.Asynchronous`.
  - Читающую петлю (`ReadEventsAsync`) и писатель (`SendCommandAsync`, защищённый `SemaphoreSlim(1, 1)`) разделяем поверх одного `Stream` (именно поэтому `PipeOptions.Asynchronous` критичен), с явной обработкой `IOException` и переподключением.

### 8. Будущий нативный десктоп на Avalonia + `libmpv` под Linux Wayland
- **Проблема:** многие старые гайды по .NET + `mpv` предлагают передавать `Handle` нативного окна (`NativeControlHost` → `--wid`) в `libmpv`.
- **Почему сломается:** под **Linux Wayland** (стандарт современных дистрибутивов) передача `wid` между окнами/субповерхностями для стороннего плеера либо не работает, либо ломает клиппинг, overlay-контролы Avalonia поверх видео и масштабирование HiDPI.
- **Как закрываем:**
  - Закладывая совместимость с будущим Этапом 7 (`DubDesk.Desktop`), ориентируемся **только на `mpv_render_context` (OpenGL FBO)** внутри `OpenGlControlBase` Avalonia UI. Тогда видео рендерится как текстура внутри композитора Avalonia — поверх него свободно рисуются Vue/XAML-оверлеи, суфлёр и контролы одинаково на Linux (Wayland/X11), Windows и macOS.
