<script setup lang="ts">
import { computed, ref } from 'vue';
import {
  ArrowLeftRight,
  Clock,
  FileUp,
  Mic,
  Plus,
  Search,
} from '@lucide/vue';
import { apiClient, uploadSubtitlesMultipart, type CueDTO } from '../api/client';
import { useProjectStore } from '../stores/project';
import { useToastStore } from '../stores/toast';
import { useTransportStore } from '../stores/transport';
import { CUE_STATUS_META, formatTimecode } from '../utils/studioConstants';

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

function selectAndSeek(cue: CueDTO): void {
  projectStore.selectedCueId = cue.id;
  transport.requestSeek(cue.start_ms / 1000);
}

async function addCueAtPlayhead(): Promise<void> {
  if (!projectStore.projectId) return;
  const startMs = Math.round(transport.currentTimeSec * 1000);
  const { data } = await apiClient.POST('/api/projects/{id}/cues', {
    params: { path: { id: projectStore.projectId } },
    body: {
      character_id: filterCharId.value || characters.value[0]?.id || '',
      start_ms: startMs,
      end_ms: startMs + 2500,
      text: 'Новая реплика',
    },
  });
  if (data) {
    await projectStore.openProject(projectStore.projectId);
    projectStore.selectedCueId = data.id;
  }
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
    <div class="shrink-0 space-y-1.5 border-b border-hairline bg-[#111318] p-2.5 text-xs">
      <div class="relative">
        <Search class="pointer-events-none absolute top-1/2 left-2 h-3.5 w-3.5 -translate-y-1/2 text-ink-subtle" />
        <input
          v-model="search"
          type="text"
          placeholder="Поиск по тексту или роли..."
          class="w-full rounded border border-hairline bg-elevated py-1 pr-2 pl-7 text-xs text-ink placeholder:text-ink-subtle"
        />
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
    <div class="flex-1 space-y-1 overflow-y-auto p-2">
      <div
        v-for="cue in filteredCues"
        :key="cue.id"
        class="group relative cursor-pointer rounded-md border p-2 transition-colors"
        :class="
          projectStore.selectedCueId === cue.id
            ? 'border-amber/70 bg-amber/10'
            : transport.currentTimeSec * 1000 >= cue.start_ms && transport.currentTimeSec * 1000 <= cue.end_ms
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
                :class="CUE_STATUS_META[cue.status]?.dotCls || 'bg-zinc-500'"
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

      <div v-if="filteredCues.length === 0" class="py-10 text-center text-xs text-ink-subtle">
        Нет реплик по выбранному фильтру
      </div>
    </div>
  </div>
</template>
