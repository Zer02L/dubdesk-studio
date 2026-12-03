<script setup lang="ts">
import { computed } from 'vue';
import type { CharacterDTO, CueDTO } from '../api/client';

const props = defineProps<{
  cues: CueDTO[];
  characters: CharacterDTO[];
  currentTimeSec: number;
  countdownLeft: number | null;
  highlightActorId?: string;
  loading?: boolean;
  error?: string;
}>();

const emit = defineEmits<{
  (e: 'retry'): void;
}>();

const pxPerSec = 140; // Constant horizontal scroll velocity across the hit line
const hitLinePercent = 24;

const visibleBandCues = computed(() => {
  const charMap = new Map(props.characters.map((c) => [c.id, c]));
  const minMs = (props.currentTimeSec - 2.5) * 1000;
  const maxMs = (props.currentTimeSec + 8.5) * 1000;

  return props.cues
    .filter((c) => c.end_ms >= minMs && c.start_ms <= maxMs)
    .map((c) => {
      const ch = charMap.get(c.character_id || '');
      const isMine = !props.highlightActorId || ch?.actor_id === props.highlightActorId;
      const startDeltaSec = c.start_ms / 1000 - props.currentTimeSec;
      const durSec = Math.max(0.4, (c.end_ms - c.start_ms) / 1000);
      const isActive = props.currentTimeSec * 1000 >= c.start_ms && props.currentTimeSec * 1000 <= c.end_ms;
      return {
        cue: c,
        charName: ch?.name || 'Реплика',
        isMine,
        leftPx: startDeltaSec * pxPerSec,
        widthPx: Math.max(48, durSec * pxPerSec),
        isActive,
      };
    });
});
</script>

<template>
  <div class="relative h-24 w-full overflow-hidden rounded-lg border border-border-strong bg-canvas">
    <div v-if="loading" class="flex h-full items-center justify-center text-xs text-ink-muted">
      Загрузка дорожки ADR Rythmo-Band...
    </div>
    <div v-else-if="error" class="flex h-full items-center justify-center gap-2 text-xs text-record">
      <span>{{ error }}</span>
      <button type="button" class="underline" @click="emit('retry')">Повторить</button>
    </div>
    <!-- Moving cue ribbon anchored relative to the hit line -->
    <div
      v-else-if="!cues.length"
      class="flex h-full items-center justify-center text-xs text-ink-subtle"
    >
      Нет реплик для ADR Rythmo-Band — загрузите субтитры или откройте демо-проект.
    </div>
    <div
      v-else
      class="absolute inset-y-0"
      :style="{ left: `${hitLinePercent}%`, right: 0 }"
    >
      <div
        v-for="item in visibleBandCues"
        :key="item.cue.id"
        class="absolute top-3 flex h-16 flex-col justify-center overflow-hidden rounded border px-2.5 text-left"
        :class="
          item.isActive
            ? 'border-amber bg-amber text-canvas'
            : item.isMine
              ? 'border-cobalt bg-elevated text-ink'
              : 'border-hairline bg-surface/70 text-ink-subtle'
        "
        :style="{
          transform: `translateX(${item.leftPx}px)`,
          width: `${item.widthPx}px`,
        }"
      >
        <div class="truncate text-[10px] font-bold tracking-tight opacity-85">{{ item.charName }}</div>
        <div class="truncate text-sm font-bold leading-tight">{{ item.cue.text }}</div>
      </div>
    </div>

    <!-- Fixed vertical hit marker ("момент вступления") -->
    <div
      class="pointer-events-none absolute inset-y-0 w-0.5 bg-amber"
      :style="{ left: `${hitLinePercent}%` }"
    >
      <div class="font-mono-tabular -translate-x-1/2 rounded-b bg-amber px-1.5 py-0.5 text-[10px] font-bold text-canvas">
        REC
      </div>
    </div>

    <!-- Countdown Pill -->
    <div
      v-if="countdownLeft !== null"
      class="font-mono-tabular absolute top-2 right-3 rounded bg-record px-2.5 py-1 text-xs font-bold text-ink"
    >
      Старт через {{ countdownLeft }}...
    </div>
  </div>
</template>
