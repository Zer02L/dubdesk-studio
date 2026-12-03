import { describe, expect, it } from 'vitest';
import { decodePeaksBinary, selectPeakLevel } from '../audio/peaks';

describe('DDPK binary peaks parser', () => {
  it('decodes DDPK v1 multi-level mipmap header and buckets', () => {
    // Build 1 level with 2 buckets (20 + 12 + 8 = 40 bytes)
    const buf = new ArrayBuffer(40);
    const bytes = new Uint8Array(buf);
    bytes.set([68, 68, 80, 75]); // "DDPK"
    const view = new DataView(buf);
    view.setUint16(4, 1, true); // version
    view.setUint16(6, 1, true); // numLevels
    view.setUint32(8, 48000, true); // sampleRate
    view.setUint32(12, 512, true); // totalSamples low
    view.setUint32(16, 0, true); // totalSamples high
    // Level 0 header
    view.setUint32(20, 256, true);
    view.setUint32(24, 2, true);
    view.setUint32(28, 0, true);
    // Bucket 0 & 1
    view.setInt16(32, -16384, true);
    view.setInt16(34, 16384, true);
    view.setInt16(36, -8000, true);
    view.setInt16(38, 12000, true);

    const parsed = decodePeaksBinary(buf);
    expect(parsed.version).toBe(1);
    expect(parsed.sampleRate).toBe(48000);
    expect(parsed.totalSamples).toBe(512);
    expect(parsed.levels).toHaveLength(1);
    expect(parsed.levels[0].min[0]).toBe(-16384);
    expect(parsed.levels[0].max[1]).toBe(12000);

    const chosen = selectPeakLevel(parsed, 40);
    expect(chosen?.samplesPerBucket).toBe(256);
  });
});
