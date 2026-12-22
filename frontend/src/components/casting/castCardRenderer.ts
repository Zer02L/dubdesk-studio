import { proxiedImageUrl, type ActorDTO, type ActorWorkload, type CharacterDTO } from '../../api/client';
import { formatDurationShort, hexToRgba } from '../../utils/studioConstants';

export type CastCardLayout = 'cards' | 'by-actor';
export type CastCardScope = 'episode' | 'unassigned' | 'all';

export interface CastCardOptions {
  layout: CastCardLayout;
  scope: CastCardScope;
  showCueCount: boolean;
  showActorSummary: boolean;
  showHeader: boolean;
  showGender: boolean;
  customNote: string;
}

export interface CastCardInput {
  title: string;
  episodeBadge: string;
  posterUrl?: string;
  characters: CharacterDTO[];
  actors: ActorDTO[];
  cueCountByChar: Map<string, number>;
  totalCues: number;
  workloadsByActor: Map<string, ActorWorkload>;
  isMainFn: (ch: CharacterDTO) => boolean;
  isHighDialogueFn: (charId: string) => boolean;
  options: CastCardOptions;
}

export interface CastCardMetrics {
  width: number;
  height: number;
  dpr: number;
  columns: number;
}

const DISCORD_WEBHOOK_HOSTS = new Set(['discord.com', 'discordapp.com', 'ptb.discord.com', 'canary.discord.com']);
const DISCORD_WEBHOOK_PATH_RE = /^\/api(?:\/v\d{1,2})?\/webhooks\/\d{10,25}\/[A-Za-z0-9._-]{8,128}$/;
const DISCORD_SNOWFLAKE_RE = /^\d{10,25}$/;
const DISCORD_MARKDOWN_MAX_CHARS = 1950;

const LOGICAL_WIDTH = 1360;
const OUTER_PAD = 36;
const CONTENT_WIDTH = LOGICAL_WIDTH - OUTER_PAD * 2;
const SECTION_GAP = 24;
const SECTION_HEADER_H = 38;
const CARD_GAP = 18;
const CARD_BODY_H = 122;
const HEADER_H_BASE = 140;
const HEADER_H_WITH_NOTE = 172;
const FOOTER_H = 44;
const ACTOR_PILL_ROW_H = 38;
const GROUP_GAP = 18;
const GROUP_HEADER_H = 58;
const GROUP_ROW_H = 66;
const GROUP_PAD_BOTTOM = 12;

const COLORS = {
  canvas: '#0D0F13',
  canvasDeep: '#090B10',
  surface: '#14171D',
  elevated: '#1B1F28',
  hairline: '#252A35',
  borderStrong: '#323948',
  ink: '#E6EAF2',
  inkMuted: '#9BA4B5',
  inkSubtle: '#6C7486',
  amber: '#F59E0B',
  amberTint: '#251B0C',
  teal: '#14B8A6',
  ready: '#16A34A',
  readyTint: '#0D2316',
  sky: '#38BDF8',
  skyTint: '#112536',
  rose: '#FB7185',
  roseTint: '#311520',
};

const FONT_DISPLAY = '"Plus Jakarta Sans", "Manrope", system-ui, -apple-system, sans-serif';
const FONT_SANS = '"Manrope", system-ui, -apple-system, sans-serif';
const FONT_MONO = '"JetBrains Mono", ui-monospace, SFMono-Regular, monospace';

interface ActorGroup {
  key: string;
  actor: ActorDTO | null;
  label: string;
  color: string;
  gender: string;
  characters: CharacterDTO[];
  cueCount: number;
  totalDurationMs: number;
}

interface CardsLayoutPlan {
  columns: number;
  cardWidth: number;
  portraitHeight: number;
  cardHeight: number;
  headerHeight: number;
  summaryRows: number;
  summaryHeight: number;
  mainChars: CharacterDTO[];
  supportingChars: CharacterDTO[];
  sections: Array<{ key: 'main' | 'supporting'; label: string; items: CharacterDTO[] }>;
  totalHeight: number;
}

interface GroupsLayoutPlan {
  columns: number;
  colWidth: number;
  headerHeight: number;
  groups: ActorGroup[];
  columnAssignments: Array<{ group: ActorGroup; col: number; y: number; h: number }>;
  totalHeight: number;
}

export function isValidDiscordWebhookUrl(raw: string): boolean {
  const trimmed = raw.trim();
  if (!trimmed) return false;
  let u: URL;
  try {
    u = new URL(trimmed);
  } catch {
    return false;
  }
  if (u.protocol !== 'https:' || u.username || u.password || u.hash || u.port) return false;
  const host = u.hostname.toLowerCase();
  if (!DISCORD_WEBHOOK_HOSTS.has(host)) return false;
  if (!DISCORD_WEBHOOK_PATH_RE.test(u.pathname)) return false;
  for (const [key, value] of u.searchParams.entries()) {
    if (key === 'thread_id') {
      if (!DISCORD_SNOWFLAKE_RE.test(value)) return false;
    } else if (key === 'wait') {
      if (value !== 'true' && value !== 'false') return false;
    } else {
      return false;
    }
  }
  return true;
}

function cleanFilenamePart(raw: string): string {
  return raw
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9а-яё]+/gi, '_')
    .replace(/^_+|_+$/g, '')
    .slice(0, 48);
}

export function buildCastCardFilename(title: string, episodeBadge: string): string {
  const parts = [cleanFilenamePart(title), cleanFilenamePart(episodeBadge)].filter(Boolean);
  if (parts.length === 0) return 'dubdesk_roles.png';
  return `${parts.join('_')}_roles.png`;
}

function pluralRoles(count: number): string {
  const mod100 = count % 100;
  const mod10 = count % 10;
  if (mod100 >= 11 && mod100 <= 14) return 'ролей';
  if (mod10 === 1) return 'роль';
  if (mod10 >= 2 && mod10 <= 4) return 'роли';
  return 'ролей';
}

function formatActorDiscordLabel(actor: ActorDTO): string {
  const mention =
    actor.discord_user_id && DISCORD_SNOWFLAKE_RE.test(actor.discord_user_id.trim())
      ? ` <@${actor.discord_user_id.trim()}>`
      : '';
  return `${actor.name}${mention}`;
}

function buildActorGroups(input: CastCardInput): ActorGroup[] {
  const actorMap = new Map<string, ActorDTO>();
  for (const a of input.actors) actorMap.set(a.id, a);

  const byActorId = new Map<string, CharacterDTO[]>();
  const unassigned: CharacterDTO[] = [];

  for (const ch of input.characters) {
    if (ch.actor_id && actorMap.has(ch.actor_id)) {
      const list = byActorId.get(ch.actor_id) || [];
      list.push(ch);
      byActorId.set(ch.actor_id, list);
    } else {
      unassigned.push(ch);
    }
  }

  const groups: ActorGroup[] = [];
  for (const [actorId, chars] of byActorId.entries()) {
    const actor = actorMap.get(actorId);
    if (!actor) continue;
    const cueCount = chars.reduce((sum, ch) => sum + (input.cueCountByChar.get(ch.id) || 0), 0);
    const workload = input.workloadsByActor.get(actorId);
    groups.push({
      key: actor.id,
      actor,
      label: actor.name,
      color: actor.color_hex || COLORS.amber,
      gender: actor.gender || 'neutral',
      characters: chars,
      cueCount,
      totalDurationMs: workload?.total_duration_ms || 0,
    });
  }

  groups.sort((a, b) => {
    if (a.cueCount !== b.cueCount) return b.cueCount - a.cueCount;
    if (a.characters.length !== b.characters.length) return b.characters.length - a.characters.length;
    return a.label.localeCompare(b.label, 'ru');
  });

  if (unassigned.length > 0) {
    const cueCount = unassigned.reduce((sum, ch) => sum + (input.cueCountByChar.get(ch.id) || 0), 0);
    groups.push({
      key: '__unassigned__',
      actor: null,
      label: 'Свободные роли',
      color: COLORS.amber,
      gender: 'neutral',
      characters: unassigned,
      cueCount,
      totalDurationMs: 0,
    });
  }

  return groups;
}

export function buildCastDiscordMarkdown(input: CastCardInput): string {
  const actorMap = new Map<string, ActorDTO>();
  for (const a of input.actors) actorMap.set(a.id, a);

  const lines: string[] = [];
  const badge = input.episodeBadge.trim();
  const title = input.title.trim() || 'Проект';
  lines.push(badge ? `🎬 **${title}** \`${badge}\`` : `🎬 **${title}**`);

  const note = input.options.customNote.trim();
  if (note) {
    lines.push(`> ${note}`);
  }

  if (input.characters.length === 0) {
    lines.push('', '_Список ролей пуст._');
  } else if (input.options.layout === 'by-actor') {
    const groups = buildActorGroups(input);
    lines.push('');
    for (const group of groups) {
      const roleItems = group.characters.map((ch) => {
        const cCount = input.cueCountByChar.get(ch.id) || 0;
        return input.options.showCueCount && cCount > 0 ? `${ch.name} (${cCount})` : ch.name;
      });
      if (group.actor) {
        const countPart =
          input.options.showCueCount && group.cueCount > 0
            ? `${group.characters.length} ${pluralRoles(group.characters.length)} (${group.cueCount} репл.)`
            : `${group.characters.length} ${pluralRoles(group.characters.length)}`;
        lines.push(`• **${formatActorDiscordLabel(group.actor)}** — ${countPart}: ${roleItems.join(', ')}`);
      } else {
        lines.push(`• **Свободные роли:** ${roleItems.join(', ')}`);
      }
    }
  } else {
    const mainChars = input.characters.filter((ch) => input.isMainFn(ch) || input.isHighDialogueFn(ch.id));
    const supportingChars = input.characters.filter((ch) => !(input.isMainFn(ch) || input.isHighDialogueFn(ch.id)));
    const formatCharLine = (ch: CharacterDTO) => {
      const cCount = input.cueCountByChar.get(ch.id) || 0;
      const cueSuffix = input.options.showCueCount && cCount > 0 ? ` (${cCount} репл.)` : '';
      const actor = ch.actor_id ? actorMap.get(ch.actor_id) : undefined;
      const actorPart = actor ? formatActorDiscordLabel(actor) : '_не назначен_';
      return `• **${ch.name}**${cueSuffix} — ${actorPart}`;
    };

    if (mainChars.length > 0) {
      lines.push('', '**Основные персонажи:**');
      for (const ch of mainChars) lines.push(formatCharLine(ch));
    }
    if (supportingChars.length > 0) {
      lines.push('', '**Второстепенные персонажи:**');
      for (const ch of supportingChars) lines.push(formatCharLine(ch));
    }
  }

  const joined = lines.join('\n');
  if (joined.length <= DISCORD_MARKDOWN_MAX_CHARS) return joined;
  return `${joined.slice(0, DISCORD_MARKDOWN_MAX_CHARS - 1).trimEnd()}…`;
}

export async function loadCastCardImages(
  rawUrls: string[],
  cache?: Map<string, HTMLImageElement | null>,
  timeoutMs = 4500
): Promise<Map<string, HTMLImageElement>> {
  const unique = Array.from(new Set(rawUrls.map((u) => u.trim()).filter(Boolean)));
  const result = new Map<string, HTMLImageElement>();

  await Promise.all(
    unique.map(async (rawUrl) => {
      if (cache?.has(rawUrl)) {
        const cached = cache.get(rawUrl);
        if (cached) result.set(rawUrl, cached);
        return;
      }

      const src = proxiedImageUrl(rawUrl);
      if (!src) {
        cache?.set(rawUrl, null);
        return;
      }

      const loaded = await new Promise<HTMLImageElement | null>((resolve) => {
        const img = new Image();
        let settled = false;
        const onLoad = () => finish(img.naturalWidth > 0 ? img : null);
        const onError = () => finish(null);
        const finish = (val: HTMLImageElement | null) => {
          if (settled) return;
          settled = true;
          clearTimeout(timer);
          img.removeEventListener('load', onLoad);
          img.removeEventListener('error', onError);
          resolve(val);
        };
        const timer = setTimeout(() => finish(null), timeoutMs);
        img.decoding = 'async';
        img.addEventListener('load', onLoad, { once: true });
        img.addEventListener('error', onError, { once: true });
        img.src = src;
      });

      cache?.set(rawUrl, loaded);
      if (loaded) result.set(rawUrl, loaded);
    })
  );

  return result;
}

function estimateActorPillWidth(label: string): number {
  return Math.round(52 + label.length * 7.6);
}

function computeSummaryRows(groups: ActorGroup[], showCueCount: boolean): number {
  const assigned = groups.filter((g) => g.actor !== null);
  if (assigned.length === 0) return 0;
  let rows = 1;
  let x = 0;
  for (const g of assigned) {
    const stat =
      showCueCount && g.cueCount > 0
        ? `${g.label} · ${g.characters.length} · ${g.cueCount} репл.`
        : `${g.label} · ${g.characters.length}`;
    const pillW = Math.min(CONTENT_WIDTH, estimateActorPillWidth(stat));
    if (x > 0 && x + pillW > CONTENT_WIDTH) {
      rows += 1;
      x = 0;
    }
    x += pillW + 10;
  }
  return rows;
}

function pickGridColumns(count: number): number {
  if (count <= 2) return 2;
  if (count === 3) return 3;
  if (count <= 12) return 4;
  return 5;
}

function planCardsLayout(input: CastCardInput): CardsLayoutPlan {
  const columns = pickGridColumns(input.characters.length);
  const cardWidth = Math.floor((CONTENT_WIDTH - CARD_GAP * (columns - 1)) / columns);
  const portraitHeight = Math.round(cardWidth * 1.05);
  const cardHeight = portraitHeight + CARD_BODY_H;

  const mainChars = input.characters.filter((ch) => input.isMainFn(ch) || input.isHighDialogueFn(ch.id));
  const supportingChars = input.characters.filter((ch) => !(input.isMainFn(ch) || input.isHighDialogueFn(ch.id)));

  const sections: CardsLayoutPlan['sections'] = [];
  if (mainChars.length > 0) {
    sections.push({ key: 'main', label: 'ОСНОВНЫЕ ПЕРСОНАЖИ', items: mainChars });
  }
  if (supportingChars.length > 0) {
    sections.push({ key: 'supporting', label: 'ВТОРОСТЕПЕННЫЕ ПЕРСОНАЖИ', items: supportingChars });
  }

  const headerHeight = input.options.showHeader
    ? input.options.customNote.trim()
      ? HEADER_H_WITH_NOTE
      : HEADER_H_BASE
    : 0;

  const groups = buildActorGroups(input);
  const summaryRows =
    input.options.showActorSummary && groups.some((g) => g.actor !== null)
      ? computeSummaryRows(groups, input.options.showCueCount)
      : 0;
  const summaryHeight = summaryRows > 0 ? summaryRows * ACTOR_PILL_ROW_H + (summaryRows - 1) * 8 + 18 : 0;

  let y = OUTER_PAD;
  if (headerHeight > 0) y += headerHeight + 22;
  if (summaryHeight > 0) y += summaryHeight + 10;

  if (sections.length === 0) {
    y += 180;
  } else {
    sections.forEach((section, idx) => {
      const rows = Math.ceil(section.items.length / columns);
      y += SECTION_HEADER_H + 14 + rows * cardHeight + Math.max(0, rows - 1) * CARD_GAP;
      if (idx < sections.length - 1) y += SECTION_GAP;
    });
  }

  y += 24 + FOOTER_H + OUTER_PAD;

  return {
    columns,
    cardWidth,
    portraitHeight,
    cardHeight,
    headerHeight,
    summaryRows,
    summaryHeight,
    mainChars,
    supportingChars,
    sections,
    totalHeight: y,
  };
}

function planGroupsLayout(input: CastCardInput): GroupsLayoutPlan {
  const groups = buildActorGroups(input);
  const columns = groups.length <= 2 ? 1 : 2;
  const colWidth = columns === 1 ? CONTENT_WIDTH : Math.floor((CONTENT_WIDTH - GROUP_GAP) / 2);

  const headerHeight = input.options.showHeader
    ? input.options.customNote.trim()
      ? HEADER_H_WITH_NOTE
      : HEADER_H_BASE
    : 0;

  const startY = OUTER_PAD + (headerHeight > 0 ? headerHeight + 22 : 0);
  const colHeights = Array.from({ length: columns }, () => startY);
  const columnAssignments: GroupsLayoutPlan['columnAssignments'] = [];

  for (const group of groups) {
    const h = GROUP_HEADER_H + Math.max(1, group.characters.length) * GROUP_ROW_H + GROUP_PAD_BOTTOM;
    let targetCol = 0;
    for (let i = 1; i < columns; i++) {
      if (colHeights[i] < colHeights[targetCol]) targetCol = i;
    }
    columnAssignments.push({ group, col: targetCol, y: colHeights[targetCol], h });
    colHeights[targetCol] += h + GROUP_GAP;
  }

  const maxBottom = groups.length === 0 ? startY + 180 : Math.max(...colHeights.map((v) => v - GROUP_GAP));
  const totalHeight = maxBottom + 24 + FOOTER_H + OUTER_PAD;

  return {
    columns,
    colWidth,
    headerHeight,
    groups,
    columnAssignments,
    totalHeight,
  };
}

export function computeCastCardMetrics(input: CastCardInput): CastCardMetrics {
  const plan = input.options.layout === 'by-actor' ? planGroupsLayout(input) : planCardsLayout(input);
  const height = plan.totalHeight;
  const dpr = height <= 2600 ? 1.5 : 1;
  return {
    width: LOGICAL_WIDTH,
    height,
    dpr,
    columns: plan.columns,
  };
}

function drawRoundedRectPath(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  radius: number
): void {
  const r = Math.max(0, Math.min(radius, w / 2, h / 2));
  ctx.beginPath();
  ctx.moveTo(x + r, y);
  ctx.lineTo(x + w - r, y);
  ctx.quadraticCurveTo(x + w, y, x + w, y + r);
  ctx.lineTo(x + w, y + h - r);
  ctx.quadraticCurveTo(x + w, y + h, x + w - r, y + h);
  ctx.lineTo(x + r, y + h);
  ctx.quadraticCurveTo(x, y + h, x, y + h - r);
  ctx.lineTo(x, y + r);
  ctx.quadraticCurveTo(x, y, x + r, y);
  ctx.closePath();
}

function fillRoundedRect(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  r: number,
  fill: string
): void {
  drawRoundedRectPath(ctx, x, y, w, h, r);
  ctx.fillStyle = fill;
  ctx.fill();
}

function strokeRoundedRect(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  r: number,
  stroke: string,
  lineWidth = 1,
  dash?: number[]
): void {
  ctx.save();
  if (dash && typeof ctx.setLineDash === 'function') {
    ctx.setLineDash(dash);
  }
  drawRoundedRectPath(ctx, x, y, w, h, r);
  ctx.strokeStyle = stroke;
  ctx.lineWidth = lineWidth;
  ctx.stroke();
  ctx.restore();
}

function measureTextWidth(ctx: CanvasRenderingContext2D, text: string): number {
  if (typeof ctx.measureText === 'function') {
    return ctx.measureText(text).width;
  }
  return text.length * 8;
}

function truncateText(ctx: CanvasRenderingContext2D, text: string, maxWidth: number): string {
  const clean = text.trim();
  if (!clean || maxWidth <= 0) return '';
  if (measureTextWidth(ctx, clean) <= maxWidth) return clean;
  const ellipsis = '…';
  let lo = 0;
  let hi = clean.length;
  while (lo < hi) {
    const mid = Math.ceil((lo + hi) / 2);
    if (measureTextWidth(ctx, clean.slice(0, mid).trimEnd() + ellipsis) <= maxWidth) {
      lo = mid;
    } else {
      hi = mid - 1;
    }
  }
  return clean.slice(0, lo).trimEnd() + ellipsis;
}

function wrapLines(ctx: CanvasRenderingContext2D, text: string, maxWidth: number, maxLines: number): string[] {
  const words = text.trim().split(/\s+/).filter(Boolean);
  if (words.length === 0) return [];
  const lines: string[] = [];
  let current = '';

  for (let i = 0; i < words.length; i++) {
    const word = words[i];
    const candidate = current ? `${current} ${word}` : word;
    if (measureTextWidth(ctx, candidate) <= maxWidth) {
      current = candidate;
      continue;
    }
    if (current) {
      lines.push(current);
      if (lines.length === maxLines - 1) {
        lines.push(truncateText(ctx, words.slice(i).join(' '), maxWidth));
        return lines;
      }
      current = word;
    } else {
      lines.push(truncateText(ctx, word, maxWidth));
      if (lines.length === maxLines) return lines;
      current = '';
    }
  }
  if (current) {
    lines.push(truncateText(ctx, current, maxWidth));
  }
  return lines.slice(0, maxLines);
}

function getSourceDims(img: CanvasImageSource): { w: number; h: number } {
  const el = img as { naturalWidth?: number; naturalHeight?: number; width?: number; height?: number };
  return {
    w: el.naturalWidth || el.width || 1,
    h: el.naturalHeight || el.height || 1,
  };
}

function drawImageCoverTop(
  ctx: CanvasRenderingContext2D,
  img: CanvasImageSource,
  dx: number,
  dy: number,
  dw: number,
  dh: number
): void {
  const { w: sw, h: sh } = getSourceDims(img);
  if (sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0) return;
  const srcRatio = sw / sh;
  const dstRatio = dw / dh;
  let sx = 0;
  let sy = 0;
  let cropW = sw;
  let cropH = sh;

  if (srcRatio > dstRatio) {
    cropW = sh * dstRatio;
    sx = (sw - cropW) / 2;
  } else {
    cropH = sw / dstRatio;
    sy = (sh - cropH) * 0.12;
  }
  ctx.drawImage(img, sx, sy, cropW, cropH, dx, dy, dw, dh);
}

function drawMonogramBox(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  name: string,
  color: string,
  fontSize: number
): void {
  ctx.save();
  if (typeof ctx.createLinearGradient === 'function') {
    const grad = ctx.createLinearGradient(x, y, x + w, y + h);
    grad.addColorStop(0, hexToRgba(color, 0.28));
    grad.addColorStop(1, COLORS.canvasDeep);
    ctx.fillStyle = grad;
  } else {
    ctx.fillStyle = hexToRgba(color, 0.2);
  }
  ctx.fillRect(x, y, w, h);
  ctx.fillStyle = COLORS.ink;
  ctx.font = `700 ${fontSize}px ${FONT_DISPLAY}`;
  ctx.textAlign = 'center';
  ctx.textBaseline = 'middle';
  ctx.fillText(name.trim().slice(0, 2).toUpperCase() || '??', x + w / 2, y + h / 2);
  ctx.restore();
}

function genderMeta(gender?: string): { short: string; fg: string; bg: string; border: string } {
  if (gender === 'male') {
    return { short: 'М', fg: COLORS.sky, bg: COLORS.skyTint, border: hexToRgba(COLORS.sky, 0.45) };
  }
  if (gender === 'female') {
    return { short: 'Ж', fg: COLORS.rose, bg: COLORS.roseTint, border: hexToRgba(COLORS.rose, 0.45) };
  }
  return { short: 'Уни', fg: COLORS.inkMuted, bg: 'rgba(63, 63, 70, 0.45)', border: 'rgba(113, 113, 122, 0.5)' };
}

function drawBadge(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  text: string,
  opts: { bg: string; border: string; fg: string; font?: string; padX?: number; height?: number }
): number {
  const height = opts.height ?? 24;
  const padX = opts.padX ?? 9;
  ctx.font = opts.font ?? `700 12px ${FONT_SANS}`;
  const width = Math.ceil(measureTextWidth(ctx, text) + padX * 2);
  fillRoundedRect(ctx, x, y, width, height, 6, opts.bg);
  strokeRoundedRect(ctx, x, y, width, height, 6, opts.border, 1);
  ctx.fillStyle = opts.fg;
  ctx.textAlign = 'left';
  ctx.textBaseline = 'middle';
  ctx.fillText(text, x + padX, y + height / 2 + 0.5);
  return width;
}

function drawHeader(
  ctx: CanvasRenderingContext2D,
  input: CastCardInput,
  headerHeight: number,
  images: Map<string, CanvasImageSource>
): number {
  const x = OUTER_PAD;
  const y = OUTER_PAD;
  const w = CONTENT_WIDTH;

  fillRoundedRect(ctx, x, y, w, headerHeight, 16, COLORS.surface);
  strokeRoundedRect(ctx, x, y, w, headerHeight, 16, COLORS.borderStrong, 1);

  // Subtle amber top accent strip inside header
  ctx.save();
  drawRoundedRectPath(ctx, x, y, w, headerHeight, 16);
  ctx.clip();
  ctx.fillStyle = COLORS.amber;
  ctx.fillRect(x, y, w, 3);
  ctx.restore();

  // Poster thumbnail or DubDesk icon tile
  const posterW = 76;
  const posterH = headerHeight - 36;
  const posterX = x + 22;
  const posterY = y + 18;
  ctx.save();
  drawRoundedRectPath(ctx, posterX, posterY, posterW, posterH, 10);
  ctx.clip();
  const posterImg = input.posterUrl ? images.get(input.posterUrl.trim()) : undefined;
  if (posterImg) {
    drawImageCoverTop(ctx, posterImg, posterX, posterY, posterW, posterH);
  } else {
    drawMonogramBox(ctx, posterX, posterY, posterW, posterH, 'DD', COLORS.amber, 24);
  }
  ctx.restore();
  strokeRoundedRect(ctx, posterX, posterY, posterW, posterH, 10, COLORS.hairline, 1);

  // Title + badge + KPI chips
  const textX = posterX + posterW + 22;
  const watermarkW = 190;
  const maxTitleAreaW = w - (textX - x) - watermarkW - 24;

  // Watermark right
  ctx.save();
  ctx.textAlign = 'right';
  ctx.textBaseline = 'top';
  ctx.fillStyle = COLORS.amber;
  ctx.font = `700 13px ${FONT_MONO}`;
  ctx.fillText('DUBDESK STUDIO', x + w - 24, y + 22);
  ctx.fillStyle = COLORS.inkSubtle;
  ctx.font = `500 12px ${FONT_SANS}`;
  ctx.fillText('Лист распределения ролей', x + w - 24, y + 42);
  ctx.restore();

  // Episode pill + Title
  let titleY = y + 22;
  ctx.font = `700 28px ${FONT_DISPLAY}`;
  const titleLines = wrapLines(ctx, input.title || 'Проект', maxTitleAreaW - (input.episodeBadge ? 110 : 0), 2);
  const firstLine = titleLines[0] || 'Проект';
  ctx.fillStyle = COLORS.ink;
  ctx.textAlign = 'left';
  ctx.textBaseline = 'top';
  ctx.fillText(firstLine, textX, titleY);

  if (input.episodeBadge) {
    const firstW = measureTextWidth(ctx, firstLine);
    const pillX = textX + Math.min(firstW + 14, maxTitleAreaW - 104);
    drawBadge(ctx, pillX, titleY + 3, input.episodeBadge, {
      bg: COLORS.amberTint,
      border: hexToRgba(COLORS.amber, 0.55),
      fg: COLORS.amber,
      font: `700 13px ${FONT_MONO}`,
      height: 26,
      padX: 10,
    });
  }

  if (titleLines[1]) {
    titleY += 34;
    ctx.font = `700 26px ${FONT_DISPLAY}`;
    ctx.fillStyle = COLORS.ink;
    ctx.fillText(titleLines[1], textX, titleY);
  }

  // KPI chips
  const assignedCount = input.characters.filter((ch) => Boolean(ch.actor_id)).length;
  const uniqueActorIds = new Set(input.characters.map((ch) => ch.actor_id).filter(Boolean));
  const chipsY = y + headerHeight - (input.options.customNote.trim() ? 72 : 44);
  let chipX = textX;

  chipX +=
    drawBadge(ctx, chipX, chipsY, `Роли: ${assignedCount}/${input.characters.length}`, {
      bg:
        assignedCount === input.characters.length && input.characters.length > 0 ? COLORS.readyTint : COLORS.amberTint,
      border:
        assignedCount === input.characters.length && input.characters.length > 0
          ? hexToRgba(COLORS.ready, 0.45)
          : hexToRgba(COLORS.amber, 0.45),
      fg: assignedCount === input.characters.length && input.characters.length > 0 ? COLORS.ready : COLORS.amber,
      font: `700 12px ${FONT_MONO}`,
      height: 26,
    }) + 8;

  chipX +=
    drawBadge(ctx, chipX, chipsY, `Актёров: ${uniqueActorIds.size}`, {
      bg: COLORS.elevated,
      border: COLORS.hairline,
      fg: COLORS.inkMuted,
      font: `600 12px ${FONT_MONO}`,
      height: 26,
    }) + 8;

  if (input.options.showCueCount && input.totalCues > 0) {
    drawBadge(ctx, chipX, chipsY, `Реплик: ${input.totalCues}`, {
      bg: COLORS.elevated,
      border: COLORS.hairline,
      fg: COLORS.inkMuted,
      font: `600 12px ${FONT_MONO}`,
      height: 26,
    });
  }

  const note = input.options.customNote.trim();
  if (note) {
    const noteY = y + headerHeight - 38;
    const noteText = truncateText(ctx, note, w - (textX - x) - 56);
    drawBadge(ctx, textX, noteY, noteText, {
      bg: hexToRgba(COLORS.amber, 0.14),
      border: hexToRgba(COLORS.amber, 0.4),
      fg: COLORS.amber,
      font: `600 12px ${FONT_SANS}`,
      height: 26,
      padX: 11,
    });
  }

  return y + headerHeight;
}

function drawActorsSummaryStrip(
  ctx: CanvasRenderingContext2D,
  groups: ActorGroup[],
  startY: number,
  showCueCount: boolean
): number {
  const assigned = groups.filter((g) => g.actor !== null);
  if (assigned.length === 0) return startY;

  let x = OUTER_PAD;
  let y = startY;

  for (const group of assigned) {
    const stat =
      showCueCount && group.cueCount > 0
        ? `${group.label} · ${group.characters.length} · ${group.cueCount} репл.`
        : `${group.label} · ${group.characters.length}`;
    ctx.font = `600 13px ${FONT_SANS}`;
    const pillW = Math.min(CONTENT_WIDTH, Math.ceil(measureTextWidth(ctx, stat) + 40));

    if (x > OUTER_PAD && x + pillW > OUTER_PAD + CONTENT_WIDTH) {
      x = OUTER_PAD;
      y += ACTOR_PILL_ROW_H + 8;
    }

    fillRoundedRect(ctx, x, y, pillW, ACTOR_PILL_ROW_H, 10, COLORS.surface);
    strokeRoundedRect(ctx, x, y, pillW, ACTOR_PILL_ROW_H, 10, hexToRgba(group.color, 0.4), 1);

    ctx.beginPath();
    ctx.arc(x + 16, y + ACTOR_PILL_ROW_H / 2, 5, 0, Math.PI * 2);
    ctx.fillStyle = group.color;
    ctx.fill();

    ctx.fillStyle = COLORS.ink;
    ctx.textAlign = 'left';
    ctx.textBaseline = 'middle';
    ctx.fillText(truncateText(ctx, stat, pillW - 36), x + 28, y + ACTOR_PILL_ROW_H / 2 + 0.5);

    x += pillW + 10;
  }

  return y + ACTOR_PILL_ROW_H + 18;
}

function drawCharacterCard(
  ctx: CanvasRenderingContext2D,
  ch: CharacterDTO,
  actor: ActorDTO | undefined,
  cueCount: number,
  x: number,
  y: number,
  w: number,
  portraitH: number,
  cardH: number,
  input: CastCardInput,
  images: Map<string, CanvasImageSource>
): void {
  const accentColor = actor?.color_hex || ch.color_hex || COLORS.amber;

  fillRoundedRect(ctx, x, y, w, cardH, 14, COLORS.elevated);
  strokeRoundedRect(ctx, x, y, w, cardH, 14, actor ? hexToRgba(accentColor, 0.35) : COLORS.hairline, 1);

  // Clip card top for accent stripe + portrait
  ctx.save();
  drawRoundedRectPath(ctx, x, y, w, cardH, 14);
  ctx.clip();

  // Top 5px accent bar
  ctx.fillStyle = accentColor;
  ctx.fillRect(x, y, w, 5);

  // Portrait area
  const imgY = y + 5;
  const imgH = portraitH - 5;
  const avatarImg = ch.avatar_url ? images.get(ch.avatar_url.trim()) : undefined;
  if (avatarImg) {
    drawImageCoverTop(ctx, avatarImg, x, imgY, w, imgH);
  } else {
    drawMonogramBox(ctx, x, imgY, w, imgH, ch.name, accentColor, Math.round(w * 0.22));
  }

  // Bottom scrim for legible cue count badge
  if (typeof ctx.createLinearGradient === 'function') {
    const scrim = ctx.createLinearGradient(x, imgY + imgH - 76, x, imgY + imgH);
    scrim.addColorStop(0, 'rgba(13, 15, 19, 0)');
    scrim.addColorStop(1, 'rgba(13, 15, 19, 0.78)');
    ctx.fillStyle = scrim;
    ctx.fillRect(x, imgY + imgH - 76, w, 76);
  }

  ctx.restore();

  // Top-left role badge
  const isMain = input.isMainFn(ch);
  const isHigh = !isMain && input.isHighDialogueFn(ch.id);
  const roleLabel = isMain ? 'Главный' : isHigh ? 'Основной' : 'Второстеп.';
  drawBadge(ctx, x + 10, y + 14, roleLabel, {
    bg: 'rgba(13, 15, 19, 0.84)',
    border: isMain || isHigh ? hexToRgba(COLORS.amber, 0.65) : COLORS.hairline,
    fg: isMain || isHigh ? COLORS.amber : COLORS.inkMuted,
    font: `700 11px ${FONT_SANS}`,
    height: 23,
    padX: 8,
  });

  // Top-right gender badge
  if (input.options.showGender) {
    const gm = genderMeta(ch.gender);
    ctx.font = `700 11px ${FONT_SANS}`;
    const gW = Math.ceil(measureTextWidth(ctx, gm.short) + 16);
    drawBadge(ctx, x + w - gW - 10, y + 14, gm.short, {
      bg: gm.bg,
      border: gm.border,
      fg: gm.fg,
      font: `700 11px ${FONT_SANS}`,
      height: 23,
      padX: 8,
    });
  }

  // Bottom-left cue count badge
  if (input.options.showCueCount) {
    drawBadge(ctx, x + 10, y + portraitH - 33, `${cueCount} репл.`, {
      bg: 'rgba(13, 15, 19, 0.85)',
      border: COLORS.hairline,
      fg: COLORS.ink,
      font: `700 11px ${FONT_MONO}`,
      height: 23,
      padX: 8,
    });
  }

  // Body: character name + alias/note + actor bar
  const bodyX = x + 13;
  const bodyW = w - 26;
  const nameY = y + portraitH + 12;

  ctx.font = `700 16px ${FONT_DISPLAY}`;
  ctx.fillStyle = COLORS.ink;
  ctx.textAlign = 'left';
  ctx.textBaseline = 'top';
  const nameLines = wrapLines(ctx, ch.name, bodyW, 2);
  nameLines.forEach((line, idx) => {
    ctx.fillText(line, bodyX, nameY + idx * 19);
  });

  const subText = ch.note || ch.aliases?.join(' · ') || '';
  if (subText && nameLines.length === 1) {
    ctx.font = `500 12px ${FONT_SANS}`;
    ctx.fillStyle = COLORS.inkMuted;
    ctx.fillText(truncateText(ctx, subText, bodyW), bodyX, nameY + 23);
  }

  // Actor assignment bar
  const barH = 38;
  const barY = y + cardH - barH - 12;
  if (actor) {
    fillRoundedRect(ctx, bodyX, barY, bodyW, barH, 9, hexToRgba(accentColor, 0.16));
    strokeRoundedRect(ctx, bodyX, barY, bodyW, barH, 9, hexToRgba(accentColor, 0.5), 1);

    ctx.beginPath();
    ctx.arc(bodyX + 14, barY + barH / 2, 5, 0, Math.PI * 2);
    ctx.fillStyle = accentColor;
    ctx.fill();

    ctx.fillStyle = COLORS.ink;
    ctx.font = `700 14px ${FONT_DISPLAY}`;
    ctx.textAlign = 'left';
    ctx.textBaseline = 'middle';
    ctx.fillText(truncateText(ctx, actor.name, bodyW - 34), bodyX + 26, barY + barH / 2 + 0.5);
  } else {
    fillRoundedRect(ctx, bodyX, barY, bodyW, barH, 9, hexToRgba(COLORS.amber, 0.08));
    strokeRoundedRect(ctx, bodyX, barY, bodyW, barH, 9, hexToRgba(COLORS.amber, 0.5), 1, [5, 4]);

    ctx.fillStyle = COLORS.amber;
    ctx.font = `700 13px ${FONT_SANS}`;
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    ctx.fillText('Не назначен', bodyX + bodyW / 2, barY + barH / 2 + 0.5);
  }
}

function drawFooter(ctx: CanvasRenderingContext2D, input: CastCardInput, height: number): void {
  const y = height - OUTER_PAD - FOOTER_H;
  const unassigned = input.characters.filter((ch) => !ch.actor_id).length;

  ctx.strokeStyle = COLORS.hairline;
  ctx.lineWidth = 1;
  ctx.beginPath();
  ctx.moveTo(OUTER_PAD, y);
  ctx.lineTo(LOGICAL_WIDTH - OUTER_PAD, y);
  ctx.stroke();

  const textY = y + FOOTER_H / 2 + 4;
  ctx.textBaseline = 'middle';
  ctx.textAlign = 'left';
  ctx.font = `600 13px ${FONT_SANS}`;

  if (input.characters.length === 0) {
    ctx.fillStyle = COLORS.inkMuted;
    ctx.fillText('Нет персонажей в выбранной выборке', OUTER_PAD, textY);
  } else if (unassigned === 0) {
    ctx.fillStyle = COLORS.ready;
    ctx.fillText('Все роли распределены ✓', OUTER_PAD, textY);
  } else {
    ctx.fillStyle = COLORS.amber;
    ctx.fillText(`Свободных ролей: ${unassigned}`, OUTER_PAD, textY);
  }

  ctx.textAlign = 'right';
  ctx.fillStyle = COLORS.inkSubtle;
  ctx.font = `600 12px ${FONT_MONO}`;
  ctx.fillText('DubDesk Studio', LOGICAL_WIDTH - OUTER_PAD, textY);
}

export function renderCastCardToCanvas(
  canvas: HTMLCanvasElement,
  input: CastCardInput,
  images: Map<string, CanvasImageSource> = new Map()
): CastCardMetrics {
  const plan = input.options.layout === 'by-actor' ? planGroupsLayout(input) : planCardsLayout(input);
  const dpr = plan.totalHeight <= 2600 ? 1.5 : 1;

  canvas.width = Math.round(LOGICAL_WIDTH * dpr);
  canvas.height = Math.round(plan.totalHeight * dpr);
  canvas.style.width = `${LOGICAL_WIDTH}px`;
  canvas.style.height = `${plan.totalHeight}px`;

  const ctx = canvas.getContext('2d');
  if (!ctx) {
    return { width: LOGICAL_WIDTH, height: plan.totalHeight, dpr, columns: plan.columns };
  }

  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);

  // Canvas background
  ctx.fillStyle = COLORS.canvas;
  ctx.fillRect(0, 0, LOGICAL_WIDTH, plan.totalHeight);

  // Subtle top glow
  if (typeof ctx.createRadialGradient === 'function') {
    const glow = ctx.createRadialGradient(LOGICAL_WIDTH * 0.15, 0, 40, LOGICAL_WIDTH * 0.15, 0, 720);
    glow.addColorStop(0, hexToRgba(COLORS.amber, 0.08));
    glow.addColorStop(1, 'rgba(13, 15, 19, 0)');
    ctx.fillStyle = glow;
    ctx.fillRect(0, 0, LOGICAL_WIDTH, 460);
  }

  let cursorY = OUTER_PAD;
  if (input.options.showHeader) {
    cursorY = drawHeader(ctx, input, plan.headerHeight, images) + 22;
  }

  if (input.options.layout === 'cards') {
    const cardsPlan = plan as CardsLayoutPlan;
    const actorMap = new Map<string, ActorDTO>();
    for (const a of input.actors) actorMap.set(a.id, a);

    if (cardsPlan.summaryRows > 0) {
      cursorY = drawActorsSummaryStrip(ctx, buildActorGroups(input), cursorY, input.options.showCueCount) + 10;
    }

    if (cardsPlan.sections.length === 0) {
      fillRoundedRect(ctx, OUTER_PAD, cursorY, CONTENT_WIDTH, 150, 14, COLORS.surface);
      strokeRoundedRect(ctx, OUTER_PAD, cursorY, CONTENT_WIDTH, 150, 14, COLORS.hairline, 1, [6, 5]);
      ctx.fillStyle = COLORS.inkMuted;
      ctx.font = `600 16px ${FONT_SANS}`;
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.fillText('Нет ролей по выбранному фильтру', LOGICAL_WIDTH / 2, cursorY + 75);
    } else {
      cardsPlan.sections.forEach((section, sIdx) => {
        const isMainSection = section.key === 'main';
        fillRoundedRect(
          ctx,
          OUTER_PAD,
          cursorY,
          CONTENT_WIDTH,
          SECTION_HEADER_H,
          9,
          isMainSection ? hexToRgba(COLORS.amber, 0.12) : COLORS.surface
        );
        strokeRoundedRect(
          ctx,
          OUTER_PAD,
          cursorY,
          CONTENT_WIDTH,
          SECTION_HEADER_H,
          9,
          isMainSection ? hexToRgba(COLORS.amber, 0.35) : COLORS.hairline,
          1
        );

        ctx.fillStyle = isMainSection ? COLORS.amber : COLORS.inkMuted;
        ctx.font = `700 13px ${FONT_DISPLAY}`;
        ctx.textAlign = 'left';
        ctx.textBaseline = 'middle';
        ctx.fillText(section.label, OUTER_PAD + 16, cursorY + SECTION_HEADER_H / 2 + 0.5);

        ctx.textAlign = 'right';
        ctx.font = `700 13px ${FONT_MONO}`;
        ctx.fillText(
          String(section.items.length),
          OUTER_PAD + CONTENT_WIDTH - 16,
          cursorY + SECTION_HEADER_H / 2 + 0.5
        );

        cursorY += SECTION_HEADER_H + 14;

        section.items.forEach((ch, idx) => {
          const col = idx % cardsPlan.columns;
          const row = Math.floor(idx / cardsPlan.columns);
          const cx = OUTER_PAD + col * (cardsPlan.cardWidth + CARD_GAP);
          const cy = cursorY + row * (cardsPlan.cardHeight + CARD_GAP);
          const actor = ch.actor_id ? actorMap.get(ch.actor_id) : undefined;
          drawCharacterCard(
            ctx,
            ch,
            actor,
            input.cueCountByChar.get(ch.id) || 0,
            cx,
            cy,
            cardsPlan.cardWidth,
            cardsPlan.portraitHeight,
            cardsPlan.cardHeight,
            input,
            images
          );
        });

        const rows = Math.ceil(section.items.length / cardsPlan.columns);
        cursorY += rows * cardsPlan.cardHeight + Math.max(0, rows - 1) * CARD_GAP;
        if (sIdx < cardsPlan.sections.length - 1) {
          cursorY += SECTION_GAP;
        }
      });
    }
  } else {
    const groupsPlan = plan as GroupsLayoutPlan;
    if (groupsPlan.columnAssignments.length === 0) {
      fillRoundedRect(ctx, OUTER_PAD, cursorY, CONTENT_WIDTH, 150, 14, COLORS.surface);
      strokeRoundedRect(ctx, OUTER_PAD, cursorY, CONTENT_WIDTH, 150, 14, COLORS.hairline, 1, [6, 5]);
      ctx.fillStyle = COLORS.inkMuted;
      ctx.font = `600 16px ${FONT_SANS}`;
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.fillText('Нет ролей по выбранному фильтру', LOGICAL_WIDTH / 2, cursorY + 75);
    } else {
      for (const item of groupsPlan.columnAssignments) {
        const { group, col, y: gy, h: gh } = item;
        const gx = OUTER_PAD + col * (groupsPlan.colWidth + GROUP_GAP);
        const gw = groupsPlan.colWidth;
        const isUnassigned = group.actor === null;

        fillRoundedRect(ctx, gx, gy, gw, gh, 14, COLORS.surface);
        strokeRoundedRect(
          ctx,
          gx,
          gy,
          gw,
          gh,
          14,
          isUnassigned ? hexToRgba(COLORS.amber, 0.5) : hexToRgba(group.color, 0.35),
          1,
          isUnassigned ? [6, 4] : undefined
        );

        // Left accent stripe
        ctx.save();
        drawRoundedRectPath(ctx, gx, gy, gw, gh, 14);
        ctx.clip();
        ctx.fillStyle = group.color;
        ctx.fillRect(gx, gy, 5, gh);
        ctx.restore();

        // Group header
        ctx.beginPath();
        ctx.arc(gx + 22, gy + GROUP_HEADER_H / 2, 6, 0, Math.PI * 2);
        ctx.fillStyle = group.color;
        ctx.fill();

        let labelX = gx + 38;
        ctx.font = `700 18px ${FONT_DISPLAY}`;
        ctx.fillStyle = isUnassigned ? COLORS.amber : COLORS.ink;
        ctx.textAlign = 'left';
        ctx.textBaseline = 'middle';
        const statParts = [`${group.characters.length} ${pluralRoles(group.characters.length)}`];
        if (input.options.showCueCount && group.cueCount > 0) {
          statParts.push(`${group.cueCount} репл.`);
        }
        if (group.totalDurationMs > 0 && !isUnassigned) {
          statParts.push(formatDurationShort(group.totalDurationMs / 1000));
        }
        const statText = statParts.join(' · ');
        ctx.font = `600 12px ${FONT_MONO}`;
        const statW = measureTextWidth(ctx, statText) + 20;

        ctx.font = `700 18px ${FONT_DISPLAY}`;
        const maxLabelW = gw - (labelX - gx) - statW - (input.options.showGender && !isUnassigned ? 52 : 16);
        const actorNameDraw = truncateText(ctx, group.label, maxLabelW);
        ctx.fillText(actorNameDraw, labelX, gy + GROUP_HEADER_H / 2 + 0.5);
        labelX += measureTextWidth(ctx, actorNameDraw) + 10;

        if (input.options.showGender && !isUnassigned) {
          const gm = genderMeta(group.gender);
          drawBadge(ctx, labelX, gy + GROUP_HEADER_H / 2 - 11, gm.short, {
            bg: gm.bg,
            border: gm.border,
            fg: gm.fg,
            font: `700 11px ${FONT_SANS}`,
            height: 22,
            padX: 7,
          });
        }

        ctx.textAlign = 'right';
        ctx.fillStyle = COLORS.inkMuted;
        ctx.font = `600 12px ${FONT_MONO}`;
        ctx.fillText(statText, gx + gw - 16, gy + GROUP_HEADER_H / 2 + 0.5);

        // Divider under group header
        ctx.strokeStyle = COLORS.hairline;
        ctx.lineWidth = 1;
        ctx.beginPath();
        ctx.moveTo(gx + 16, gy + GROUP_HEADER_H - 1);
        ctx.lineTo(gx + gw - 16, gy + GROUP_HEADER_H - 1);
        ctx.stroke();

        // Character rows
        group.characters.forEach((ch, rIdx) => {
          const ry = gy + GROUP_HEADER_H + rIdx * GROUP_ROW_H;
          if (rIdx > 0) {
            ctx.strokeStyle = 'rgba(37, 42, 53, 0.7)';
            ctx.beginPath();
            ctx.moveTo(gx + 16, ry);
            ctx.lineTo(gx + gw - 16, ry);
            ctx.stroke();
          }

          const thumbW = 44;
          const thumbH = 50;
          const tx = gx + 16;
          const ty = ry + Math.round((GROUP_ROW_H - thumbH) / 2);
          ctx.save();
          drawRoundedRectPath(ctx, tx, ty, thumbW, thumbH, 8);
          ctx.clip();
          const avatarImg = ch.avatar_url ? images.get(ch.avatar_url.trim()) : undefined;
          if (avatarImg) {
            drawImageCoverTop(ctx, avatarImg, tx, ty, thumbW, thumbH);
          } else {
            drawMonogramBox(ctx, tx, ty, thumbW, thumbH, ch.name, ch.color_hex || group.color, 16);
          }
          ctx.restore();
          strokeRoundedRect(ctx, tx, ty, thumbW, thumbH, 8, COLORS.hairline, 1);

          const cCount = input.cueCountByChar.get(ch.id) || 0;
          const cueStr = input.options.showCueCount ? `${cCount} репл.` : '';
          const cueW = cueStr ? 84 : 16;
          const isMain = input.isMainFn(ch);
          const isHigh = !isMain && input.isHighDialogueFn(ch.id);

          const nameX = tx + thumbW + 12;
          const nameMaxW = gw - (nameX - gx) - cueW - 14;
          ctx.textAlign = 'left';
          ctx.textBaseline = 'top';
          ctx.fillStyle = COLORS.ink;
          ctx.font = `700 15px ${FONT_DISPLAY}`;
          ctx.fillText(truncateText(ctx, ch.name, nameMaxW), nameX, ry + 13);

          let tagX = nameX;
          const tagY = ry + 35;
          if (isMain || isHigh) {
            tagX +=
              drawBadge(ctx, tagX, tagY, isMain ? 'Главный' : 'Основной', {
                bg: COLORS.amberTint,
                border: hexToRgba(COLORS.amber, 0.45),
                fg: COLORS.amber,
                font: `700 10px ${FONT_SANS}`,
                height: 19,
                padX: 6,
              }) + 6;
          }
          if (input.options.showGender) {
            const gm = genderMeta(ch.gender);
            drawBadge(ctx, tagX, tagY, gm.short, {
              bg: gm.bg,
              border: gm.border,
              fg: gm.fg,
              font: `700 10px ${FONT_SANS}`,
              height: 19,
              padX: 6,
            });
          }

          if (cueStr) {
            ctx.textAlign = 'right';
            ctx.textBaseline = 'middle';
            ctx.fillStyle = COLORS.inkMuted;
            ctx.font = `600 13px ${FONT_MONO}`;
            ctx.fillText(cueStr, gx + gw - 16, ry + GROUP_ROW_H / 2 + 0.5);
          }
        });
      }
    }
  }

  drawFooter(ctx, input, plan.totalHeight);

  return {
    width: LOGICAL_WIDTH,
    height: plan.totalHeight,
    dpr,
    columns: plan.columns,
  };
}

export function canvasToPngBlob(canvas: HTMLCanvasElement): Promise<Blob> {
  return new Promise((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (blob) {
        resolve(blob);
      } else {
        reject(new Error('Не удалось сформировать PNG'));
      }
    }, 'image/png');
  });
}
