import { computed, ref, watch } from 'vue';
import { apiClient, normalizeWorkload, type CharacterDTO } from '../../api/client';
import { useCatalogStore } from '../../stores/catalog';
import { buildEpisodeSyncKey } from '../../stores/catalog/useCharacterEnrichment';
import { charactersInCurrentEpisode, effectiveCastCharacters, useProjectStore } from '../../stores/project';
import { useToastStore } from '../../stores/toast';
import { STUDIO_PALETTE } from '../../utils/studioConstants';

export function isMainCharacterRole(role?: string): boolean {
  return (role || '').trim().toLowerCase() === 'main';
}

export function isHighDialogueCharacter(cueCount: number, totalEpisodeCues: number): boolean {
  if (cueCount >= 15) return true;
  return totalEpisodeCues > 0 && cueCount >= 8 && cueCount / totalEpisodeCues >= 0.08;
}

export function sortCharactersForCasting(
  characters: CharacterDTO[],
  cueCountByChar: Map<string, number>,
  totalEpisodeCues: number
): CharacterDTO[] {
  const roleWeight = (ch: CharacterDTO) => {
    if (isMainCharacterRole(ch.role)) return 0;
    if (isHighDialogueCharacter(cueCountByChar.get(ch.id) || 0, totalEpisodeCues)) return 1;
    if ((ch.role || '').trim().toLowerCase() === 'supporting') return 2;
    return 3;
  };
  return [...characters].sort((a, b) => {
    const aCues = cueCountByChar.get(a.id) || 0;
    const bCues = cueCountByChar.get(b.id) || 0;
    if (aCues > 0 !== bCues > 0) return bCues > 0 ? 1 : -1;
    if (aCues !== bCues) return bCues - aCues;
    const byAvatar = Number(Boolean(b.avatar_url)) - Number(Boolean(a.avatar_url));
    if (byAvatar) return byAvatar;
    const rw = roleWeight(a) - roleWeight(b);
    if (rw !== 0) return rw;
    return a.name.localeCompare(b.name, 'ru');
  });
}

export function useRoleAssignment() {
  const projectStore = useProjectStore();
  const catalogStore = useCatalogStore();
  const toastStore = useToastStore();

  const charName = ref('');
  const charRole = ref('Main');
  const charGender = ref('neutral');
  const charNote = ref('');
  const showAddForm = ref(false);
  const showOnlineSearch = ref(false);
  const balancing = ref(false);
  const classifying = ref(false);
  const charFilter = ref<'episode' | 'unassigned' | 'all'>('episode');
  const roleTierFilter = ref<'all' | 'main' | 'supporting'>('all');
  const userSelectedFilter = ref(false);

  // Only characters with lines in the current episode are assignable here,
  // falling back to all project characters when no cues have linked speakers yet.
  const characters = computed(() => charactersInCurrentEpisode(projectStore.snapshot));
  const allCharacters = computed(() => projectStore.snapshot?.characters || []);
  const effectiveCharacters = computed(() => effectiveCastCharacters(projectStore.snapshot));
  const hiddenCount = computed(() => allCharacters.value.length - characters.value.length);

  watch(
    [() => characters.value.length, () => allCharacters.value.length],
    ([epLen, allLen]) => {
      if (userSelectedFilter.value) return;
      if (epLen === 0 && allLen > 0) {
        charFilter.value = 'all';
      } else if (epLen > 0 && charFilter.value === 'all') {
        charFilter.value = 'episode';
      }
    },
    { immediate: true }
  );

  function selectCharFilter(next: 'episode' | 'unassigned' | 'all'): void {
    userSelectedFilter.value = true;
    charFilter.value = next;
  }

  const actors = computed(() => projectStore.snapshot?.actors || []);
  const cueCountByChar = computed(() => {
    const m = new Map<string, number>();
    for (const cue of projectStore.snapshot?.cues || []) {
      if (!cue.character_id) continue;
      m.set(cue.character_id, (m.get(cue.character_id) || 0) + 1);
    }
    return m;
  });

  const inEpisodeCount = computed(
    () => characters.value.filter((ch) => (cueCountByChar.value.get(ch.id) || 0) > 0).length
  );
  const unassignedCharsCount = computed(() => effectiveCharacters.value.filter((ch) => !ch.actor_id).length);

  const characterSyncStatus = computed<{
    state: 'loading' | 'actual' | 'fallback' | 'stale' | 'empty' | 'unverified';
    label: string;
    compactLabel: string;
    title: string;
    actionable: boolean;
  }>(() => {
    const snap = projectStore.snapshot;
    const ep = snap?.episode;
    const projectId = snap?.project.id || '';
    const epTag =
      ep?.media_type === 'movie'
        ? 'Фильм'
        : ep && (ep.season || ep.episode_num)
          ? `S${String(ep.season || 1).padStart(2, '0')}E${String(ep.episode_num || 1).padStart(2, '0')}`
          : '';

    if (catalogStore.charactersLoading) {
      return {
        state: 'loading',
        label: 'Подтягиваются…',
        compactLabel: 'Загрузка…',
        title: 'Загружаем персонажей текущей серии из онлайн-баз…',
        actionable: false,
      };
    }

    const syncInfo = catalogStore.characterSyncInfo;
    const currentEpKey = projectId ? buildEpisodeSyncKey(projectId, ep?.season, ep?.episode_num, ep?.media_type) : '';
    const syncedForCurrent = Boolean(syncInfo && currentEpKey && syncInfo.episodeKey === currentEpKey);
    const syncedForDifferent = Boolean(syncInfo && projectId && syncInfo.projectId === projectId && !syncedForCurrent);

    if (allCharacters.value.length === 0) {
      return {
        state: 'empty',
        label: 'Не подтянуты',
        compactLabel: 'Не подтянуты',
        title: 'Персонажи ещё не подтянуты — нажмите, чтобы загрузить каст текущей серии',
        actionable: true,
      };
    }

    if (syncedForDifferent) {
      return {
        state: 'stale',
        label: epTag ? `Не для ${epTag}` : 'Не для этой серии',
        compactLabel: 'Не актуальны',
        title: 'Персонажи остались от другой серии — нажмите, чтобы подтянуть каст текущей серии',
        actionable: true,
      };
    }

    if (syncedForCurrent && syncInfo?.state === 'synced-fallback' && inEpisodeCount.value === 0) {
      return {
        state: 'fallback',
        label: 'Общий каст',
        compactLabel: 'Общий каст',
        title: 'Подтянут общий каст тайтла (совпадений с репликами серии пока нет). Нажмите, чтобы обновить',
        actionable: true,
      };
    }

    if (totalEpisodeCues.value > 0 && inEpisodeCount.value === 0) {
      return {
        state: 'stale',
        label: 'Не для этой серии',
        compactLabel: 'Не актуальны',
        title: 'Персонажи в проекте не привязаны к репликам текущей серии — нажмите, чтобы подтянуть каст серии',
        actionable: true,
      };
    }

    if (inEpisodeCount.value > 0 || (syncedForCurrent && syncInfo?.state === 'synced-episode')) {
      return {
        state: 'actual',
        label: epTag ? `Актуальны · ${epTag}` : 'Актуальны',
        compactLabel: 'Актуальны',
        title: 'Персонажи подтянуты и актуальны для текущей серии',
        actionable: false,
      };
    }

    return {
      state: 'unverified',
      label: 'Без реплик',
      compactLabel: 'Без реплик',
      title: 'Субтитры серии ещё не загружены — нажмите «Каст серии», чтобы проверить актуальность персонажей',
      actionable: true,
    };
  });

  const totalEpisodeCues = computed(() => (projectStore.snapshot?.cues || []).length);

  function isHighDialogueInEpisode(charId: string): boolean {
    return isHighDialogueCharacter(cueCountByChar.value.get(charId) || 0, totalEpisodeCues.value);
  }

  function isEffectiveMain(ch: { id: string; role?: string }): boolean {
    return isMainCharacterRole(ch.role) || isHighDialogueInEpisode(ch.id);
  }

  const filteredCharacters = computed(() => {
    const source =
      charFilter.value === 'all'
        ? allCharacters.value
        : charFilter.value === 'unassigned'
          ? effectiveCharacters.value
          : characters.value;
    const sorted = sortCharactersForCasting(source, cueCountByChar.value, totalEpisodeCues.value);

    if (charFilter.value === 'unassigned') {
      return sorted.filter((ch) => !ch.actor_id);
    }
    return sorted;
  });

  const mainCharacters = computed(() => filteredCharacters.value.filter((ch) => isEffectiveMain(ch)));
  const supportingCharacters = computed(() => filteredCharacters.value.filter((ch) => !isEffectiveMain(ch)));

  const visibleCharacters = computed(() => {
    if (roleTierFilter.value === 'main') return mainCharacters.value;
    if (roleTierFilter.value === 'supporting') return supportingCharacters.value;
    return filteredCharacters.value;
  });

  const characterSections = computed(() => {
    const sections: Array<{ key: 'main' | 'supporting'; label: string; items: typeof filteredCharacters.value }> = [];
    if (roleTierFilter.value !== 'supporting' && mainCharacters.value.length > 0) {
      sections.push({ key: 'main', label: 'Основные персонажи', items: mainCharacters.value });
    }
    if (roleTierFilter.value !== 'main' && supportingCharacters.value.length > 0) {
      sections.push({ key: 'supporting', label: 'Второстепенные персонажи', items: supportingCharacters.value });
    }
    return sections;
  });

  async function patchCharacter(
    charId: string,
    body: { actor_id?: string; gender?: string; role?: 'Main' | 'Supporting'; muted?: boolean }
  ): Promise<void> {
    if (!projectStore.projectId) return;
    const { error } = await apiClient.PATCH('/api/characters/{charId}', {
      params: { path: { charId } },
      body,
    });
    if (error) {
      toastStore.error('Не удалось обновить персонажа');
      return;
    }
    await projectStore.refreshProjectSnapshot();
  }

  watch(
    () => ({
      projectId: projectStore.projectId,
      missingIds: characters.value
        .filter((c) => !c.avatar_url)
        .map((c) => c.id)
        .join(','),
    }),
    ({ projectId, missingIds }) => {
      if (projectId && missingIds && !catalogStore.charactersLoading) {
        void catalogStore.enrichMissingCharacterAvatars();
      }
    },
    { immediate: true }
  );

  async function createCharacter(): Promise<void> {
    const name = charName.value.trim();
    if (!name || !projectStore.projectId) return;
    const color = STUDIO_PALETTE[characters.value.length % STUDIO_PALETTE.length];
    await apiClient.POST('/api/projects/{id}/characters', {
      params: { path: { id: projectStore.projectId } },
      body: {
        name,
        role: charRole.value,
        gender: charGender.value,
        color_hex: color,
        note: charNote.value.trim(),
      },
    });
    charName.value = '';
    charNote.value = '';
    await projectStore.refreshProjectSnapshot();
    toastStore.success(`Персонаж «${name}» добавлен`);
  }

  async function deleteCharacter(charId: string): Promise<void> {
    if (!projectStore.projectId) return;
    await apiClient.DELETE('/api/characters/{charId}', {
      params: { path: { charId } },
    });
    await projectStore.refreshProjectSnapshot();
  }

  async function runAutoClassifyGenders(): Promise<void> {
    if (classifying.value) return;
    classifying.value = true;
    try {
      const res = await projectStore.classifyGenders(false);
      toastStore.success(`Пол определён: М ${res.male_count} · Ж ${res.female_count} · Уни ${res.neutral_count}`);
    } catch (err) {
      toastStore.error(err instanceof Error ? err.message : 'Ошибка классификации пола');
    } finally {
      classifying.value = false;
    }
  }

  async function runAutoBalance(reassignAll: boolean): Promise<void> {
    if (!projectStore.projectId || balancing.value) return;
    balancing.value = true;
    try {
      const { data, error } = await apiClient.POST('/api/projects/{id}/casting/autobalance', {
        params: { path: { id: projectStore.projectId } },
        body: { reassign_all: reassignAll },
      });
      if (error || !data) {
        toastStore.error('Не удалось выполнить автоподбор ролей');
        return;
      }
      projectStore.workload = normalizeWorkload(data.workload);
      await projectStore.refreshProjectSnapshot();
      toastStore.success(
        `Умный автоподбор: конфл. ${(data.workload.all_conflicts || []).length} (учитывает пол и паузы)`
      );
    } finally {
      balancing.value = false;
    }
  }

  async function pullCharacters(): Promise<void> {
    if (catalogStore.charactersLoading) return;
    try {
      const added = await catalogStore.pullCharactersForCurrentProject();
      if (added > 0) {
        toastStore.success(`Подтянуто новых персонажей: ${added}`);
      } else {
        toastStore.info('Новых персонажей в базах не найдено (или все уже в проекте)');
      }
    } catch (err) {
      toastStore.error(err instanceof Error ? err.message : 'Ошибка загрузки персонажей');
    }
  }

  return {
    catalogStore,
    charName,
    charRole,
    charGender,
    charNote,
    showAddForm,
    showOnlineSearch,
    balancing,
    classifying,
    charFilter,
    roleTierFilter,
    characters,
    allCharacters,
    hiddenCount,
    actors,
    cueCountByChar,
    inEpisodeCount,
    unassignedCharsCount,
    characterSyncStatus,
    filteredCharacters,
    mainCharacters,
    supportingCharacters,
    visibleCharacters,
    characterSections,
    isMainRole: isMainCharacterRole,
    isHighDialogueInEpisode,
    selectCharFilter,
    patchCharacter,
    createCharacter,
    deleteCharacter,
    runAutoClassifyGenders,
    runAutoBalance,
    pullCharacters,
  };
}
