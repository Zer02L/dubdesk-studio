<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { Play, Search } from '@lucide/vue';
import type { CatalogDetails } from '../../api/client';

const CHUNK_SIZE = 24;
const GENERIC_TITLE_RE = /^Серия\s+\d+$/i;

const props = defineProps<{
  seasons: number[];
  seasonCounts?: Record<number, number>;
  selectedSeason: number;
  selectedEpisode: number;
  episodes: CatalogDetails['episodes'];
}>();

const emit = defineEmits<{
  (e: 'select-season', seasonNum: number): void;
  (e: 'start-casting', epNum: number): void;
  (e: 'open-player', epNum: number): void;
}>();

const filterText = ref('');
const activeChunk = ref(0);

const hasMany = computed(() => props.episodes.length > CHUNK_SIZE);

const hasNamedEpisodes = computed(() =>
  props.episodes.some((ep) => {
    const t = (ep.title || '').trim();
    return t !== '' && !GENERIC_TITLE_RE.test(t);
  })
);

const chunks = computed(() => {
  if (!hasMany.value) return [];
  const total = Math.ceil(props.episodes.length / CHUNK_SIZE);
  return Array.from({ length: total }, (_, idx) => {
    const start = idx * CHUNK_SIZE;
    const end = Math.min(props.episodes.length, start + CHUNK_SIZE);
    const firstNum = props.episodes[start]?.number ?? start + 1;
    const lastNum = props.episodes[end - 1]?.number ?? end;
    return { idx, start, end, label: `${firstNum}–${lastNum}` };
  });
});

watch(
  () => [props.selectedSeason, props.selectedEpisode, props.episodes.length] as const,
  () => {
    filterText.value = '';
    if (!hasMany.value) {
      activeChunk.value = 0;
      return;
    }
    const epIdx = props.episodes.findIndex((e) => e.number === props.selectedEpisode);
    activeChunk.value = epIdx >= 0 ? Math.floor(epIdx / CHUNK_SIZE) : 0;
  },
  { immediate: true }
);

const displayedEpisodes = computed(() => {
  const q = filterText.value.trim().toLowerCase();
  if (q) {
    return props.episodes.filter((ep) => String(ep.number).includes(q) || (ep.title || '').toLowerCase().includes(q));
  }
  if (!hasMany.value) return props.episodes;
  const start = activeChunk.value * CHUNK_SIZE;
  return props.episodes.slice(start, start + CHUNK_SIZE);
});
</script>

<template>
  <div class="space-y-3">
    <div v-if="seasons.length > 1" class="flex flex-wrap items-center gap-1.5">
      <button
        v-for="s in seasons"
        :key="s"
        type="button"
        class="rounded border px-2.5 py-1 font-mono-tabular text-[11px] font-semibold transition-colors"
        :class="
          selectedSeason === s
            ? 'border-amber bg-amber/20 text-amber'
            : 'border-hairline bg-surface text-ink-muted hover:text-ink'
        "
        @click="emit('select-season', s)"
      >
        Сезон {{ s }}
        <span v-if="seasonCounts?.[s]" class="ml-1 opacity-75">({{ seasonCounts[s] }})</span>
      </button>
    </div>

    <div v-if="hasMany" class="flex flex-wrap items-center gap-2">
      <div class="relative w-full max-w-[240px]">
        <Search class="pointer-events-none absolute top-1/2 left-2 h-3.5 w-3.5 -translate-y-1/2 text-ink-subtle" />
        <input
          v-model="filterText"
          type="text"
          aria-label="Фильтр серий"
          placeholder="Номер или название..."
          class="w-full rounded border border-hairline bg-elevated py-1 pr-2 pl-7 text-[11px] text-ink placeholder:text-ink-subtle"
        />
      </div>

      <div v-if="!filterText.trim()" class="flex flex-wrap items-center gap-1">
        <button
          v-for="ch in chunks"
          :key="ch.idx"
          type="button"
          class="rounded border px-2 py-0.5 font-mono-tabular text-[10px] font-semibold transition-colors"
          :class="
            activeChunk === ch.idx
              ? 'border-amber bg-amber/20 text-amber'
              : 'border-hairline bg-surface text-ink-muted hover:text-ink'
          "
          @click="activeChunk = ch.idx"
        >
          {{ ch.label }}
        </button>
      </div>
    </div>

    <p v-if="episodes.length > 0" class="text-[11px] text-ink-subtle">
      Нажмите на серию для перехода к ролям или ▶ — сразу в плеер
    </p>

    <div
      v-if="episodes.length === 0"
      class="rounded-lg border border-dashed border-hairline p-6 text-center text-ink-muted"
    >
      В этом сезоне список серий не найден. Укажите номер серии вверху и нажмите «Распределить роли».
    </div>

    <div
      v-else-if="displayedEpisodes.length === 0"
      class="flex flex-col items-center gap-2 rounded-lg border border-dashed border-hairline p-6 text-center text-ink-muted"
    >
      <span>Серии по фильтру не найдены.</span>
      <button
        type="button"
        class="rounded border border-hairline bg-elevated px-2.5 py-1 text-[11px] font-semibold text-amber hover:border-amber/60"
        @click="filterText = ''"
      >
        Сбросить фильтр
      </button>
    </div>

    <!-- Compact numbered grid when episode titles are generic placeholders -->
    <div v-else-if="!hasNamedEpisodes" class="grid grid-cols-2 gap-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6">
      <div
        v-for="ep in displayedEpisodes"
        :key="`${ep.season || 1}-${ep.number}`"
        class="flex items-center justify-between gap-1.5 rounded-lg border px-2.5 py-2 transition-colors"
        :class="
          selectedEpisode === ep.number
            ? 'border-amber bg-amber/10'
            : 'border-hairline bg-surface hover:border-border-strong'
        "
      >
        <button type="button" class="min-w-0 flex-1 text-left" @click="emit('start-casting', ep.number)">
          <div class="truncate font-mono-tabular text-xs font-bold text-ink">
            <span class="text-amber">{{ String(ep.number).padStart(2, '0') }}</span> · Серия {{ ep.number }}
          </div>
          <div v-if="ep.duration_sec" class="mt-0.5 font-mono-tabular text-[10px] text-ink-subtle">
            {{ Math.round(ep.duration_sec / 60) }} мин
          </div>
        </button>
        <button
          type="button"
          title="Открыть серию сразу в плеере"
          aria-label="Открыть серию сразу в плеере"
          class="shrink-0 rounded border border-hairline bg-elevated p-1.5 text-ink-muted transition-colors hover:border-amber/60 hover:text-amber"
          @click="emit('open-player', ep.number)"
        >
          <Play class="h-3 w-3" />
        </button>
      </div>
    </div>

    <!-- Clean episode cards when episodes have real titles -->
    <div v-else class="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
      <div
        v-for="ep in displayedEpisodes"
        :key="`${ep.season || 1}-${ep.number}`"
        class="flex items-center justify-between gap-2 rounded-lg border p-2.5 transition-colors"
        :class="
          selectedEpisode === ep.number
            ? 'border-amber bg-amber/10'
            : 'border-hairline bg-surface hover:border-border-strong'
        "
      >
        <button type="button" class="min-w-0 flex-1 text-left" @click="emit('start-casting', ep.number)">
          <div class="flex items-center gap-2">
            <span class="shrink-0 font-mono-tabular text-xs font-bold text-amber">
              {{ String(ep.number).padStart(2, '0') }}
            </span>
            <span class="truncate text-xs font-medium text-ink">{{ ep.title || `Серия ${ep.number}` }}</span>
          </div>
          <div v-if="ep.aired || ep.duration_sec" class="mt-1 flex gap-2 font-mono-tabular text-[10px] text-ink-subtle">
            <span v-if="ep.aired">{{ ep.aired }}</span>
            <span v-if="ep.duration_sec">{{ Math.round(ep.duration_sec / 60) }} мин</span>
          </div>
        </button>

        <button
          type="button"
          title="Открыть серию сразу в плеере"
          aria-label="Открыть серию сразу в плеере"
          class="shrink-0 rounded border border-hairline bg-elevated p-1.5 text-ink-muted transition-colors hover:border-amber/60 hover:text-amber"
          @click="emit('open-player', ep.number)"
        >
          <Play class="h-3 w-3" />
        </button>
      </div>
    </div>
  </div>
</template>
