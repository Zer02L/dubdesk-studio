import type { SubtitleSourceMetrics, SubtitleStyle } from '../api/client';
import { normalizeSubtitleBgMode } from './studioConstants';

export interface DetectedVideoSubtitleMetrics {
  source: 'video-frame' | 'ass-header' | 'preset-fallback';
  fontSize: number;
  bottomOffset: number;
  lineHeight: number;
  maxWidthPercent?: number;
  detectedLines?: number;
  confidence: number;
}

export interface VideoSubtitleMatchOptions {
  bgMode?: string;
  bgPaddingY?: number;
}

interface TextLineBand {
  top: number;
  bottom: number;
  minX: number;
  maxX: number;
}

function pixelLuma(data: Uint8ClampedArray, idx: number): number {
  return 0.299 * data[idx] + 0.587 * data[idx + 1] + 0.114 * data[idx + 2];
}

function isBrightSubInk(r: number, g: number, b: number): boolean {
  const luma = 0.299 * r + 0.587 * g + 0.114 * b;
  const chroma = Math.max(r, g, b) - Math.min(r, g, b);
  if (luma >= 185 && chroma <= 75) {
    return true;
  }
  return r >= 195 && g >= 175 && b <= 125;
}

function clamp(val: number, minVal: number, maxVal: number): number {
  return Math.max(minVal, Math.min(maxVal, val));
}

function roundHalf(val: number): number {
  return Math.round(val * 2) / 2;
}

/**
 * Detects bottom-centered outlined subtitle text bands inside a raw RGBA video frame
 * and maps their height, bottom margin, and line pitch to DubDesk's 1080p style space.
 */
export function analyzeSubtitleFramePixels(
  data: Uint8ClampedArray,
  width: number,
  height: number,
  opts?: VideoSubtitleMatchOptions
): DetectedVideoSubtitleMetrics | null {
  if (width < 120 || height < 68 || data.length < width * height * 4) {
    return null;
  }

  const yStart = Math.floor(height * 0.56);
  const yEnd = Math.floor(height * 0.985);
  const xStart = Math.floor(width * 0.05);
  const xEnd = Math.floor(width * 0.95);
  const maxStrokeW = Math.max(6, Math.round(width * 0.016));
  const minSpanW = width * 0.06;

  const isDarkContrast = (x: number, y: number, runLuma: number): boolean => {
    if (x < 0 || x >= width || y < 0 || y >= height) return false;
    const idx = (y * width + x) * 4;
    const luma = pixelLuma(data, idx);
    return luma <= 85 || runLuma - luma >= 105;
  };

  const textRows: Array<{ y: number; minX: number; maxX: number }> = [];

  for (let y = yStart; y <= yEnd; y++) {
    let strokeCount = 0;
    let rowMinX = width;
    let rowMaxX = -1;

    let x = xStart;
    while (x <= xEnd) {
      const idx = (y * width + x) * 4;
      if (!isBrightSubInk(data[idx], data[idx + 1], data[idx + 2])) {
        x++;
        continue;
      }
      const runStart = x;
      let runLumaSum = 0;
      while (x <= xEnd) {
        const pIdx = (y * width + x) * 4;
        if (!isBrightSubInk(data[pIdx], data[pIdx + 1], data[pIdx + 2])) break;
        runLumaSum += pixelLuma(data, pIdx);
        x++;
      }
      const runEnd = x - 1;
      const runLen = runEnd - runStart + 1;
      if (runLen < 1 || runLen > maxStrokeW) continue;

      const avgLuma = runLumaSum / runLen;
      const centerX = Math.floor((runStart + runEnd) / 2);
      let hasOutline = false;
      for (let d = 1; d <= 3; d++) {
        if (
          isDarkContrast(runStart - d, y, avgLuma) ||
          isDarkContrast(runEnd + d, y, avgLuma) ||
          isDarkContrast(centerX, y - d, avgLuma) ||
          isDarkContrast(centerX, y + d, avgLuma)
        ) {
          hasOutline = true;
          break;
        }
      }
      if (hasOutline) {
        strokeCount++;
        if (runStart < rowMinX) rowMinX = runStart;
        if (runEnd > rowMaxX) rowMaxX = runEnd;
      }
    }

    if (strokeCount >= 4 && rowMaxX - rowMinX + 1 >= minSpanW) {
      textRows.push({ y, minX: rowMinX, maxX: rowMaxX });
    }
  }

  if (textRows.length === 0) return null;

  const maxRowGap = Math.max(1, Math.round(height * 0.005));
  const bands: TextLineBand[] = [];
  let cur: TextLineBand = {
    top: textRows[0].y,
    bottom: textRows[0].y,
    minX: textRows[0].minX,
    maxX: textRows[0].maxX,
  };
  for (let i = 1; i < textRows.length; i++) {
    const row = textRows[i];
    if (row.y - cur.bottom <= maxRowGap + 1) {
      cur.bottom = row.y;
      if (row.minX < cur.minX) cur.minX = row.minX;
      if (row.maxX > cur.maxX) cur.maxX = row.maxX;
    } else {
      bands.push(cur);
      cur = { top: row.y, bottom: row.y, minX: row.minX, maxX: row.maxX };
    }
  }
  bands.push(cur);

  const minBandH = Math.max(5, Math.round(height * 0.018));
  const maxBandH = Math.round(height * 0.14);
  const validBands = bands.filter((b) => {
    const h = b.bottom - b.top + 1;
    const span = b.maxX - b.minX + 1;
    const cx = (b.minX + b.maxX) / 2;
    return h >= minBandH && h <= maxBandH && span >= width * 0.08 && cx >= width * 0.2 && cx <= width * 0.8;
  });

  if (validBands.length === 0) return null;

  const bottomBand = validBands[validBands.length - 1];
  const picked: TextLineBand[] = [bottomBand];
  if (validBands.length >= 2) {
    const prevBand = validBands[validBands.length - 2];
    const h1 = prevBand.bottom - prevBand.top + 1;
    const h2 = bottomBand.bottom - bottomBand.top + 1;
    const ratio = h1 / h2;
    const gap = bottomBand.top - prevBand.bottom;
    if (ratio >= 0.55 && ratio <= 1.8 && gap >= 0 && gap <= Math.max(h1, h2) * 1.45) {
      picked.unshift(prevBand);
    }
  }

  const to1080 = 1080 / height;
  const rawBottomPct = ((height - (bottomBand.bottom + 1)) / height) * 100;
  let adjustedBottomPct = rawBottomPct;
  if (normalizeSubtitleBgMode(opts?.bgMode) === 'box') {
    const padYPct = (((opts?.bgPaddingY ?? 6) * 1.5) / 1080) * 100;
    adjustedBottomPct -= padYPct * 0.65;
  }
  const bottomOffset = clamp(roundHalf(adjustedBottomPct), 0, 35);

  const refLineH1080 = Math.max(...picked.map((b) => (b.bottom - b.top + 1) * to1080));
  const estFontPx1080 = refLineH1080 / 0.86;
  const fontSize = clamp(Math.round(estFontPx1080 / 1.8), 16, 64);

  let lineHeight = 1.22;
  if (picked.length >= 2) {
    const c0 = (picked[0].top + picked[0].bottom) / 2;
    const c1 = (picked[1].top + picked[1].bottom) / 2;
    const pitch1080 = (c1 - c0) * to1080;
    lineHeight = clamp(Math.round((pitch1080 / estFontPx1080) * 100) / 100, 1.08, 1.55);
  }

  const spanMinX = Math.min(...picked.map((b) => b.minX));
  const spanMaxX = Math.max(...picked.map((b) => b.maxX));
  const maxWidthPercent = clamp(Math.round(((spanMaxX - spanMinX) / width) * 100 + 8), 55, 96);

  return {
    source: 'video-frame',
    fontSize,
    bottomOffset,
    lineHeight,
    maxWidthPercent,
    detectedLines: picked.length,
    confidence: picked.length >= 2 ? 0.92 : 0.8,
  };
}

/** Captures the current `<video>` frame onto an offscreen canvas and measures hardsub layout. */
export function detectVideoSubtitleFromElement(
  video: HTMLVideoElement | null,
  opts?: VideoSubtitleMatchOptions
): DetectedVideoSubtitleMetrics | null {
  if (!video || video.videoWidth <= 0 || video.videoHeight <= 0 || video.readyState < 2) {
    return null;
  }
  const targetW = Math.min(640, video.videoWidth);
  const targetH = Math.max(68, Math.round(targetW * (video.videoHeight / video.videoWidth)));
  const canvas = document.createElement('canvas');
  canvas.width = targetW;
  canvas.height = targetH;
  const ctx = canvas.getContext('2d', { willReadFrequently: true });
  if (!ctx) return null;
  try {
    ctx.drawImage(video, 0, 0, targetW, targetH);
    const img = ctx.getImageData(0, 0, targetW, targetH);
    return analyzeSubtitleFramePixels(img.data, targetW, targetH, opts);
  } catch {
    // Tainted cross-origin video canvas: fall back to ASS metadata or preset.
    return null;
  }
}

/** Picks the highest-confidence original subtitle layout source: video frame -> ASS header -> fallback. */
export function resolveOriginalVideoSubtitleMatch(args: {
  detected?: DetectedVideoSubtitleMetrics | null;
  assMetrics?: SubtitleSourceMetrics | null;
  currentStyle?: SubtitleStyle | null;
}): DetectedVideoSubtitleMetrics {
  if (args.detected) {
    return args.detected;
  }
  if (args.assMetrics && args.assMetrics.dubdesk_size > 0) {
    let bottomOffset = args.assMetrics.bottom_offset;
    if (normalizeSubtitleBgMode(args.currentStyle?.bgMode) === 'box') {
      const padYPct = (((args.currentStyle?.bgPaddingY ?? 6) * 1.5) / 1080) * 100;
      bottomOffset = roundHalf(Math.max(0, bottomOffset - padYPct * 0.5));
    }
    return {
      source: 'ass-header',
      fontSize: args.assMetrics.dubdesk_size,
      bottomOffset,
      lineHeight: args.assMetrics.line_height || 1.22,
      confidence: 0.78,
    };
  }
  return {
    source: 'preset-fallback',
    fontSize: 36,
    bottomOffset: 5,
    lineHeight: 1.22,
    confidence: 0.4,
  };
}

export function formatVideoSubtitleMatchToast(res: DetectedVideoSubtitleMetrics): string {
  switch (res.source) {
    case 'video-frame':
      return `Подогнано по кадру видео: шрифт ${res.fontSize} px, отступ ${res.bottomOffset}%`;
    case 'ass-header':
      return `Подогнано по параметрам ASS: шрифт ${res.fontSize} px, отступ ${res.bottomOffset}%`;
    default:
      return `Подгонка под видео: шрифт ${res.fontSize} px, отступ ${res.bottomOffset}% (включите кадр с титрами для точной калибровки)`;
  }
}
