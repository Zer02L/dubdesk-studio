<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { ArrowLeftRight, Clock, FileUp, Mic, Plus, Search, X } from '@lucide/vue';
import { uploadSubtitlesMultipart, type CueDTO } from '../api/client';
import { useProjectStore } from '../stores/project';
import { useToastStore } from '../stores/toast';
import { useTransportStore } from '../stores/transport';
import { CUE_STATUS_META, formatTimecode } from '../utils/studioConstants';
import { buildPrefixMaxEnd, findActiveCue } from '../utils/timelineMath';

const projectStore = useProjectStore();
const transport = useTransportStore();
const toastStore = useToastStore();

const search = ref('');
const filterCharId = ref('');
const filterStatus = ref('');
const subInputEl = ref<HTMLInputElement | null>(null);
const secondaryInputEl = ref<HTMLInputElement | null>(null);
const busyShift = ref(false);

const characters = computed(() => projectStore.snapshot?.characters || []);
const charMap = computed(() => new Map(characters.value.map((c) => [c.id, c])));
const hasSecondaryLang = computed(() =>
  (projectStore.snapshot?.cues || []).some((c) => Boolean(c.secondary_text?.trim()))
);

const filteredCues = computed(() => {
  const q = search.value.trim().toLowerCase();
  return [...(projectStore.snapshot?.cues || [])]
    .sort((a, b) => a.start_ms - b.start_ms)
    .filter((cue) => {
      if (filterCharId.value && (cue.character_id || '') !== filterCharId.value) return false;
      if (filterStatus.value && cue.status !== filterStatus.value) return false;
      if (!q) return true;
      const chName = charMap.value.get(cue.character_id || '')?.name || '';
      return (
        cue.text.toLowerCase().includes(q) ||
        (cue.secondary_text || '').toLowerCase().includes(q) ||
        chName.toLowerCase().includes(q)
      );
    });
});

const filteredPrefixMaxEnd = computed(() => buildPrefixMaxEnd(filteredCues.value));
const activeCueId = computed<string | null>(
  () => findActiveCue(filteredCues.value, transport.currentTimeSec * 1000, filteredPrefixMaxEnd.value)?.id ?? null
);

const VIRTUALIZE_THRESHOLD = 200;
const OVERSCAN = 8;
const listEl = ref<HTMLDivElement | null>(null);
const scrollTop = ref(0);
const viewportHeight = ref(600);

function estimateCueHeight(cue: CueDTO): number {
  return 64 + (cue.text.length > 42 ? 16 : 0) + (cue.secondary_text ? 20 : 0) + 4;
}

const rowOffsets = computed<number[]>(() => {
  const cues = filteredCues.value;
  const offsets = Array.from<number>({ length: cues.length + 1 });
  offsets[0] = 0;
  for (let i = 0; i < cues.length; i += 1) {
    offsets[i + 1] = offsets[i] + estimateCueHeight(cues[i]);
  }
  return offsets;
});

const visibleSlice = computed(() => {
  const cues = filteredCues.value;
  const n = cues.length;
  if (n <= VIRTUALIZE_THRESHOLD) {
    return { cues, topPx: 0, bottomPx: 0 };
  }
  const offsets = rowOffsets.value;
  const top = Math.max(0, scrollTop.value);
  let lo = 0;
  let hi = n - 1;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (offsets[mid + 1] <= top) {
      lo = mid + 1;
    } else {
      hi = mid;
    }
  }
  const first = lo;
  const bottom = top + Math.max(200, viewportHeight.value);
  let lo2 = first;
  let hi2 = n - 1;
  while (lo2 < hi2) {
    const mid = (lo2 + hi2) >> 1;
    if (offsets[mid + 1] < bottom) {
      lo2 = mid + 1;
    } else {
      hi2 = mid;
    }
  }
  const start = Math.max(0, first - OVERSCAN);
  const end = Math.min(n, lo2 + 1 + OVERSCAN);
  return {
    cues: cues.slice(start, end),
    topPx: offsets[start],
    bottomPx: Math.max(0, offsets[n] - offsets[end]),
  };
});

function onListScroll(): void {
  if (listEl.value) {
    scrollTop.value = listEl.value.scrollTop;
  }
}

watch([search, filterCharId, filterStatus], () => {
  scrollTop.value = 0;
  if (listEl.value) {
    listEl.value.scrollTop = 0;
  }
});

watch(
  () => projectStore.selectedCueId,
  async (id) => {
    const el = listEl.value;
    if (!id || !el) return;
    const cues = filteredCues.value;
    const idx = cues.findIndex((c) => c.id === id);
    if (idx < 0) return;

    if (cues.length > VIRTUALIZE_THRESHOLD) {
      const offsets = rowOffsets.value;
      const curTop = el.scrollTop;
      const viewH = Math.max(200, viewportHeight.value);
      if (offsets[idx] < curTop || offsets[idx + 1] > curTop + viewH) {
        const targetTop = Math.max(0, offsets[idx] - viewH * 0.33);
        el.scrollTop = targetTop;
        scrollTop.value = targetTop;
      }
    }
    await nextTick();
    const card = el.querySelector<HTMLElement>(`[data-cue-id="${CSS?.escape ? CSS.escape(id) : id}"]`);
    card?.scrollIntoView?.({ block: 'nearest' });
  }
);

let listResizeObs: ResizeObserver | null = null;
onMounted(() => {
  const el = listEl.value;
  if (!el) return;
  viewportHeight.value = el.clientHeight || 600;
  if (typeof ResizeObserver !== 'undefined') {
    listResizeObs = new ResizeObserver(() => {
      if (listEl.value) {
        viewportHeight.value = listEl.value.clientHeight || 600;
      }
    });
    listResizeObs.observe(el);
  }
});

onBeforeUnmount(() => {
  listResizeObs?.disconnect();
});

function selectAndSeek(cue: CueDTO): void {
  projectStore.selectedCueId = cue.id;
  transport.requestSeek(cue.start_ms / 1000);
}

async function addCueAtPlayhead(): Promise<void> {
  await projectStore.createCueAt(Math.round(transport.currentTimeSec * 1000), {
    characterId: filterCharId.value || characters.value[0]?.id || '',
  });
}

async function handleSubtitleFile(e: Event, mode: 'replace' | 'secondary'): Promise<void> {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = '';
  if (!file || !projectStore.projectId) return;
  try {
    const res = await uploadSubtitlesMultipart(projectStore.projectId, file, 'auto', mode);
    projectStore.applySnapshot(res.snapshot);
    await projectStore.refreshWorkload();
    toastStore.success(
      mode === 'secondary'
        ? `Второй язык привязан (${res.count} строк)`
        : `Импортировано ${res.count} реплик (${res.format.toUpperCase()} · ${res.encoding})`
    );
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Ошибка импорта субтитров');
  }
}

async function shiftTimings(deltaMs: number): Promise<void> {
  if (busyShift.value) return;
  busyShift.value = true;
  try {
    await projectStore.shiftAllCues(deltaMs);
    toastStore.info(`Тайминги сдвинуты на ${deltaMs > 0 ? '+' : ''}${deltaMs} мс`);
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Ошибка сдвига');
  } finally {
    busyShift.value = false;
  }
}

async function handleSwapLanguages(): Promise<void> {
  try {
    await projectStore.swapCueLanguages();
    toastStore.success('Основной текст и оригинал (2-й язык) поменяны местами');
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Не удалось поменять языки');
  }
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col border-r border-hairline bg-surface">
    <input
      ref="subInputEl"
      type="file"
      accept=".ass,.ssa,.srt,.vtt,.sub,.txt,.csv"
      class="hidden"
      @change="handleSubtitleFile($event, 'replace')"
    />
    <input
      ref="secondaryInputEl"
      type="file"
      accept=".ass,.ssa,.srt,.vtt,.sub,.txt,.csv"
      class="hidden"
      @change="handleSubtitleFile($event, 'secondary')"
    />

    <!-- Header bar -->
    <div class="flex shrink-0 items-center justify-between gap-2 border-b border-hairline px-3 py-2">
      <div class="flex items-center gap-1.5">
        <h2 class="font-display text-xs font-bold tracking-wide text-ink uppercase">Сценарий</h2>
        <span class="rounded bg-elevated px-1.5 py-0.5 font-mono-tabular text-[10px] text-ink-muted">
          {{ filteredCues.length }}
        </span>
      </div>

      <div class="flex items-center gap-1">
        <button
          type="button"
          title="Импорт субтитров (ASS/SRT/VTT/CSV)"
          class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted hover:border-amber/60 hover:text-ink"
          @click="subInputEl?.click()"
        >
          <FileUp class="h-3 w-3 text-amber" />
          <span>Импорт</span>
        </button>
        <button
          type="button"
          title="Добавить реплику на курсоре (N)"
          class="flex items-center gap-1 rounded bg-amber/20 px-2 py-1 text-[11px] font-semibold text-amber hover:bg-amber/30"
          @click="addCueAtPlayhead"
        >
          <Plus class="h-3.5 w-3.5" />
          <span>Реплика</span>
        </button>
      </div>
    </div>

    <!-- Search & filters -->
    <div class="shrink-0 space-y-1.5 border-b border-hairline bg-panel p-2.5 text-xs">
      <div class="relative">
        <Search class="pointer-events-none absolute top-1/2 left-2 h-3.5 w-3.5 -translate-y-1/2 text-ink-subtle" />
        <input
          v-model="search"
          type="text"
          placeholder="Поиск по тексту или роли..."
          class="w-full rounded border border-hairline bg-elevated py-1 pr-7 pl-7 text-xs text-ink placeholder:text-ink-subtle"
        />
        <button
          v-if="search"
          type="button"
          aria-label="Очистить поиск"
          class="absolute top-1/2 right-1.5 -translate-y-1/2 rounded p-0.5 text-ink-subtle hover:text-ink"
          @click="search = ''"
        >
          <X class="h-3 w-3" />
        </button>
      </div>

      <div class="flex items-center gap-1.5">
        <select
          v-model="filterCharId"
          aria-label="Фильтр по персонажу"
          class="min-w-0 flex-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted"
        >
          <option value="">Все персонажи</option>
          <option v-for="ch in characters" :key="ch.id" :value="ch.id">{{ ch.name }}</option>
        </select>
        <select
          v-model="filterStatus"
          aria-label="Фильтр по статусу"
          class="rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted"
        >
          <option value="">Все статусы</option>
          <option v-for="(meta, key) in CUE_STATUS_META" :key="key" :value="key">
            {{ meta.label }}
          </option>
        </select>
      </div>

      <!-- Compact subtitle utilities -->
      <div class="flex flex-wrap items-center justify-between gap-1 pt-0.5 text-[10px]">
        <div class="flex items-center gap-1">
          <Clock class="h-3 w-3 text-ink-subtle" />
          <button
            type="button"
            :disabled="busyShift"
            class="rounded border border-hairline bg-elevated px-1.5 py-0.5 font-mono-tabular text-ink-muted hover:text-ink"
            @click="shiftTimings(-500)"
          >
            -0.5с
          </button>
          <button
            type="button"
            :disabled="busyShift"
            class="rounded border border-hairline bg-elevated px-1.5 py-0.5 font-mono-tabular text-ink-muted hover:text-ink"
            @click="shiftTimings(500)"
          >
            +0.5с
          </button>
        </div>

        <div class="flex items-center gap-1">
          <button
            v-if="hasSecondaryLang"
            type="button"
            title="Поменять местами RU и EN текст"
            class="flex items-center gap-1 rounded border border-hairline bg-elevated px-1.5 py-0.5 text-ink-muted hover:border-amber/50 hover:text-ink"
            @click="handleSwapLanguages"
          >
            <ArrowLeftRight class="h-3 w-3" />
            <span>RU⇄EN</span>
          </button>
          <button
            type="button"
            title="Загрузить EN/второй язык как подстрочник"
            class="rounded border border-hairline bg-elevated px-1.5 py-0.5 text-ink-muted hover:text-ink"
            @click="secondaryInputEl?.click()"
          >
            +2-й яз
          </button>
        </div>
      </div>
    </div>

    <!-- Scrollable cue list -->
    <div ref="listEl" class="flex-1 overflow-y-auto p-2" @scroll="onListScroll">
      <div v-if="visibleSlice.topPx > 0" :style="{ height: `${visibleSlice.topPx}px` }" aria-hidden="true" />
      <div class="space-y-1">
        <div
          v-for="cue in visibleSlice.cues"
          :key="cue.id"
          :data-cue-id="cue.id"
          style="contain: layout style"
          class="group relative cursor-pointer rounded-md border p-2 transition-colors"
          :class="
            projectStore.selectedCueId === cue.id
              ? 'border-amber/70 bg-amber/10'
              : activeCueId === cue.id
                ? 'border-teal/50 bg-teal/10'
                : 'border-hairline bg-elevated/60 hover:border-border-strong hover:bg-hover/60'
          "
          @click="selectAndSeek(cue)"
        >
          <div
            class="absolute inset-y-1.5 left-0 w-1 rounded-r"
            :style="{ backgroundColor: charMap.get(cue.character_id || '')?.color_hex || '#6C7486' }"
          />

          <div class="pl-2">
            <div class="flex items-center justify-between gap-2 text-[10px]">
              <span
                class="truncate font-semibold"
                :style="{ color: charMap.get(cue.character_id || '')?.color_hex || '#9BA4B5' }"
              >
                {{ charMap.get(cue.character_id || '')?.name || 'Без роли' }}
              </span>

              <div class="flex shrink-0 items-center gap-1.5">
                <span
                  v-if="cue.takes.length > 0"
                  class="flex items-center gap-0.5 rounded bg-teal/15 px-1 py-0.5 text-teal"
                  title="Есть записанные дубли"
                >
                  <Mic class="h-2.5 w-2.5" />
                  {{ cue.takes.length }}
                </span>
                <span
                  class="h-1.5 w-1.5 rounded-full"
                  :class="CUE_STATUS_META[cue.status]?.dotCls || 'bg-ink-subtle'"
                  :title="CUE_STATUS_META[cue.status]?.label || cue.status"
                />
                <span class="font-mono-tabular text-ink-subtle">
                  {{ formatTimecode(cue.start_ms) }}
                </span>
              </div>
            </div>

            <p class="mt-1 line-clamp-2 text-xs leading-snug text-ink">{{ cue.text }}</p>
            <p v-if="cue.secondary_text" class="mt-0.5 line-clamp-1 text-[11px] text-ink-subtle">
              {{ cue.secondary_text }}
            </p>
          </div>
        </div>
      </div>
      <div v-if="visibleSlice.bottomPx > 0" :style="{ height: `${visibleSlice.bottomPx}px` }" aria-hidden="true" />

      <div v-if="filteredCues.length === 0" class="py-10 text-center text-xs text-ink-subtle">
        <div
          v-if="(projectStore.snapshot?.cues || []).length === 0"
          data-testid="no-subtitles-banner"
          class="mx-auto max-w-sm rounded-lg border border-record/40 bg-record/10 px-3 py-2.5 text-[11px] text-record"
        >
          <strong>Субтитров нет.</strong> Качественные субтитры с указанием персонажей (RU или EN) не найдены.
          Импортируйте файл субтитров (.ass / .srt) кнопкой выше.
        </div>
        <span v-else>Нет реплик по выбранному фильтру</span>
      </div>
    </div>
  </div>
</template>
