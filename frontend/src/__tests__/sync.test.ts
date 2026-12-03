import { describe, expect, it } from 'vitest';
import {
  computeExpectedMediaSec,
  evaluateDriftCorrection,
  selectBestClockSample,
  type AnchorState,
} from '../sync/roomClient';

describe('Room NTP & 3-Zone Drift Controller', () => {
  it('selects minimum-RTT NTP offset sample', () => {
    const best = selectBestClockSample([
      { rtt: 42, offset: 15 },
      { rtt: 8, offset: -3 },
      { rtt: 110, offset: 40 },
    ]);
    expect(best).toEqual({ rtt: 8, offset: -3 });
  });

  it('extrapolates expectedMediaSec and holds during pre-roll countdown', () => {
    const anchor: AnchorState = {
      revision: 5,
      state: 'playing',
      anchorMediaSec: 10,
      anchorServerUtcMs: 2000,
      rate: 1.0,
      bufferingPolicy: 'strict',
      videoDeliveryMode: 'hub_hls',
    };
    expect(computeExpectedMediaSec(anchor, 1500)).toBe(10); // pre-roll hold
    expect(computeExpectedMediaSec(anchor, 3500)).toBeCloseTo(11.5, 4);
  });

  it('applies 3-zone drift correction (<60ms noop, 60-350ms rate, >350ms seek)', () => {
    expect(evaluateDriftCorrection(10.0, 10.04, 1.0, 20).action).toBe('noop');

    const rateCorr = evaluateDriftCorrection(10.0, 10.18, 1.0, 20, false);
    expect(rateCorr.action).toBe('rate');
    expect(rateCorr.targetRate).toBeGreaterThan(1.0);
    expect(rateCorr.targetRate).toBeLessThanOrEqual(1.05);

    const seekCorr = evaluateDriftCorrection(10.0, 10.6, 1.0, 40, false);
    expect(seekCorr.action).toBe('seek');
    expect(seekCorr.targetMediaSec).toBeCloseTo(10.62, 2);
  });
});
