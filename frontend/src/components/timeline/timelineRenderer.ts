import type { AudioTrackDTO, CueDTO } from '../../api/client';
import { selectPeakLevel, type PeakFile } from '../../audio/peaks';
import { filterVisibleCues, formatTimecodeSec } from '../../utils/timelineMath';

export type TimelineMode = 'characters' | 'actors' | 'audio';

export const UNASSIGNED_LANE_ID = '__unassigned__';

export const TIMELINE_LAYOUT = {
  laneLabelWidth: 176,
  rulerHeight: 24,
  laneHeight: 38,
} as const;

export function getTimelineLabelWidth(containerWidth: number): number {
  if (containerWidth < 520) return 104;
  if (containerWidth < 768) return 132;
  return TIMELINE_LAYOUT.laneLabelWidth;
}

export interface TimelineLane {
  id: string;
  label: string;
  sub: string;
  color: string;
  muted: boolean;
  solo: boolean;
  kind: 'char' | 'actor' | 'audio' | 'unassigned';
}

export type TimelineDragAction =
  | { kind: 'scrub' }
  | {
      kind: 'cue-move' | 'cue-resize-left' | 'cue-resize-right';
      cueId: string;
      origStartMs: number;
      origEndMs: number;
      downSec: number;
      curStartMs: number;
      curEndMs: number;
      origLaneIdx?: number;
      curLaneIdx?: number;
      targetLaneId?: string;
    };

export interface TimelineCueHit {
  cue: CueDTO;
  zone: 'left' | 'right' | 'body';
  sec: number;
}

export interface TimelineRenderState {
  mode: TimelineMode;
  lanes: TimelineLane[];
  sortedCues: CueDTO[];
  charToActor: Map<string, string>;
  audioTracks: AudioTrackDTO[];
  peaksCache: Record<string, PeakFile>;
  hasSnapshot: boolean;
  selectedCueId: string | null;
  currentTimeSec: number;
  zoomPxPerSec: number;
  scrollStartSec: number;
  showWaveform: boolean;
  dragState: TimelineDragAction | null;
}

export interface TimelineHitTestState {
  mode: TimelineMode;
  lanes: TimelineLane[];
  sortedCues: CueDTO[];
  charToActor: Map<string, string>;
  hasSnapshot: boolean;
  zoomPxPerSec: number;
  scrollStartSec: number;
  laneLabelWidth?: number;
}

function drawRuler(
  ctx: CanvasRenderingContext2D,
  width: number,
  height: number,
  labelW: number,
  viewStartSec: number,
  viewEndSec: number,
  pxPerSec: number
): void {
  const { rulerHeight } = TIMELINE_LAYOUT;

  ctx.fillStyle = '#14171D';
  ctx.fillRect(0, 0, width, rulerHeight);
  ctx.strokeStyle = '#252A35';
  ctx.beginPath();
  ctx.moveTo(0, rulerHeight);
  ctx.lineTo(width, rulerHeight);
  ctx.stroke();

  const stepSec = pxPerSec > 45 ? 2 : pxPerSec > 20 ? 5 : 10;
  const firstTick = Math.floor(viewStartSec / stepSec) * stepSec;
  ctx.font = '10px "JetBrains Mono", monospace';
  ctx.fillStyle = '#9BA4B5';
  for (let s = firstTick; s <= viewEndSec + stepSec; s += stepSec) {
    if (s < 0) continue;
    const x = labelW + (s - viewStartSec) * pxPerSec;
    if (x < labelW || x > width) continue;
    ctx.strokeStyle = '#252A35';
    ctx.beginPath();
    ctx.moveTo(x, rulerHeight - 5);
    ctx.lineTo(x, height);
    ctx.stroke();
    ctx.fillText(formatTimecodeSec(s).slice(0, 5), x + 4, 16);
  }
}

function drawLaneBackgrounds(
  ctx: CanvasRenderingContext2D,
  width: number,
  labelW: number,
  trackAreaW: number,
  lanes: TimelineLane[],
  highlightLaneIdx?: number
): Map<string, number> {
  const { rulerHeight, laneHeight } = TIMELINE_LAYOUT;
  const laneIdxById = new Map<string, number>();

  lanes.forEach((ln, idx) => {
    laneIdxById.set(ln.id, idx);
    const y = rulerHeight + idx * laneHeight;
    ctx.fillStyle = idx % 2 === 0 ? '#11141A' : '#0F1217';
    ctx.fillRect(labelW, y, trackAreaW, laneHeight);

    if (highlightLaneIdx === idx) {
      ctx.fillStyle = 'rgba(245, 158, 11, 0.14)';
      ctx.fillRect(labelW, y, trackAreaW, laneHeight);
      ctx.strokeStyle = '#F59E0B';
      ctx.lineWidth = 1;
      ctx.beginPath();
      ctx.moveTo(labelW, y + 0.5);
      ctx.lineTo(width, y + 0.5);
      ctx.moveTo(labelW, y + laneHeight - 0.5);
      ctx.lineTo(width, y + laneHeight - 0.5);
      ctx.stroke();
    }

    ctx.strokeStyle = '#1E232E';
    ctx.lineWidth = 1;
    ctx.beginPath();
    ctx.moveTo(0, y + laneHeight);
    ctx.lineTo(width, y + laneHeight);
    ctx.stroke();
  });

  return laneIdxById;
}

function resolveCueLaneId(
  cue: CueDTO,
  mode: TimelineMode,
  charToActor: Map<string, string>,
  knownLaneIds: { has: (id: string) => boolean }
): string {
  if (mode === 'actors') {
    const actorId = charToActor.get(cue.character_id || '') || '';
    if (actorId && knownLaneIds.has(actorId)) {
      return actorId;
    }
    return knownLaneIds.has(UNASSIGNED_LANE_ID) ? UNASSIGNED_LANE_ID : '';
  }
  const charId = cue.character_id || '';
  if (charId && knownLaneIds.has(charId)) {
    return charId;
  }
  return knownLaneIds.has(UNASSIGNED_LANE_ID) ? UNASSIGNED_LANE_ID : '';
}

function drawCueBlocks(
  ctx: CanvasRenderingContext2D,
  width: number,
  labelW: number,
  viewStartSec: number,
  viewEndSec: number,
  pxPerSec: number,
  laneIdxById: Map<string, number>,
  state: TimelineRenderState
): void {
  const { rulerHeight, laneHeight } = TIMELINE_LAYOUT;
  const visibleCues = filterVisibleCues(state.sortedCues, viewStartSec * 1000, viewEndSec * 1000);

  for (const cue of visibleCues) {
    const laneId = resolveCueLaneId(cue, state.mode, state.charToActor, laneIdxById);
    let laneIdx = laneIdxById.get(laneId);
    if (laneIdx === undefined) continue;

    let startMs = cue.start_ms;
    let endMs = cue.end_ms;
    if (state.dragState && state.dragState.kind !== 'scrub' && state.dragState.cueId === cue.id) {
      startMs = state.dragState.curStartMs;
      endMs = state.dragState.curEndMs;
      if (
        state.dragState.kind === 'cue-move' &&
        state.dragState.curLaneIdx !== undefined &&
        state.dragState.curLaneIdx >= 0 &&
        state.dragState.curLaneIdx < state.lanes.length
      ) {
        laneIdx = state.dragState.curLaneIdx;
      }
    }

    const x1 = labelW + (startMs / 1000 - viewStartSec) * pxPerSec;
    const x2 = labelW + (endMs / 1000 - viewStartSec) * pxPerSec;
    const clampedX = Math.max(labelW, x1);
    const w = Math.max(4, Math.min(width, x2) - clampedX);
    const y = rulerHeight + laneIdx * laneHeight + 5;
    const h = laneHeight - 10;

    const isSelected = state.selectedCueId === cue.id;
    const color = state.lanes[laneIdx]?.color || '#3B82F6';
    ctx.fillStyle = color;
    ctx.globalAlpha = isSelected ? 0.92 : 0.72;
    ctx.fillRect(clampedX, y, w, h);
    ctx.globalAlpha = 1;

    if (isSelected) {
      ctx.strokeStyle = '#F59E0B';
      ctx.lineWidth = 1.5;
      ctx.strokeRect(clampedX, y, w, h);
    }

    if (w > 26) {
      ctx.save();
      ctx.beginPath();
      ctx.rect(clampedX + 4, y, Math.max(0, w - 8), h);
      ctx.clip();
      ctx.fillStyle = '#0D0F13';
      ctx.font = '600 10px "Manrope", sans-serif';
      ctx.fillText(cue.text, clampedX + 6, y + h / 2 + 3.5);
      ctx.restore();
    }
  }
}

function drawAudioWaveforms(
  ctx: CanvasRenderingContext2D,
  width: number,
  labelW: number,
  viewStartSec: number,
  viewEndSec: number,
  pxPerSec: number,
  laneIdxById: Map<string, number>,
  state: TimelineRenderState
): void {
  const { rulerHeight, laneHeight } = TIMELINE_LAYOUT;

  for (const tr of state.audioTracks) {
    const laneIdx = laneIdxById.get(tr.id);
    if (laneIdx === undefined) continue;
    const y = rulerHeight + laneIdx * laneHeight + 4;
    const h = laneHeight - 8;
    const trStartSec = tr.start_ms / 1000;
    const trEndSec = trStartSec + Math.max(1, tr.duration_ms / 1000);
    if (trEndSec < viewStartSec || trStartSec > viewEndSec) continue;

    const xStart = Math.max(labelW, labelW + (trStartSec - viewStartSec) * pxPerSec);
    const xEnd = Math.min(width, labelW + (trEndSec - viewStartSec) * pxPerSec);
    const barSpan = Math.max(2, xEnd - xStart);

    ctx.fillStyle = tr.muted ? 'rgba(100,116,139,0.16)' : 'rgba(20, 184, 166, 0.16)';
    ctx.fillRect(xStart, y, barSpan, h);

    const peakFile = tr.peaks_rel_path ? state.peaksCache[tr.peaks_rel_path] : null;
    if (!peakFile) continue;

    const lvl = selectPeakLevel(peakFile, pxPerSec);
    if (!lvl) continue;

    ctx.fillStyle = tr.muted ? '#64748B' : tr.color_hex || '#14B8A6';
    const midY = y + h / 2;
    const minArr = lvl.min;
    const maxArr = lvl.max;
    const bucketsPerSec = peakFile.sampleRate / Math.max(1, lvl.samplesPerBucket);
    const bucketsPerPx = Math.max(1, Math.round(bucketsPerSec / pxPerSec));
    for (let px = 0; px < barSpan; px++) {
      const audioSec = (xStart + px - labelW) / pxPerSec + viewStartSec - trStartSec + tr.offset_ms / 1000;
      const bucket = Math.floor(audioSec * bucketsPerSec);
      if (bucket < 0 || bucket >= minArr.length) continue;
      let maxAbs = 0;
      const endB = Math.min(maxArr.length, bucket + bucketsPerPx);
      for (let b = bucket; b < endB; b++) {
        const a = Math.max(Math.abs(minArr[b]), Math.abs(maxArr[b])) / 32768;
        if (a > maxAbs) maxAbs = a;
      }
      const barH = Math.max(1, maxAbs * (h * 0.45));
      ctx.fillRect(xStart + px, midY - barH, 1, barH * 2);
    }
  }
}

function drawTrackHeaders(ctx: CanvasRenderingContext2D, height: number, labelW: number, lanes: TimelineLane[]): void {
  const { rulerHeight, laneHeight } = TIMELINE_LAYOUT;

  ctx.fillStyle = '#14171D';
  ctx.fillRect(0, rulerHeight, labelW, height - rulerHeight);
  ctx.strokeStyle = '#252A35';
  ctx.beginPath();
  ctx.moveTo(labelW, 0);
  ctx.lineTo(labelW, height);
  ctx.stroke();

  lanes.forEach((ln, idx) => {
    const y = rulerHeight + idx * laneHeight;
    ctx.fillStyle = ln.color;
    ctx.fillRect(6, y + 7, 3.5, laneHeight - 14);

    ctx.save();
    ctx.beginPath();
    ctx.rect(13, y, Math.max(24, labelW - 30), laneHeight);
    ctx.clip();

    ctx.fillStyle = ln.muted ? '#6C7486' : '#E6EAF2';
    ctx.font = '600 11px "Manrope", sans-serif';
    ctx.fillText(ln.label, 15, y + 16);
    ctx.fillStyle = '#9BA4B5';
    ctx.font = '10px "Manrope", sans-serif';
    ctx.fillText(ln.sub || '', 15, y + 29);
    ctx.restore();

    if (ln.muted || ln.solo) {
      ctx.fillStyle = ln.solo ? '#F59E0B' : '#DC2626';
      ctx.font = 'bold 9px "JetBrains Mono", monospace';
      ctx.fillText(ln.solo ? 'S' : 'M', labelW - 14, y + 15);
    }
  });
}

function drawPlayhead(
  ctx: CanvasRenderingContext2D,
  width: number,
  height: number,
  labelW: number,
  currentTimeSec: number,
  viewStartSec: number,
  pxPerSec: number
): void {
  const playX = labelW + (currentTimeSec - viewStartSec) * pxPerSec;
  if (playX < labelW || playX > width) return;

  ctx.strokeStyle = '#F59E0B';
  ctx.lineWidth = 2;
  ctx.beginPath();
  ctx.moveTo(playX, 0);
  ctx.lineTo(playX, height);
  ctx.stroke();
  ctx.fillStyle = '#F59E0B';
  ctx.fillRect(playX - 4, 0, 8, 9);
}

/**
 * Renders the multi-lane studio timeline (ruler, lanes, virtualized cues or DDPK waveforms, headers, playhead).
 */
export function drawTimelineCanvas(
  canvas: HTMLCanvasElement,
  containerWidth: number,
  canvasHeight: number,
  state: TimelineRenderState
): void {
  const dpr = window.devicePixelRatio || 1;
  const width = Math.max(280, containerWidth);
  const height = canvasHeight;
  const labelW = getTimelineLabelWidth(width);

  if (canvas.width !== Math.round(width * dpr) || canvas.height !== Math.round(height * dpr)) {
    canvas.width = Math.round(width * dpr);
    canvas.height = Math.round(height * dpr);
    canvas.style.width = `${width}px`;
    canvas.style.height = `${height}px`;
  }

  const ctx = canvas.getContext('2d');
  if (!ctx) return;
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);

  ctx.fillStyle = '#0D0F13';
  ctx.fillRect(0, 0, width, height);

  const pxPerSec = state.zoomPxPerSec;
  const viewStartSec = Math.max(0, state.scrollStartSec);
  const trackAreaW = Math.max(100, width - labelW);
  const viewEndSec = viewStartSec + trackAreaW / pxPerSec;

  drawRuler(ctx, width, height, labelW, viewStartSec, viewEndSec, pxPerSec);
  const highlightLaneIdx =
    state.dragState &&
    state.dragState.kind === 'cue-move' &&
    state.dragState.curLaneIdx !== undefined &&
    state.dragState.curLaneIdx !== state.dragState.origLaneIdx &&
    state.lanes[state.dragState.curLaneIdx]?.kind !== 'unassigned'
      ? state.dragState.curLaneIdx
      : undefined;
  const laneIdxById = drawLaneBackgrounds(ctx, width, labelW, trackAreaW, state.lanes, highlightLaneIdx);

  if (state.hasSnapshot && state.mode !== 'audio') {
    drawCueBlocks(ctx, width, labelW, viewStartSec, viewEndSec, pxPerSec, laneIdxById, state);
  }
  if (state.hasSnapshot && state.mode === 'audio' && state.showWaveform) {
    drawAudioWaveforms(ctx, width, labelW, viewStartSec, viewEndSec, pxPerSec, laneIdxById, state);
  }

  drawTrackHeaders(ctx, height, labelW, state.lanes);
  drawPlayhead(ctx, width, height, labelW, state.currentTimeSec, viewStartSec, pxPerSec);
}

/**
 * Hit-tests a canvas-relative coordinate against visible cues in the active lane.
 */
export function hitTestTimelineCue(x: number, y: number, state: TimelineHitTestState): TimelineCueHit | null {
  const { rulerHeight, laneHeight } = TIMELINE_LAYOUT;
  const labelW = state.laneLabelWidth ?? TIMELINE_LAYOUT.laneLabelWidth;
  if (!state.hasSnapshot || state.mode === 'audio') return null;
  if (x < labelW || y < rulerHeight) return null;

  const pxPerSec = state.zoomPxPerSec;
  const sec = Math.max(0, state.scrollStartSec + (x - labelW) / pxPerSec);
  const laneIdx = Math.floor((y - rulerHeight) / laneHeight);
  const lane = state.lanes[laneIdx];
  if (!lane) return null;

  const laneIds = new Set(state.lanes.map((l) => l.id));
  const padSec = Math.max(0.5, 8 / Math.max(1, pxPerSec));
  const candidates = filterVisibleCues(state.sortedCues, Math.max(0, (sec - padSec) * 1000), (sec + padSec) * 1000);
  for (const cue of candidates) {
    if (resolveCueLaneId(cue, state.mode, state.charToActor, laneIds) !== lane.id) continue;
    const x1 = labelW + (cue.start_ms / 1000 - state.scrollStartSec) * pxPerSec;
    const x2 = labelW + (cue.end_ms / 1000 - state.scrollStartSec) * pxPerSec;
    if (x >= x1 - 4 && x <= x2 + 4) {
      let zone: 'left' | 'right' | 'body' = 'body';
      if (x2 - x1 >= 12) {
        if (Math.abs(x - x1) <= 6) zone = 'left';
        else if (Math.abs(x - x2) <= 6) zone = 'right';
      }
      return { cue, zone, sec };
    }
  }
  return null;
}
