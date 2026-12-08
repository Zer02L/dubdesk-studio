<script setup lang="ts">
import { computed, ref } from 'vue';
import { Check, Download, Loader2, Search, UserPlus } from '@lucide/vue';
import {
  apiClient,
  normalizeCharacterSearchResponse,
  proxiedImageUrl,
  type CharacterSearchResult,
} from '../../api/client';
import { dedupeAndRankCharacters, normalizeCharacterKey } from '../../stores/catalog';
import { useProjectStore } from '../../stores/project';
import { useToastStore } from '../../stores/toast';
import { GENDER_META, STUDIO_PALETTE } from '../../utils/studioConstants';

const props = defineProps<{
  open: boolean;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'imported'): void;
}>();

const projectStore = useProjectStore();
const toastStore = useToastStore();

const query = ref('');
const loading = ref(false);
const importing = ref(false);
const warning = ref('');
const sourceLabel = ref('');
const results = ref<CharacterSearchResult[]>([]);
const selectedIds = ref<Set<string>>(new Set());

const currentEpisode = computed(() => projectStore.snapshot?.episode || null);
const episodeBadge = computed(() => {
  const ep = currentEpisode.value;
  if (!ep || ep.media_type === 'movie' || (!ep.season && !ep.episode_num)) return '';
  return `S${String(ep.season || 1).padStart(2, '0')}E${String(ep.episode_num || 1).padStart(2, '0')}`;
});

const existingKeys = computed(() => {
  const keys = new Set<string>();
  for (const ch of projectStore.snapshot?.characters || []) {
    keys.add(normalizeCharacterKey(ch.name));
    for (const al of ch.aliases || []) {
      keys.add(normalizeCharacterKey(al));
    }
  }
  return keys;
});

function isAlreadyInProject(ch: CharacterSearchResult): boolean {
  if (existingKeys.value.has(normalizeCharacterKey(ch.name))) return true;
  return (ch.aliases || []).some((al) => existingKeys.value.has(normalizeCharacterKey(al)));
}

async function runSearch(loadCastFromTitle = false, forceEpisodeCast = false): Promise<void> {
  loading.value = true;
  warning.value = '';
  sourceLabel.value = '';
  selectedIds.value = new Set();
  try {
    const ep = currentEpisode.value;
    const byTitle = loadCastFromTitle || forceEpisodeCast;
    const { data, error } = await apiClient.GET('/api/catalog/characters/search', {
      params: {
        query: {
          q: byTitle ? '' : query.value.trim(),
          mal_id: ep?.mal_id || undefined,
          anidb_id: ep?.anidb_id || undefined,
          imdb_id: ep?.imdb_id || undefined,
          season: loadCastFromTitle ? undefined : ep?.season || undefined,
          episode: loadCastFromTitle ? undefined : ep?.episode_num || undefined,
          type: ep?.media_type || undefined,
          title: projectStore.snapshot?.project.title_en || projectStore.snapshot?.project.title_ru || '',
        },
      },
    });
    if (error || !data) {
      toastStore.error('Ошибка поиска персонажей');
      return;
    }
    const norm = normalizeCharacterSearchResponse(data);
    results.value = dedupeAndRankCharacters(norm.characters);
    warning.value = norm.warning || '';
    sourceLabel.value =
      norm.source === 'anime-cast-episode' || norm.source === 'imdb-cast-episode'
        ? `Каст серии${episodeBadge.value ? ` · ${episodeBadge.value}` : ''} · ${norm.source}`
        : norm.source
          ? `Весь каст тайтла · ${norm.source}`
          : '';

    // Pre-select missing Main/Supporting characters for convenience
    const nextSel = new Set<string>();
    for (const ch of results.value.slice(0, 12)) {
      if (!isAlreadyInProject(ch)) {
        nextSel.add(ch.id);
      }
    }
    selectedIds.value = nextSel;
  } finally {
    loading.value = false;
  }
}

function toggleSelect(id: string): void {
  const next = new Set(selectedIds.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  selectedIds.value = next;
}

async function importSelected(): Promise<void> {
  const toImport = results.value.filter((r) => selectedIds.value.has(r.id) && !isAlreadyInProject(r));
  if (toImport.length === 0) return;
  importing.value = true;
  try {
    const baseLen = projectStore.snapshot?.characters.length || 0;
    await projectStore.batchCreateCharacters(
      toImport.map((item, idx) => ({
        name: item.name,
        role: item.role || 'Supporting',
        gender: item.gender || '',
        color_hex: STUDIO_PALETTE[(baseLen + idx) % STUDIO_PALETTE.length],
        note: item.note || item.anime_title || '',
        avatar_url: item.avatar || '',
        aliases: item.aliases || [],
      }))
    );
    toastStore.success(`Добавлено персонажей в кастинг: ${toImport.length}`);
    selectedIds.value = new Set();
    emit('imported');
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Ошибка импорта персонажей');
  } finally {
    importing.value = false;
  }
}
</script>

<template>
  <div v-if="open" class="space-y-2.5 rounded-lg border border-amber/35 bg-canvas p-3 text-xs">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex items-center gap-1.5 font-display font-semibold text-ink">
        <UserPlus class="h-3.5 w-3.5 text-amber" />
        <span>Импорт персонажей (Shikimori · AniList · AniDB · TVmaze · Wikidata)</span>
      </div>
      <div class="flex items-center gap-1.5">
        <button
          v-if="episodeBadge || currentEpisode?.mal_id || currentEpisode?.anidb_id || currentEpisode?.imdb_id"
          type="button"
          :disabled="loading"
          title="Подтянуть каст именно этой серии (AniDB / TVmaze), а не весь список персонажей"
          class="rounded border border-teal/40 bg-teal/15 px-2 py-0.5 text-[11px] font-medium text-teal hover:bg-teal/25"
          @click="runSearch(false, true)"
        >
          Каст текущей серии<template v-if="episodeBadge"> · {{ episodeBadge }}</template>
        </button>
        <button
          v-if="
            currentEpisode?.mal_id ||
            currentEpisode?.anidb_id ||
            currentEpisode?.imdb_id ||
            projectStore.snapshot?.project.title_en ||
            projectStore.snapshot?.project.title_ru
          "
          type="button"
          :disabled="loading"
          class="rounded border border-hairline bg-elevated px-2 py-0.5 text-[11px] font-medium text-ink-muted hover:text-ink"
          @click="runSearch(true)"
        >
          Весь каст тайтла
        </button>
        <button
          type="button"
          class="rounded border border-hairline bg-elevated px-2 py-0.5 text-[11px] text-ink-muted hover:text-ink"
          @click="emit('close')"
        >
          Скрыть
        </button>
      </div>
    </div>

    <form class="flex gap-1.5" @submit.prevent="runSearch(false)">
      <div class="relative flex-1">
        <Search class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-ink-subtle" />
        <input
          v-model="query"
          type="text"
          placeholder="Имя персонажа, aid:23 или https://anidb.net/anime/23..."
          class="w-full rounded border border-hairline bg-elevated py-1.5 pr-2 pl-8 text-xs text-ink placeholder:text-ink-subtle"
        />
      </div>
      <button
        type="submit"
        :disabled="loading"
        class="rounded bg-amber px-3 py-1.5 text-xs font-bold text-canvas hover:bg-amber/90 disabled:opacity-50"
      >
        {{ loading ? '...' : 'Найти' }}
      </button>
    </form>

    <p v-if="sourceLabel" class="text-[11px] font-medium text-teal">{{ sourceLabel }}</p>
    <p v-if="warning" class="text-[11px] text-ink-muted">{{ warning }}</p>

    <div v-if="loading" class="flex items-center justify-center gap-2 py-4 text-ink-muted">
      <Loader2 class="h-4 w-4 animate-spin text-amber" />
      <span>Поиск персонажей...</span>
    </div>

    <div v-else-if="results.length > 0" class="space-y-2">
      <div class="max-h-60 space-y-1 overflow-y-auto pr-1">
        <button
          v-for="ch in results"
          :key="ch.id"
          type="button"
          class="flex w-full items-center gap-2 rounded border p-1.5 text-left transition-colors"
          :class="
            isAlreadyInProject(ch)
              ? 'border-hairline/50 bg-elevated/30 opacity-60'
              : selectedIds.has(ch.id)
                ? 'border-amber/60 bg-amber/10'
                : 'border-hairline bg-elevated hover:border-border-strong'
          "
          @click="!isAlreadyInProject(ch) && toggleSelect(ch.id)"
        >
          <div
            class="flex h-4 w-4 shrink-0 items-center justify-center rounded border"
            :class="selectedIds.has(ch.id) ? 'border-amber bg-amber text-canvas' : 'border-border-strong bg-canvas'"
          >
            <Check v-if="selectedIds.has(ch.id)" class="h-3 w-3" />
          </div>

          <img
            v-if="ch.avatar"
            :src="proxiedImageUrl(ch.avatar)"
            :alt="ch.name"
            loading="lazy"
            decoding="async"
            class="h-8 w-8 shrink-0 rounded object-cover"
          />

          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-1.5">
              <span class="truncate font-semibold text-ink">{{ ch.name }}</span>
              <span
                v-if="ch.gender && GENDER_META[ch.gender]"
                class="rounded border px-1 py-0.2 text-[9px] font-bold"
                :class="GENDER_META[ch.gender].cls"
              >
                {{ GENDER_META[ch.gender].short }}
              </span>
              <span class="rounded bg-surface px-1 py-0.2 text-[9px] text-ink-subtle">{{ ch.source }}</span>
            </div>
            <p class="truncate text-[10px] text-ink-muted">
              {{ ch.anime_title || (ch.aliases || []).slice(0, 3).join(' · ') }}
            </p>
          </div>
        </button>
      </div>

      <button
        type="button"
        :disabled="importing || selectedIds.size === 0"
        class="flex w-full items-center justify-center gap-1.5 rounded bg-teal py-1.5 text-xs font-bold text-canvas hover:opacity-90 disabled:opacity-40"
        @click="importSelected"
      >
        <Download class="h-3.5 w-3.5" />
        <span>Импортировать выбранных ({{ selectedIds.size }})</span>
      </button>
    </div>
  </div>
</template>
