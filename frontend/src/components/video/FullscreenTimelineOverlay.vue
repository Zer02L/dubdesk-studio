<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import type { ActorDTO, CharacterDTO, CueDTO } from '../../api/client';
import { formatCentisecondsTimecode } from '../../utils/studioConstants';
import {
  buildTimelineLanes,
  drawFullscreenTimelineLanes,
  findCueInLane,
  LANE_HEIGHT,
  type FullscreenTimelineMode,
  type TimelineLane,
} from './fullscreenTimelineRenderer';

export type { FullscreenTimelineMode };

const props = withDefaults(
  defineProps<{
    mode: FullscreenTimelineMode;
    currentTimeSec: number;
    durationSec: number;
    cues: CueDTO[];
    characters: CharacterDTO[];
    actors: ActorDTO[];
    selectedCueId: string | null;
    loopCueId: string | null;
    externalHoverSec?: number | null;
  }>(),
  {
    externalHoverSec: null,
  }
);

const emit = defineEmits<{
  (e: 'update:mode', mode: FullscreenTimelineMode): void;
  (e: 'seek', sec: number): void;
  (e: 'select-cue', cue: CueDTO): void;
  (e: 'drag-change', dragging: boolean): void;
}>();

const surfaceEl = ref<HTMLElement | null>(null);
const canvasRef = ref<HTMLCanvasElement | null>(null);
const surfaceWidth = ref(0);
const localHoverSec = ref<number | null>(null);
const localHoverLaneIdx = ref<number | null>(null);
const isDragging = ref(false);

let cachedRect: DOMRect | null = null;
let pointerDownX = 0;
let pointerDownLaneIdx = 0;
let pointerDragged = false;
let rafPending = false;
let resizeObs: ResizeObserver | null = null;

function refreshRect(): DOMRect | null {
  const rect = surfaceEl.value?.getBoundingClientRect() ?? null;
  cachedRect = rect;
  if (rect && rect.width > 0) {
    surfaceWidth.value = rect.width;
  }
  return rect;
}

function getRect(): DOMRect | null {
  return cachedRect ?? refreshRect();
}

function invalidateRect(): void {
  cachedRect = null;
}

const sortedCues = computed(() => [...props.cues].sort((a, b) => a.start_ms - b.start_ms));

const lanes = computed<TimelineLane[]>(() =>
  buildTimelineLanes(props.mode, sortedCues.value, props.actors, props.characters)
);

const totalHeight = computed(() => Math.max(LANE_HEIGHT, lanes.value.length * LANE_HEIGHT));
const safeDuration = computed(() => Math.max(0.1, props.durationSec || 60));

const effectiveHoverSec = computed(() => localHoverSec.value ?? props.externalHoverSec ?? null);
const headerTimecode = computed(() =>
  formatCentisecondsTimecode((effectiveHoverSec.value ?? props.currentTimeSec) * 1000)
);

const playheadX = computed(() => {
  const ratio = Math.max(0, Math.min(1, props.currentTimeSec / safeDuration.value));
  return ratio * surfaceWidth.value;
});

const hoverX = computed(() => {
  if (effectiveHoverSec.value === null) return 0;
  const ratio = Math.max(0, Math.min(1, effectiveHoverSec.value / safeDuration.value));
  return ratio * surfaceWidth.value;
});

const loopCue = computed(() => (props.loopCueId ? props.cues.find((c) => c.id === props.loopCueId) || null : null));

const hoverCueInfo = computed(() => {
  if (localHoverSec.value === null || localHoverLaneIdx.value === null) return null;
  const lane = lanes.value[localHoverLaneIdx.value];
  const cue = findCueInLane(lane, localHoverSec.value, surfaceWidth.value, safeDuration.value);
  if (!lane || !cue) return null;
  return { laneLabel: lane.label, cueText: cue.text };
});

function scheduleDraw(): void {
  if (rafPending) return;
  rafPending = true;
  requestAnimationFrame(() => {
    rafPending = false;
    if (!canvasRef.value) return;
    drawFullscreenTimelineLanes(canvasRef.value, {
      lanes: lanes.value,
      surfaceWidth: surfaceWidth.value,
      totalHeight: totalHeight.value,
      safeDuration: safeDuration.value,
      loopCue: loopCue.value,
      selectedCueId: props.selectedCueId,
    });
  });
}

watch([lanes, () => props.selectedCueId, () => props.loopCueId, safeDuration, surfaceWidth], () => {
  scheduleDraw();
});

onMounted(() => {
  refreshRect();
  if (surfaceEl.value) {
    surfaceWidth.value = surfaceEl.value.clientWidth || surfaceWidth.value;
    if (typeof ResizeObserver !== 'undefined') {
      resizeObs = new ResizeObserver(() => {
        invalidateRect();
        if (surfaceEl.value) {
          surfaceWidth.value = surfaceEl.value.clientWidth || surfaceWidth.value;
        }
        scheduleDraw();
      });
      resizeObs.observe(surfaceEl.value);
    }
  }
  window.addEventListener('resize', invalidateRect);
  scheduleDraw();
});

onBeforeUnmount(() => {
  resizeObs?.disconnect();
  window.removeEventListener('resize', invalidateRect);
});

function pointerToPosition(e: PointerEvent): { sec: number; laneIdx: number } {
  const rect = getRect();
  if (!rect || rect.width <= 0) return { sec: 0, laneIdx: 0 };
  const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
  const rawLane = Math.floor((e.clientY - rect.top) / LANE_HEIGHT);
  const maxLane = Math.max(0, lanes.value.length - 1);
  return {
    sec: ratio * safeDuration.value,
    laneIdx: Math.max(0, Math.min(maxLane, rawLane)),
  };
}

function onPointerDown(e: PointerEvent): void {
  refreshRect();
  isDragging.value = true;
  emit('drag-change', true);
  pointerDownX = e.clientX;
  pointerDragged = false;
  (e.currentTarget as HTMLElement)?.setPointerCapture?.(e.pointerId);
  const { sec, laneIdx } = pointerToPosition(e);
  pointerDownLaneIdx = laneIdx;
  localHoverSec.value = sec;
  localHoverLaneIdx.value = laneIdx;
  emit('seek', sec);
}

function onPointerMove(e: PointerEvent): void {
  if (isDragging.value && Math.abs(e.clientX - pointerDownX) > 3) {
    pointerDragged = true;
  }
  const { sec, laneIdx } = pointerToPosition(e);
  localHoverSec.value = sec;
  localHoverLaneIdx.value = laneIdx;
  if (isDragging.value) {
    emit('seek', sec);
  }
}

function onPointerUp(e: PointerEvent): void {
  if (!isDragging.value) return;
  isDragging.value = false;
  emit('drag-change', false);
  const target = e.currentTarget as HTMLElement | null;
  if (target?.hasPointerCapture?.(e.pointerId)) {
    target.releasePointerCapture(e.pointerId);
  }
  if (!pointerDragged) {
    const { sec, laneIdx } = pointerToPosition(e);
    const hit = findCueInLane(lanes.value[laneIdx ?? pointerDownLaneIdx], sec, surfaceWidth.value, safeDuration.value);
    if (hit) {
      emit('select-cue', hit);
    }
  }
}

function onPointerCancel(e: PointerEvent): void {
  if (!isDragging.value) return;
  isDragging.value = false;
  emit('drag-change', false);
  const target = e.currentTarget as HTMLElement | null;
  if (target?.hasPointerCapture?.(e.pointerId)) {
    target.releasePointerCapture(e.pointerId);
  }
}

function onPointerLeave(): void {
  if (!isDragging.value) {
    localHoverSec.value = null;
    localHoverLaneIdx.value = null;
  }
}
</script>

<template>
  <div
    data-testid="fullscreen-timeline-overlay"
    class="absolute bottom-full inset-x-0 z-40 border-t border-hairline/90 bg-overlay-surface/95 px-2.5 pt-2 pb-2 shadow-2xl backdrop-blur-md sm:px-3"
  >
    <!-- Header row -->
    <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
      <div class="flex min-w-0 items-center gap-2 sm:gap-2.5">
        <span class="shrink-0 text-xs font-medium text-ink-muted">
          {{ mode === 'actors' ? `Таймлайн актёров (${lanes.length})` : `Таймлайн персонажей (${lanes.length})` }}
        </span>
        <button
          v-if="mode === 'actors' && lanes.length === 1 && lanes[0]?.id === '__unassigned__'"
          type="button"
          data-testid="fullscreen-switch-to-characters"
          class="shrink-0 rounded border border-amber/40 bg-overlay-well px-2 py-0.5 text-[11px] font-medium text-amber hover:border-amber"
          @click="emit('update:mode', 'characters')"
        >
          Показать персонажей
        </button>
        <span
          data-testid="fullscreen-timeline-timecode"
          class="shrink-0 rounded-md border border-hairline bg-overlay-well px-2.5 py-0.5 font-mono-tabular text-xs font-semibold text-amber"
        >
          {{ headerTimecode }}
        </span>
        <span v-if="hoverCueInfo" class="hidden min-w-0 truncate text-[11px] text-ink-muted md:inline">
          {{ hoverCueInfo.laneLabel }} · {{ hoverCueInfo.cueText }}
        </span>
      </div>

      <div
        role="group"
        aria-label="Группировка таймлайна"
        class="inline-flex shrink-0 items-center rounded-md border border-hairline bg-overlay-bar p-0.5 text-[11px]"
      >
        <button
          type="button"
          class="rounded px-2.5 py-0.5 transition-colors"
          :class="mode === 'actors' ? 'bg-overlay-active font-semibold text-amber' : 'text-ink-muted hover:text-ink'"
          @click="emit('update:mode', 'actors')"
        >
          По актёрам
        </button>
        <button
          type="button"
          class="rounded px-2.5 py-0.5 transition-colors"
          :class="
            mode === 'characters' ? 'bg-overlay-active font-semibold text-amber' : 'text-ink-muted hover:text-ink'
          "
          @click="emit('update:mode', 'characters')"
        >
          По персонажам
        </button>
      </div>
    </div>

    <!-- Scrollable multi-lane timeline canvas -->
    <div
      class="max-h-[224px] overflow-y-auto overflow-x-hidden rounded-md border border-hairline bg-canvas-deep"
      @scroll="invalidateRect"
    >
      <div v-if="!lanes.length" class="px-3 py-4 text-center text-xs text-ink-muted">Нет реплик для отображения.</div>
      <div
        v-else
        ref="surfaceEl"
        class="relative cursor-pointer select-none"
        :style="{ height: `${totalHeight}px` }"
        @pointerenter="refreshRect"
        @pointerdown="onPointerDown"
        @pointermove="onPointerMove"
        @pointerup="onPointerUp"
        @pointercancel="onPointerCancel"
        @pointerleave="onPointerLeave"
      >
        <canvas ref="canvasRef" class="block h-full w-full" aria-hidden="true" />

        <!-- Subtle left contrast scrim for lane labels -->
        <div
          class="pointer-events-none absolute inset-y-0 left-0 w-28 bg-gradient-to-r from-canvas-deep/70 via-canvas-deep/35 to-transparent"
        />

        <!-- Floating lane pills -->
        <div class="pointer-events-none absolute inset-0">
          <div
            v-for="lane in lanes"
            :key="lane.id"
            class="flex items-center px-1.5"
            :style="{ height: `${LANE_HEIGHT}px` }"
          >
            <span
              class="inline-flex max-w-[140px] items-center gap-1.5 rounded bg-overlay-pill/90 px-1.5 py-0.5 text-[10px] font-medium text-ink ring-1 ring-white/10"
            >
              <span class="h-1.5 w-1.5 shrink-0 rounded-full" :style="{ backgroundColor: lane.color }" />
              <span class="truncate">{{ lane.label }}</span>
            </span>
          </div>
        </div>

        <!-- Hover crosshair line -->
        <div
          v-if="effectiveHoverSec !== null"
          class="pointer-events-none absolute inset-y-0 left-0 w-px bg-white/45 will-change-transform"
          :style="{ transform: `translate3d(${hoverX}px, 0, 0)` }"
        />

        <!-- Current playhead -->
        <div
          class="pointer-events-none absolute inset-y-0 left-0 w-[2px] bg-amber shadow-[0_0_8px_rgba(245,158,11,0.5)] will-change-transform"
          :style="{ transform: `translate3d(${playheadX}px, 0, 0)` }"
        />
      </div>
    </div>
  </div>
</template>
