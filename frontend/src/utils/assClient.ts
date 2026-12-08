import type { ActorDTO, CharacterDTO, CueDTO, SubtitleStyle } from '../api/client';
import { normalizeSubtitleBgMode, normalizeSubtitleBottomOffset, normalizeSubtitleFontFamily } from './studioConstants';

function hexToAssColor(hex: string, opacity = 1): string {
  const clean = (hex || '').replace('#', '').trim();
  const full =
    clean.length === 3
      ? clean
          .split('')
          .map((c) => c + c)
          .join('')
      : clean.padEnd(6, 'F').slice(0, 6);
  const r = full.slice(0, 2) || 'FF';
  const g = full.slice(2, 4) || 'FF';
  const b = full.slice(4, 6) || 'FF';
  const alphaByte = Math.round((1 - Math.max(0, Math.min(1, opacity))) * 255)
    .toString(16)
    .padStart(2, '0')
    .toUpperCase();
  return `&H${alphaByte}${b.toUpperCase()}${g.toUpperCase()}${r.toUpperCase()}`;
}

function hexToAssTagBGR(hex: string): string {
  const clean = (hex || '').replace('#', '').trim();
  const full =
    clean.length === 3
      ? clean
          .split('')
          .map((c) => c + c)
          .join('')
      : clean.padEnd(6, 'F').slice(0, 6);
  const r = full.slice(0, 2) || 'FF';
  const g = full.slice(2, 4) || 'FF';
  const b = full.slice(4, 6) || 'FF';
  return `&H${b.toUpperCase()}${g.toUpperCase()}${r.toUpperCase()}&`;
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
  style: SubtitleStyle,
  actors: ActorDTO[] = []
): string {
  const fontName = normalizeSubtitleFontFamily(style.fontFamily);
  const fontSize = Math.round((style.fontSize || 28) * 1.9);
  const boldFlag = style.fontWeight >= 600 ? -1 : 0;
  const bgActive = normalizeSubtitleBgMode(style.bgMode) !== 'none';
  const primaryColor = hexToAssColor(style.textColor || '#FFFFFF', 1);
  const outlineColor = bgActive
    ? hexToAssColor(style.bgColor, style.bgOpacity)
    : hexToAssColor(style.outlineColor, style.outlineEnabled ? 1 : 0);
  const backColor = bgActive
    ? hexToAssColor(style.bgColor, style.bgOpacity)
    : hexToAssColor(style.shadowColor, style.shadowEnabled ? style.shadowOpacity : 0);
  const borderStyle = bgActive ? 3 : 1;
  const outline = bgActive
    ? Math.max(4, Math.round(style.bgPaddingY * 0.8))
    : style.outlineEnabled
      ? style.outlineWidth
      : 0;
  const shadow = style.shadowEnabled ? Math.round(Math.hypot(style.shadowOffsetX, style.shadowOffsetY)) : 0;
  const alignment = style.textAlign === 'left' ? 1 : style.textAlign === 'right' ? 3 : 2;
  const bottomPct = normalizeSubtitleBottomOffset(style.bottomOffset);
  const marginV = Math.round((bottomPct / 100) * 1080);

  const charMap = new Map(characters.map((c) => [c.id, c]));
  const actorMap = new Map(actors.map((a) => [a.id, a]));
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

  const secSize = Math.max(20, Math.round(fontSize * 0.78));

  const rows = sorted.map((c) => {
    const ch = charMap.get(c.character_id || '');
    const act = ch?.actor_id ? actorMap.get(ch.actor_id) : undefined;
    const speaker = (ch?.name || 'Unknown').replace(/,/g, ' ');
    const trackColor = act?.color_hex || ch?.color_hex || '';

    let tags = '';
    if (style.textColorFromActor && trackColor) {
      tags += `\\c${hexToAssTagBGR(trackColor)}`;
    }
    if (style.shadowColorFromActor && trackColor) {
      tags += `\\4c${hexToAssTagBGR(trackColor)}`;
    }
    const prefixTag = tags ? `{${tags}}` : '';

    let speakerPrefix = '';
    if (style.showSpeakerName && speaker !== 'Unknown') {
      if (style.speakerColorFromTrack && ch?.color_hex) {
        const baseColor = style.textColorFromActor && trackColor ? trackColor : style.textColor || '#FFFFFF';
        speakerPrefix = `{\\c${hexToAssTagBGR(ch.color_hex)}}${speaker}: {\\c${hexToAssTagBGR(baseColor)}}`;
      } else {
        speakerPrefix = `${speaker}: `;
      }
    }

    let safeText = `${prefixTag}${speakerPrefix}${c.text}`.replace(/\n/g, '\\N');
    if (style.showSecondaryLang && c.secondary_text?.trim()) {
      const sec = c.secondary_text.replace(/\n/g, '\\N');
      safeText += `\\N{\\fs${secSize}\\c&HDDDDDD&}${sec}`;
    }
    return `Dialogue: 0,${formatAssMs(c.start_ms)},${formatAssMs(c.end_ms)},Default,${speaker},0,0,0,,${safeText}`;
  });

  return `${header}\n${rows.join('\n')}\n`;
}
