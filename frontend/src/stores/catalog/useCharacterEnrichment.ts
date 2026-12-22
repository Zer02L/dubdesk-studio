import { ref, type Ref } from 'vue';
import {
  apiClient,
  normalizeCharacterSearchResponse,
  type CatalogItem,
  type CharacterSearchResult,
} from '../../api/client';
import { STUDIO_PALETTE } from '../../utils/studioConstants';
import type { useProjectStore } from '../project';
import type { useToastStore } from '../toast';
import type { EpisodePrepState } from './catalogHelpers';
import {
  dedupeAndRankCharacters,
  EPISODE_CAST_SOURCES,
  filterCharactersByEpisodeCues,
  findIllustratedAvatarMatch,
  hasCyrillic,
  transliterateRuToLat,
} from './characterMatching';

type ProjectStore = ReturnType<typeof useProjectStore>;
type ToastStore = ReturnType<typeof useToastStore>;

export interface SyncCharacterInput {
  id: string;
  name: string;
  role?: string;
  gender?: string;
  aliases?: string[];
  avatar?: string;
}

export interface CharacterSyncInfo {
  episodeKey: string;
  projectId: string;
  state: 'synced-episode' | 'synced-fallback' | 'empty';
  source: string;
}

const GENERIC_SPEAKER_RE =
  /^(?:мужчина|женщина|стражник|охранник|солдат|толпа|массовка|диктор|голос|реб[её]нок|прохожий|парень|девушка|старик|старуха|учитель|ученик|продавец|торговец|полицейский|доктор|врач|ведущий|narrator|guard|man|woman|crowd|voice|boy|girl|old\s+man|soldier|student|teacher)(?:\s*#?\d+)?$/i;

function isGenericSpeakerName(name: string): boolean {
  const cleaned = name.trim();
  if (!cleaned) return true;
  if (GENERIC_SPEAKER_RE.test(cleaned)) return true;
  return /\s*#\d+$/.test(cleaned) || /\s+\d+$/.test(cleaned);
}

export function buildEpisodeSyncKey(
  projectId: string,
  season?: number,
  episodeNum?: number,
  mediaType?: string
): string {
  return `${projectId}:${mediaType || 'anime'}:${season || 0}:${episodeNum || 0}`;
}

export function useCharacterEnrichment(deps: {
  projectStore: ProjectStore;
  toastStore: ToastStore;
  episodePrep: Ref<EpisodePrepState | null>;
}) {
  const { projectStore, toastStore, episodePrep } = deps;

  const charactersLoading = ref(false);
  const characterSyncInfo = ref<CharacterSyncInfo | null>(null);
  const attemptedAvatarEnrich = new Set<string>();
  let avatarEnrichRunning = false;

  async function syncEpisodeCharacters(opts: {
    item: CatalogItem;
    season: number;
    epNum: number;
    resolvedTitle: string;
    normalizedMediaType: 'anime' | 'series' | 'movie';
    shouldReplaceChars: boolean;
    initialCharacters: SyncCharacterInput[];
    isStale: () => boolean;
  }): Promise<void> {
    const { item, season, epNum, resolvedTitle, normalizedMediaType, shouldReplaceChars, initialCharacters, isStale } =
      opts;

    charactersLoading.value = true;
    let lastSource = '';
    try {
      let charsToImport = [...initialCharacters];
      const appendUniqueCast = (list: SyncCharacterInput[]) => {
        const seenNames = new Set(charsToImport.map((c) => c.name.trim().toLowerCase()));
        for (const g of list) {
          const key = g.name.trim().toLowerCase();
          if (!key || seenNames.has(key)) continue;
          seenNames.add(key);
          charsToImport.push({
            id: g.id,
            name: g.name,
            role: g.role || 'Supporting',
            gender: g.gender || '',
            aliases: g.aliases || [],
            avatar: g.avatar || '',
          });
        }
      };

      if (item.type === 'series' && item.imdb_id) {
        try {
          const { data: epCastData } = await apiClient.GET('/api/catalog/characters/search', {
            params: {
              query: {
                imdb_id: item.imdb_id,
                season,
                episode: epNum,
                type: 'series',
                title: resolvedTitle,
              },
            },
          });
          if (isStale()) return;
          if (epCastData) {
            const norm = normalizeCharacterSearchResponse(epCastData);
            if (norm.source) lastSource = norm.source;
            appendUniqueCast(norm.characters);
          }
        } catch {
          // Non-fatal if per-episode guest cast lookup fails
        }
      }

      if (charsToImport.length === 0 || (normalizedMediaType === 'anime' && charsToImport.length < 3)) {
        try {
          const { data: fallbackCastData } = await apiClient.GET('/api/catalog/characters/search', {
            params: {
              query: {
                mal_id: item.mal_id || undefined,
                anidb_id: item.anidb_id || undefined,
                imdb_id: item.imdb_id || undefined,
                season: season || undefined,
                episode: epNum || undefined,
                type: normalizedMediaType,
                title: item.title_en || item.title_ru,
              },
            },
          });
          if (isStale()) return;
          if (fallbackCastData) {
            const norm = normalizeCharacterSearchResponse(fallbackCastData);
            if (norm.source && !lastSource) lastSource = norm.source;
            appendUniqueCast(norm.characters);
          }
        } catch {
          // Non-fatal if fallback character lookup fails
        }
      }

      charsToImport = dedupeAndRankCharacters(charsToImport);
      if (charsToImport.length > 0) {
        const baseLen = shouldReplaceChars ? 0 : projectStore.snapshot?.characters.length || 0;
        try {
          await projectStore.batchCreateCharacters(
            charsToImport.map((ch, idx) => ({
              name: ch.name,
              role: ch.role || 'Supporting',
              gender: ch.gender || '',
              color_hex: STUDIO_PALETTE[(baseLen + idx) % STUDIO_PALETTE.length],
              avatar_url: ch.avatar || '',
              aliases: ch.aliases || [],
            })),
            shouldReplaceChars
          );
          if (episodePrep.value) {
            episodePrep.value.charactersCount = projectStore.snapshot?.characters.length || charsToImport.length;
          }
          const projId = projectStore.snapshot?.project.id || projectStore.projectId || '';
          if (projId) {
            characterSyncInfo.value = {
              episodeKey: buildEpisodeSyncKey(projId, season, epNum, normalizedMediaType),
              projectId: projId,
              state: 'synced-episode',
              source: lastSource,
            };
          }
        } catch {
          // Non-fatal if character import fails
        }
      } else {
        const projId = projectStore.snapshot?.project.id || projectStore.projectId || '';
        if (projId) {
          characterSyncInfo.value = {
            episodeKey: buildEpisodeSyncKey(projId, season, epNum, normalizedMediaType),
            projectId: projId,
            state: 'empty',
            source: lastSource,
          };
        }
      }
    } finally {
      if (!isStale()) {
        charactersLoading.value = false;
      }
    }
  }

  async function enrichMissingCharacterAvatars(): Promise<number> {
    if (avatarEnrichRunning) return 0;
    const snap = projectStore.snapshot;
    if (!snap) return 0;
    const ep = snap.episode;
    const title = snap.project.title_en || snap.project.title_ru || '';
    if (!ep?.mal_id && !ep?.anidb_id && !ep?.imdb_id && !title) {
      return 0;
    }

    const epCharIds = new Set(snap.cues.map((c) => c.character_id).filter(Boolean));
    const missing = snap.characters.filter(
      (ch) =>
        !ch.avatar_url &&
        !isGenericSpeakerName(ch.name) &&
        (epCharIds.size === 0 || epCharIds.has(ch.id)) &&
        !attemptedAvatarEnrich.has(`${snap.project.id}:${ch.id}`)
    );
    if (missing.length === 0) return 0;

    avatarEnrichRunning = true;
    try {
      const updates: Array<{ id: string; avatar: string }> = [];
      let castPool: CharacterSearchResult[] = [];
      try {
        const { data } = await apiClient.GET('/api/catalog/characters/search', {
          params: {
            query: {
              mal_id: ep?.mal_id || undefined,
              anidb_id: ep?.anidb_id || undefined,
              imdb_id: ep?.imdb_id || undefined,
              season: ep?.season || undefined,
              episode: ep?.episode_num || undefined,
              type: ep?.media_type || undefined,
              title: title || undefined,
              skip_fanart: true,
            },
          },
        });
        if (data) {
          castPool = normalizeCharacterSearchResponse(data).characters;
        }
      } catch {
        // Continue to per-character name lookup if cast fetch fails
      }

      const stillMissing: typeof missing = [];
      for (const ch of missing) {
        const match = findIllustratedAvatarMatch(ch, castPool);
        if (match?.avatar) {
          attemptedAvatarEnrich.add(`${snap.project.id}:${ch.id}`);
          updates.push({ id: ch.id, avatar: match.avatar });
        } else {
          stillMissing.push(ch);
        }
      }

      const toQuery = stillMissing.slice(0, 8);
      for (const ch of toQuery) {
        attemptedAvatarEnrich.add(`${snap.project.id}:${ch.id}`);
      }
      for (let i = 0; i < toQuery.length; i += 4) {
        const batch = toQuery.slice(i, i + 4);
        await Promise.all(
          batch.map(async (ch) => {
            const rawQ = ch.name
              .replace(/[()[\]]/g, ' ')
              .replace(/\s+/g, ' ')
              .trim();
            const latinAlias = (ch.aliases || []).find((a) => /^[a-z0-9 .,'’-]{2,}$/i.test(a.trim()));
            const q = latinAlias?.trim() || (hasCyrillic(rawQ) ? transliterateRuToLat(rawQ) : rawQ);
            if (q.length < 2) return;
            try {
              const { data } = await apiClient.GET('/api/catalog/characters/search', {
                params: {
                  query: {
                    q,
                    mal_id: ep?.mal_id || undefined,
                    anidb_id: ep?.anidb_id || undefined,
                    type: ep?.media_type || undefined,
                    skip_fanart: true,
                  },
                },
              });
              if (!data) return;
              const results = normalizeCharacterSearchResponse(data).characters;
              const match = findIllustratedAvatarMatch(ch, results);
              if (match?.avatar) {
                updates.push({ id: ch.id, avatar: match.avatar });
              }
            } catch {
              // Non-fatal
            }
          })
        );
      }

      if (updates.length === 0) return 0;
      for (let i = 0; i < updates.length; i += 4) {
        const batch = updates.slice(i, i + 4);
        await Promise.all(
          batch.map((u) =>
            apiClient.PATCH('/api/characters/{charId}', {
              params: { path: { charId: u.id } },
              body: { avatar_url: u.avatar },
            })
          )
        );
      }
      await projectStore.refreshProjectSnapshot();
      return updates.length;
    } finally {
      avatarEnrichRunning = false;
    }
  }

  async function pullCharactersForCurrentProject(): Promise<number> {
    const snap = projectStore.snapshot;
    if (!snap) return 0;
    const ep = snap.episode;
    const title = snap.project.title_en || snap.project.title_ru || '';
    if (!ep?.mal_id && !ep?.anidb_id && !ep?.imdb_id && !title) {
      return 0;
    }
    charactersLoading.value = true;
    try {
      const { data, error } = await apiClient.GET('/api/catalog/characters/search', {
        params: {
          query: {
            mal_id: ep?.mal_id || undefined,
            anidb_id: ep?.anidb_id || undefined,
            imdb_id: ep?.imdb_id || undefined,
            season: ep?.season || undefined,
            episode: ep?.episode_num || undefined,
            type: ep?.media_type || undefined,
            title,
          },
        },
      });
      if (error || !data) {
        throw new Error('Не удалось загрузить персонажей из каталога');
      }
      const norm = normalizeCharacterSearchResponse(data);
      // AniDB appearance lists and TVmaze guest casts are authoritative for the
      // requested episode; other sources are whole-title casts and are narrowed
      // by matching character names against this episode's cues (with fallback to
      // the main title cast when cues do not mention character names).
      let rawCandidates = EPISODE_CAST_SOURCES.has(norm.source || '')
        ? norm.characters
        : filterCharactersByEpisodeCues(norm.characters, projectStore.snapshot?.cues || []);
      let usedWholeCastFallback = false;
      if (rawCandidates.length === 0 && norm.characters.length > 0) {
        rawCandidates = norm.characters;
        usedWholeCastFallback = true;
      }
      const candidates = dedupeAndRankCharacters(rawCandidates).slice(
        0,
        usedWholeCastFallback ? 24 : rawCandidates.length
      );
      if (candidates.length === 0) {
        characterSyncInfo.value = {
          episodeKey: buildEpisodeSyncKey(snap.project.id, ep?.season, ep?.episode_num, ep?.media_type),
          projectId: snap.project.id,
          state: 'empty',
          source: norm.source || '',
        };
        toastStore.info('Персонажи для этого проекта не найдены в базах');
        return 0;
      }
      if (usedWholeCastFallback) {
        toastStore.info('По тексту реплик совпадений нет — загружен основной каст тайтла');
      }
      const beforeCount = projectStore.snapshot?.characters.length || 0;
      const updated = await projectStore.batchCreateCharacters(
        candidates.map((ch, idx) => ({
          name: ch.name,
          role: ch.role || 'Supporting',
          gender: ch.gender || '',
          color_hex: STUDIO_PALETTE[(beforeCount + idx) % STUDIO_PALETTE.length],
          note: ch.note || ch.anime_title || '',
          avatar_url: ch.avatar || '',
          aliases: ch.aliases || [],
        })),
        false
      );
      if (episodePrep.value) {
        episodePrep.value.charactersCount = updated.length;
      }
      characterSyncInfo.value = {
        episodeKey: buildEpisodeSyncKey(snap.project.id, ep?.season, ep?.episode_num, ep?.media_type),
        projectId: snap.project.id,
        state: usedWholeCastFallback ? 'synced-fallback' : 'synced-episode',
        source: norm.source || '',
      };
      await enrichMissingCharacterAvatars();
      return Math.max(0, updated.length - beforeCount);
    } finally {
      charactersLoading.value = false;
    }
  }

  return {
    charactersLoading,
    characterSyncInfo,
    syncEpisodeCharacters,
    enrichMissingCharacterAvatars,
    pullCharactersForCurrentProject,
  };
}
