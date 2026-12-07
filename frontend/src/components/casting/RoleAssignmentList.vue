<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  Loader2,
  Plus,
  RefreshCw,
  Search,
  Sparkles,
  Trash2,
  UserPlus,
  Volume2,
  VolumeX,
  Wand2,
} from '@lucide/vue';
import { apiClient, normalizeWorkload, proxiedImageUrl, type CharacterDTO } from '../../api/client';
import { useCatalogStore } from '../../stores/catalog';
import { charactersInCurrentEpisode, useProjectStore } from '../../stores/project';
import { useToastStore } from '../../stores/toast';
import { GENDER_META, STUDIO_PALETTE } from '../../utils/studioConstants';
import AnidbCharacterSearchPanel from './AnidbCharacterSearchPanel.vue';
import CharacterAvatarGalleryModal from './CharacterAvatarGalleryModal.vue';

const props = withDefaults(
  defineProps<{
    compact?: boolean;
  }>(),
  {
    compact: false,
  }
);

const emit = defineEmits<{
  (e: 'focus-actors'): void;
}>();

const projectStore = useProjectStore();
const catalogStore = useCatalogStore();
const toastStore = useToastStore();

const charName = ref('');
const charRole = ref('Main');
const charGender = ref('neutral');
const charNote = ref('');
const showAddForm = ref(false);
const showOnlineSearch = ref(false);
const galleryChar = ref<CharacterDTO | null>(null);
const balancing = ref(false);
const classifying = ref(false);
const charFilter = ref<'episode' | 'unassigned' | 'all'>('episode');
const roleTierFilter = ref<'all' | 'main' | 'supporting'>('all');
const userSelectedFilter = ref(false);

// Only characters with lines in the current episode are assignable here.
const characters = computed(() => charactersInCurrentEpisode(projectStore.snapshot));
const allCharacters = computed(() => projectStore.snapshot?.characters || []);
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
const unassignedCharsCount = computed(
  () => characters.value.filter((ch) => !ch.actor_id).length
);

function isMainRole(role?: string): boolean {
  return (role || '').trim().toLowerCase() === 'main';
}

const totalEpisodeCues = computed(() => (projectStore.snapshot?.cues || []).length);

function isHighDialogueInEpisode(charId: string): boolean {
  const count = cueCountByChar.value.get(charId) || 0;
  if (count >= 15) return true;
  const total = totalEpisodeCues.value;
  return total > 0 && count >= 8 && count / total >= 0.08;
}

function isEffectiveMain(ch: { id: string; role?: string }): boolean {
  return isMainRole(ch.role) || isHighDialogueInEpisode(ch.id);
}

const filteredCharacters = computed(() => {
  const roleWeight = (ch: { id: string; role?: string }) =>
    isMainRole(ch.role) ? 0 : isHighDialogueInEpisode(ch.id) ? 1 : (ch.role || '').trim().toLowerCase() === 'supporting' ? 2 : 3;
  const source = charFilter.value === 'all' ? allCharacters.value : characters.value;
  const sorted = [...source].sort((a, b) => {
    const aCues = cueCountByChar.value.get(a.id) || 0;
    const bCues = cueCountByChar.value.get(b.id) || 0;
    if ((aCues > 0) !== (bCues > 0)) return bCues > 0 ? 1 : -1;
    if (aCues !== bCues) return bCues - aCues;
    const byAvatar = Number(!!b.avatar_url) - Number(!!a.avatar_url);
    if (byAvatar) return byAvatar;
    const rw = roleWeight(a) - roleWeight(b);
    if (rw !== 0) return rw;
    return a.name.localeCompare(b.name, 'ru');
  });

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

async function assignActor(charId: string, actorId: string): Promise<void> {
  if (!projectStore.projectId) return;
  await apiClient.PATCH('/api/characters/{charId}', {
    params: { path: { charId } },
    body: { actor_id: actorId },
  });
  await projectStore.refreshProjectSnapshot();
}

async function setCharGender(charId: string, gender: string): Promise<void> {
  if (!projectStore.projectId) return;
  await apiClient.PATCH('/api/characters/{charId}', {
    params: { path: { charId } },
    body: { gender },
  });
  await projectStore.refreshProjectSnapshot();
}

async function setCharRole(charId: string, role: 'Main' | 'Supporting'): Promise<void> {
  if (!projectStore.projectId) return;
  await apiClient.PATCH('/api/characters/{charId}', {
    params: { path: { charId } },
    body: { role },
  });
  await projectStore.refreshProjectSnapshot();
}

async function toggleCharMute(charId: string, muted: boolean): Promise<void> {
  if (!projectStore.projectId) return;
  await apiClient.PATCH('/api/characters/{charId}', {
    params: { path: { charId } },
    body: { muted },
  });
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
  showAddForm.value = false;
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
    toastStore.success(
      `Пол определён: М ${res.male_count} · Ж ${res.female_count} · Уни ${res.neutral_count}`
    );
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
    const { data } = await apiClient.POST('/api/projects/{id}/casting/autobalance', {
      params: { path: { id: projectStore.projectId } },
      body: { reassign_all: reassignAll },
    });
    if (data) {
      projectStore.workload = normalizeWorkload(data.workload);
      await projectStore.refreshProjectSnapshot();
      toastStore.success(
        `Умный автоподбор: конфл. ${(data.workload.all_conflicts || []).length} (учитывает пол и паузы)`
      );
    }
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
</script>

<template>
  <div class="flex h-full min-h-0 flex-col space-y-2.5 text-xs">
    <!-- Action toolbar -->
    <div class="flex flex-wrap items-center justify-between gap-1.5">
      <div class="flex items-center gap-1.5">
        <span class="font-display text-xs font-bold tracking-wide text-ink uppercase">
          Персонажи серии ({{ characters.length }})
        </span>
      </div>

      <div class="flex flex-wrap items-center gap-1">
        <button
          type="button"
          :disabled="classifying"
          title="Определить пол персонажей по имени, заметке и репликам"
          class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] font-medium text-ink-muted hover:border-amber/50 hover:text-ink"
          @click="runAutoClassifyGenders"
        >
          <Sparkles class="h-3 w-3 text-amber" />
          <span>Авто-пол</span>
        </button>

        <button
          type="button"
          :disabled="balancing || !actors.length"
          title="Распределить неназначенные роли по актёрам с учётом пола и конфликтов <0.8с"
          class="flex items-center gap-1 rounded bg-amber px-2.5 py-1 text-[11px] font-bold text-canvas hover:bg-amber/90 disabled:opacity-40"
          @click="runAutoBalance(false)"
        >
          <Wand2 class="h-3 w-3" />
          <span>{{ props.compact ? 'Авто' : 'Автоподбор' }}</span>
        </button>

        <button
          v-if="!props.compact"
          type="button"
          :disabled="balancing || !actors.length"
          class="rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted hover:text-ink disabled:opacity-40"
          @click="runAutoBalance(true)"
        >
          Перераспределить всех
        </button>

        <button
          type="button"
          :disabled="catalogStore.charactersLoading"
          title="Подтянуть каст текущей серии: AniDB/ TVmaze по S/E, иначе персонажи тайтла, отфильтрованные по репликам серии"
          class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] font-medium text-ink-muted hover:border-teal/60 hover:text-teal disabled:opacity-50"
          @click="pullCharacters"
        >
          <RefreshCw class="h-3 w-3 text-teal" :class="catalogStore.charactersLoading ? 'animate-spin' : ''" />
          <span>{{ props.compact ? 'База' : 'Каст серии' }}</span>
        </button>

        <button
          type="button"
          class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted hover:border-teal/60 hover:text-teal"
          @click="showOnlineSearch = !showOnlineSearch"
        >
          <Search class="h-3 w-3" />
          <span>{{ props.compact ? 'Поиск' : 'Поиск вручную' }}</span>
        </button>

        <button
          type="button"
          class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-amber hover:border-amber/60"
          @click="showAddForm = !showAddForm"
        >
          <Plus class="h-3 w-3" />
          <span>Роль</span>
        </button>
      </div>
    </div>

    <AnidbCharacterSearchPanel
      :open="showOnlineSearch"
      @close="showOnlineSearch = false"
      @imported="showOnlineSearch = false"
    />

    <!-- Loading banner while pulling cast from online DBs -->
    <div
      v-if="catalogStore.charactersLoading"
      class="flex items-center gap-2 rounded-md border border-teal/35 bg-teal/10 px-2.5 py-2 text-[11px] text-teal"
    >
      <Loader2 class="h-3.5 w-3.5 shrink-0 animate-spin" />
      <span>Подтягиваем каст текущей серии (AniDB · Shikimori · AniList · TVmaze)...</span>
    </div>

    <!-- Hint banner if no actors exist yet -->
    <div
      v-if="actors.length === 0"
      class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-amber/35 bg-amber/10 px-2.5 py-2 text-[11px] text-amber"
    >
      <div class="flex min-w-0 flex-1 items-center gap-2">
        <UserPlus class="h-3.5 w-3.5 shrink-0" />
        <span>Добавьте хотя бы одного актёра, чтобы распределить роли вручную или через автоподбор.</span>
      </div>
      <button
        type="button"
        class="shrink-0 rounded border border-amber/50 bg-amber/15 px-2 py-0.5 text-[10px] font-semibold text-amber hover:bg-amber/25 lg:hidden"
        @click="emit('focus-actors')"
      >
        Добавить актёра →
      </button>
    </div>

    <!-- Filter pills: distribution is scoped to the current episode only -->
    <div v-if="allCharacters.length > 0" class="flex flex-wrap items-center gap-1 text-[10px]">
      <button
        type="button"
        class="rounded border px-2 py-0.5 font-medium transition-colors"
        :class="charFilter === 'episode' ? 'border-amber/50 bg-amber/15 text-amber' : 'border-hairline bg-elevated text-ink-muted hover:text-ink'"
        @click="selectCharFilter('episode')"
      >
        В этой серии ({{ inEpisodeCount }})
      </button>
      <button
        type="button"
        class="rounded border px-2 py-0.5 font-medium transition-colors"
        :class="charFilter === 'unassigned' ? 'border-amber/50 bg-amber/15 text-amber' : 'border-hairline bg-elevated text-ink-muted hover:text-ink'"
        @click="selectCharFilter('unassigned')"
      >
        Без актёра ({{ unassignedCharsCount }})
      </button>
      <button
        type="button"
        class="rounded border px-2 py-0.5 font-medium transition-colors"
        :class="charFilter === 'all' ? 'border-amber/50 bg-amber/15 text-amber' : 'border-hairline bg-elevated text-ink-muted hover:text-ink'"
        @click="selectCharFilter('all')"
      >
        Все ({{ allCharacters.length }})
      </button>
      <span v-if="hiddenCount > 0" class="ml-auto text-[10px] text-ink-subtle">
        Вне серии: {{ hiddenCount }} (не распределяются)
      </span>
    </div>

    <!-- Role tier split pills (Main vs Supporting) -->
    <div v-if="filteredCharacters.length > 0" class="flex flex-wrap items-center gap-1 text-[10px]">
      <button
        type="button"
        class="rounded border px-2 py-0.5 font-medium transition-colors"
        :class="roleTierFilter === 'all' ? 'border-border-strong bg-elevated text-ink' : 'border-hairline bg-surface text-ink-muted hover:text-ink'"
        @click="roleTierFilter = 'all'"
      >
        Все роли ({{ filteredCharacters.length }})
      </button>
      <button
        type="button"
        class="rounded border px-2 py-0.5 font-medium transition-colors"
        :class="roleTierFilter === 'main' ? 'border-amber/50 bg-amber/15 text-amber' : 'border-hairline bg-surface text-ink-muted hover:text-ink'"
        @click="roleTierFilter = 'main'"
      >
        Основные ({{ mainCharacters.length }})
      </button>
      <button
        type="button"
        class="rounded border px-2 py-0.5 font-medium transition-colors"
        :class="roleTierFilter === 'supporting' ? 'border-teal/50 bg-teal/15 text-teal' : 'border-hairline bg-surface text-ink-muted hover:text-ink'"
        @click="roleTierFilter = 'supporting'"
      >
        Второстепенные ({{ supportingCharacters.length }})
      </button>
    </div>

    <!-- Quick create role form -->
    <form
      v-if="showAddForm"
      class="flex flex-wrap items-center gap-1.5 rounded-lg border border-border-strong bg-elevated p-2.5"
      @submit.prevent="createCharacter"
    >
      <input
        v-model="charName"
        type="text"
        placeholder="Имя персонажа..."
        class="min-w-[140px] flex-1 rounded border border-hairline bg-canvas px-2 py-1 text-xs text-ink"
      />
      <select v-model="charRole" class="rounded border border-hairline bg-canvas px-2 py-1 text-xs text-ink">
        <option value="Main">Главный</option>
        <option value="Supporting">Второстепенный</option>
      </select>
      <select v-model="charGender" class="rounded border border-hairline bg-canvas px-2 py-1 text-xs text-ink">
        <option value="male">Муж (М)</option>
        <option value="female">Жен (Ж)</option>
        <option value="neutral">Уни</option>
      </select>
      <input
        v-model="charNote"
        type="text"
        placeholder="Подача / заметка..."
        class="min-w-[130px] flex-1 rounded border border-hairline bg-canvas px-2 py-1 text-xs text-ink"
      />
      <button type="submit" class="rounded bg-amber px-3 py-1 text-xs font-bold text-canvas">
        Создать
      </button>
    </form>

    <!-- Characters list -->
    <div class="min-h-0 flex-1 space-y-2.5 overflow-y-auto pr-0.5">
      <div v-for="section in characterSections" :key="section.key" class="space-y-1.5">
        <div
          class="flex items-center justify-between rounded border px-2 py-1 text-[10px] font-bold tracking-wide uppercase"
          :class="
            section.key === 'main'
              ? 'border-amber/30 bg-amber/10 text-amber'
              : 'border-hairline bg-surface text-ink-muted'
          "
        >
          <span>{{ section.label }}</span>
          <span class="font-mono-tabular">{{ section.items.length }}</span>
        </div>

        <div
          v-for="ch in section.items"
          :key="ch.id"
          class="flex flex-wrap items-center gap-2 rounded-md border border-hairline bg-elevated/80 px-2.5 py-2 transition-colors hover:border-border-strong"
        >
          <button
            type="button"
            :title="`Открыть галерею портретов: ${ch.name}`"
            :aria-label="`Открыть галерею портретов ${ch.name}`"
            class="flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center overflow-hidden rounded border border-hairline bg-canvas transition-colors hover:border-amber"
            :style="{ borderLeftColor: ch.color_hex || '#3B82F6', borderLeftWidth: '3px' }"
            @click="galleryChar = ch"
          >
            <img
              v-if="ch.avatar_url"
              :src="proxiedImageUrl(ch.avatar_url)"
              :alt="ch.name"
              loading="lazy"
              decoding="async"
              class="h-full w-full object-cover"
            />
            <span v-else class="text-[10px] font-bold text-ink-muted">{{ ch.name.slice(0, 2).toUpperCase() }}</span>
          </button>

          <div class="min-w-[120px] flex-1">
            <div class="flex items-center gap-1.5">
              <span class="truncate font-semibold text-ink">{{ ch.name }}</span>
              <button
                type="button"
                :title="
                  isMainRole(ch.role)
                    ? 'Перенести во второстепенные'
                    : isHighDialogueInEpisode(ch.id)
                      ? `Много реплик в серии (${cueCountByChar.get(ch.id) || 0}) — отнесён к основным в серии. Нажмите, чтобы закрепить как Главный`
                      : 'Сделать основным персонажем'
                "
                class="shrink-0 rounded border px-1.5 py-0.2 text-[9px] font-semibold transition-colors"
                :class="
                  isMainRole(ch.role)
                    ? 'border-amber/40 bg-amber/15 text-amber hover:bg-amber/25'
                    : isHighDialogueInEpisode(ch.id)
                      ? 'border-amber/35 bg-amber/10 text-amber/90 hover:bg-amber/20'
                      : 'border-hairline bg-surface text-ink-subtle hover:text-ink'
                "
                @click="setCharRole(ch.id, isMainRole(ch.role) ? 'Supporting' : 'Main')"
              >
                {{ isMainRole(ch.role) ? 'Главный' : isHighDialogueInEpisode(ch.id) ? 'Основной в серии' : 'Второстеп.' }}
              </button>
              <span class="rounded bg-surface px-1 py-0.2 font-mono-tabular text-[9px] text-ink-subtle">
                {{ cueCountByChar.get(ch.id) || 0 }} репл.
              </span>
            </div>
            <p v-if="ch.note || (ch.aliases && ch.aliases.length)" class="truncate text-[10px] text-ink-muted">
              {{ ch.note || ch.aliases?.join(' · ') }}
            </p>
          </div>

          <div class="flex w-full items-center gap-1.5 sm:w-auto">
            <!-- Compact M / F / U gender buttons -->
            <div class="flex shrink-0 items-center overflow-hidden rounded border border-hairline bg-canvas">
              <button
                v-for="g in ['male', 'female', 'neutral']"
                :key="g"
                type="button"
                :title="GENDER_META[g].label"
                class="px-1.5 py-0.5 text-[10px] font-bold transition-colors"
                :class="(ch.gender || 'neutral') === g ? GENDER_META[g].cls : 'text-ink-subtle hover:text-ink'"
                @click="setCharGender(ch.id, g)"
              >
                {{ GENDER_META[g].short }}
              </button>
            </div>

            <!-- Actor selector -->
            <select
              :value="ch.actor_id || ''"
              :aria-label="`Актёр для ${ch.name}`"
              class="min-w-0 flex-1 rounded border border-hairline bg-canvas px-2 py-1 text-[11px] text-ink sm:flex-initial sm:max-w-[165px]"
              @change="assignActor(ch.id, ($event.target as HTMLSelectElement).value)"
            >
              <option value="">— Не назначен —</option>
              <option v-for="act in actors" :key="act.id" :value="act.id">
                {{ act.name }}
              </option>
            </select>

            <button
              type="button"
              :title="ch.muted ? 'Включить реплики персонажа' : 'Приглушить персонажа'"
              :aria-label="ch.muted ? `Включить реплики ${ch.name}` : `Приглушить ${ch.name}`"
              class="shrink-0 rounded border border-hairline bg-canvas p-1 text-ink-muted hover:text-ink"
              @click="toggleCharMute(ch.id, !ch.muted)"
            >
              <VolumeX v-if="ch.muted" class="h-3.5 w-3.5 text-record" />
              <Volume2 v-else class="h-3.5 w-3.5" />
            </button>

            <button
              type="button"
              title="Удалить персонажа"
              :aria-label="`Удалить персонажа ${ch.name}`"
              class="shrink-0 rounded border border-hairline bg-canvas p-1 text-ink-subtle hover:border-record/50 hover:text-record"
              @click="deleteCharacter(ch.id)"
            >
              <Trash2 class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      </div>

      <div v-if="visibleCharacters.length === 0" class="rounded-lg border border-dashed border-hairline p-6 text-center text-ink-muted">
        <template v-if="allCharacters.length === 0">
          <p>Список ролей пуст. Подтяните персонажей из баз, импортируйте субтитры или выберите серию в каталоге.</p>
          <button
            type="button"
            :disabled="catalogStore.charactersLoading"
            class="mt-3 inline-flex items-center gap-1.5 rounded bg-teal px-3 py-1.5 text-xs font-bold text-canvas hover:opacity-90 disabled:opacity-50"
            @click="pullCharacters"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="catalogStore.charactersLoading ? 'animate-spin' : ''" />
            <span>Подтянуть персонажей</span>
          </button>
        </template>
        <template v-else-if="characters.length === 0">
          <p>В репликах серии пока нет привязанных ролей, но в проекте есть персонажи ({{ allCharacters.length }}).</p>
          <button
            type="button"
            class="mt-3 inline-flex items-center gap-1.5 rounded border border-amber/50 bg-amber/15 px-3 py-1.5 text-xs font-semibold text-amber hover:bg-amber/25"
            @click="selectCharFilter('all')"
          >
            Показать весь каст ({{ allCharacters.length }})
          </button>
        </template>
        <template v-else>
          Нет персонажей по выбранному фильтру.
        </template>
      </div>
    </div>

    <CharacterAvatarGalleryModal
      v-if="galleryChar"
      :character="galleryChar"
      @close="galleryChar = null"
    />
  </div>
</template>
