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

/**
 * Builds monotonically non-decreasing prefix max of end_ms for O(log N) overlapping interval queries.
 */
export function buildPrefixMaxEnd(sortedCues: CueDTO[]): number[] {
  const prefix = new Array<number>(sortedCues.length);
  let maxEnd = -Infinity;
  for (let i = 0; i < sortedCues.length; i += 1) {
    if (sortedCues[i].end_ms > maxEnd) {
      maxEnd = sortedCues[i].end_ms;
    }
    prefix[i] = maxEnd;
  }
  return prefix;
}

/**
 * Returns the first cue in start_ms-sorted cues active at timeMs (start_ms <= timeMs <= end_ms)
 * in O(log N) average time, handling arbitrarily long earlier overlapping cues via prefixMaxEnd.
 */
export function findActiveCue(
  sortedCues: CueDTO[],
  timeMs: number,
  prefixMaxEnd?: number[]
): CueDTO | null {
  const n = sortedCues.length;
  if (n === 0) return null;

  const maxEnds =
    prefixMaxEnd && prefixMaxEnd.length === n ? prefixMaxEnd : buildPrefixMaxEnd(sortedCues);

  if (maxEnds[n - 1] < timeMs) return null;

  let lo = 0;
  let hi = n - 1;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (maxEnds[mid] < timeMs) {
      lo = mid + 1;
    } else {
      hi = mid;
    }
  }

  for (let i = lo; i < n; i += 1) {
    const cue = sortedCues[i];
    if (cue.start_ms > timeMs) break;
    if (cue.end_ms >= timeMs) {
      return cue;
    }
  }
  return null;
}
