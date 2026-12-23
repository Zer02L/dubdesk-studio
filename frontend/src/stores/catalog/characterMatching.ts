import type { CharacterSearchResult } from '../../api/client';

/**
 * Backend sources that already resolved the requested S/E (AniDB appearance
 * list, TVmaze episode guest cast). Their casts must not be narrowed further by
 * cue text — guest characters may not have spoken lines yet.
 */
export const EPISODE_CAST_SOURCES = new Set(['anime-cast-episode', 'imdb-cast-episode']);

const CYRILLIC_TO_LATIN_MAP: Record<string, string> = {
  а: 'a',
  б: 'b',
  в: 'v',
  г: 'g',
  д: 'd',
  е: 'e',
  ё: 'e',
  ж: 'zh',
  з: 'z',
  и: 'i',
  й: 'y',
  к: 'k',
  л: 'l',
  м: 'm',
  н: 'n',
  о: 'o',
  п: 'p',
  р: 'r',
  с: 's',
  т: 't',
  у: 'u',
  ф: 'f',
  х: 'h',
  ц: 'ts',
  ч: 'ch',
  ш: 'sh',
  щ: 'shch',
  ъ: '',
  ы: 'y',
  ь: '',
  э: 'e',
  ю: 'yu',
  я: 'ya',
  і: 'i',
  ї: 'yi',
  є: 'ye',
  ґ: 'g',
};

export function stripCombiningMarks(value?: string | null): string {
  return (value || '').replace(/\p{Mn}+/gu, '');
}

export function hasCyrillic(value?: string | null): boolean {
  return /\p{Script=Cyrillic}/u.test(stripCombiningMarks(value));
}

export function transliterateRuToLat(raw?: string | null): string {
  const lower = stripCombiningMarks(raw).toLowerCase().trim();
  if (!lower) return '';
  let out = '';
  for (const ch of lower) {
    out += CYRILLIC_TO_LATIN_MAP[ch] ?? ch;
  }
  return out.replace(/\s+/g, ' ').trim();
}

export function phoneticCharKey(raw?: string | null): string {
  const lat = transliterateRuToLat(raw)
    .replace(/[^\p{L}\p{N}]+/gu, '')
    .trim();
  if (!lat) return '';
  const folded = lat
    .replace(/shch|sch/g, 'sh')
    .replace(/sht/g, 'st')
    .replace(/shp/g, 'sp')
    .replace(/dzh|dz|zh/g, 'j')
    .replace(/dzi/g, 'ji')
    .replace(/dzu/g, 'zu')
    .replace(/shi/g, 'si')
    .replace(/sha/g, 'sa')
    .replace(/shu/g, 'su')
    .replace(/sho/g, 'so')
    .replace(/chi/g, 'ti')
    .replace(/cha/g, 'ta')
    .replace(/chu/g, 'tu')
    .replace(/cho/g, 'to')
    .replace(/qu/g, 'kv')
    .replace(/ph/g, 'f')
    .replace(/ck/g, 'k')
    .replace(/kh/g, 'h')
    .replace(/tz|ts/g, 's')
    .replace(/c([eiy])/g, 's$1')
    .replace(/c/g, 'k')
    .replace(/w/g, 'v')
    .replace(/z/g, 's')
    .replace(/ey|ei|ay/g, 'ai')
    .replace(/ie|ee/g, 'i')
    .replace(/oo|ou/g, 'o')
    .replace(/uu|yu/g, 'u')
    .replace(/yo/g, 'o');
  return folded.replace(/(.)\1+/g, '$1');
}

export function normalizeCharacterKey(value?: string | null): string {
  return stripCombiningMarks(value)
    .toLocaleLowerCase('ru')
    .replace(/ё/g, 'е')
    .replace(/[^\p{L}\p{N}]+/gu, ' ')
    .trim();
}

export function mergeCharacterAliases(a: string[] = [], b: string[] = []): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const alias of [...a, ...b]) {
    const key = normalizeCharacterKey(alias);
    if (!key || seen.has(key)) continue;
    seen.add(key);
    out.push(alias);
  }
  return out;
}

/**
 * Collapses name/alias duplicates across providers, keeps the illustrated
 * variant and its aliases, then puts characters with avatars first (Main roles
 * next). Provider relevance is preserved for candidates of equal quality.
 */
export function dedupeAndRankCharacters<
  T extends { name: string; native_name?: string; aliases?: string[]; avatar?: string; role?: string },
>(chars: T[]): T[] {
  const seen = new Map<string, number>();
  const out: T[] = [];
  for (const ch of chars) {
    const keys = [ch.name, ch.native_name, ...(ch.aliases || [])].map(normalizeCharacterKey).filter(Boolean);
    let target: number | undefined;
    for (const key of keys) {
      const idx = seen.get(key);
      if (idx !== undefined) {
        target = idx;
        break;
      }
    }
    if (target === undefined) {
      target = out.length;
      out.push({ ...ch, aliases: mergeCharacterAliases(ch.aliases) });
    } else {
      const prev = out[target];
      const aliases = mergeCharacterAliases(prev.aliases, ch.aliases);
      const illustrated = !prev.avatar && !!ch.avatar;
      const mainRole = prev.role !== 'Main' && ch.role === 'Main';
      out[target] = {
        ...(illustrated ? ch : prev),
        name: prev.name,
        role: mainRole ? 'Main' : prev.role || ch.role,
        avatar: prev.avatar || ch.avatar,
        aliases,
      };
    }
    const merged = out[target];
    for (const key of [merged.name, merged.native_name, ...(merged.aliases || [])]
      .map(normalizeCharacterKey)
      .filter(Boolean)) {
      seen.set(key, target);
    }
  }
  return out.sort((a, b) => {
    const byAvatar = Number(!!b.avatar) - Number(!!a.avatar);
    if (byAvatar) return byAvatar;
    return Number(b.role === 'Main') - Number(a.role === 'Main');
  });
}

function cyrillicInflectionStem(token: string): string {
  if (!/^\p{Script=Cyrillic}+$/u.test(token) || token.length < 5) return '';
  const s1 = token.replace(/[аяуюеиыойь]$/u, '');
  if (s1.length >= 4) return s1;
  return '';
}

/**
 * Fallback for whole-title casts: keep only characters whose name or alias is
 * mentioned in the current episode's cues.
 */
export function filterCharactersByEpisodeCues(
  chars: CharacterSearchResult[],
  cues: Array<{ text?: string; secondary_text?: string }>
): CharacterSearchResult[] {
  if (cues.length === 0) return chars;
  const haystack = stripCombiningMarks(cues.map((cue) => `${cue.text || ''} ${cue.secondary_text || ''}`).join(' '))
    .toLocaleLowerCase('ru')
    .replace(/ё/g, 'е');
  if (!haystack.trim()) return chars;

  const haystackWords = new Set<string>();
  const haystackPhonetics = new Set<string>();
  for (const word of haystack.split(/[^\p{L}\p{N}]+/u)) {
    if (word.length < 3) continue;
    haystackWords.add(word);
    if (word.length >= 4) {
      const pk = phoneticCharKey(word);
      if (pk.length >= 4) haystackPhonetics.add(pk);
    }
  }

  return chars.filter((ch) => {
    const names = [ch.name, ch.native_name, ...(ch.aliases || [])].filter((name): name is string =>
      Boolean(name && name.trim())
    );
    return names.some((name) => {
      const value = stripCombiningMarks(name).trim().toLocaleLowerCase('ru').replace(/ё/g, 'е');
      if (value.length >= 3 && haystack.includes(value)) return true;
      return value
        .split(/[^\p{L}\p{N}]+/u)
        .filter((token) => token.length >= 4)
        .some((token) => {
          if (haystackWords.has(token)) return true;
          const stem = cyrillicInflectionStem(token);
          if (stem) {
            for (const w of haystackWords) {
              if (w.startsWith(stem) && w.length <= token.length + 2) {
                return true;
              }
            }
          }
          const pk = phoneticCharKey(token);
          return pk.length >= 4 && haystackPhonetics.has(pk);
        });
    });
  });
}

export function charTokens(raw: string): string[] {
  return stripCombiningMarks(raw)
    .toLocaleLowerCase('ru')
    .replace(/ё/g, 'е')
    .replace(/[^\p{L}\p{N}]+/gu, ' ')
    .trim()
    .split(/\s+/)
    .filter((t) => t.length >= 3);
}

export function findIllustratedAvatarMatch(
  target: { name: string; aliases?: string[] },
  pool: CharacterSearchResult[]
): CharacterSearchResult | null {
  const targetNames = [target.name, ...(target.aliases || [])].filter((s) => s.trim().length > 0);
  const targetKeys = new Set(targetNames.map((n) => normalizeCharacterKey(n)).filter(Boolean));
  const targetPhoneticKeys = new Set(targetNames.map((n) => phoneticCharKey(n)).filter((k) => k.length >= 3));
  const targetSorted = new Set(targetNames.map((n) => charTokens(n).sort().join('|')).filter((k) => k.includes('|')));
  const targetTokenSet = new Set(targetNames.flatMap((n) => charTokens(n)));
  const targetPhoneticTokens = new Set(
    targetNames
      .flatMap((n) => charTokens(n))
      .map((t) => phoneticCharKey(t))
      .filter((k) => k.length >= 3)
  );

  let best: CharacterSearchResult | null = null;
  let bestScore = 0;

  for (const cand of pool) {
    if (!cand.avatar) continue;
    const candNames = [cand.name, cand.native_name || '', ...(cand.aliases || [])].filter((s) => s.trim().length > 0);
    for (const cn of candNames) {
      if (targetKeys.has(normalizeCharacterKey(cn))) return cand;
      if (hasCyrillic(cn) !== targetNames.some((tn) => hasCyrillic(tn))) {
        const pk = phoneticCharKey(cn);
        if (pk.length >= 3 && targetPhoneticKeys.has(pk)) return cand;
      }
      const sorted = charTokens(cn).sort().join('|');
      if (sorted.includes('|') && targetSorted.has(sorted)) return cand;
    }
    const candTokens = new Set(candNames.flatMap((n) => charTokens(n)));
    let overlap = 0;
    let hasLongToken = false;
    for (const tok of targetTokenSet) {
      if (candTokens.has(tok)) {
        overlap++;
        if (tok.length >= 4) hasLongToken = true;
      }
    }
    if (overlap === 0 && targetPhoneticTokens.size > 0) {
      const candPhoneticTokens = new Set(
        Array.from(candTokens)
          .map((t) => phoneticCharKey(t))
          .filter((k) => k.length >= 3)
      );
      for (const pt of targetPhoneticTokens) {
        if (candPhoneticTokens.has(pt)) {
          overlap++;
          if (pt.length >= 4) hasLongToken = true;
        }
      }
    }
    const score = overlap >= 2 || (overlap === 1 && hasLongToken) ? overlap : 0;
    if (score > bestScore) {
      bestScore = score;
      best = cand;
    }
  }
  return best;
}
