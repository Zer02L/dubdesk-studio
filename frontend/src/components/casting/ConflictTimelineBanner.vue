<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { AlertTriangle, ChevronLeft, ChevronRight, Wand2 } from '@lucide/vue';
import type { WorkloadReport } from '../../api/client';
import { formatTimecode } from '../../utils/studioConstants';

const props = defineProps<{
  conflicts: WorkloadReport['all_conflicts'];
  durationMs: number;
  actorsCount: number;
  resolvingConflicts: boolean;
}>();

const emit = defineEmits<{
  (e: 'jump-to-time', sec: number): void;
  (e: 'resolve-conflicts'): void;
}>();

const activeConflictIdx = ref(0);

watch(
  () => props.conflicts.length,
  (len) => {
    if (len === 0 || activeConflictIdx.value >= len) {
      activeConflictIdx.value = 0;
    }
  }
);

const conflictTimelineDurationMs = computed(() => {
  let maxConf = 0;
  for (const c of props.conflicts) {
    if (c.time_ms > maxConf) maxConf = c.time_ms;
  }
  return Math.max(props.durationMs, maxConf, 1);
});

const activeConflict = computed(() => props.conflicts[activeConflictIdx.value] || null);

function conflictPositionPct(timeMs: number): number {
  const pct = (timeMs / conflictTimelineDurationMs.value) * 100;
  return Math.max(1.5, Math.min(98.5, pct));
}

function stepConflict(delta: number): void {
  const len = props.conflicts.length;
  if (len === 0) return;
  activeConflictIdx.value = (activeConflictIdx.value + delta + len) % len;
}
</script>

<template>
  <div v-if="conflicts.length > 0" class="rounded-lg border border-record/40 bg-record/10 px-2.5 py-1.5">
    <div class="mb-1.5 flex items-center justify-between gap-2">
      <div class="flex min-w-0 items-center gap-1.5 text-xs font-semibold text-record">
        <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
        <span class="truncate">Переключение (&lt;0.8с): {{ conflicts.length }}</span>
      </div>
      <button
        type="button"
        :disabled="resolvingConflicts || actorsCount < 2"
        title="Перераспределить роли с учётом пола, тембра и устранения пауз <0.8с"
        class="flex shrink-0 items-center gap-1 rounded border border-amber/50 bg-amber/15 px-2 py-0.5 text-xs font-semibold text-amber transition-colors hover:bg-amber/25 disabled:opacity-40"
        @click="emit('resolve-conflicts')"
      >
        <Wand2 class="h-3 w-3" />
        <span>{{ resolvingConflicts ? 'Подбор...' : 'Автоподбор' }}</span>
      </button>
    </div>

    <!-- Visual timeline track -->
    <div
      class="relative h-6 w-full overflow-hidden rounded border border-hairline bg-canvas-deep"
      aria-label="Таймлайн конфликтов переключения ролей"
    >
      <div class="pointer-events-none absolute inset-y-0 left-1/4 w-px bg-hairline/40" />
      <div class="pointer-events-none absolute inset-y-0 left-1/2 w-px bg-hairline/40" />
      <div class="pointer-events-none absolute inset-y-0 left-3/4 w-px bg-hairline/40" />
      <div class="pointer-events-none absolute inset-x-0 top-1/2 h-px -translate-y-1/2 bg-hairline/60" />

      <button
        v-for="(conf, idx) in conflicts"
        :key="`${conf.time_ms}-${conf.actor_id}-${idx}`"
        type="button"
        :title="`${formatTimecode(conf.time_ms)} · ${conf.actor_name}: ${conf.char_a_name} → ${conf.char_b_name} (${conf.gap_ms}мс)`"
        :aria-label="`Конфликт ${formatTimecode(conf.time_ms)}: ${conf.actor_name}`"
        class="absolute top-1/2 flex h-5 w-2.5 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-sm transition-transform focus-visible:outline-none"
        :style="{ left: `${conflictPositionPct(conf.time_ms)}%` }"
        @mouseenter="activeConflictIdx = idx"
        @focus="activeConflictIdx = idx"
        @click="
          activeConflictIdx = idx;
          emit('jump-to-time', conf.time_ms / 1000);
        "
      >
        <span
          class="h-3.5 w-1 rounded-full transition-[width,height,opacity]"
          :class="[
            conf.gap_ms <= 0 ? 'bg-record' : 'bg-amber',
            activeConflictIdx === idx ? 'h-4 w-1.5 ring-2 ring-amber/70' : 'opacity-80 hover:opacity-100',
          ]"
        />
      </button>
    </div>

    <!-- Compact active conflict readout + prev/next stepper -->
    <div v-if="activeConflict" class="mt-1.5 flex items-center justify-between gap-2 text-xs">
      <button
        type="button"
        class="flex min-w-0 flex-1 items-center gap-1.5 truncate text-left text-ink hover:text-amber"
        title="Перейти к этому моменту в плеере"
        @click="emit('jump-to-time', activeConflict.time_ms / 1000)"
      >
        <span class="shrink-0 rounded bg-surface px-1.5 py-0.5 font-mono-tabular font-bold text-amber">
          {{ formatTimecode(activeConflict.time_ms) }}
        </span>
        <span class="truncate">
          <strong class="font-semibold">{{ activeConflict.actor_name }}</strong>: {{ activeConflict.char_a_name }} →
          {{ activeConflict.char_b_name }}
          <span class="font-mono-tabular text-ink-muted">({{ activeConflict.gap_ms }}мс)</span>
        </span>
      </button>

      <div v-if="conflicts.length > 1" class="flex shrink-0 items-center gap-0.5 font-mono-tabular text-ink-muted">
        <button
          type="button"
          aria-label="Предыдущий конфликт"
          class="rounded border border-hairline bg-surface p-0.5 hover:border-amber/60 hover:text-ink"
          @click="stepConflict(-1)"
        >
          <ChevronLeft class="h-3 w-3" />
        </button>
        <span class="px-1">{{ activeConflictIdx + 1 }}/{{ conflicts.length }}</span>
        <button
          type="button"
          aria-label="Следующий конфликт"
          class="rounded border border-hairline bg-surface p-0.5 hover:border-amber/60 hover:text-ink"
          @click="stepConflict(1)"
        >
          <ChevronRight class="h-3 w-3" />
        </button>
      </div>
    </div>
  </div>
</template>
