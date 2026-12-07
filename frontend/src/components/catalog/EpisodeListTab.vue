<script setup lang="ts">
import { Play } from '@lucide/vue';
import type { CatalogDetails } from '../../api/client';

defineProps<{
  seasons: number[];
  selectedSeason: number;
  selectedEpisode: number;
  episodes: CatalogDetails['episodes'];
}>();

const emit = defineEmits<{
  (e: 'select-season', seasonNum: number): void;
  (e: 'start-casting', epNum: number): void;
  (e: 'open-player', epNum: number): void;
}>();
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
      </button>
    </div>

    <div v-if="episodes.length === 0" class="rounded-lg border border-dashed border-hairline p-6 text-center text-ink-muted">
      В этом сезоне список серий не найден. Укажите номер серии вверху и нажмите «Распределить роли».
    </div>

    <div v-else class="grid grid-cols-1 gap-1.5 sm:grid-cols-2 lg:grid-cols-3">
      <div
        v-for="ep in episodes"
        :key="`${ep.season || 1}-${ep.number}`"
        class="flex items-center justify-between gap-2 rounded-lg border p-2.5 transition-colors"
        :class="
          selectedEpisode === ep.number
            ? 'border-amber bg-amber/10'
            : 'border-hairline bg-surface hover:border-border-strong'
        "
      >
        <button
          type="button"
          class="min-w-0 flex-1 text-left"
          @click="emit('start-casting', ep.number)"
        >
          <div class="flex items-center gap-1.5">
            <span class="font-mono-tabular font-bold text-amber">E{{ String(ep.number).padStart(2, '0') }}</span>
            <span class="truncate font-medium text-ink">{{ ep.title || `Серия ${ep.number}` }}</span>
          </div>
          <div class="mt-0.5 flex gap-2 text-[10px] text-ink-subtle">
            <span v-if="ep.aired">{{ ep.aired }}</span>
            <span v-if="ep.duration_sec">{{ Math.round(ep.duration_sec / 60) }} мин</span>
            <span class="text-amber/80">→ Роли</span>
          </div>
        </button>

        <div class="flex shrink-0 items-center gap-1">
          <button
            type="button"
            title="Открыть серию сразу в плеере"
            aria-label="Открыть серию сразу в плеере"
            class="rounded border border-hairline bg-elevated p-1.5 text-ink-muted hover:border-amber/60 hover:text-amber"
            @click="emit('open-player', ep.number)"
          >
            <Play class="h-3 w-3" />
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
