<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import type { ActorDTO, CharacterDTO, CueDTO } from '../../api/client';
import { STUDIO_PALETTE, formatCentisecondsTimecode } from '../../utils/studioConstants';
import { buildPrefixMaxEnd, filterVisibleCues, findActiveCue } from '../../utils/timelineMath';

export type FullscreenTimelineMode = 'actors' | 'characters';

interface TimelineLane {
  id: string;
  label: string;
  color: string;
  cues: CueDTO[];
  prefixMaxEnd: number[];
}

const LANE_HEIGHT = 26;
const BLOCK_PAD_Y = 4;
const BLOCK_RADIUS = 2.5;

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

function buildLane(id: string, label: string, color: string, laneCues: CueDTO[]): TimelineLane {
  return {
    id,
    label,
    color,
    cues: laneCues,
    prefixMaxEnd: buildPrefixMaxEnd(laneCues),
  };
}

const sortedCues = computed(() => [...props.cues].sort((a, b) => a.start_ms - b.start_ms));

const lanes = computed<TimelineLane[]>(() => {
  const cues = sortedCues.value;

  if (props.mode === 'actors') {
    const charToActor = new Map<string, string>();
    for (const ch of props.characters) {
      charToActor.set(ch.id, ch.actor_id || '');
    }

    const byActor = new Map<string, CueDTO[]>();
    const unassigned: CueDTO[] = [];
    const actorIds = new Set(props.actors.map((a) => a.id));

    for (const cue of cues) {
      const actorId = charToActor.get(cue.character_id || '') || '';
      if (!actorId || !actorIds.has(actorId)) {
        unassigned.push(cue);
        continue;
      }
      const list = byActor.get(actorId);
      if (list) {
        list.push(cue);
      } else {
        byActor.set(actorId, [cue]);
      }
    }

    const result: TimelineLane[] = [];
    const hasCues = cues.length > 0;
    props.actors.forEach((actor, idx) => {
      const laneCues = byActor.get(actor.id) || [];
      if (hasCues && laneCues.length === 0) return;
      result.push(
        buildLane(
          actor.id,
          actor.name,
          actor.color_hex || STUDIO_PALETTE[idx % STUDIO_PALETTE.length],
          laneCues
        )
      );
    });

    if (result.length === 0 && props.actors.length > 0) {
      props.actors.forEach((actor, idx) => {
        result.push(
          buildLane(
            actor.id,
            actor.name,
            actor.color_hex || STUDIO_PALETTE[idx % STUDIO_PALETTE.length],
            []
          )
        );
      });
    }

    if (unassigned.length > 0) {
      result.push(buildLane('__unassigned__', 'Без актёра', '#64748B', unassigned));
    }

    return result;
  }

  const byChar = new Map<string, CueDTO[]>();
  const unassigned: CueDTO[] = [];
  const charIds = new Set(props.characters.map((c) => c.id));

  for (const cue of cues) {
    const cid = cue.character_id || '';
    if (!cid || !charIds.has(cid)) {
      unassigned.push(cue);
      continue;
    }
    const list = byChar.get(cid);
    if (list) {
      list.push(cue);
    } else {
      byChar.set(cid, [cue]);
    }
  }

  const result: TimelineLane[] = [];
  const hasCues = cues.length > 0;
  props.characters.forEach((ch, idx) => {
    const laneCues = byChar.get(ch.id) || [];
    if (hasCues && laneCues.length === 0) return;
    result.push(
      buildLane(
        ch.id,
        ch.name,
        ch.color_hex || STUDIO_PALETTE[idx % STUDIO_PALETTE.length],
        laneCues
      )
    );
  });

  if (result.length === 0 && props.characters.length > 0) {
    props.characters.forEach((ch, idx) => {
      result.push(
        buildLane(
          ch.id,
          ch.name,
          ch.color_hex || STUDIO_PALETTE[idx % STUDIO_PALETTE.length],
          []
        )
      );
    });
  }

  if (unassigned.length > 0) {
    result.push(buildLane('__unassigned__', 'Без персонажа', '#64748B', unassigned));
  }

  return result;
});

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

const loopCue = computed(() =>
  props.loopCueId ? props.cues.find((c) => c.id === props.loopCueId) || null : null
);

function findCueInLane(laneIdx: number, sec: number): CueDTO | null {
  const lane = lanes.value[laneIdx];
  if (!lane || !lane.cues.length) return null;
  const timeMs = sec * 1000;
  const exact = findActiveCue(lane.cues, timeMs, lane.prefixMaxEnd);
  if (exact) return exact;

  const tolMs = (4 / Math.max(100, surfaceWidth.value)) * safeDuration.value * 1000;
  const near = filterVisibleCues(lane.cues, Math.max(0, timeMs - tolMs), timeMs + tolMs);
  if (!near.length) return null;

  let best = near[0];
  let bestDist = Infinity;
  for (const cue of near) {
    const dist =
      timeMs < cue.start_ms ? cue.start_ms - timeMs : timeMs > cue.end_ms ? timeMs - cue.end_ms : 0;
    if (dist < bestDist) {
      bestDist = dist;
      best = cue;
    }
  }
  return best;
}

const hoverCueInfo = computed(() => {
  if (localHoverSec.value === null || localHoverLaneIdx.value === null) return null;
  const lane = lanes.value[localHoverLaneIdx.value];
  const cue = findCueInLane(localHoverLaneIdx.value, localHoverSec.value);
  if (!lane || !cue) return null;
  return { laneLabel: lane.label, cueText: cue.text };
});

function drawRoundedRect(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  radius: number
): void {
  const r = Math.min(radius, w / 2, h / 2);
  ctx.beginPath();
  ctx.moveTo(x + r, y);
  ctx.lineTo(x + w - r, y);
  ctx.quadraticCurveTo(x + w, y, x + w, y + r);
  ctx.lineTo(x + w, y + h - r);
  ctx.quadraticCurveTo(x + w, y + h, x + w - r, y + h);
  ctx.lineTo(x + r, y + h);
  ctx.quadraticCurveTo(x, y + h, x, y + h - r);
  ctx.lineTo(x, y + r);
  ctx.quadraticCurveTo(x, y, x + r, y);
  ctx.closePath();
}

function drawLanes(): void {
  const canvas = canvasRef.value;
  if (!canvas) return;
  const w = surfaceWidth.value || canvas.clientWidth;
  const h = totalHeight.value;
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

  const laneList = lanes.value;
  const dur = safeDuration.value;

  for (let i = 0; i < laneList.length; i++) {
    const y = i * LANE_HEIGHT;
    ctx.fillStyle = i % 2 === 0 ? '#0B0E14' : '#090C11';
    ctx.fillRect(0, y, w, LANE_HEIGHT);

    ctx.strokeStyle = '#1A1F2B';
    ctx.lineWidth = 1;
    ctx.beginPath();
    ctx.moveTo(0, y + LANE_HEIGHT - 0.5);
    ctx.lineTo(w, y + LANE_HEIGHT - 0.5);
    ctx.stroke();
  }

  if (loopCue.value) {
    const lx1 = Math.max(0, (loopCue.value.start_ms / 1000 / dur) * w);
    const lx2 = Math.min(w, (loopCue.value.end_ms / 1000 / dur) * w);
    const lw = Math.max(2, lx2 - lx1);
    ctx.fillStyle = 'rgba(20, 184, 166, 0.14)';
    ctx.fillRect(lx1, 0, lw, h);
    ctx.fillStyle = 'rgba(20, 184, 166, 0.55)';
    ctx.fillRect(lx1, 0, 1, h);
    ctx.fillRect(Math.max(lx1, lx1 + lw - 1), 0, 1, h);
  }

  const blockH = LANE_HEIGHT - BLOCK_PAD_Y * 2;
  const selId = props.selectedCueId;

  for (let i = 0; i < laneList.length; i++) {
    const lane = laneList[i];
    const y = i * LANE_HEIGHT + BLOCK_PAD_Y;

    for (const cue of lane.cues) {
      const x = Math.max(0, Math.min(Math.max(0, w - 3), (cue.start_ms / 1000 / dur) * w));
      const rawW = ((cue.end_ms - cue.start_ms) / 1000 / dur) * w;
      const bw = Math.max(3, Math.min(w - x, rawW));
      const isSelected = cue.id === selId;

      ctx.globalAlpha = isSelected ? 0.92 : 0.72;
      ctx.fillStyle = lane.color;
      drawRoundedRect(ctx, x, y, bw, blockH, BLOCK_RADIUS);
      ctx.fill();

      ctx.globalAlpha = 1;
      ctx.strokeStyle = isSelected ? '#FFFFFF' : lane.color;
      ctx.lineWidth = 1;
      drawRoundedRect(ctx, x + 0.5, y + 0.5, Math.max(1, bw - 1), Math.max(1, blockH - 1), BLOCK_RADIUS);
      ctx.stroke();
    }
  }
  ctx.globalAlpha = 1;
}

function scheduleDraw(): void {
  if (rafPending) return;
  rafPending = true;
  requestAnimationFrame(() => {
    rafPending = false;
    drawLanes();
  });
}

watch(
  [lanes, () => props.selectedCueId, () => props.loopCueId, safeDuration, surfaceWidth],
  () => {
    scheduleDraw();
  }
);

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
    const hit = findCueInLane(laneIdx ?? pointerDownLaneIdx, sec);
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
          :class="mode === 'characters' ? 'bg-overlay-active font-semibold text-amber' : 'text-ink-muted hover:text-ink'"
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
      <div v-if="!lanes.length" class="px-3 py-4 text-center text-xs text-ink-muted">
        Нет реплик для отображения.
      </div>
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
              <span
                class="h-1.5 w-1.5 shrink-0 rounded-full"
                :style="{ backgroundColor: lane.color }"
              />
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
