import { describe, expect, it } from 'vitest';
import { decodePeaksBinary, isPeakLevelMaterialized, selectPeakLevel } from '../audio/peaks';

function buildMultiLevelDDPK(levels: { spb: number; pairs: [number, number][] }[], sampleRate = 48000): ArrayBuffer {
  const totalBuckets = levels.reduce((acc, lvl) => acc + lvl.pairs.length, 0);
  const totalBytes = 20 + levels.length * 12 + totalBuckets * 4;
  const buf = new ArrayBuffer(totalBytes);
  new Uint8Array(buf).set([68, 68, 80, 75]); // "DDPK"
  const view = new DataView(buf);
  view.setUint16(4, 1, true);
  view.setUint16(6, levels.length, true);
  view.setUint32(8, sampleRate, true);
  view.setUint32(12, 4096, true);
  view.setUint32(16, 0, true);

  let off = 20;
  for (const lvl of levels) {
    view.setUint32(off, lvl.spb, true);
    view.setUint32(off + 4, lvl.pairs.length, true);
    view.setUint32(off + 8, 0, true);
    off += 12;
  }

  for (const lvl of levels) {
    for (const [lo, hi] of lvl.pairs) {
      view.setInt16(off, lo, true);
      view.setInt16(off + 2, hi, true);
      off += 4;
    }
  }

  return buf;
}

describe('DDPK binary peaks parser', () => {
  it('decodes DDPK v1 multi-level mipmap header and buckets', () => {
    const buf = buildMultiLevelDDPK([
      {
        spb: 256,
        pairs: [
          [-16384, 16384],
          [-8000, 12000],
        ],
      },
    ]);

    const parsed = decodePeaksBinary(buf);
    expect(parsed.version).toBe(1);
    expect(parsed.sampleRate).toBe(48000);
    expect(parsed.totalSamples).toBe(4096);
    expect(parsed.levels).toHaveLength(1);
    expect(parsed.levels[0].min[0]).toBe(-16384);
    expect(parsed.levels[0].max[1]).toBe(12000);

    const chosen = selectPeakLevel(parsed, 40);
    expect(chosen?.samplesPerBucket).toBe(256);
  });

  it('materializes only the accessed mipmap level lazily and preserves exact bucket values', () => {
    const buf = buildMultiLevelDDPK([
      {
        spb: 256,
        pairs: [
          [-100, 100],
          [-200, 200],
          [-300, 300],
          [-400, 400],
        ],
      },
      {
        spb: 1024,
        pairs: [
          [-1100, 1100],
          [-1200, 1200],
        ],
      },
      {
        spb: 4096,
        pairs: [[-5000, 7500]],
      },
    ]);

    const parsed = decodePeaksBinary(buf);
    expect(parsed.levels).toHaveLength(3);
    expect(isPeakLevelMaterialized(parsed.levels[0])).toBe(false);
    expect(isPeakLevelMaterialized(parsed.levels[1])).toBe(false);
    expect(isPeakLevelMaterialized(parsed.levels[2])).toBe(false);

    // At 10 px/s, 48000/4096 = 11.71 >= max(4, 5) -> picks coarsest level 2 (spb 4096)
    const chosen = selectPeakLevel(parsed, 10)!;
    expect(chosen.samplesPerBucket).toBe(4096);
    expect(chosen.min[0]).toBe(-5000);
    expect(chosen.max[0]).toBe(7500);

    expect(isPeakLevelMaterialized(parsed.levels[0])).toBe(false);
    expect(isPeakLevelMaterialized(parsed.levels[1])).toBe(false);
    expect(isPeakLevelMaterialized(parsed.levels[2])).toBe(true);

    // Accessing level 0 later still yields exact values
    expect(parsed.levels[0].min[3]).toBe(-400);
    expect(parsed.levels[0].max[3]).toBe(400);
    expect(isPeakLevelMaterialized(parsed.levels[0])).toBe(true);
    expect(isPeakLevelMaterialized(parsed.levels[1])).toBe(false);

    // Accessing remaining level 1 finishes materialization
    expect(parsed.levels[1].min[1]).toBe(-1200);
    expect(parsed.levels[1].max[1]).toBe(1200);
    expect(isPeakLevelMaterialized(parsed.levels[1])).toBe(true);
  });

  it('throws on truncated DDPK payload', () => {
    const buf = buildMultiLevelDDPK([
      {
        spb: 256,
        pairs: [
          [-10, 10],
          [-20, 20],
        ],
      },
    ]);
    const truncated = buf.slice(0, buf.byteLength - 2);
    expect(() => decodePeaksBinary(truncated)).toThrow('Truncated DDPK payload');
  });
});
