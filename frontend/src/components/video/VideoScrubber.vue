<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import type { CharacterDTO, CueDTO } from '../../api/client';
import { formatFullTimecode } from '../../utils/studioConstants';
import { buildPrefixMaxEnd, filterVisibleCues, findActiveCue } from '../../utils/timelineMath';

const props = withDefaults(
  defineProps<{
    currentTimeSec: number;
    durationSec: number;
    cues: CueDTO[];
    characters: CharacterDTO[];
    selectedCueId: string | null;
    loopCueId: string | null;
    suppressTooltip?: boolean;
  }>(),
  {
    suppressTooltip: false,
  }
);

const emit = defineEmits<{
  (e: 'seek', sec: number): void;
  (e: 'select-cue', cue: CueDTO): void;
  (e: 'hover-change', sec: number | null): void;
}>();

const trackEl = ref<HTMLElement | null>(null);
const markersCanvasRef = ref<HTMLCanvasElement | null>(null);
const trackWidth = ref(0);
const hoverSec = ref<number | null>(null);
const hoverPct = ref(0);
const isDragging = ref(false);

let cachedTrackRect: DOMRect | null = null;
let pointerDownX = 0;
let pointerDragged = false;
let markersRafPending = false;
let resizeObs: ResizeObserver | null = null;

function refreshTrackRect(): DOMRect | null {
  const rect = trackEl.value?.getBoundingClientRect() ?? null;
  cachedTrackRect = rect;
  if (rect && rect.width > 0) {
    trackWidth.value = rect.width;
  }
  return rect;
}

function getTrackRect(): DOMRect | null {
  return cachedTrackRect ?? refreshTrackRect();
}

function invalidateTrackRect(): void {
  cachedTrackRect = null;
}

const charColorMap = computed(() => {
  const m = new Map<string, string>();
  for (const c of props.characters) {
    m.set(c.id, c.color_hex || '#F59E0B');
  }
  return m;
});

const safeDuration = computed(() => Math.max(0.1, props.durationSec || 60));

const progressRatio = computed(() => Math.max(0, Math.min(1, props.currentTimeSec / safeDuration.value)));

const knobTranslatePx = computed(() => progressRatio.value * trackWidth.value);

const hoverTranslatePx = computed(() => {
  if (trackWidth.value <= 0) return 0;
  const raw = (hoverPct.value / 100) * trackWidth.value;
  return Math.max(16, Math.min(Math.max(16, trackWidth.value - 16), raw));
});

const sortedCues = computed(() => [...props.cues].sort((a, b) => a.start_ms - b.start_ms));
const prefixMaxEnd = computed(() => buildPrefixMaxEnd(sortedCues.value));

const loopCue = computed(() => (props.loopCueId ? props.cues.find((c) => c.id === props.loopCueId) || null : null));

function findCueAtSec(sec: number): CueDTO | null {
  const timeMs = sec * 1000;
  const exact = findActiveCue(sortedCues.value, timeMs, prefixMaxEnd.value);
  if (exact) return exact;

  const tolMs = (4 / Math.max(100, trackWidth.value)) * safeDuration.value * 1000;
  const near = filterVisibleCues(sortedCues.value, Math.max(0, timeMs - tolMs), timeMs + tolMs);
  if (!near.length) return null;

  let best: CueDTO = near[0];
  let bestDist = Infinity;
  for (const cue of near) {
    const dist = timeMs < cue.start_ms ? cue.start_ms - timeMs : timeMs > cue.end_ms ? timeMs - cue.end_ms : 0;
    if (dist < bestDist) {
      bestDist = dist;
      best = cue;
    }
  }
  return best;
}

const hoverCue = computed(() => (hoverSec.value === null ? null : findCueAtSec(hoverSec.value)));

const scrubberAriaLabel = computed(() => {
  if (hoverCue.value) {
    return `Шкала видео: ${formatFullTimecode(hoverCue.value.start_ms)} · ${hoverCue.value.text}`;
  }
  return `Шкала видео: ${formatFullTimecode(props.currentTimeSec * 1000)}`;
});

function drawMarkers(): void {
  const canvas = markersCanvasRef.value;
  if (!canvas) return;
  const w = trackWidth.value || canvas.clientWidth;
  const h = canvas.clientHeight || 10;
  if (w <= 0 || h <= 0) return;

  const dpr = window.devicePixelRatio || 1;
  const targetW = Math.round(w * dpr);
  const targetH = Math.round(h * dpr);
  if (canvas.width !== targetW || canvas.height !== targetH) {
    canvas.width = targetW;
    canvas.height = targetH;
  }

  const ctx = canvas.getContext('2d');
  if (!ctx) return;
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.clearRect(0, 0, w, h);

  const dur = safeDuration.value;
  const colors = charColorMap.value;
  const selId = props.selectedCueId;
  let selectedCue: CueDTO | null = null;

  ctx.globalAlpha = 0.75;
  for (const cue of props.cues) {
    if (cue.id === selId) {
      selectedCue = cue;
      continue;
    }
    const x = Math.max(0, (cue.start_ms / 1000 / dur) * w);
    const mw = Math.max(2, ((cue.end_ms - cue.start_ms) / 1000 / dur) * w);
    ctx.fillStyle = colors.get(cue.character_id || '') || '#F59E0B';
    ctx.fillRect(x, 0, mw, h);
  }

  if (selectedCue) {
    const x = Math.max(0, (selectedCue.start_ms / 1000 / dur) * w);
    const mw = Math.max(2, ((selectedCue.end_ms - selectedCue.start_ms) / 1000 / dur) * w);
    ctx.globalAlpha = 1;
    ctx.fillStyle = colors.get(selectedCue.character_id || '') || '#F59E0B';
    ctx.fillRect(x, 0, mw, h);
    ctx.strokeStyle = '#FFFFFF';
    ctx.lineWidth = 1;
    ctx.strokeRect(x + 0.5, 0.5, Math.max(1, mw - 1), Math.max(1, h - 1));
  }
  ctx.globalAlpha = 1;
}

function scheduleDrawMarkers(): void {
  if (markersRafPending) return;
  markersRafPending = true;
  requestAnimationFrame(() => {
    markersRafPending = false;
    drawMarkers();
  });
}

watch([() => props.cues, () => props.characters, () => props.selectedCueId, safeDuration, trackWidth], () => {
  scheduleDrawMarkers();
});

onMounted(() => {
  refreshTrackRect();
  if (trackEl.value) {
    trackWidth.value = trackEl.value.clientWidth || trackWidth.value;
    if (typeof ResizeObserver !== 'undefined') {
      resizeObs = new ResizeObserver(() => {
        invalidateTrackRect();
        if (trackEl.value) {
          trackWidth.value = trackEl.value.clientWidth || trackWidth.value;
        }
        scheduleDrawMarkers();
      });
      resizeObs.observe(trackEl.value);
    }
  }
  window.addEventListener('resize', invalidateTrackRect);
  scheduleDrawMarkers();
});

onBeforeUnmount(() => {
  resizeObs?.disconnect();
  window.removeEventListener('resize', invalidateTrackRect);
});

function pointerToSec(e: PointerEvent | MouseEvent): { sec: number; pct: number } {
  const rect = getTrackRect();
  if (!rect || rect.width <= 0) return { sec: 0, pct: 0 };
  const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
  return { sec: ratio * safeDuration.value, pct: ratio * 100 };
}

function onPointerDown(e: PointerEvent): void {
  refreshTrackRect();
  isDragging.value = true;
  pointerDownX = e.clientX;
  pointerDragged = false;
  (e.currentTarget as HTMLElement)?.setPointerCapture?.(e.pointerId);
  const { sec } = pointerToSec(e);
  emit('seek', sec);
}

function onPointerMove(e: PointerEvent): void {
  if (isDragging.value && Math.abs(e.clientX - pointerDownX) > 3) {
    pointerDragged = true;
  }
  const { sec, pct } = pointerToSec(e);
  hoverSec.value = sec;
  hoverPct.value = pct;
  emit('hover-change', sec);
  if (isDragging.value) {
    emit('seek', sec);
  }
}

function onPointerUp(e: PointerEvent): void {
  if (isDragging.value) {
    isDragging.value = false;
    (e.currentTarget as HTMLElement)?.releasePointerCapture?.(e.pointerId);
    if (!pointerDragged) {
      const { sec } = pointerToSec(e);
      const hit = findCueAtSec(sec);
      if (hit) {
        emit('select-cue', hit);
      }
    }
  }
}
</script>

<template>
  <div class="shrink-0 bg-scrubber/80 px-3 pt-2 pb-1 backdrop-blur-md">
    <div
      ref="trackEl"
      :aria-label="scrubberAriaLabel"
      class="group relative flex h-7 cursor-pointer items-center select-none sm:h-5"
      @pointerenter="refreshTrackRect"
      @pointerdown="onPointerDown"
      @pointermove="onPointerMove"
      @pointerup="onPointerUp"
      @pointerleave="
        hoverSec = null;
        emit('hover-change', null);
      "
    >
      <!-- Base rail -->
      <div
        class="relative h-2 w-full origin-center overflow-hidden rounded-full bg-hairline transition-transform group-hover:scale-y-125"
      >
        <!-- Loop region -->
        <div
          v-if="loopCue"
          class="absolute inset-y-0 bg-teal/30 border-x border-teal"
          :style="{
            left: `${(loopCue.start_ms / 1000 / safeDuration) * 100}%`,
            width: `${Math.max(0.5, ((loopCue.end_ms - loopCue.start_ms) / 1000 / safeDuration) * 100)}%`,
          }"
        />

        <!-- Cue markers along scrubber rendered to a static cached canvas -->
        <canvas ref="markersCanvasRef" class="pointer-events-none absolute inset-0 h-full w-full" aria-hidden="true" />

        <!-- Playback progress overlay (compositor-only transform) -->
        <div
          class="pointer-events-none absolute inset-0 origin-left bg-amber/85 will-change-transform"
          :style="{ transform: `scaleX(${progressRatio})` }"
        />
      </div>

      <!-- Scrubber playhead knob (compositor-only translate3d) -->
      <div
        class="pointer-events-none absolute top-1/2 left-0 will-change-transform"
        :style="{ transform: `translate3d(${knobTranslatePx}px, -50%, 0)` }"
      >
        <div
          class="h-3.5 w-3.5 -translate-x-1/2 rounded-full border-2 border-canvas bg-amber shadow transition-transform group-hover:scale-110"
        />
      </div>

      <!-- Hover tooltip -->
      <div
        v-if="hoverSec !== null && !suppressTooltip"
        class="pointer-events-none absolute bottom-full left-0 z-30 mb-1 will-change-transform"
        :style="{ transform: `translate3d(${hoverTranslatePx}px, 0, 0)` }"
      >
        <div
          class="max-w-64 -translate-x-1/2 truncate rounded border border-border-strong bg-surface px-1.5 py-0.5 font-mono-tabular text-[10px] text-ink shadow"
        >
          {{ formatFullTimecode(hoverSec * 1000) }}<template v-if="hoverCue"> · {{ hoverCue.text }}</template>
        </div>
      </div>
    </div>
  </div>
</template>
