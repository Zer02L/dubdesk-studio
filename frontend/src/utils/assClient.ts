import type { CharacterDTO, CueDTO, SubtitleStyle } from '../api/client';

const FONT_ASS_NAMES: Record<string, string> = {
  "'Manrope', sans-serif": 'Manrope',
  "'Plus Jakarta Sans', sans-serif": 'Plus Jakarta Sans',
  "'Montserrat', sans-serif": 'Montserrat',
  "'Rubik', sans-serif": 'Rubik',
  "'Oswald', sans-serif": 'Oswald',
  "'PT Serif', serif": 'PT Serif',
  "'JetBrains Mono', monospace": 'JetBrains Mono',
};

function hexToAssColor(hex: string, opacity = 1): string {
  const clean = hex.replace('#', '');
  const r = clean.slice(0, 2) || 'FF';
  const g = clean.slice(2, 4) || 'FF';
  const b = clean.slice(4, 6) || 'FF';
  const alphaByte = Math.round((1 - Math.max(0, Math.min(1, opacity))) * 255)
    .toString(16)
    .padStart(2, '0')
    .toUpperCase();
  return `&H${alphaByte}${b.toUpperCase()}${g.toUpperCase()}${r.toUpperCase()}`;
}

function formatAssMs(ms: number): string {
  const safe = Math.max(0, ms);
  const h = Math.floor(safe / 3600000);
  const m = Math.floor((safe % 3600000) / 60000);
  const s = Math.floor((safe % 60000) / 1000);
  const cs = Math.floor((safe % 1000) / 10);
  return `${h}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}.${String(cs).padStart(2, '0')}`;
}

export function buildClientASS(
  title: string,
  cues: CueDTO[],
  characters: CharacterDTO[],
  style: SubtitleStyle
): string {
  const fontName = FONT_ASS_NAMES[style.fontFamily] || 'liberation sans';
  const fontSize = Math.round((style.fontSize || 28) * 1.9);
  const boldFlag = style.fontWeight >= 600 ? -1 : 0;
  const primaryColor = hexToAssColor(style.textColor || '#FFFFFF', 1);
  const outlineColor =
    style.bgMode !== 'none'
      ? hexToAssColor(style.bgColor, style.bgOpacity)
      : hexToAssColor(style.outlineColor, style.outlineEnabled ? 1 : 0);
  const backColor =
    style.bgMode !== 'none'
      ? hexToAssColor(style.bgColor, style.bgOpacity)
      : hexToAssColor(style.shadowColor, style.shadowEnabled ? style.shadowOpacity : 0);
  const borderStyle = style.bgMode !== 'none' ? 3 : 1;
  const outline =
    style.bgMode !== 'none'
      ? Math.max(4, Math.round(style.bgPaddingY * 0.8))
      : style.outlineEnabled
        ? style.outlineWidth
        : 0;
  const shadow = style.shadowEnabled ? Math.round(Math.hypot(style.shadowOffsetX, style.shadowOffsetY)) : 0;
  const alignment = style.textAlign === 'left' ? 1 : style.textAlign === 'right' ? 3 : 2;
  const marginV = Math.round(((style.bottomOffset || 8) / 100) * 1080);

  const charMap = new Map(characters.map((c) => [c.id, c]));
  const sorted = [...cues].sort((a, b) => a.start_ms - b.start_ms);

  const header = `[Script Info]
Title: ${title || 'DubDesk Preview'}
ScriptType: v4.00+
PlayResX: 1920
PlayResY: 1080
ScaledBorderAndShadow: yes

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
Style: Default,${fontName},${fontSize},${primaryColor},&H000000FF,${outlineColor},${backColor},${boldFlag},0,0,0,100,100,${style.letterSpacing},0,${borderStyle},${outline},${shadow},${alignment},60,60,${marginV},1

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text`;

  const rows = sorted.map((c) => {
    const speaker = (charMap.get(c.character_id || '')?.name || 'Unknown').replace(/,/g, ' ');
    const prefix = style.showSpeakerName && speaker !== 'Unknown' ? `${speaker}: ` : '';
    const safeText = `${prefix}${c.text}`.replace(/\n/g, '\\N');
    return `Dialogue: 0,${formatAssMs(c.start_ms)},${formatAssMs(c.end_ms)},Default,${speaker},0,0,0,,${safeText}`;
  });

  return `${header}\n${rows.join('\n')}\n`;
}
