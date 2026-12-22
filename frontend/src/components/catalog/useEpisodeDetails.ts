import { computed, ref, watch, type ComputedRef } from 'vue';
import { storeToRefs } from 'pinia';
import {
  apiClient,
  normalizeCharacterSearchResponse,
  normalizeSnapshot,
  normalizeVideosResponse,
  type CatalogDetails,
  type OnlineVideoSource,
  type ProviderStatus,
  type SubtitleTrack,
} from '../../api/client';
import {
  dedupeAndRankCharacters,
  normalizeCharacterKey,
  useCatalogStore,
  type OpenInStudioOptions,
} from '../../stores/catalog';
import { useProjectStore } from '../../stores/project';
import { useToastStore } from '../../stores/toast';
import { STUDIO_PALETTE } from '../../utils/studioConstants';

export type DetailsTab = 'episodes' | 'videos' | 'subtitles' | 'characters';

export function useEpisodeDetails(opts: {
  getDetails: () => CatalogDetails | null;
  emitGoToCasting: () => void;
  emitAppliedToStudio: () => void;
}) {
  const { getDetails, emitGoToCasting, emitAppliedToStudio } = opts;

  const catalogStore = useCatalogStore();
  const projectStore = useProjectStore();
  const toastStore = useToastStore();

  const tab = ref<DetailsTab>('episodes');
  const { selectedSeason, selectedEpisode } = storeToRefs(catalogStore);
  const onlyNoSubtitles = ref(false);

  const videosLoading = ref(false);
  const videosChecking = ref(false);
  const videos = ref<OnlineVideoSource[]>([]);
  const videoStatuses = ref<ProviderStatus[]>([]);

  const subsLoading = ref(false);
  const subtitles = ref<SubtitleTrack[]>([]);
  const subStatuses = ref<ProviderStatus[]>([]);
  const importingSub = ref(false);
  const charsPulling = ref(false);
  const episodeCharsLoading = ref(false);
  const episodeCharsLoaded = ref(false);
  const episodeCharsSource = ref<'subtitles-episode' | 'catalog-fallback'>('catalog-fallback');
  const episodeSubtitleFilename = ref('');
  const episodeParsedChars = ref<CatalogDetails['characters']>([]);
  const applyingAll = computed(() => projectStore.catalogLoading);

  const item = computed(() => getDetails()?.item || null);
  const isMovie = computed(() => item.value?.type === 'movie');
  const episodes = computed(() => getDetails()?.episodes || []);
  const characters = computed(() =>
    episodeCharsSource.value === 'subtitles-episode' && episodeParsedChars.value.length > 0
      ? episodeParsedChars.value
      : getDetails()?.characters || []
  );

  const seasons = computed(() => {
    const set = new Set<number>();
    for (const ep of episodes.value) {
      set.add(ep.season && ep.season > 0 ? ep.season : 1);
    }
    const arr = [...set].sort((a, b) => a - b);
    return arr.length > 0 ? arr : [1];
  });

  const seasonCounts = computed(() => {
    const counts: Record<number, number> = {};
    for (const ep of episodes.value) {
      const s = ep.season && ep.season > 0 ? ep.season : 1;
      counts[s] = (counts[s] || 0) + 1;
    }
    return counts;
  });

  const filteredEpisodes = computed(() => {
    if (isMovie.value) return [];
    const targetSeason = selectedSeason.value || 1;
    return episodes.value.filter((ep) => (ep.season && ep.season > 0 ? ep.season : 1) === targetSeason);
  });

  const availableEpisodes = computed(() => {
    if (isMovie.value) return [];
    if (filteredEpisodes.value.length > 0) {
      const seen = new Set<number>();
      const list: Array<{ number: number; title: string }> = [];
      for (const ep of filteredEpisodes.value) {
        if (!ep.number || ep.number < 1 || seen.has(ep.number)) continue;
        seen.add(ep.number);
        list.push({ number: ep.number, title: ep.title || `Серия ${ep.number}` });
      }
      return list.sort((a, b) => a.number - b.number);
    }
    const total = item.value?.episodes_count ?? 0;
    if (total > 0) {
      return Array.from({ length: total }, (_, idx) => ({
        number: idx + 1,
        title: `Серия ${idx + 1}`,
      }));
    }
    return [];
  });

  const filteredVideos = computed(() => {
    const withoutRuDub = videos.value.filter((src) => !src.has_russian_dub);
    if (!onlyNoSubtitles.value) return withoutRuDub;
    return withoutRuDub.filter((src) => src.is_original_audio && (!src.subtitle_mode || src.subtitle_mode === 'none'));
  });

  const selectionTag: ComputedRef<string> = computed(() =>
    isMovie.value
      ? 'Фильм'
      : `S${String(selectedSeason.value || 1).padStart(2, '0')}E${String(selectedEpisode.value || 1).padStart(2, '0')}`
  );

  function clampSelectedEpisode(): void {
    if (isMovie.value) return;
    if (availableEpisodes.value.length > 0) {
      if (!availableEpisodes.value.some((ep) => ep.number === selectedEpisode.value)) {
        selectedEpisode.value = availableEpisodes.value[0].number;
      }
      return;
    }
    const normalized = Math.floor(Number(selectedEpisode.value) || 1);
    selectedEpisode.value = normalized >= 1 ? normalized : 1;
  }

  function resetEpisodeMedia(): void {
    videos.value = [];
    subtitles.value = [];
    episodeCharsLoaded.value = false;
    episodeCharsSource.value = 'catalog-fallback';
    episodeSubtitleFilename.value = '';
    episodeParsedChars.value = [];
    if (tab.value === 'videos') void loadVideos();
    if (tab.value === 'subtitles') void loadSubtitles();
    if (tab.value === 'characters') void loadEpisodeCharactersFromSubtitles();
  }

  watch(
    () => getDetails()?.item.id,
    (newId, oldId) => {
      if (item.value?.type === 'movie') {
        selectedSeason.value = 0;
        selectedEpisode.value = 0;
        if (tab.value === 'episodes') {
          tab.value = 'characters';
        }
      } else if (newId !== oldId && oldId !== undefined) {
        const firstSeason = seasons.value[0] || 1;
        selectedSeason.value = firstSeason;
        const firstInSeason = episodes.value.find((e) => (e.season || 1) === firstSeason);
        selectedEpisode.value = firstInSeason?.number || episodes.value[0]?.number || 1;
        if (tab.value === 'characters' && episodes.value.length > 0) {
          tab.value = 'episodes';
        }
      } else {
        if (!seasons.value.includes(selectedSeason.value)) {
          selectedSeason.value = seasons.value[0] || 1;
        }
        clampSelectedEpisode();
      }
      resetEpisodeMedia();
    },
    { immediate: true }
  );

  watch(tab, (nextTab) => {
    if (nextTab === 'videos' && videos.value.length === 0) void loadVideos();
    if (nextTab === 'subtitles' && subtitles.value.length === 0) void loadSubtitles();
    if (nextTab === 'characters' && !episodeCharsLoaded.value) void loadEpisodeCharactersFromSubtitles();
  });

  function selectSeason(seasonNum: number): void {
    selectedSeason.value = seasons.value.includes(seasonNum) ? seasonNum : seasons.value[0] || 1;
    clampSelectedEpisode();
    resetEpisodeMedia();
  }

  function onEpisodeChange(): void {
    clampSelectedEpisode();
    resetEpisodeMedia();
  }

  async function loadVideos(force = false): Promise<void> {
    if (!item.value) return;
    videosLoading.value = true;
    try {
      const norm = await catalogStore.fetchEpisodeVideos(
        {
          title: item.value.title_en || item.value.title_ru,
          title_en: item.value.title_en,
          title_ru: item.value.title_ru,
          title_romaji: item.value.title_romaji,
          title_ja: item.value.title_ja,
          imdb_id: item.value.imdb_id,
          mal_id: item.value.mal_id,
          anilibria_id: item.value.anilibria_id,
          season: isMovie.value ? 0 : selectedSeason.value,
          episode: isMovie.value ? 0 : selectedEpisode.value,
          type: item.value.type,
          original_only: true,
        },
        { force }
      );
      videos.value = norm.sources;
      videoStatuses.value = norm.statuses;
    } finally {
      videosLoading.value = false;
    }
  }

  async function checkVideosAvailability(): Promise<void> {
    if (videos.value.length === 0 || videosChecking.value) return;
    videosChecking.value = true;
    try {
      const { data } = await apiClient.POST('/api/catalog/videos/check', {
        body: { sources: videos.value },
      });
      if (data?.sources) {
        const norm = normalizeVideosResponse({ sources: data.sources, statuses: [] });
        videos.value = norm.sources.filter((src) => !src.has_russian_dub);
      }
    } finally {
      videosChecking.value = false;
    }
  }

  async function loadSubtitles(force = false): Promise<void> {
    if (!item.value) return;
    subsLoading.value = true;
    try {
      const norm = await catalogStore.fetchEpisodeSubtitles(
        {
          title: item.value.title_en || item.value.title_ru,
          title_en: item.value.title_en,
          title_ru: item.value.title_ru,
          imdb_id: item.value.imdb_id,
          type: item.value.type,
          mal_id: item.value.mal_id,
          anilibria_id: item.value.anilibria_id,
          season: isMovie.value ? 0 : selectedSeason.value,
          episode: isMovie.value ? 0 : selectedEpisode.value,
        },
        { force }
      );
      subtitles.value = norm.tracks;
      subStatuses.value = norm.statuses;
    } finally {
      subsLoading.value = false;
    }
  }

  function openStudio(target: 'casting' | 'player', epNum?: number, extraOpts?: Partial<OpenInStudioOptions>): void {
    if (epNum !== undefined) {
      selectedEpisode.value = epNum;
    }
    if (!item.value) return;
    if (target === 'casting') {
      emitGoToCasting();
    } else {
      emitAppliedToStudio();
    }
    void catalogStore.openItemInStudio(item.value, {
      season: isMovie.value ? 0 : selectedSeason.value,
      episodeNum: isMovie.value ? 0 : (epNum ?? selectedEpisode.value),
      existingDetails: getDetails(),
      originalOnly: true,
      ...extraOpts,
    });
  }

  function loadVideoIntoMonitor(src: OnlineVideoSource): void {
    openStudio('player', undefined, {
      originalOnly: undefined,
      preferredVideo: src,
      knownSources: videos.value,
      skipContentSync: true,
    });
  }

  async function importSingleSubtitle(url: string, asSecondary = false): Promise<void> {
    if (!projectStore.projectId || importingSub.value) return;
    importingSub.value = true;
    try {
      const { data, error } = await apiClient.POST('/api/projects/{id}/catalog/import-subtitles', {
        params: { path: { id: projectStore.projectId } },
        body: { url, as_secondary: asSecondary },
      });
      if (error || !data) {
        toastStore.error('Не удалось скачать или разобрать файл субтитров');
        return;
      }
      projectStore.applySnapshot(normalizeSnapshot(data));
      await projectStore.refreshWorkload();
      if (!asSecondary) {
        catalogStore.activeSubtitleUrl = url;
      }
      toastStore.success(asSecondary ? 'Второй язык привязан' : 'Субтитры импортированы в проект');
    } finally {
      importingSub.value = false;
    }
  }

  async function autoImportBestSubtitles(): Promise<void> {
    if (!item.value || importingSub.value) return;
    importingSub.value = true;
    try {
      const res = await projectStore.importBestSubtitles({
        title: item.value.title_en || item.value.title_ru,
        title_en: item.value.title_en,
        title_ru: item.value.title_ru,
        imdb_id: item.value.imdb_id,
        type: item.value.type,
        mal_id: item.value.mal_id,
        anilibria_id: item.value.anilibria_id,
        season: isMovie.value ? 0 : selectedSeason.value,
        episode: isMovie.value ? 0 : selectedEpisode.value,
      });
      toastStore.success(
        `Загружено ${res.count} строк (${(res.primary_lang || 'sub').toUpperCase()}${res.secondary_lang ? ` + ${res.secondary_lang.toUpperCase()}` : ''})`
      );
    } catch (err) {
      toastStore.error(err instanceof Error ? err.message : 'Лучшие субтитры не найдены');
    } finally {
      importingSub.value = false;
    }
  }

  async function loadEpisodeCharactersFromSubtitles(force = false): Promise<void> {
    if (!item.value || episodeCharsLoading.value) return;
    if (episodeCharsLoaded.value && !force) return;
    episodeCharsLoading.value = true;
    try {
      const targetSeason = isMovie.value ? 0 : selectedSeason.value;
      const targetEpisode = isMovie.value ? 0 : selectedEpisode.value;
      const baseCast = getDetails()?.characters || [];
      const { data } = await apiClient.POST('/api/catalog/episode-characters', {
        body: {
          title: item.value.title_en || item.value.title_ru,
          title_en: item.value.title_en,
          title_ru: item.value.title_ru,
          imdb_id: item.value.imdb_id,
          type: item.value.type,
          mal_id: item.value.mal_id,
          anilibria_id: item.value.anilibria_id,
          season: targetSeason,
          episode: targetEpisode,
          cast: baseCast,
        },
      });
      episodeCharsLoaded.value = true;
      if (data && data.source === 'subtitles-episode' && (data.characters || []).length > 0) {
        episodeCharsSource.value = 'subtitles-episode';
        episodeSubtitleFilename.value = data.subtitle_filename || '';
        episodeParsedChars.value = (data.characters || []).map((c) => ({
          id: c.id,
          name: c.name,
          role: c.role,
          gender: c.gender,
          avatar: c.avatar,
          aliases: c.aliases || [],
        }));
      } else {
        episodeCharsSource.value = 'catalog-fallback';
        episodeSubtitleFilename.value = '';
        episodeParsedChars.value = [];
      }
    } catch {
      episodeCharsSource.value = 'catalog-fallback';
    } finally {
      episodeCharsLoading.value = false;
    }
  }

  async function pullDetailsCharacters(): Promise<void> {
    if (!item.value || charsPulling.value) return;
    charsPulling.value = true;
    try {
      const { data, error } = await apiClient.GET('/api/catalog/characters/search', {
        params: {
          query: {
            mal_id: item.value.mal_id || undefined,
            anidb_id: item.value.anidb_id || undefined,
            imdb_id: item.value.imdb_id || undefined,
            season: isMovie.value ? 0 : selectedSeason.value,
            episode: isMovie.value ? 0 : selectedEpisode.value,
            type: item.value.type,
            title: item.value.title_en || item.value.title_ru,
          },
        },
      });
      if (error || !data) {
        toastStore.error('Не удалось подтянуть персонажей из онлайн-баз');
        return;
      }
      const found = dedupeAndRankCharacters(normalizeCharacterSearchResponse(data).characters);
      if (found.length === 0) {
        toastStore.info('Персонажи для этого тайтла не найдены');
        return;
      }
      const existing = getDetails()?.characters || [];
      const seen = new Set(
        existing
          .flatMap((c) => [normalizeCharacterKey(c.name), ...(c.aliases || []).map(normalizeCharacterKey)])
          .filter(Boolean)
      );
      const merged = [...existing];
      let added = 0;
      for (const g of found) {
        const keys = [normalizeCharacterKey(g.name), ...(g.aliases || []).map(normalizeCharacterKey)].filter(Boolean);
        if (keys.some((k) => seen.has(k))) continue;
        for (const k of keys) seen.add(k);
        merged.push({
          id: g.id,
          name: g.name,
          role: g.role || 'Supporting',
          gender: g.gender || '',
          aliases: g.aliases || [],
          avatar: g.avatar || '',
        });
        added++;
      }
      if (catalogStore.details && catalogStore.details.item.id === item.value.id) {
        catalogStore.details = { ...catalogStore.details, characters: merged };
      }
      toastStore.success(added > 0 ? `Подтянуто персонажей: ${added}` : 'Все доступные персонажи уже в списке');
    } finally {
      charsPulling.value = false;
    }
  }

  async function importCharactersToCast(): Promise<void> {
    if (!characters.value.length) return;
    const baseLen = projectStore.snapshot?.characters.length || 0;
    try {
      await projectStore.batchCreateCharacters(
        characters.value.map((ch, idx) => ({
          name: ch.name,
          role: ch.role || 'Supporting',
          gender: ch.gender || '',
          color_hex: STUDIO_PALETTE[(baseLen + idx) % STUDIO_PALETTE.length],
          avatar_url: ch.avatar || '',
          aliases: ch.aliases || [],
        }))
      );
      toastStore.success(`Каст дополнен персонажами (${characters.value.length})`);
      emitGoToCasting();
    } catch (err) {
      toastStore.error(err instanceof Error ? err.message : 'Ошибка импорта персонажей');
    }
  }

  return {
    tab,
    selectedSeason,
    selectedEpisode,
    onlyNoSubtitles,
    videosLoading,
    videosChecking,
    videos,
    videoStatuses,
    subsLoading,
    subtitles,
    subStatuses,
    importingSub,
    charsPulling,
    episodeCharsLoading,
    episodeCharsSource,
    episodeSubtitleFilename,
    applyingAll,
    item,
    isMovie,
    episodes,
    characters,
    seasons,
    seasonCounts,
    filteredEpisodes,
    availableEpisodes,
    filteredVideos,
    selectionTag,
    selectSeason,
    onEpisodeChange,
    loadVideos,
    checkVideosAvailability,
    loadSubtitles,
    openStudio,
    loadVideoIntoMonitor,
    importSingleSubtitle,
    autoImportBestSubtitles,
    pullDetailsCharacters,
    loadEpisodeCharactersFromSubtitles,
    importCharactersToCast,
  };
}
