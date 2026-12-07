import type { ActorDTO, CharacterDTO, CueDTO } from '../../api/client';
import { STUDIO_PALETTE } from '../../utils/studioConstants';
import { buildPrefixMaxEnd, filterVisibleCues, findActiveCue } from '../../utils/timelineMath';

export type FullscreenTimelineMode = 'actors' | 'characters';

export interface TimelineLane {
  id: string;
  label: string;
  color: string;
  cues: CueDTO[];
  prefixMaxEnd: number[];
}

export const LANE_HEIGHT = 26;
const BLOCK_PAD_Y = 4;
const BLOCK_RADIUS = 2.5;

function buildLane(id: string, label: string, color: string, laneCues: CueDTO[]): TimelineLane {
  return {
    id,
    label,
    color,
    cues: laneCues,
    prefixMaxEnd: buildPrefixMaxEnd(laneCues),
  };
}

export function buildTimelineLanes(
  mode: FullscreenTimelineMode,
  sortedCues: CueDTO[],
  actors: ActorDTO[],
  characters: CharacterDTO[]
): TimelineLane[] {
  const isActors = mode === 'actors';
  const charToActor = new Map<string, string>();
  if (isActors) {
    for (const ch of characters) {
      charToActor.set(ch.id, ch.actor_id || '');
    }
  }

  const owners = isActors ? actors : characters;
  const ownerIds = new Set(owners.map((o) => o.id));
  const byOwner = new Map<string, CueDTO[]>();
  const unassigned: CueDTO[] = [];

  for (const cue of sortedCues) {
    const cid = cue.character_id || '';
    const key = isActors ? (charToActor.get(cid) || '') : cid;
    if (!key || !ownerIds.has(key)) {
      unassigned.push(cue);
      continue;
    }
    const list = byOwner.get(key);
    if (list) {
      list.push(cue);
    } else {
      byOwner.set(key, [cue]);
    }
  }

  const result: TimelineLane[] = [];
  const hasCues = sortedCues.length > 0;
  owners.forEach((owner, idx) => {
    const laneCues = byOwner.get(owner.id) || [];
    if (hasCues && laneCues.length === 0) return;
    result.push(
      buildLane(
        owner.id,
        owner.name,
        owner.color_hex || STUDIO_PALETTE[idx % STUDIO_PALETTE.length],
        laneCues
      )
    );
  });

  if (result.length === 0 && owners.length > 0) {
    owners.forEach((owner, idx) => {
      result.push(
        buildLane(
          owner.id,
          owner.name,
          owner.color_hex || STUDIO_PALETTE[idx % STUDIO_PALETTE.length],
          []
        )
      );
    });
  }

  if (unassigned.length > 0) {
    result.push(buildLane('__unassigned__', isActors ? 'Без актёра' : 'Без персонажа', '#64748B', unassigned));
  }

  return result;
}

export function findCueInLane(
  lane: TimelineLane | undefined,
  sec: number,
  surfaceWidth: number,
  safeDuration: number
): CueDTO | null {
  if (!lane || !lane.cues.length) return null;
  const timeMs = sec * 1000;
  const exact = findActiveCue(lane.cues, timeMs, lane.prefixMaxEnd);
  if (exact) return exact;

  const tolMs = (4 / Math.max(100, surfaceWidth)) * safeDuration * 1000;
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

export function drawFullscreenTimelineLanes(
  canvas: HTMLCanvasElement,
  params: {
    lanes: TimelineLane[];
    surfaceWidth: number;
    totalHeight: number;
    safeDuration: number;
    loopCue: CueDTO | null;
    selectedCueId: string | null;
  }
): void {
  const { lanes, surfaceWidth, totalHeight, safeDuration, loopCue, selectedCueId } = params;
  const w = surfaceWidth || canvas.clientWidth;
  const h = totalHeight;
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

  ctx.lineWidth = 1;
  for (let i = 0; i < lanes.length; i++) {
    const y = i * LANE_HEIGHT;
    ctx.fillStyle = i % 2 === 0 ? '#0B0E14' : '#090C11';
    ctx.fillRect(0, y, w, LANE_HEIGHT);

    ctx.strokeStyle = '#1A1F2B';
    ctx.beginPath();
    ctx.moveTo(0, y + LANE_HEIGHT - 0.5);
    ctx.lineTo(w, y + LANE_HEIGHT - 0.5);
    ctx.stroke();
  }

  if (loopCue) {
    const lx1 = Math.max(0, (loopCue.start_ms / 1000 / safeDuration) * w);
    const lx2 = Math.min(w, (loopCue.end_ms / 1000 / safeDuration) * w);
    const lw = Math.max(2, lx2 - lx1);
    ctx.fillStyle = 'rgba(20, 184, 166, 0.14)';
    ctx.fillRect(lx1, 0, lw, h);
    ctx.fillStyle = 'rgba(20, 184, 166, 0.55)';
    ctx.fillRect(lx1, 0, 1, h);
    ctx.fillRect(Math.max(lx1, lx1 + lw - 1), 0, 1, h);
  }

  const blockH = LANE_HEIGHT - BLOCK_PAD_Y * 2;
  const scale = w / (safeDuration * 1000);
  const maxX = Math.max(0, w - 3);

  for (let i = 0; i < lanes.length; i++) {
    const lane = lanes[i];
    const y = i * LANE_HEIGHT + BLOCK_PAD_Y;
    ctx.fillStyle = lane.color;
    ctx.strokeStyle = lane.color;

    let selectedCue: CueDTO | null = null;
    ctx.globalAlpha = 0.72;
    for (const cue of lane.cues) {
      if (cue.id === selectedCueId) {
        selectedCue = cue;
        continue;
      }
      const x = Math.max(0, Math.min(maxX, cue.start_ms * scale));
      const bw = Math.max(3, Math.min(w - x, (cue.end_ms - cue.start_ms) * scale));
      drawRoundedRect(ctx, x, y, bw, blockH, BLOCK_RADIUS);
      ctx.fill();
    }

    ctx.globalAlpha = 1;
    for (const cue of lane.cues) {
      if (cue.id === selectedCueId) continue;
      const x = Math.max(0, Math.min(maxX, cue.start_ms * scale));
      const bw = Math.max(3, Math.min(w - x, (cue.end_ms - cue.start_ms) * scale));
      drawRoundedRect(ctx, x + 0.5, y + 0.5, Math.max(1, bw - 1), Math.max(1, blockH - 1), BLOCK_RADIUS);
      ctx.stroke();
    }

    if (selectedCue) {
      const x = Math.max(0, Math.min(maxX, selectedCue.start_ms * scale));
      const bw = Math.max(3, Math.min(w - x, (selectedCue.end_ms - selectedCue.start_ms) * scale));
      ctx.globalAlpha = 0.92;
      drawRoundedRect(ctx, x, y, bw, blockH, BLOCK_RADIUS);
      ctx.fill();
      ctx.globalAlpha = 1;
      ctx.strokeStyle = '#FFFFFF';
      drawRoundedRect(ctx, x + 0.5, y + 0.5, Math.max(1, bw - 1), Math.max(1, blockH - 1), BLOCK_RADIUS);
      ctx.stroke();
    }
  }
  ctx.globalAlpha = 1;
}
