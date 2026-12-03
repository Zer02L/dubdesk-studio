import { describe, expect, it } from 'vitest';
import type { CueDTO } from '../api/client';
import { filterVisibleCues } from '../utils/timelineMath';

describe('Timeline virtualization windowing', () => {
  it('filters 3,000 cues down to only the visible time range', () => {
    const cues: CueDTO[] = Array.from({ length: 3000 }, (_, i) => ({
      id: `cue-${i}`,
      project_id: 'p1',
      character_id: 'c1',
      start_ms: i * 1000,
      end_ms: i * 1000 + 800,
      text: `Line ${i}`,
      secondary_text: '',
      status: 'pending',
      active_take_id: '',
      review_note: '',
      sort_order: i,
      takes: [],
    }));

    const visible = filterVisibleCues(cues, 1500_000, 1510_000);
    expect(visible.length).toBeGreaterThan(8);
    expect(visible.length).toBeLessThan(15);
    expect(visible[0].id).toBe('cue-1500');
  });
});
