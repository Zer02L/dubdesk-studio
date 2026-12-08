# План оптимизации производительности DubDesk Studio

Этот документ фиксирует пошаговый план устранения узких мест производительности **DubDesk Studio** (`frontend/` на Vue 3 + Vite 8, `backend/` на Go 1.27 + SQLite WAL + FFmpeg, `ai-worker/` на FastAPI) на основе проведённого аудита (`$bottleneck-audit`).

**Цель документа:** довести отзывчивость интерфейса студии до стабильных **60 FPS** при скраббинге и воспроизведении на эпизодах с **500–3 000+ реплик**, снизить потребление оперативной памяти Go-бэкендом при обработке длинных аудиодорожек с сотен мегабайт до единиц, убрать лишние сетевые раунд-трипы и ускорить загрузку студии по локальной сети (LAN).

---

## 1. Базовые замеры и методология

> [!NOTE]
> В таблице ниже разделены **эмпирически измеренные** базовые показатели (получены локальным прогоном `bench-cmd.py`, микро-бенчмарками Vue 3.5.46 + `happy-dom`, SQLite `EXPLAIN QUERY PLAN` и Go 1.27) и **статические гипотезы**, выявленные по исходному коду без записи живого браузерного/сетевого профиля.

### 1.1. Эмпирически измеренная база

| Область | Измеренный показатель | Детали замера |
| --- | --- | --- |
| **Сборка фронтенда (`cd frontend && pnpm build`)** | `p50 = 899.9 мс` (`p95 = 906.7 мс`), `peak_rss = 544.4 МБ` | `cpu_ratio = 2.17`, `sys_share = 15%` (CPU-bound multi-core) |
| **Тесты бэкенда (`cd backend && go test ./...`)** | `p50 = 119.1 мс` с кэшем (`max = 2 358.1 мс` холодный), `peak_rss = 314.7 МБ` | `cpu_ratio = 3.58`, `sys_share = 35%` (CPU-bound multi-core) |
| **Размер встроенного UI (`frontend/dist/assets/`)** | **8.43 МБ** сырых / **5.12 МБ** gzip | `index-IukER8U-.js`: **922.3 КБ** (281.8 КБ gzip); 3 JPEG раскадровки: **2.91 МБ**; 2 WASM-модуля JASSUB: **4.15 МБ**; релизные бинари Go: **20–25 МБ** |
| **`CanvasTimeline.vue` deep watch на тик `currentTimeSec`** | **7.91 мс** (500 реплик) · **28.83 мс** (1 500) · **60.72 мс** (3 000) | Против `0.0015–0.0027 мс` при shallow watch (**в 4 464×–22 183× медленнее**) |
| **`CueScriptPanel.vue` VDOM-патч на тик (без виртуализации)** | **10.00 мс** (500 реплик) · **32.54 мс** (1 500) | Против **0.006 мс** при бинарном `computed` `activeCueId` (**в 1 664×–5 544× медленнее**) |
| **`VideoScrubber.vue` VDOM-патч на тик** | **10.56 мс** (500 реплик) · **22.16 мс** (1 500) | Передифф всех `<button>`-маркеров и вызовы `formatFullTimecode()` на каждом тике |
| **Суммарный оверхед одного тика студии (без Canvas/Paint)** | **28.5 мс/тик** (500 реплик) · **83.5 мс/тик** (1 500 реплик) | Превышает бюджет кадра 16.6 мс (60 FPS) и порог Long Task 50 мс для INP |
| **Конвейер `.peaks` Go (24 мин моно 48 кГц = 69.12M сэмплов)** | **1 530.1 МБ** аллокаций · **313.3 МБ** живой кучи · **576 мс** CPU | `409 мс` рост `allMonoFloats` + `155 мс` 3-проходный скан + `12 мс` `binary.Write`; цель: **1.4 МБ** RAM, **61.5 мс** (`480 мкс` `PutUint16`) |
| **SQLite `EXPLAIN QUERY PLAN` (бенчмарк 15 проектов / 7 500 реплик / 15 000 дублей)** | `ListTakesByProject`: **5.33 мс** (`SCAN ct`); `ListTakesByCue`: **0.863 мс** (`SCAN cue_takes`); `ListCuesByProject`: **0.867 мс** (`TEMP B-TREE`) | С индексами: **1.68 мс** (3.2×), **0.015 мс** (57.5×) и **0.663 мс** (без `TEMP B-TREE`) |

### 1.2. Статические гипотезы (подлежат профилированию до/после правок)

- **Пересоздание 2.15 МБ WASM-воркера JASSUB** при каждом изменении реплик или стиля субтитров (`VideoMonitor.vue`) и гонки при быстрых правках.
- **Квадратичное `O(K²)` перечитывание OPFS/IndexedDB** при восстановлении связи в `ChunkUploadQueue` (~700 МБ I/O при `K = 60` чанков).
- **Последовательные `HEAD`-запросы** перед каждым `Range`-чанком и обрыв потока через 30 с в `/api/proxy/media` (`proxy.go`).
- **Двойная запись на диск** при загрузке видео >64 МБ (`ParseMultipartForm` + `io.Copy`), **93.75 Гц** обновления RMS-метра через `width: %` в `ActorRoomView.vue` и отсутствие ограничения конкурентности / очистки `.tmp_*` в `RenderQueue`.

---

## 2. Дорожная карта и матрица ROI

| Фаза / Приоритет | Задачи | Целевой результат | Трудоёмкость / Риск |
| --- | --- | --- | --- |
| **Фаза 1 (P0)** — Плавные 60 FPS в студии | **1.1** Shallow watch + кэш карт/хит-теста в `CanvasTimeline.vue` & `markRaw` в `project.ts`<br>**1.2** Бинарный `activeCueId` + виртуализация в `CueScriptPanel.vue`<br>**1.3** Изоляция/Canvas меток в `VideoScrubber.vue` | Оверхед тика воспроизведения/скраббинга: **28.5–83.5 мс → <1–2 мс** на 500–3 000 репликах | Низкая–средняя / Низкий |
| **Фаза 2 (P0)** — Потоковое аудио без скачков RAM | **2.1** Потоковый `PeakBuilder` + иерархические мипмапы в `peaks.go`, `ComputePeaksFromWAVFile` в `wav.go`, удаление `allMonoFloats` и параллелизация акторов в `chunks.go` | Живая куча на 24-мин стем: **313.3 МБ → 1.4 МБ** (**в 220×**), пики в **9.2×** быстрее, устранение OOM на длинных записях | Средняя / Низкий |
| **Фаза 3 (P1)** — WASM, сеть, кэш и оффлайн-очередь | **3.1** Переиспользование `JASSUB` через `setTrack()` + debounce + эпоха<br>**3.2** `immutable`-кэш (`assets.go`), `middleware.Compress` (`router.go`), code-splitting (`App.vue`, `VideoMonitor.vue`), WebP-раскадровка<br>**3.3** Разделение `ChunkStorageDriver` (`count`/`listMeta`/`readPCM`)<br>**3.4** Убрать `HEAD`-хоп для `mode != "audio"` и общий `Timeout` в `proxy.go` | **0** перезапусков WASM при правках; LAN-трафик старта **-70–80%** и бинари **-2.6 МБ**; OPFS I/O **O(K²) → O(K)**; **-1 RTT** и нет обрыва на 30 с в видеопрокси | Средняя / Низкий |
| **Фаза 4 (P2)** — SQLite, аплоады, метр и рендер | **4.1** Миграция `00003_perf_indexes.sql` + одиночные `UPDATE` для сдвига/свапа<br>**4.2** Потоковый аплоад видео через `MultipartReader()`<br>**4.3** Троттлинг RMS-метра до ~20 Гц + `scaleX`<br>**4.4** Семафор в `RenderQueue` и автоочистка `exports/.tmp_*` | `ListTakesByCue` в **57×** быстрее; **-50%** дисковой записи на MKV-аплоаде; нет 94 Гц layout-шторма; ограничение CPU/диска при рендере | Низкая / Очень низкий–Низкий |

---

## 3. Детальный план реализации

### Фаза 1 (P0): Устранение покадрового торможения во Vue при воспроизведении и скраббинге

#### Задача 1.1. Убрать `{ deep: true }` и оптимизировать `hitTestCue` на таймлайне

- **Файлы и символы:**
  - [frontend/src/components/CanvasTimeline.vue](../../frontend/src/components/CanvasTimeline.vue#L321-L355) — `hitTestCue`, строки `185`, `336`, `543–568` (`watch`).
  - [frontend/src/stores/project.ts](../../frontend/src/stores/project.ts#L26) — `peaksCache`, строка `176` (`loadAllPeaks`).
- **Проблема и механизм:**
  - `watch(..., { deep: true })` на строках `543–568` включает `transport.currentTimeSec` вместе с `projectStore.snapshot` и `projectStore.peaksCache`. Поскольку `currentTimeSec` меняется с частотой 4–60 Гц, Vue на каждом кадре рекурсивно обходит тысячи объектов реплик и дублей, тратя **7.9–60.7 мс/тик**.
  - При каждом `pointermove` функция `hitTestCue` заново вызывает `getBoundingClientRect()`, пересобирает `new Map(snap.characters...)` и линейно перебирает все `sortedCues`.
  - В `project.ts` бинарные буферы `PeakFile` (с десятками тысяч `Int16Array`-элементов) проксируются реактивностью Vue при записи в `peaksCache.value`.
- **Чеклист реализации:**
  1. В [frontend/src/stores/project.ts](../../frontend/src/stores/project.ts#L176) оборачивать декодированный результат `decodePeaksBinary(buf)` в `markRaw(...)` из `'vue'`, чтобы Vue не обвешивал типизированные массивы мипмапов прокси-обёртками.
  2. В [frontend/src/components/CanvasTimeline.vue](../../frontend/src/components/CanvasTimeline.vue#L543-L568) удалить `{ deep: true }`. Все обновления в `projectStore` уже заменяют `snapshot.value` и `peaksCache.value` по ссылке. Для массивов/полей внутри `lanes` использовать поверхностный `watch` от вычисляемых зависимостей (`lanes`, `projectStore.snapshot`, `projectStore.peaksCache`, `transport.currentTimeSec`, `transport.zoomPxPerSec`, `transport.scrollStartSec`, `transport.showWaveform`, `mode`, `projectStore.selectedCueId`).
  3. Вынести `charToActor` в отдельный `computed(() => new Map(...))` вместо создания `Map` на каждый `draw()` и `hitTestCue()`.
  4. В `hitTestCue` ([строка 337](../../frontend/src/components/CanvasTimeline.vue#L337)) вместо полного обхода `sortedCues.value` вызывать `filterVisibleCues(sortedCues.value, (sec - 0.5) * 1000, (sec + 0.5) * 1000)` (или бинарный поиск по времени), а `rect` обновлять по `pointerenter`/ресайзу, а не на каждый `pointermove` без драга.
- **Компромиссы и подводные камни:** После удаления `{ deep: true }` любые будущие мутации в `projectStore` обязаны заменять `snapshot.value` (или инкрементировать явный счётчик версии), а не мутировать поля `cue` на месте.
- **Проверка и критерий приёмки:**
  - Запустить `cd frontend && pnpm run typecheck && pnpm run test`.
  - Повторить замер `watch` или снять профиль Performance в Chrome при воспроизведении проекта на 1 500 реплик: время на реактивный триггер `CanvasTimeline` должно упасть с ~29 мс до `< 0.1 мс` (плюс отрисовка видимого окна на Canvas).

#### Задача 1.2. Бинарный `activeCueId` и виртуализация списка сценария

- **Файлы и символы:**
  - [frontend/src/components/CueScriptPanel.vue](../../frontend/src/components/CueScriptPanel.vue#L34-L49) (`filteredCues`) и [строки 244–296](../../frontend/src/components/CueScriptPanel.vue#L244-L296) (рендер списка реплик).
- **Проблема и механизм:** Шаблон списка напрямую обращается к `transport.currentTimeSec * 1000 >= cue.start_ms && ...` внутри `v-for="cue in filteredCues"`. В результате **весь DOM-список из 500–3 000 карточек** (по ~10 узлов на карточку = 5 000–30 000 DOM-элементов) заново прогоняется через VDOM-рендер и патч на каждом тике `currentTimeSec` (**10.0–32.5 мс/тик**).
- **Чеклист реализации:**
  1. Добавить `computed` `activeCueId`, который бинарным поиском находит текущую активную реплику в отсортированном списке (при наличии пересечений можно возвращать `Set` или строку, пересчитываемую только при выходе за интервал).
  2. Заменить в шаблоне условие подсветки на `activeCueId === cue.id`. Это изолирует перерисовку: на обычных тиках внутри одной реплики `activeCueId` не меняется и `CueScriptPanel` **вообще не перерендеривается** (замер: **0.006 мс/тик**).
  3. Добавить оконную виртуализацию списка (`v-for` по видимому срезу `visibleRange` + overscan ~8 элементов) при `filteredCues.length > 200` (фиксированная/оценочная высота карточки с `ResizeObserver` или `contain: layout style` + расчёт скролл-отступов сверху/снизу).
- **Компромиссы и подводные камни:** Виртуализация скрывает внеэкранные узлы от браузерного `Ctrl+F`, но в `CueScriptPanel` уже есть собственный поиск по тексту, второму языку и роли (`search`). При выборе/переходе к реплике через хоткеи (`StepCue`) необходимо вызывать `scrollIntoView` через вычисленный индекс виртуального скролла.
- **Проверка и критерий приёмки:**
  - `cd frontend && pnpm run typecheck && pnpm run test`.
  - В DevTools → Elements количество DOM-узлов внутри `.overflow-y-auto` списка сценария остаётся ограниченным (~25–40 карточек вместо тысяч) даже при импорте полнометражного `.ass` (2 000+ реплик); VDOM-патч на тиках внутри реплики `< 0.1 мс`.

#### Задача 1.3. Изоляция статических меток реплик и GPU-композитинг плейхеда в `VideoScrubber`

- **Файлы и символы:**
  - [frontend/src/components/video/VideoScrubber.vue](../../frontend/src/components/video/VideoScrubber.vue#L35-L125).
- **Проблема и механизм:** `VideoScrubber` получает `currentTimeSec` как проп и в одном шаблоне с полосой прогресса рендерит `v-for="cue in cues"` как `<button>` с вызовом `formatFullTimecode(cue.start_ms)` на каждом кадре (**10.6–22.2 мс/тик**).
- **Чеклист реализации:**
  1. Вынести маркеры реплик в один из двух вариантов (рекомендуется **вариант А**):
     - **Вариант А (предпочтительный):** заменить `v-for` из сотен `<button>` на один `<canvas>` (перерисовывается только при изменении `cues`, `characters`, `safeDuration` или ширины контейнера), сохранив клик/тултип по координате через бинарный поиск ближайшей реплики.
     - **Вариант Б:** вынести `v-for="cue in cues"` в отдельный дочерний компонент `ScrubberCueMarkers.vue` без пропсов `currentTimeSec` и `hoverSec`.
  2. Перемещать ползунок плейхеда и полосу прогресса через `transform: translate3d(...)` / `scaleX(...)` (composited properties) вместо `left` и `width`, чтобы исключить Layout на каждом кадре.
- **Компромиссы и подводные камни:** При переходе на `<canvas>` для маркеров нужно сохранить `aria-label`/тултип при наведении (`hoverCue`) и клик по маркеру (`select-cue`), используя `filterVisibleCues` в узком окне вокруг `hoverSec`.
- **Проверка и критерий приёмки:**
  - `cd frontend && pnpm run typecheck && pnpm run test`.
  - При перетаскивании скраббера в Chrome DevTools Performance отсутствуют фиолетовые события `Layout` и VDOM-обновления сотен кнопок; время скрипта на событие `pointermove` `< 1.5 мс`.

---

### Фаза 2 (P0): Потоковое вычисление `.peaks` и снижение аллокаций в Go-аудиопайплайне

#### Задача 2.1. Потоковый `PeakBuilder`, иерархические мипмапы и параллелизация финализации

- **Файлы и символы:**
  - [backend/internal/audio/peaks.go](../../backend/internal/audio/peaks.go#L31-L188) (`ComputePeaksFloat32`, `EncodePeaks`, `DecodePeaks`).
  - [backend/internal/audio/wav.go](../../backend/internal/audio/wav.go#L86-L186) (`ReadWAVMonoFloat32`, `decodePCMToMonoFloat32`).
  - [backend/internal/audio/chunks.go](../../backend/internal/audio/chunks.go#L162-L174) (`FinalizeSession`), [строки 234–302](../../backend/internal/audio/chunks.go#L234-L302) (`finalizeActor`, `allMonoFloats`), [строки 324–345](../../backend/internal/audio/chunks.go#L324-L345).
  - Вызывающие места: [backend/internal/api/audio.go:560](../../backend/internal/api/audio.go#L560), [backend/internal/api/subtitles.go:893](../../backend/internal/api/subtitles.go#L893), [backend/cmd/dubdesk/main.go:378](../../backend/cmd/dubdesk/main.go#L378).
- **Проблема и механизм:**
  - `finalizeActor` хранит **всю** сессию в `allMonoFloats []float32` (и дополнительно аллоцирует `make([]float32, n)` на каждую паузу), а `ReadWAVMonoFloat32` грузит в память целиком `data`-чанк (`[]byte`) и декодирует его целиком в `[]float32` (**3× размера WAV в RAM**). На 24-минутной дорожке это даёт **1 530.1 МБ аллокаций** и **313.3 МБ живой кучи**; на часовой сессии нескольких актёров — риск OOM.
  - `EncodePeaks` вызывает `binary.Write` дважды на каждый бакет (лишние аллокации/рефлексия).
  - `FinalizeSession` обрабатывает актёров и запускает `ffmpeg -c:a libopus` последовательно.
- **Чеклист реализации:**
  1. В [backend/internal/audio/peaks.go](../../backend/internal/audio/peaks.go) добавить структуру `PeakBuilder`:
     - Инициализируется частотой `sampleRate uint32`; хранит текущий незавершённый бакет уровня 0 (`256` сэмплов: `lo float32`, `hi float32`, `inBucket int`) и срезы `mins0, maxs0 []int16`.
     - Методы `Push(samples []float32)`, `PushSilence(n int)` (продвигает бакеты с `0` без выделения `make([]float32, n)`!) и `Finish() PeakData`.
     - В `Finish()` закрывает хвост последнего бакета и вычисляет уровни `1024` и `4096` иерархически из `mins0`/`maxs0` (свёртка по 4 элемента), делая ровно 1 проход по исходным сэмплам.
  2. Переписать `EncodePeaks` и `DecodePeaks` в `peaks.go` без `binary.Write`/`binary.Read` поштучно: предварительно выделить `out := make([]byte, totalBytes)` и записывать/читать пары `int16` через `binary.LittleEndian.PutUint16` / `Uint16` (ускорение **~24×**).
  3. В [backend/internal/audio/wav.go](../../backend/internal/audio/wav.go) добавить потоковую функцию `ComputePeaksFromWAVFile(wavPath string) (PeakData, int64, error)`: после чтения `fmt `-чанка потоково читать `data`-чанк фиксированными буферами по 64 КБ (выровненными по `frameSize`), декодировать в небольшой переиспользуемый `[]float32` и скармливать в `PeakBuilder`. Возвращать `(PeakData, durationMs, err)`.
  4. В [backend/internal/audio/chunks.go](../../backend/internal/audio/chunks.go):
     - В `finalizeActor` удалить `allMonoFloats`; подключить `PeakBuilder` напрямую внутрь callback-функции `WritePCM16WAV` (передавать `PushSilence(n)` при гэпах и `Push(mono)` / `Push(floats)` при записи чанков).
     - Переиспользовать срез `mono` / `mono16` между чанками в цикле `for _, c := range chunks`.
     - Если сработал `driftApplied` или `resampleTo48k` (`sampleRate != 48000`), пересчитывать пики через `ComputePeaksFromWAVFile(wavFull)` вместо `ReadWAVMonoFloat32`.
     - В `FinalizeSession` распараллелить цикл по `actorDirs` через ограниченный пул горутин (`min(4, runtime.NumCPU())`) с сохранением детерминированной сортировки `results` по `ActorID`.
  5. Обновить `finalizeImportedAudioTrack` ([audio.go:560](../../backend/internal/api/audio.go#L560)), `handleUploadCueTake` ([subtitles.go:893](../../backend/internal/api/subtitles.go#L893)) и `handleReaperMasterDetected` ([main.go:378](../../backend/cmd/dubdesk/main.go#L378)) на вызов `ComputePeaksFromWAVFile`. Оставить `ReadWAVMonoFloat32` только если он используется внешними тестами/пакетами (или пометить как deprecated).
- **Компромиссы и подводные камни:**
  - Иерархическая агрегация уровней `1024`/`4096` из квантованного `int16` уровня `256` может отличаться от прямого расчёта из `float32` максимум на `±1` единицу `int16` (`0.003%`) — визуально на волне это незаметно.
  - В `ComputePeaksFromWAVFile` важно следить за тем, чтобы размер очередного `io.ReadFull`/`io.ReadAtLeast` буфера был кратен `frameSize` и не превышал остаток `chunkSize` (могут встречаться trailing-чанки после `data`).
- **Проверка и критерий приёмки:**
  - Добавить бенчмарк `BenchmarkComputePeaksStreaming` в `backend/internal/audio/audio_test.go` и прогнать:

    ```bash
    cd backend && CGO_ENABLED=0 go test -v ./... && go test -bench=. -benchmem ./internal/audio/
    ```

  - Критерий: рабочий heap на 24-минутной дорожке `<= 2 МБ` (вместо 313 МБ), скорость расчёта + кодирования `.peaks` <= 80 мс, `TestPeaksEncodeDecodeRoundtrip` и `TestChunkStoreIdempotentAndGapSilence` проходят без регрессий.

---

### Фаза 3 (P1): Повторное использование JASSUB, HTTP-оптимизация доставки, OPFS и медиа-прокси

#### Задача 3.1. Переиспользование воркера `JASSUB` через `setTrack()` и защита от гонок

- **Файлы и символы:**
  - [frontend/src/components/VideoMonitor.vue](../../frontend/src/components/VideoMonitor.vue#L183-L221) (`initOrReloadJassub`), [строки 540–551](../../frontend/src/components/VideoMonitor.vue#L540-L551) (`watch`).
- **Проблема и механизм:** Любая правка текста/тайминга/статуса реплики вызывает `initOrReloadJassub()`, которая полностью уничтожает Web Worker (`await jassubInstance.destroy()`) и создаёт новый `new JASSUB(...)`, повторно загружая **2.15 МБ** WASM и шрифты. Без debounce и проверки актуальности параллельные вызовы порождают гонки и висячие воркеры.
- **Чеклист реализации:**
  1. Добавить монотонный счётчик `let jassubEpoch = 0` и таймер debounce (~120–150 мс) для обновлений контента.
  2. Отслеживать ключ окружения воркера: `fontsKey = (snap.fonts || []).join('|')` + активность субтитров + `resolvedPlaybackUrl` + элемент `<video>`.
  3. Если воркер уже инициализирован с тем же `video` и `fontsKey` (и не менялся `showSubtitles`), пересобирать `assContent` и вызывать `await jassubInstance.setTrack(assContent)` (при необходимости `setIsPaused` / синхронизации) **без** `destroy()` и пересоздания WASM.
  4. Пересоздавать `JASSUB` только при смене `video`, `fontsKey`, выключении/включении `showSubtitles` или сбросе видео, проверяя `epoch === jassubEpoch` после каждого `await` (если устарел — немедленно вызывать `destroy()` на свежесозданном экземпляре).
  5. Убрать `{ deep: true }` из `watch` на строках `540–551`, следя за `() => projectStore.snapshot?.cues`, `() => projectStore.activeSubtitleStyle`, `() => projectStore.snapshot?.fonts`, `() => transport.showSubtitles` (проверив, что все места редактирования стиля/реплик обновляют ссылки; при необходимости добавить счётчик версии в store).
- **Компромиссы и подводные камни:** Перед использованием `jassubInstance.setTrack(...)` проверить точную сигнатуру метода в установленной версии `jassub@2.5.38` (`frontend/node_modules/jassub`). Если при мутации полей стиля в `SubtitleStylerPanel.vue` объект стиля мутируется in-place, нужно либо следить за сериализованным ключом стиля, либо заменять объект стиля иммутабельно.
- **Проверка и критерий приёмки:**
  - `cd frontend && pnpm run typecheck && pnpm run test`.
  - В DevTools → Network / Application (Workers) при редактировании текста реплик, перетаскивании на таймлайне и переключении пресетов субтитров: **0** перезагрузок `jassub-worker*.wasm` и строго **1** активный worker в памяти.

#### Задача 3.2. Кэширование, gzip-сжатие, code-splitting бандла и оптимизация изображений

- **Файлы и символы:**
  - [backend/cmd/dubdesk/assets.go](../../backend/cmd/dubdesk/assets.go#L26-L49) (`buildFrontendHandler`).
  - [backend/internal/api/router.go](../../backend/internal/api/router.go#L58-L62) (`NewServer`).
  - [frontend/src/App.vue](../../frontend/src/App.vue#L4-L15) (импорты вкладок и модалок).
  - [frontend/src/components/VideoMonitor.vue](../../frontend/src/components/VideoMonitor.vue#L3-L4) (`Hls`, `JASSUB`).
  - [frontend/src/utils/studioConstants.ts](../../frontend/src/utils/studioConstants.ts#L1-L3) и `frontend/src/assets/images/anime_scene_*.jpg`.
- **Проблема и механизм:** `embed.FS` отдаёт файлы с нулевым `ModTime()` и без `Cache-Control` (нет кэширования в браузере), сервер не сжимает JS/WASM/JSON (`8.43 МБ` сырых файлов, `index-*.js` весит `922.3 КБ`), а 3 фоновые раскадровки в JPEG занимают `2.91 МБ` как в трафике, так и внутри каждого скомпилированного Go-бинаря.
- **Чеклист реализации:**
  1. В [backend/cmd/dubdesk/assets.go](../../backend/cmd/dubdesk/assets.go#L32-L49):
     - Если путь начинается с `assets/` (файлы имеют content-hash от Vite), устанавливать `w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")`.
     - Для `index.html` и SPA fallback устанавливать `w.Header().Set("Cache-Control", "no-cache")`.
  2. В [backend/internal/api/router.go](../../backend/internal/api/router.go#L61): подключить `middleware.Compress(5, "application/json", "application/javascript", "text/javascript", "text/css", "text/html", "application/wasm", "image/svg+xml")` **только** для текстовых/JS/CSS/JSON/WASM MIME-типов, чтобы не сжимать `.m4s`, `.mp4`, `.opus`, `.wav`, `.zip` и картинки.
  3. В [frontend/src/App.vue](../../frontend/src/App.vue#L5-L15) обернуть `CatalogView`, `CastingPanel`, `ActorRoomView`, `ExportDawPanel` и модальные окна (`VideoUrlModal`, `OnlineAudioModal`, `ExportModal`, `SystemModal`, `HotkeysModal`) в `defineAsyncComponent(() => import(...))`.
  4. В [frontend/src/components/VideoMonitor.vue](../../frontend/src/components/VideoMonitor.vue#L3-L4) заменить статические импорты `Hls` и `JASSUB` на ленивые `const { default: Hls } = await import('hls.js')` (кэшированный модуль при первом подключении HLS) и `const { default: JASSUB } = await import('jassub')` (при реальном наличии субтитров и видео).
  5. Пережать 3 JPEG-кадра (`anime_scene_*.jpg`) в WebP (~1280×720, quality ~78, ~70–100 КБ каждый) и обновить импорты в [frontend/src/utils/studioConstants.ts](../../frontend/src/utils/studioConstants.ts#L1-L3), удалив старые тяжёлые `.jpg`.
- **Компромиссы и подводные камни:**
  - Динамический `import()` добавляет 1 кэшируемый запрос (~5–15 мс в LAN) при первом открытии вкладки или первом запуске видео.
  - Gzip-сжатие для `application/wasm` требует проверить корректность `Content-Type` при раздаче `.wasm` из `embed.FS` (в Linux обычно берётся из `/etc/mime.types`; надёжнее убедиться, что `mime.TypeByExtension(".wasm")` или явная установка `application/wasm` работает одинаково на Linux/Windows/macOS).
  - Не забыть проверить совместимость с заголовками `Cross-Origin-Embedder-Policy: credentialless` для асинхронных чанков и воркеров.
- **Проверка и критерий приёмки:**
  - Пересобрать фронтенд (`mise run build:frontend`) и сверить размеры чанков и `frontend/dist/assets/`.
  - Запустить сервер и проверить заголовки:

    ```bash
    curl -sI -H 'Accept-Encoding: gzip' http://127.0.0.1:8080/assets/index-*.js
    ```

    Ожидание: `Content-Encoding: gzip`, `Cache-Control: public, max-age=31536000, immutable`, размер основного `index-*.js` ~120–250 КБ сырым, общий `dist/assets` уменьшен минимум на ~2.5 МБ.

#### Задача 3.3. Устранение `O(K²)` перечитывания PCM из OPFS/IndexedDB в `ChunkUploadQueue`

- **Файлы и символы:**
  - [frontend/src/audio/chunkBuffer.ts](../../frontend/src/audio/chunkBuffer.ts#L21-L25) (`ChunkStorageDriver`), [строки 37–136](../../frontend/src/audio/chunkBuffer.ts#L37-L136) (`PersistentChunkStorage`), [строки 144–208](../../frontend/src/audio/chunkBuffer.ts#L144-L208) (`ChunkUploadQueue`).
  - [frontend/src/__tests__/chunkBuffer.test.ts](../../frontend/src/__tests__/chunkBuffer.test.ts) — юнит-тесты очереди.
- **Проблема и механизм:** В `ChunkUploadQueue` методы `enqueue()` и `flush()` вызывают `storage.list()` при каждой постановке в очередь, в начале сброса и **после каждого загруженного чанка**. При этом `PersistentChunkStorage.list()` открывает и вычитывает в память каждый `.pcm`-файл (~384 КБ) целиком только для подсчёта `.length` и очереди, создавая `O(K²)` дискового I/O (~700 МБ при 60 накопленных чанках). Кроме того, IndexedDB заново открывается и закрывается на каждую операцию.
- **Чеклист реализации:**
  1. Расширить `ChunkStorageDriver`:
     - `count(): Promise<number>` — в OPFS считает только `.json`-записи без открытия файлов; в IndexedDB использует `store.count()`.
     - `listMeta(): Promise<Array<{ key: string; meta: PendingChunkMeta }>>` — читает только лёгкие `.json`-метаданные (в IDB можно хранить метаданные в отдельном objectStore или читать курсором / проекцией, не таща все PCM в `flush()` сразу).
     - `readPCM(key: string): Promise<ArrayBuffer | null>` — читает ровно один `.pcm`-буфер непосредственно перед `uploadFn`.
     - Сохранить `list()` при необходимости для обратной совместимости тестов или обновить `MemoryStorage` в `chunkBuffer.test.ts`.
  2. В `PersistentChunkStorage` кэшировать `Promise<FileSystemDirectoryHandle>` (OPFS) и переиспользовать открытое соединение `IDBDatabase` вместо `openIDB()`/`db.close()` на каждый вызов.
  3. В `ChunkUploadQueue`:
     - Вести локальный счётчик `pendingCount` (инициализируется лениво из `storage.count()` при старте / `flush()`, инкрементируется в `enqueue()`, декрементируется после `remove(item.key)`).
     - В `flush()` вызывать `listMeta()`, затем в цикле подгружать `const pcm = await this.storage.readPCM(item.key)` по одному чанку и передавать в `this.uploadFn(item.meta, pcm)` без повторных `list()` после каждого чанка.
- **Компромиссы и подводные камни:** Если пользователь вручную очистит OPFS/IDB или откроет две вкладки с одним проектом, локальный счётчик может временно расходиться до следующего `flush()` (синхронизировать `pendingCount = pending.length` в начале каждого `flush()`).
- **Проверка и критерий приёмки:**
  - Дополнить [frontend/src/__tests__/chunkBuffer.test.ts](../../frontend/src/__tests__/chunkBuffer.test.ts) тестом со spy-хранилищем для 50 чанков: убедиться, что при полном сбросе очереди `readPCM` вызывается ровно 50 раз (`O(K)`), а `listMeta` — 1–2 раза (а не 50+ раз).
  - Прогнать `cd frontend && pnpm run typecheck && pnpm run test`.

#### Задача 3.4. Удаление лишнего `HEAD`-запроса на каждый `Range`-чанк и фиксация таймаутов в `/api/proxy/media`

- **Файлы и символы:**
  - [backend/internal/api/proxy.go](../../backend/internal/api/proxy.go#L112-L257) (`handleProxyMedia`, `newValidatedRedirectClient`, `resolveValidatedMediaURL`).
- **Проблема и механизм:** `handleProxyMedia` безусловно вызывает `resolveValidatedMediaURL` (1–6 синхронных `HEAD`-запросов) даже для обычного видео-прокси (`mode != "audio"`), хотя `newValidatedRedirectClient` уже проверяет каждый редирект внутри `CheckRedirect`. Кроме того, `Client.Timeout = 30s` обрывает чтение `resp.Body` при просмотре видео длительностью >30 с, а новый `http.Client` с новым `Transport` (если не переиспользовать) мешает пулингу соединений.
- **Чеклист реализации:**
  1. Перенести вызов `resolveValidatedMediaURL(r.Context(), parsed)` внутрь ветки `if mode == "audio"` (он нужен только для передачи финального URL в аргумент `-i` для `ffmpeg`).
  2. Для потокового проксирования (`mode != "audio"`) завести переиспользуемый `http.Client` на уровне `Server` или пакета с общим `http.Transport{ResponseHeaderTimeout: 15 * time.Second, IdleConnTimeout: 90 * time.Second, MaxIdleConnsPerHost: 16}`, проверкой `CheckRedirect` через `validateAllowedMediaURL` и **без** глобального `Client.Timeout` (жизнь запроса ограничивается `r.Context()` от закрытия соединения браузером и `io.LimitReader(..., 128<<20)`).
  3. Передавать `parsed.String()` напрямую в `http.NewRequestWithContext(r.Context(), http.MethodGet, parsed.String(), nil)` с заголовком `Range`.
- **Компромиссы и подводные камни:** Увеличение времени жизни потока при отсутствии `Client.Timeout` безопасно, так как `r.Context()` отменяется при уходе клиента, а `ResponseHeaderTimeout: 15s` защищает от зависшего апстрима на этапе установки ответа.
- **Проверка и критерий приёмки:**
  - Написать юнит-тест в `backend/internal/api/` с `httptest.NewTLSServer` (или mock-транспортом/валидатором), проверяющий, что при `GET /api/proxy/media?url=...&mode=stream` с заголовком `Range` к апстриму уходит ровно **1** `GET`-запрос (и **0** `HEAD`-запросов).
  - Запустить `cd backend && CGO_ENABLED=0 go test -v ./internal/api/...`.

---

### Фаза 4 (P2): Индексы SQLite, групповые запросы, потоковый аплоад и гигиена фоновых задач

#### Задача 4.1. Индексы SQLite и групповые SQL `UPDATE` вместо циклов

- **Файлы и символы:**
  - Новая миграция: `backend/internal/store/migrations/00003_perf_indexes.sql`.
  - [backend/internal/store/queries/cues.sql](../../backend/internal/store/queries/cues.sql#L2-L32) — добавить set-based запросы `ShiftCuesByProject` и `SwapCueLanguagesByProject`.
  - [backend/internal/api/subtitles.go](../../backend/internal/api/subtitles.go#L339-L358) (`shift-cues`) и [строки 389–409](../../backend/internal/api/subtitles.go#L389-L409) (`swap-cue-languages`).
- **Проблема и механизм:** При множестве проектов в `dubdesk.sqlite` запросы `ListTakesByCue` и `ListTakesByProject` выполняют полное сканирование `cue_takes`, `idx_cues_project_sort(project_id, sort_order, start_ms)` не совпадает с `ORDER BY start_ms ASC, sort_order ASC` (`TEMP B-TREE`), а массовый сдвиг таймингов и свап языков исполняют до тысяч одиночных `UPDATE` из Go-цикла.
- **Чеклист реализации:**
  1. Создать `backend/internal/store/migrations/00003_perf_indexes.sql` (`-- +goose Up` / `-- +goose Down`):

     ```sql
     -- +goose Up
     DROP INDEX IF EXISTS idx_cues_project_sort;
     CREATE INDEX IF NOT EXISTS idx_cues_project_start ON cues(project_id, start_ms, sort_order);
     CREATE INDEX IF NOT EXISTS idx_cue_takes_cue_created ON cue_takes(cue_id, created_at DESC);
     CREATE INDEX IF NOT EXISTS idx_characters_project ON characters(project_id);
     CREATE INDEX IF NOT EXISTS idx_actors_project_name ON actors(project_id, name);
     CREATE INDEX IF NOT EXISTS idx_subtitle_styles_project ON subtitle_styles(project_id, is_builtin DESC, name);
     CREATE INDEX IF NOT EXISTS idx_media_project_kind_created ON media_assets(project_id, kind, created_at DESC);

     -- +goose Down
     DROP INDEX IF EXISTS idx_media_project_kind_created;
     DROP INDEX IF EXISTS idx_subtitle_styles_project;
     DROP INDEX IF EXISTS idx_actors_project_name;
     DROP INDEX IF EXISTS idx_characters_project;
     DROP INDEX IF EXISTS idx_cue_takes_cue_created;
     DROP INDEX IF EXISTS idx_cues_project_start;
     CREATE INDEX IF NOT EXISTS idx_cues_project_sort ON cues(project_id, sort_order, start_ms);
     ```

  2. Добавить в `cues.sql` запросы:
     - `ShiftCuesByProject`: один `UPDATE cues SET start_ms = MAX(0, start_ms + @delta_ms), end_ms = MAX(MAX(0, start_ms + @delta_ms) + 100, end_ms + @delta_ms) WHERE project_id = @project_id;`
     - `SwapCueLanguagesByProject`: один `UPDATE cues SET text = secondary_text, secondary_text = text WHERE project_id = ? AND TRIM(secondary_text) != '';`
  3. Перегенерировать код sqlc: `mise run sqlc` (убедиться, что `sqlc` обновил `backend/internal/store/sqlc/`), и заменить циклы в `subtitles.go` на вызовы новых методов.
- **Компромиссы и подводные камни:** Незначительное удорожание вставок (~1–2%) и небольшой прирост размера `.sqlite`. Внимательно проверить SQLite-формулу `ShiftCuesByProject`: в одном `UPDATE` все выражения справа видят исходные значения столбцов строки до присваивания (это стандарт SQLite, но лучше покрыть тестом, особенно для реплик у границы `0 мс`).
- **Проверка и критерий приёмки:**
  - Выполнить `EXPLAIN QUERY PLAN` по всем запросам из `store_test.go` / на реальной БД: ни одного `SCAN` по таблицам `cues`, `cue_takes`, `characters`, `actors`, `subtitle_styles`, `media_assets` и ни одного `USE TEMP B-TREE` для `ListCuesByProject` и `ListTakesByCue`.
  - `mise run test:backend` проходит успешно.

#### Задача 4.2. Потоковая загрузка локального видео через `MultipartReader()`

- **Файлы и символы:**
  - [backend/internal/api/media.go](../../backend/internal/api/media.go#L273-L308) (`handleMediaUpload`).
- **Проблема и механизм:** `r.ParseMultipartForm(64 << 20)` сбрасывает файлы >64 МБ во временный файл `/tmp`, а затем `io.Copy(dst, file)` копирует гигабайтный файл повторно на диск в папку проекта — удваивая дисковый I/O и задержку импорта.
- **Чеклист реализации:**
  1. Заменить `r.ParseMultipartForm` + `r.FormFile` в `handleMediaUpload` на `mr, err := r.MultipartReader()`.
  2. Итерироваться по `part, err := mr.NextPart()`, найти часть с `part.FormName() == "file"`, вычислить расширение из `part.FileName()` и писать `io.Copy(dst, part)` напрямую в целевой файл `media/source_*.ext` (при ошибке записи удалять неполный файл).
- **Компромиссы и подводные камни:** `MultipartReader` читает поток строго последовательно, поэтому при расширении формы доп. полями в будущем нужно либо передавать их через query/заголовки, либо сохранять их перед/после файла (`uploadMediaMultipart` в [frontend/src/api/client.ts:200](../../frontend/src/api/client.ts#L200) отправляет только `file`).
- **Проверка и критерий приёмки:**
  - Проверить существующий тест загрузки видео в `backend/internal/api/api_test.go` и прогнать `cd backend && CGO_ENABLED=0 go test -v ./internal/api/...`.
  - При загрузке файла >100 МБ убедиться (через мониторинг `/tmp` / `strace`), что временные файлы `multipart-*` в `/tmp` не создаются.

#### Задача 4.3. Троттлинг RMS-метра AudioWorklet (~20 Гц) и GPU-анимация (`scaleX`)

- **Файлы и символы:**
  - [frontend/public/worklets/double-ender-processor.js](../../frontend/public/worklets/double-ender-processor.js#L71-L76).
  - [frontend/src/components/ActorRoomView.vue](../../frontend/src/components/ActorRoomView.vue#L371-L373) (индикатор RMS-уровня микрофона).
- **Проблема и механизм:** Ворклет отправляет `{ type: 'meter', rms }` каждые 4 кванта (~93.75 Гц при 48 кГц / 128 сэмплах). Обработчик в [recorder.ts:86](../../frontend/src/audio/recorder.ts#L86) пересоздаёт объект `recorderDiag`, что заставляет `ActorRoomView` обновлять DOM и пересчитывать CSS layout (`width: %`) ~94 раза в секунду.
- **Чеклист реализации:**
  1. В `double-ender-processor.js` увеличить порог счётчика `peakRmsCounter` с `>= 4` до `>= 18` (~20.8 Гц при 48 кГц — достаточно плавно для глаз и в ~4.5× реже).
  2. В `ActorRoomView.vue` вынести полосу RMS-метра (строки `368–379`) в лёгкий дочерний компонент или напрямую обновлять CSS `transform: scaleX(...)` с `origin-left` вместо `width: ...%`, чтобы обновления шли без CSS Layout.
- **Компромиссы и подводные камни:** Разрешение индикатора остаётся ~21 кадр/с, чего достаточно для контроля клиппинга; мастер калибровки (`runCalibrationWizard` в `ActorRoomView.vue:142-160`) опрашивает `rms` каждые 20 мс — проверить, что пик хлопка не теряется (можно дополнительно сохранять max-hold RMS между `meter`-сообщениями внутри `double-ender-processor.js` вместо мгновенного последнего кванта — это даже **улучшит** точность калибровки!).
- **Проверка и критерий приёмки:**
  - В DevTools → Performance во время активного микрофона в `ActorRoomView` частота `onmessage` от AudioWorklet ~20 Гц, в кадрах отсутствуют `Layout` пересчёты для индикатора громкости.

#### Задача 4.4. Лимит конкурентности и очистка временных каталогов в `RenderQueue`

- **Файлы и символы:**
  - [backend/internal/media/render.go](../../backend/internal/media/render.go#L317-L531) (`RenderQueue`, `ExecuteJob`).
  - [backend/internal/api/render.go](../../backend/internal/api/render.go#L138-L168) (`start-render-job`).
- **Проблема и механизм:** Каждый POST `/api/projects/{id}/render` запускает неограниченную горутину `ExecuteJob`, способную одновременно поднять несколько тяжёлых процессов `ffmpeg` (забивая CPU/RAM/GPU-энкодер), а временная папка `exports/.tmp_<jobID>` с промежуточными WAV Stage A и скриптами фильтров никогда не удаляется после завершения или отмены рендера.
- **Чеклист реализации:**
  1. Добавить в `RenderQueue` ([render.go:317](../../backend/internal/media/render.go#L317)) буферизованный семафор `sem chan struct{}` (ёмкость 1 или 2, по умолчанию `1` — сериализация тяжёлого рендера видео/FFmpeg, чтобы не отбирать CPU у работающего HLS/аудио). Ожидание слота семафора должно учитывать `ctx.Done()`, чтобы отмена задачи в очереди сразу переводила её в `cancelled`.
  2. В начале `ExecuteJob` после создания `workDir` добавить `defer func() { _ = os.RemoveAll(workDir) }()`, чтобы удалять промежуточные `stage_a_*.wav` и `*_filter_script.txt` при успешном завершении, ошибке или отмене.
- **Компромиссы и подводные камни:** При `sem = 1` вторая задача рендера остаётся в статусе `queued`, пока не завершится первая (корректно отражается текущим UI/статусом `queued`). Очистка `workDir` удалит `stage_b_filter_script.txt` после ошибки — при необходимости отладки текст ошибки уже сохраняется в `error_text` в таблице `render_jobs` (при желании можно логировать `ErrorText` перед удалением).
- **Проверка и критерий приёмки:**
  - Прогнать `cd backend && CGO_ENABLED=0 go test -v ./internal/media/... ./internal/api/...` и добавить тест, проверяющий, что `workDir` очищается после завершения `ExecuteJob` и отмена задачи в очереди корректно освобождает семафор.

---

## 4. Протокол верификации и регрессионных замеров

После завершения **каждой** фазы прогонять единый набор проверок, сравнивая метрики с базовыми значениями из раздела 1:

1. **Автотесты и CGo-чистота:**

   ```bash
   mise run test:backend
   mise run test:frontend
   mise run lint:cgo
   ```

2. **Микробенчмарк аудио-пайплайна (после Фазы 2):**

   ```bash
   cd backend && CGO_ENABLED=0 go test -bench=. -benchmem ./internal/audio/
   ```

3. **Планы запросов SQLite (после Фазы 4.1):**
   - Проверить `EXPLAIN QUERY PLAN` на `ListCuesByProject`, `ListTakesByProject`, `ListTakesByCue`, `ListCharactersByProject`, `ListActorsByProject`, `ListSubtitleStylesByProject`, `GetLatestMediaAssetByKind` — ноль `SCAN` на индексируемых выборках.
4. **Проверка сжатия, кэширования и веса бандла (после Фазы 3.2):**

   ```bash
   mise run build:frontend
   ls -lh frontend/dist/assets/
   curl -sI -H 'Accept-Encoding: gzip' http://127.0.0.1:8080/assets/index-*.js
   ```

5. **Браузерная проверка (после Фаз 1 и 3):**
   - Открыть проект с 1 500 репликами в Chrome DevTools → Performance (CPU 4× slowdown): убедиться в отсутствии жёлтых Long Tasks >50 мс при воспроизведении и скраббинге, в отсутствии перезапусков WASM-воркера JASSUB при редактировании реплик и в загрузке неиспользуемых вкладок только по клику.

---

## 5. Отложено / Не является узким местом

Следующие участки проверены при аудите и осознанно **не включены** в основной план, поскольку не влияют на критический путь:

- **Сборка и CI-пайплайн:** `pnpm build` занимает **900 мс** (`p50`), а `go test ./...` — **119 мс** с кэшем (**2.36 с** на холодную); оптимизация сборщика или шардирование CI не дадут заметного выигрыша.
- **`SELECT *` в sqlc-запросах ([backend/internal/store/queries/](../../backend/internal/store/queries/casting.sql#L2)):** DTO API сериализуют практически все поля таблиц; реальный прирост дают недостающие индексы (Задача 4.1).
- **Последовательный `loadAllPeaks()` ([project.ts:170](../../frontend/src/stores/project.ts#L170)) и двойной `fetchProjectsList()` при старте ([App.vue:233](../../frontend/src/App.vue#L233)):** Локальный LAN RTT составляет ~1–5 мс, загрузка пиков не блокирует UI. Можно легко перевести на `Promise.all` попутно при рефакторинге, но это не приоритет.
- **Вложенные циклы в кастинге и подстрочнике ([casting.go:225](../../backend/internal/api/casting.go#L225), [workload.go:333](../../backend/internal/casting/workload.go#L333), [subtitles.go:594](../../backend/internal/api/subtitles.go#L594)):** Работают по небольшим слайсам в памяти (10–40 персонажей, 300–1 500 реплик) при редких ручных действиях (<5 мс в Go).
- **Динамическая компиляция `regexp` в каталогах ([media_classifier.go:118](../../backend/internal/catalog/providers/media_classifier.go#L118), [internet_archive.go:402](../../backend/internal/catalog/providers/internet_archive.go#L402)):** Пренебрежимо мала на фоне внешних HTTP/ffprobe-запросов (1–7 с, кэшируются в SQLite на 10 мин).
- **Словарь `jobs` в памяти `ai-worker` ([ai-worker/app.py:62](../../ai-worker/app.py#L62)):** GPU-инференс уже сериализован `asyncio.Semaphore(1)` с очисткой VRAM; для длительной работы без перезапуска достаточно в будущем ограничить кэш последних N задач (`OrderedDict`).
