import type { VideoQualityVariant } from '../../api/client';
import type { HlsQualityOption } from './useVideoEngines';

export interface PlayerQualityOption {
  id: string;
  height: number;
  label: string;
  badge?: string;
  mode: 'hls' | 'variant' | 'local';
  hlsLevelIndex?: number;
  variantUrl?: string;
  variantKind?: 'hls' | 'mp4';
  variantCodec?: string;
}

export function effectiveVideoHeight(width?: number, height?: number): number {
  const w = width || 0;
  const h = height || 0;
  if (h <= 0 && w <= 0) return 0;
  if (h >= 2100 || w >= 3800) return Math.max(h, 2160);
  if (h >= 1400 || w >= 2500) return Math.max(h, 1440);
  if (h >= 1000 || w >= 1900) return Math.max(h, 1080);
  if (h >= 700 || w >= 1260) return Math.max(h, 720);
  if (h >= 460 || w >= 800) return Math.max(h, 480);
  return h;
}

export function parseQualityHeightFromLabel(raw?: string): number {
  if (!raw) return 0;
  const s = raw.toLowerCase();
  const dim = s.match(/(\d{3,4})\s*[x×]\s*(\d{3,4})/);
  if (dim) {
    return effectiveVideoHeight(Number.parseInt(dim[1], 10), Number.parseInt(dim[2], 10));
  }
  const p = s.match(/\b(2160|1440|1080|720|576|540|480|476|360|240|144)p\b/);
  if (p) {
    return effectiveVideoHeight(0, Number.parseInt(p[1], 10));
  }
  if (/\b(?:4k|uhd)\b/.test(s)) return 2160;
  if (/\b(?:2k|qhd)\b/.test(s)) return 1440;
  if (/\b(?:fhd|full\s*hd)\b/.test(s)) return 1080;
  return 0;
}

export function qualityBadgeForHeight(height: number): string | undefined {
  if (height >= 2100) return '4K';
  if (height >= 1400) return '2K';
  if (height >= 1000) return 'FHD';
  if (height >= 700) return 'HD';
  if (height >= 460) return 'SD';
  return undefined;
}

export function formatQualityLabel(height: number): string {
  if (height >= 2100) return '2160p';
  if (height >= 1400) return '1440p';
  if (height >= 1000) return '1080p';
  if (height >= 700) return '720p';
  if (height >= 460) return '480p';
  return height > 0 ? `${height}p` : '';
}

export function replaceLabelQuality(label: string, nextQuality: string): string {
  if (!nextQuality) return label;
  if (!label) return nextQuality;
  const qRegex = /\b(?:2160|1440|1080|720|576|540|480|476|360)p\b/i;
  if (qRegex.test(label)) {
    return label.replace(qRegex, nextQuality);
  }
  return `${label} (${nextQuality})`;
}

export interface BuildPlayerQualityStateInput {
  activeUrl: string;
  activeKind: string;
  activeQualities: VideoQualityVariant[];
  activeSourceQuality: string;
  hlsLevels: HlsQualityOption[];
  selectedHlsLevel: number;
  activeHlsHeight: number;
  isLocalProjectVideo: boolean;
  localHlsHeight: number;
  sourceVideoHeight: number;
}

export interface PlayerQualityState {
  options: PlayerQualityOption[];
  activeId: string;
  triggerLabel: string;
}

function normalizeVariantHeight(v: VideoQualityVariant): number {
  const h = v.height || parseQualityHeightFromLabel(v.quality) || parseQualityHeightFromLabel(v.stream_url);
  return effectiveVideoHeight(0, h);
}

function normalizeVariantKind(raw?: string, streamUrl?: string): 'hls' | 'mp4' {
  if (raw === 'hls' || raw === 'mp4') return raw;
  const u = (streamUrl || '').toLowerCase();
  if (u.includes('.m3u8') || u.includes('.mpd')) return 'hls';
  return 'mp4';
}

export function buildPlayerQualityState(input: BuildPlayerQualityStateInput): PlayerQualityState {
  // 1. Multi-URL provider variants (Aksor, Kodik, PlayerJS)
  const variantByHeight = new Map<number, PlayerQualityOption>();
  for (const v of input.activeQualities) {
    if (!v.stream_url) continue;
    const h = normalizeVariantHeight(v);
    if (h < 460) continue;
    const canonicalH = Number.parseInt(formatQualityLabel(h), 10) || h;
    if (variantByHeight.has(canonicalH)) continue;
    variantByHeight.set(canonicalH, {
      id: `var:${canonicalH}:${v.stream_url}`,
      height: canonicalH,
      label: formatQualityLabel(canonicalH),
      badge: qualityBadgeForHeight(canonicalH),
      mode: 'variant',
      variantUrl: v.stream_url,
      variantKind: normalizeVariantKind(v.stream_type, v.stream_url),
      variantCodec: v.codec,
    });
  }
  const variantOptions = [...variantByHeight.values()].sort((a, b) => b.height - a.height);
  if (variantOptions.length > 1) {
    let activeOpt = variantOptions.find((opt) => opt.variantUrl === input.activeUrl);
    if (!activeOpt) {
      const targetH =
        parseQualityHeightFromLabel(input.activeSourceQuality) || effectiveVideoHeight(0, input.activeHlsHeight);
      if (targetH > 0) {
        activeOpt = variantOptions.find((opt) => opt.height === targetH);
      }
    }
    const chosen = activeOpt || variantOptions[0];
    return {
      options: variantOptions,
      activeId: chosen.id,
      triggerLabel: chosen.label,
    };
  }

  // 2. Adaptive HLS levels (including proxied DASH->HLS multi-rep manifests)
  const validHlsLevels = input.hlsLevels
    .filter((lvl) => effectiveVideoHeight(lvl.width, lvl.height) >= 460)
    .sort((a, b) => b.height - a.height);
  if (validHlsLevels.length > 1) {
    const activeCanonH =
      input.activeHlsHeight > 0
        ? Number.parseInt(formatQualityLabel(effectiveVideoHeight(0, input.activeHlsHeight)), 10) ||
          input.activeHlsHeight
        : 0;
    const autoOption: PlayerQualityOption = {
      id: 'hls:auto',
      height: 0,
      label: 'Авто',
      badge: activeCanonH > 0 ? formatQualityLabel(activeCanonH) : undefined,
      mode: 'hls',
      hlsLevelIndex: -1,
    };
    const levelOptions: PlayerQualityOption[] = validHlsLevels.map((lvl) => {
      const eff = effectiveVideoHeight(lvl.width, lvl.height);
      const canon = Number.parseInt(formatQualityLabel(eff), 10) || eff;
      return {
        id: `hls:${lvl.index}`,
        height: canon,
        label: formatQualityLabel(canon),
        badge: qualityBadgeForHeight(canon),
        mode: 'hls',
        hlsLevelIndex: lvl.index,
      };
    });
    const options = [autoOption, ...levelOptions];
    const selectedOpt =
      input.selectedHlsLevel >= 0
        ? levelOptions.find((opt) => opt.hlsLevelIndex === input.selectedHlsLevel)
        : undefined;
    const activeOpt = selectedOpt || autoOption;
    const triggerLabel = selectedOpt?.label || (activeCanonH > 0 ? formatQualityLabel(activeCanonH) : autoOption.label);
    return {
      options,
      activeId: activeOpt.id,
      triggerLabel,
    };
  }

  // 3. Local uploaded / MKV project video transcoded via /media/hls/start
  if (input.isLocalProjectVideo) {
    const srcEff = effectiveVideoHeight(0, input.sourceVideoHeight);
    const maxCap = srcEff >= 460 && srcEff < 1000 ? srcEff : 1080;
    const tiers = [1080, 720, 480].filter((t) => t <= maxCap);
    if (tiers.length === 0) tiers.push(480);
    const options: PlayerQualityOption[] = tiers.map((t) => ({
      id: `local:${t}`,
      height: t,
      label: formatQualityLabel(t),
      badge: qualityBadgeForHeight(t),
      mode: 'local',
    }));
    const activeH = input.localHlsHeight > 0 ? input.localHlsHeight : options[0].height;
    const activeOpt = options.find((opt) => opt.height === activeH) || options[0];
    return {
      options,
      activeId: activeOpt.id,
      triggerLabel: activeOpt.label,
    };
  }

  // 4. Single available quality readout
  if (variantOptions.length === 1) {
    return {
      options: variantOptions,
      activeId: variantOptions[0].id,
      triggerLabel: variantOptions[0].label,
    };
  }
  if (validHlsLevels.length === 1) {
    const eff = effectiveVideoHeight(validHlsLevels[0].width, validHlsLevels[0].height);
    const canon = Number.parseInt(formatQualityLabel(eff), 10) || eff;
    const single: PlayerQualityOption = {
      id: `hls:${validHlsLevels[0].index}`,
      height: canon,
      label: formatQualityLabel(canon),
      badge: qualityBadgeForHeight(canon),
      mode: 'hls',
      hlsLevelIndex: validHlsLevels[0].index,
    };
    return { options: [single], activeId: single.id, triggerLabel: single.label };
  }
  const fallbackH =
    parseQualityHeightFromLabel(input.activeSourceQuality) ||
    effectiveVideoHeight(0, input.activeHlsHeight) ||
    effectiveVideoHeight(0, input.sourceVideoHeight);
  if (fallbackH >= 460) {
    const canon = Number.parseInt(formatQualityLabel(fallbackH), 10) || fallbackH;
    const single: PlayerQualityOption = {
      id: `single:${canon}`,
      height: canon,
      label: formatQualityLabel(canon),
      badge: qualityBadgeForHeight(canon),
      mode: input.activeKind === 'hls' ? 'hls' : 'variant',
    };
    return { options: [single], activeId: single.id, triggerLabel: single.label };
  }

  return { options: [], activeId: '', triggerLabel: '' };
}
