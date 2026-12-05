export interface PeakLevel {
  samplesPerBucket: number;
  readonly min: Int16Array;
  readonly max: Int16Array;
}

export interface PeakFile {
  version: number;
  sampleRate: number;
  totalSamples: number;
  levels: PeakLevel[];
}

const IS_LITTLE_ENDIAN = new Uint16Array(new Uint8Array([1, 0]).buffer)[0] === 1;
const materializedLevels = new WeakSet<PeakLevel>();

/**
 * Returns true if the given PeakLevel has already decoded its Int16Array buckets.
 */
export function isPeakLevelMaterialized(level: PeakLevel): boolean {
  return materializedLevels.has(level);
}

/**
 * Decodes the compact binary "DDPK" v1 header eagerly and decodes each mipmap level lazily on first read.
 */
export function decodePeaksBinary(buffer: ArrayBuffer): PeakFile {
  if (buffer.byteLength < 20) {
    throw new Error('Truncated DDPK header');
  }
  const bytes = new Uint8Array(buffer);
  const magic = String.fromCharCode(bytes[0], bytes[1], bytes[2], bytes[3]);
  if (magic !== 'DDPK') {
    throw new Error(`Invalid peaks magic: ${magic}`);
  }
  const view = new DataView(buffer);
  const version = view.getUint16(4, true);
  const numLevels = view.getUint16(6, true);
  const sampleRate = view.getUint32(8, true);
  const totalSamplesLo = view.getUint32(12, true);
  const totalSamplesHi = view.getUint32(16, true);
  const totalSamples = totalSamplesHi * 4294967296 + totalSamplesLo;

  const descriptorEnd = 20 + numLevels * 12;
  if (buffer.byteLength < descriptorEnd) {
    throw new Error('Truncated DDPK header');
  }

  let offset = 20;
  let payloadOffset = descriptorEnd;
  const levelHeaders: { spb: number; count: number; byteOffset: number }[] = [];
  for (let i = 0; i < numLevels; i += 1) {
    const spb = view.getUint32(offset, true);
    const count = view.getUint32(offset + 4, true);
    offset += 12;
    levelHeaders.push({ spb, count, byteOffset: payloadOffset });
    payloadOffset += count * 4;
  }

  if (payloadOffset > buffer.byteLength) {
    throw new Error('Truncated DDPK payload');
  }

  let rawBuffer: ArrayBuffer | null = buffer;
  let remainingToDecode = levelHeaders.length;

  const levels: PeakLevel[] = levelHeaders.map((h) => {
    let cachedMin: Int16Array | null = null;
    let cachedMax: Int16Array | null = null;

    const materialize = () => {
      if (cachedMin && cachedMax) return;
      const min = new Int16Array(h.count);
      const max = new Int16Array(h.count);
      const buf = rawBuffer;
      if (buf && h.count > 0) {
        if (IS_LITTLE_ENDIAN && h.byteOffset % 2 === 0) {
          const interleaved = new Int16Array(buf, h.byteOffset, h.count * 2);
          for (let b = 0, idx = 0; b < h.count; b += 1, idx += 2) {
            min[b] = interleaved[idx];
            max[b] = interleaved[idx + 1];
          }
        } else {
          const dv = new DataView(buf, h.byteOffset, h.count * 4);
          for (let b = 0, off = 0; b < h.count; b += 1, off += 4) {
            min[b] = dv.getInt16(off, true);
            max[b] = dv.getInt16(off + 2, true);
          }
        }
      }
      cachedMin = min;
      cachedMax = max;
      materializedLevels.add(level);
      remainingToDecode -= 1;
      if (remainingToDecode <= 0) {
        rawBuffer = null;
      }
    };

    const level: PeakLevel = {
      samplesPerBucket: h.spb,
      get min(): Int16Array {
        materialize();
        return cachedMin!;
      },
      get max(): Int16Array {
        materialize();
        return cachedMax!;
      },
    };
    return level;
  });

  return { version, sampleRate, totalSamples, levels };
}

/**
 * Picks the coarsest mipmap level that still supplies >= 1 bucket per ~2 pixels on Canvas.
 */
export function selectPeakLevel(peaks: PeakFile, pxPerSec: number): PeakLevel | null {
  if (!peaks.levels.length) return null;
  const targetBucketsPerSec = Math.max(4, pxPerSec / 2);
  let chosen = peaks.levels[0];
  for (const lvl of peaks.levels) {
    const bucketsPerSec = peaks.sampleRate / lvl.samplesPerBucket;
    if (bucketsPerSec >= targetBucketsPerSec) {
      chosen = lvl;
    }
  }
  return chosen;
}
