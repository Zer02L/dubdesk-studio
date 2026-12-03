import type { CueDTO } from '../api/client';

export function formatTimecodeSec(sec: number): string {
  const safe = Math.max(0, Number.isFinite(sec) ? sec : 0);
  const hrs = Math.floor(safe / 3600);
  const mins = Math.floor((safe % 3600) / 60);
  const secs = Math.floor(safe % 60);
  const cs = Math.floor((safe - Math.floor(safe)) * 100);
  const hh = hrs > 0 ? `${String(hrs).padStart(2, '0')}:` : '';
  return `${hh}${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}.${String(cs).padStart(2, '0')}`;
}

export function formatDurationMs(ms: number): string {
  const sec = Math.max(0, ms) / 1000;
  if (sec < 60) return `${sec.toFixed(1)} с`;
  const m = Math.floor(sec / 60);
  const rem = Math.round(sec % 60);
  return `${m}м ${String(rem).padStart(2, '0')}с`;
}

/**
 * Binary-search + linear scan window filter returning only cues intersecting [viewStartMs, viewEndMs]
 * so Canvas 2D renders smoothly at 60–120 FPS even with 3,000+ cues.
 */
export function filterVisibleCues(sortedCues: CueDTO[], viewStartMs: number, viewEndMs: number): CueDTO[] {
  if (!sortedCues.length || viewEndMs <= viewStartMs) return [];

  // Lower-bound binary search on end_ms / start_ms
  let lo = 0;
  let hi = sortedCues.length - 1;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (sortedCues[mid].end_ms < viewStartMs) {
      lo = mid + 1;
    } else {
      hi = mid;
    }
  }

  // Backtrack conservatively in case an earlier long cue overlaps viewStartMs
  let idx = Math.max(0, lo - 8);
  const out: CueDTO[] = [];
  for (; idx < sortedCues.length; idx += 1) {
    const c = sortedCues[idx];
    if (c.start_ms > viewEndMs) break;
    if (c.end_ms >= viewStartMs && c.start_ms <= viewEndMs) {
      out.push(c);
    }
  }
  return out;
}
