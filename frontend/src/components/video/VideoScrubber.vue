<script setup lang="ts">
import { computed, ref } from 'vue';
import type { CharacterDTO, CueDTO } from '../../api/client';
import { formatFullTimecode } from '../../utils/studioConstants';

const props = defineProps<{
  currentTimeSec: number;
  durationSec: number;
  cues: CueDTO[];
  characters: CharacterDTO[];
  selectedCueId: string | null;
  loopCueId: string | null;
}>();

const emit = defineEmits<{
  (e: 'seek', sec: number): void;
  (e: 'select-cue', cue: CueDTO): void;
}>();

const trackEl = ref<HTMLElement | null>(null);
const hoverSec = ref<number | null>(null);
const hoverPct = ref(0);
const isDragging = ref(false);

const charColorMap = computed(() => {
  const m = new Map<string, string>();
  for (const c of props.characters) {
    m.set(c.id, c.color_hex || '#F59E0B');
  }
  return m;
});

const safeDuration = computed(() => Math.max(1, props.durationSec || 60));

const progressPct = computed(() =>
  Math.max(0, Math.min(100, (props.currentTimeSec / safeDuration.value) * 100))
);

const loopCue = computed(() =>
  props.loopCueId ? props.cues.find((c) => c.id === props.loopCueId) || null : null
);

function pointerToSec(e: PointerEvent | MouseEvent): { sec: number; pct: number } {
  const rect = trackEl.value?.getBoundingClientRect();
  if (!rect || rect.width <= 0) return { sec: 0, pct: 0 };
  const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
  return { sec: ratio * safeDuration.value, pct: ratio * 100 };
}

function onPointerDown(e: PointerEvent): void {
  isDragging.value = true;
  (e.currentTarget as HTMLElement)?.setPointerCapture?.(e.pointerId);
  const { sec } = pointerToSec(e);
  emit('seek', sec);
}

function onPointerMove(e: PointerEvent): void {
  const { sec, pct } = pointerToSec(e);
  hoverSec.value = sec;
  hoverPct.value = pct;
  if (isDragging.value) {
    emit('seek', sec);
  }
}

function onPointerUp(e: PointerEvent): void {
  if (isDragging.value) {
    isDragging.value = false;
    (e.currentTarget as HTMLElement)?.releasePointerCapture?.(e.pointerId);
  }
}
</script>

<template>
  <div class="shrink-0 bg-[#0F1218] px-3 pt-2 pb-1">
    <div
      ref="trackEl"
      class="group relative h-5 cursor-pointer select-none flex items-center"
      @pointerdown="onPointerDown"
      @pointermove="onPointerMove"
      @pointerup="onPointerUp"
      @pointerleave="hoverSec = null"
    >
      <!-- Base rail -->
      <div class="relative h-2 w-full overflow-hidden rounded-full bg-hairline group-hover:h-2.5 transition-all">
        <!-- Loop region -->
        <div
          v-if="loopCue"
          class="absolute inset-y-0 bg-teal/30 border-x border-teal"
          :style="{
            left: `${(loopCue.start_ms / 1000 / safeDuration) * 100}%`,
            width: `${Math.max(0.5, ((loopCue.end_ms - loopCue.start_ms) / 1000 / safeDuration) * 100)}%`,
          }"
        />

        <!-- Cue markers along scrubber -->
        <button
          v-for="cue in cues"
          :key="cue.id"
          type="button"
          :title="`${formatFullTimecode(cue.start_ms)} · ${cue.text}`"
          class="absolute inset-y-0 opacity-75 hover:opacity-100"
          :class="cue.id === selectedCueId ? 'ring-1 ring-white z-10' : ''"
          :style="{
            left: `${Math.max(0, (cue.start_ms / 1000 / safeDuration) * 100)}%`,
            width: `${Math.max(0.35, ((cue.end_ms - cue.start_ms) / 1000 / safeDuration) * 100)}%`,
            backgroundColor: charColorMap.get(cue.character_id || '') || '#F59E0B',
          }"
          @pointerdown.stop
          @click.stop="emit('select-cue', cue)"
        />

        <!-- Playback progress overlay -->
        <div
          class="pointer-events-none absolute inset-y-0 left-0 bg-amber/85"
          :style="{ width: `${progressPct}%` }"
        />
      </div>

      <!-- Scrubber playhead knob -->
      <div
        class="pointer-events-none absolute top-1/2 h-3.5 w-3.5 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-canvas bg-amber shadow transition-transform group-hover:scale-110"
        :style="{ left: `${progressPct}%` }"
      />

      <!-- Hover tooltip -->
      <div
        v-if="hoverSec !== null"
        class="pointer-events-none absolute bottom-full z-30 mb-1 -translate-x-1/2 rounded border border-border-strong bg-surface px-1.5 py-0.5 font-mono-tabular text-[10px] text-ink shadow"
        :style="{ left: `${Math.max(4, Math.min(96, hoverPct))}%` }"
      >
        {{ formatFullTimecode(hoverSec * 1000) }}
      </div>
    </div>
  </div>
</template>
