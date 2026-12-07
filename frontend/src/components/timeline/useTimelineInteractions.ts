import { onBeforeUnmount, onMounted, ref, type ComputedRef, type Ref } from 'vue';
import type { CueDTO } from '../../api/client';
import {
  getTimelineLabelWidth,
  hitTestTimelineCue,
  TIMELINE_LAYOUT,
  type TimelineDragAction,
  type TimelineLane,
  type TimelineMode,
} from './timelineRenderer';

interface UseTimelineInteractionsOptions {
  canvasRef: Ref<HTMLCanvasElement | null>;
  containerRef: Ref<HTMLDivElement | null>;
  mode: Ref<TimelineMode>;
  lanes: ComputedRef<TimelineLane[]>;
  sortedCues: ComputedRef<CueDTO[]>;
  charToActor: ComputedRef<Map<string, string>>;
  hasSnapshot: () => boolean;
  getDurationSec: () => number;
  getZoomPxPerSec: () => number;
  setZoomPxPerSec: (v: number) => void;
  getScrollStartSec: () => number;
  setScrollStartSec: (v: number) => void;
  onSelectCue: (cueId: string) => void;
  onUpdateCueTiming: (cueId: string, startMs: number, endMs: number) => Promise<void>;
  onToggleLaneMute: (lane: TimelineLane) => void;
  onSeek: (sec: number) => void;
  scheduleDraw: () => void;
}

/**
 * Manages cached Canvas DOMRect measurement, pointer capture drag/resize/scrub, and wheel zoom/scroll.
 */
export function useTimelineInteractions(opts: UseTimelineInteractionsOptions) {
  const cursorStyle = ref('crosshair');

  let dragState: TimelineDragAction | null = null;
  let pointerDownX = 0;
  let pointerDragged = false;
  let cachedCanvasRect: DOMRect | null = null;
  let resizeObs: ResizeObserver | null = null;

  function refreshCanvasRect(): DOMRect | null {
    cachedCanvasRect = opts.canvasRef.value?.getBoundingClientRect() ?? null;
    return cachedCanvasRect;
  }

  function getCanvasRect(): DOMRect | null {
    return cachedCanvasRect ?? refreshCanvasRect();
  }

  function invalidateCanvasRect(): void {
    cachedCanvasRect = null;
  }

  function getLabelWidth(providedRect?: DOMRect): number {
    const w =
      providedRect?.width ||
      opts.canvasRef.value?.clientWidth ||
      opts.containerRef.value?.clientWidth ||
      800;
    return getTimelineLabelWidth(w);
  }

  function hitTestEvent(e: MouseEvent, providedRect?: DOMRect) {
    if (!opts.canvasRef.value) return null;
    const rect = providedRect ?? getCanvasRect();
    if (!rect) return null;
    return hitTestTimelineCue(e.clientX - rect.left, e.clientY - rect.top, {
      mode: opts.mode.value,
      lanes: opts.lanes.value,
      sortedCues: opts.sortedCues.value,
      charToActor: opts.charToActor.value,
      hasSnapshot: opts.hasSnapshot(),
      zoomPxPerSec: opts.getZoomPxPerSec(),
      scrollStartSec: opts.getScrollStartSec(),
      laneLabelWidth: getLabelWidth(rect),
    });
  }

  function handlePointerDown(e: PointerEvent): void {
    const canvas = opts.canvasRef.value;
    if (!canvas) return;
    const rect = refreshCanvasRect();
    if (!rect) return;
    const x = e.clientX - rect.left;
    const y = e.clientY - rect.top;
    const { rulerHeight, laneHeight } = TIMELINE_LAYOUT;
    const labelW = getLabelWidth(rect);

    // Toggle Mute on left header click
    if (x < labelW && y >= rulerHeight) {
      const laneIdx = Math.floor((y - rulerHeight) / laneHeight);
      const ln = opts.lanes.value[laneIdx];
      if (ln && (ln.kind === 'char' || ln.kind === 'audio')) {
        opts.onToggleLaneMute(ln);
      }
      return;
    }

    pointerDownX = e.clientX;
    pointerDragged = false;
    canvas.setPointerCapture(e.pointerId);

    const hit = hitTestEvent(e, rect);
    if (hit && y >= rulerHeight) {
      opts.onSelectCue(hit.cue.id);
      const kind =
        hit.zone === 'left'
          ? 'cue-resize-left'
          : hit.zone === 'right'
            ? 'cue-resize-right'
            : 'cue-move';
      dragState = {
        kind,
        cueId: hit.cue.id,
        origStartMs: hit.cue.start_ms,
        origEndMs: hit.cue.end_ms,
        downSec: hit.sec,
        curStartMs: hit.cue.start_ms,
        curEndMs: hit.cue.end_ms,
      };
      opts.scheduleDraw();
      return;
    }

    const sec = Math.max(
      0,
      Math.min(opts.getDurationSec(), opts.getScrollStartSec() + (x - labelW) / opts.getZoomPxPerSec())
    );
    dragState = { kind: 'scrub' };
    opts.onSeek(sec);
  }

  function handlePointerMove(e: PointerEvent): void {
    const canvas = opts.canvasRef.value;
    if (!canvas) return;
    const rect = getCanvasRect();
    if (!rect) return;
    const x = e.clientX - rect.left;
    const labelW = getLabelWidth(rect);

    if (!dragState) {
      const hit = hitTestEvent(e, rect);
      if (hit) {
        cursorStyle.value = hit.zone === 'body' ? 'grab' : 'ew-resize';
      } else {
        cursorStyle.value = x < labelW ? 'pointer' : 'crosshair';
      }
      return;
    }

    if (Math.abs(e.clientX - pointerDownX) > 3) {
      pointerDragged = true;
    }

    const sec = Math.max(
      0,
      Math.min(opts.getDurationSec(), opts.getScrollStartSec() + (x - labelW) / opts.getZoomPxPerSec())
    );
    if (dragState.kind === 'scrub') {
      opts.onSeek(sec);
      return;
    }

    const deltaMs = Math.round((sec - dragState.downSec) * 1000);
    const dur = Math.max(150, dragState.origEndMs - dragState.origStartMs);
    if (dragState.kind === 'cue-move') {
      dragState.curStartMs = Math.max(0, dragState.origStartMs + deltaMs);
      dragState.curEndMs = dragState.curStartMs + dur;
    } else if (dragState.kind === 'cue-resize-left') {
      dragState.curStartMs = Math.max(0, Math.min(dragState.origEndMs - 150, dragState.origStartMs + deltaMs));
    } else if (dragState.kind === 'cue-resize-right') {
      dragState.curEndMs = Math.max(dragState.origStartMs + 150, dragState.origEndMs + deltaMs);
    }
    opts.scheduleDraw();
  }

  async function handlePointerUp(e: PointerEvent): Promise<void> {
    const canvas = opts.canvasRef.value;
    if (!dragState) return;
    const finalState = dragState;
    dragState = null;
    if (canvas?.hasPointerCapture(e.pointerId)) {
      canvas.releasePointerCapture(e.pointerId);
    }

    if (finalState.kind !== 'scrub') {
      if (
        pointerDragged &&
        (finalState.curStartMs !== finalState.origStartMs || finalState.curEndMs !== finalState.origEndMs)
      ) {
        await opts.onUpdateCueTiming(finalState.cueId, finalState.curStartMs, finalState.curEndMs);
      } else if (!pointerDragged) {
        opts.onSeek(finalState.origStartMs / 1000);
      }
    }
    opts.scheduleDraw();
  }

  function handleWheel(e: WheelEvent): void {
    if (e.ctrlKey || e.metaKey) {
      e.preventDefault();
      const factor = e.deltaY < 0 ? 1.15 : 0.87;
      opts.setZoomPxPerSec(Math.max(8, Math.min(180, opts.getZoomPxPerSec() * factor)));
    } else {
      const deltaSec = ((e.deltaX || e.deltaY) / opts.getZoomPxPerSec()) * 0.6;
      opts.setScrollStartSec(Math.max(0, Math.min(opts.getDurationSec(), opts.getScrollStartSec() + deltaSec)));
    }
    opts.scheduleDraw();
  }

  function fitToProject(): void {
    const wrap = opts.containerRef.value;
    if (!wrap) return;
    const trackW = Math.max(100, wrap.clientWidth - getTimelineLabelWidth(wrap.clientWidth));
    opts.setScrollStartSec(0);
    opts.setZoomPxPerSec(Math.max(6, Math.min(180, trackW / Math.max(10, opts.getDurationSec()))));
    opts.scheduleDraw();
  }

  onMounted(() => {
    if (opts.containerRef.value && typeof ResizeObserver !== 'undefined') {
      resizeObs = new ResizeObserver(() => {
        invalidateCanvasRect();
        opts.scheduleDraw();
      });
      resizeObs.observe(opts.containerRef.value);
    }
    window.addEventListener('resize', invalidateCanvasRect);
  });

  onBeforeUnmount(() => {
    resizeObs?.disconnect();
    window.removeEventListener('resize', invalidateCanvasRect);
  });

  return {
    cursorStyle,
    getDragState: () => dragState,
    refreshCanvasRect,
    invalidateCanvasRect,
    handlePointerDown,
    handlePointerMove,
    handlePointerUp,
    handleWheel,
    fitToProject,
  };
}
