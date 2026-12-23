import type { MediaAssetDTO } from '../api/client';
import bridgeCockpitImg from '../assets/images/anime_scene_bridge_cockpit_1796198122881.webp';
import neonAlleyImg from '../assets/images/anime_scene_neon_alley_1796198126228.webp';
import noirStationImg from '../assets/images/anime_scene_noir_station_1796198124503.webp';

export interface ProbeAudioStream {
  index: number;
  codec_name?: string;
  language?: string;
  title?: string;
}

export interface ProbeSubStream {
  index: number;
  codec_name?: string;
  language?: string;
  title?: string;
}

/** Parses ffprobe audio/subtitle streams and optional video height from the latest original_video asset. */
export function parseOriginalVideoCodecInfo(mediaAssets?: MediaAssetDTO[]): {
  audioStreams: ProbeAudioStream[];
  subtitleStreams: ProbeSubStream[];
  videoHeight: number;
} {
  const assets = mediaAssets || [];
  const orig = [...assets].reverse().find((a) => a.kind === 'original_video');
  if (!orig?.codec_info_json) {
    return { audioStreams: [], subtitleStreams: [], videoHeight: 0 };
  }
  try {
    const parsed = JSON.parse(orig.codec_info_json) as {
      audio_streams?: ProbeAudioStream[];
      subtitle_streams?: ProbeSubStream[];
      height?: number;
    };
    return {
      audioStreams: parsed.audio_streams || [],
      subtitleStreams: parsed.subtitle_streams || [],
      videoHeight: typeof parsed.height === 'number' && parsed.height > 0 ? parsed.height : 0,
    };
  } catch {
    return { audioStreams: [], subtitleStreams: [], videoHeight: 0 };
  }
}

export const STUDIO_PALETTE = [
  '#3B82F6',
  '#14B8A6',
  '#F59E0B',
  '#EC4899',
  '#8B5CF6',
  '#10B981',
  '#F97316',
  '#06B6D4',
] as const;

export const ACTOR_VOICE_TYPES = [
  'Тенор · универсальный',
  'Лирический тенор',
  'Драматический тенор',
  'Баритон',
  'Бас',
  'Сопрано',
  'Меццо-сопрано',
  'Контральто / Альт',
  'Детский / Юный',
  'Характерный / Гротеск',
  'Универсальный голос',
] as const;

export const SUBTITLE_FONTS = [
  { id: 'Manrope', label: 'Manrope (Современный UI)' },
  { id: 'Montserrat', label: 'Montserrat (Кино / Фансаб)' },
  { id: 'Rubik', label: 'Rubik (Мягкий экранный)' },
  { id: 'Plus Jakarta Sans', label: 'Plus Jakarta Sans' },
  { id: 'Oswald', label: 'Oswald (Плакатный титр)' },
  { id: 'PT Serif', label: 'PT Serif (Драма / Титры)' },
  { id: 'JetBrains Mono', label: 'JetBrains Mono (Технический)' },
] as const;

export function normalizeSubtitleFontFamily(raw?: string): string {
  const s = (raw || '').toLowerCase();
  for (const f of SUBTITLE_FONTS) {
    if (s.includes(f.id.toLowerCase())) {
      return f.id;
    }
  }
  return 'Manrope';
}

export function normalizeSubtitleBgMode(raw?: string): 'none' | 'per-line' | 'box' {
  switch ((raw || '').toLowerCase()) {
    case 'per-line':
    case 'pill':
      return 'per-line';
    case 'box':
    case 'bar':
      return 'box';
    default:
      return 'none';
  }
}

export function normalizeSubtitleBottomOffset(raw?: number): number {
  if (raw == null || Number.isNaN(raw)) return 8;
  if (raw > 40) {
    return Math.min(35, Math.max(0, Math.round(raw * 0.25 * 2) / 2));
  }
  return Math.min(35, Math.max(0, Math.round(raw * 2) / 2));
}

export function hexToRgba(hex: string, opacity: number): string {
  const clean = (hex || '').replace('#', '').trim();
  const full =
    clean.length === 3
      ? clean
          .split('')
          .map((c) => c + c)
          .join('')
      : clean.padEnd(6, '0').slice(0, 6);
  const r = Number.parseInt(full.slice(0, 2), 16) || 0;
  const g = Number.parseInt(full.slice(2, 4), 16) || 0;
  const b = Number.parseInt(full.slice(4, 6), 16) || 0;
  const a = Math.max(0, Math.min(1, opacity));
  return `rgba(${r}, ${g}, ${b}, ${a})`;
}

export const GENDER_META: Record<string, { label: string; short: string; cls: string }> = {
  male: {
    label: 'Мужской голос',
    short: 'М',
    cls: 'bg-sky-500/15 text-sky-300 border-sky-500/30',
  },
  female: {
    label: 'Женский голос',
    short: 'Ж',
    cls: 'bg-rose-500/15 text-rose-300 border-rose-500/30',
  },
  neutral: {
    label: 'Универсальный',
    short: 'Уни',
    cls: 'bg-zinc-700/40 text-zinc-300 border-zinc-600/50',
  },
};

export const CUE_STATUS_META: Record<string, { label: string; badgeCls: string; dotCls: string }> = {
  pending: {
    label: 'Ожидает',
    badgeCls: 'bg-zinc-800/80 text-zinc-300 border-zinc-700',
    dotCls: 'bg-zinc-400',
  },
  recorded: {
    label: 'Записана',
    badgeCls: 'bg-amber-500/15 text-amber-300 border-amber-500/30',
    dotCls: 'bg-amber-400',
  },
  approved: {
    label: 'Утверждена',
    badgeCls: 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30',
    dotCls: 'bg-emerald-400',
  },
  retake: {
    label: 'Переснять',
    badgeCls: 'bg-rose-500/15 text-rose-300 border-rose-500/30',
    dotCls: 'bg-rose-400',
  },
};

export const STORYBOARD_FALLBACK_FRAMES = [
  { startMs: 0, src: neonAlleyImg, caption: 'Кадр 01 · Городской сектор · Ориентир синхронизации' },
  { startMs: 24000, src: bridgeCockpitImg, caption: 'Кадр 02 · Мостик корабля · Диалоговая сцена' },
  { startMs: 48000, src: noirStationImg, caption: 'Кадр 03 · Орбитальный терминал · Финал сцены' },
] as const;

export function pickStoryboardFrame(timeMs: number) {
  for (let i = STORYBOARD_FALLBACK_FRAMES.length - 1; i >= 0; i--) {
    if (timeMs >= STORYBOARD_FALLBACK_FRAMES[i].startMs) {
      return STORYBOARD_FALLBACK_FRAMES[i];
    }
  }
  return STORYBOARD_FALLBACK_FRAMES[0];
}

export function formatTimecode(ms: number): string {
  const safe = Math.max(0, Math.round(ms));
  const totalSec = Math.floor(safe / 1000);
  const mins = Math.floor(totalSec / 60);
  const secs = totalSec % 60;
  const tenths = Math.floor((safe % 1000) / 100);
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}.${tenths}`;
}

export function formatFullTimecode(ms: number): string {
  const safe = Math.max(0, Math.round(ms));
  const mins = Math.floor(safe / 60000);
  const secs = Math.floor((safe % 60000) / 1000);
  const millis = safe % 1000;
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}.${String(millis).padStart(3, '0')}`;
}

export function formatCentisecondsTimecode(ms: number): string {
  const safe = Math.max(0, Math.round(ms));
  const mins = Math.floor(safe / 60000);
  const secs = Math.floor((safe % 60000) / 1000);
  const centis = Math.floor((safe % 1000) / 10);
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}.${String(centis).padStart(2, '0')}`;
}

export function formatDurationShort(sec: number): string {
  const s = Math.max(0, Math.round(sec));
  const m = Math.floor(s / 60);
  const rem = s % 60;
  if (m === 0) return `${rem}с`;
  return `${m}м ${rem}с`;
}

export const VIDEO_PROVIDER_SITE_MAP: Record<string, string> = {
  nyaa_torrserve: 'nyaa.si',
  ru_yummyanime: 'ru.yummyani.me',
  yummyanime_tv: 'yummyanime.tv',
  kodik_yummy: 'old.yummyani.me',
  anisubtv: 'anisub.tv',
  otakujoy: 'otakujoy.fun',
  animejoy: 'animejoy.ru',
  rutube: 'rutube.ru',
  anilibria: 'anilibria.top',
  jutsu_tv: 'jutsu.tv',
  kinopoisk_mirror: 'kinokino.win',
};

export const PRIORITY_VIDEO_PROVIDERS = new Set(['ru_yummyanime', 'yummyanime_tv', 'kodik_yummy']);

export function formatVideoSourceSite(provider?: string, sourceSite?: string, fallbackUrl?: string): string {
  const explicit = (sourceSite || '').trim();
  if (explicit) return explicit;
  const prov = (provider || '').trim();
  if (prov && VIDEO_PROVIDER_SITE_MAP[prov]) return VIDEO_PROVIDER_SITE_MAP[prov];
  if (fallbackUrl) {
    try {
      const host = new URL(fallbackUrl).hostname.replace(/^www\./, '');
      if (host) return host;
    } catch {
      // Ignore relative or invalid URLs
    }
  }
  return prov;
}

export function isPriorityVideoSource(provider?: string, sourceSite?: string): boolean {
  if (provider && PRIORITY_VIDEO_PROVIDERS.has(provider)) return true;
  const site = (sourceSite || '').toLowerCase().trim();
  return (
    site === 'ru.yummyani.me' ||
    site === 'yummyani.me' ||
    site.endsWith('.yummyani.me') ||
    site === 'yummyanime.tv' ||
    site.endsWith('.yummyanime.tv') ||
    site === 'api.yani.tv' ||
    site === 'yani.tv'
  );
}

export interface StreamAvailabilityBadge {
  label: string;
  cls: string;
  dotCls: string;
  title: string;
}

export function streamAvailabilityBadge(src: {
  availability?: string;
  availability_error?: string;
}): StreamAvailabilityBadge {
  if (src.availability === 'available') {
    return {
      label: 'Доступен',
      cls: 'border-ready/40 bg-ready/15 text-ready',
      dotCls: 'bg-ready',
      title: 'Поток проверен и доступен',
    };
  }
  if (src.availability === 'unavailable') {
    const err = (src.availability_error || '').trim();
    return {
      label: err ? `Недоступен · ${err}` : 'Недоступен',
      cls: 'border-record/40 bg-record/15 text-record',
      dotCls: 'bg-record',
      title: err || 'Поток недоступен',
    };
  }
  const reason = (src.availability_error || '').trim();
  return {
    label: reason || 'Не проверен',
    cls: 'border-hairline bg-canvas text-ink-muted',
    dotCls: 'bg-ink-muted',
    title: reason || 'Доступность ещё не проверена',
  };
}

export function resolveStreamKind(streamType?: string): 'hls' | 'mp4' | 'mkv' {
  if (streamType === 'hls') return 'hls';
  if (streamType === 'mkv') return 'mkv';
  return 'mp4';
}

const CHARACTER_ROLE_LABELS: Record<string, string> = {
  main: 'Главный',
  supporting: 'Второстепенный',
  background: 'Эпизодический',
};

export function formatCharacterRole(role?: string | null): string {
  const key = (role || '').trim().toLowerCase();
  return CHARACTER_ROLE_LABELS[key] || (role || '').trim();
}
