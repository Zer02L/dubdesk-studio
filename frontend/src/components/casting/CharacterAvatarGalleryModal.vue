<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { Check, Image as ImageIcon, Loader2, Search, Trash2, X } from '@lucide/vue';
import {
  apiClient,
  normalizeCharacterSearchResponse,
  proxiedImageUrl,
  type CharacterDTO,
  type CharacterSearchResult,
} from '../../api/client';
import { useProjectStore } from '../../stores/project';
import { useToastStore } from '../../stores/toast';

const props = defineProps<{
  character: CharacterDTO;
}>();

const emit = defineEmits<{
  close: [];
}>();

const projectStore = useProjectStore();
const toastStore = useToastStore();

const defaultProjectTitle = computed(
  () => projectStore.snapshot?.project.title_en || projectStore.snapshot?.project.title_ru || ''
);

const searchQuery = ref(props.character.name);
const titleQuery = ref(defaultProjectTitle.value);
const customUrl = ref(props.character.avatar_url || '');
const loading = ref(false);
const saving = ref(false);
const candidates = ref<CharacterSearchResult[]>([]);

const aliases = computed(() =>
  (props.character.aliases || []).map((a) => a.trim()).filter((a) => a.length >= 2 && a !== props.character.name)
);

interface GalleryCard {
  avatar: string;
  name: string;
  source: string;
  subtitle: string;
}

function normalizeCharKey(raw: string): string {
  return raw.toLowerCase().replace(/[^a-z0-9а-яё]+/gi, '');
}

const characterMatchKeys = computed(() => {
  const keys = new Set<string>();
  for (const val of [props.character.name, ...(props.character.aliases || [])]) {
    const k = normalizeCharKey(val);
    if (k.length >= 2) keys.add(k);
  }
  return keys;
});

// Expand item.avatars and deduplicate by URL so every portrait of the matched character is shown.
const galleryItems = computed<GalleryCard[]>(() => {
  const keys = characterMatchKeys.value;
  const isDefaultCharQuery =
    normalizeCharKey(searchQuery.value) === normalizeCharKey(props.character.name);
  const matchingCandidates = isDefaultCharQuery
    ? candidates.value.filter((item) => {
        if (item.id.startsWith('fanart-')) return true;
        const itemNames = [item.name, item.native_name || '', ...(item.aliases || [])];
        return itemNames.some((n) => keys.has(normalizeCharKey(n)));
      })
    : [];
  const sourceList = matchingCandidates.length > 0 ? matchingCandidates : candidates.value;

  const seen = new Set<string>();
  const out: GalleryCard[] = [];
  for (const item of sourceList) {
    const urls = [...(item.avatars || []), ...(item.avatar ? [item.avatar] : [])];
    for (const raw of urls) {
      const url = raw.trim();
      if (!url || seen.has(url)) continue;
      seen.add(url);
      out.push({
        avatar: url,
        name: item.name,
        source: item.source,
        subtitle: item.anime_title || item.note || '',
      });
    }
  }
  return out;
});

async function fetchImagesForQuery(query: string): Promise<CharacterSearchResult[]> {
  const snap = projectStore.snapshot;
  const ep = snap?.episode;
  const trimmedTitle = titleQuery.value.trim();
  const sameAsProjectTitle =
    trimmedTitle === '' ||
    trimmedTitle === (snap?.project.title_en || '') ||
    trimmedTitle === (snap?.project.title_ru || '');

  const { data, error } = await apiClient.GET('/api/catalog/characters/search', {
    params: {
      query: {
        q: query,
        anidb_id: sameAsProjectTitle ? ep?.anidb_id || undefined : undefined,
        mal_id: sameAsProjectTitle ? ep?.mal_id || undefined : undefined,
        imdb_id: sameAsProjectTitle ? ep?.imdb_id || undefined : undefined,
        title: trimmedTitle || undefined,
        type: sameAsProjectTitle ? ep?.media_type || undefined : undefined,
        season: sameAsProjectTitle ? ep?.season || undefined : undefined,
        episode: sameAsProjectTitle ? ep?.episode_num || undefined : undefined,
      },
    },
  });
  if (error || !data) return [];
  return normalizeCharacterSearchResponse(data).characters.filter(
    (c) => Boolean(c.avatar) || (c.avatars && c.avatars.length > 0)
  );
}

async function runSearch(overrideQuery?: string): Promise<void> {
  const q = (overrideQuery ?? searchQuery.value).trim();
  if (overrideQuery !== undefined) {
    searchQuery.value = q;
  }
  if (q.length < 2) {
    candidates.value = [];
    return;
  }
  loading.value = true;
  try {
    const primary = await fetchImagesForQuery(q);
    // If initial query is Cyrillic and returned few images, also query the first Latin alias in parallel.
    const latinAlias = aliases.value.find((a) => /^[a-z0-9 .,'’-]{2,}$/i.test(a));
    if (primary.length < 4 && latinAlias && latinAlias.toLowerCase() !== q.toLowerCase()) {
      const extra = await fetchImagesForQuery(latinAlias);
      candidates.value = [...primary, ...extra];
    } else {
      candidates.value = primary;
    }
  } finally {
    loading.value = false;
  }
}

async function selectAvatar(url: string): Promise<void> {
  if (!projectStore.projectId || saving.value) return;
  saving.value = true;
  try {
    const { error } = await apiClient.PATCH('/api/characters/{charId}', {
      params: { path: { charId: props.character.id } },
      body: { avatar_url: url.trim() },
    });
    if (error) {
      toastStore.error('Не удалось обновить портрет');
      return;
    }
    await projectStore.refreshProjectSnapshot();
    toastStore.success(url.trim() ? `Портрет обновлён: ${props.character.name}` : 'Портрет удалён');
    emit('close');
  } finally {
    saving.value = false;
  }
}

function applyCustomUrl(): void {
  const trimmed = customUrl.value.trim();
  if (!trimmed) {
    void selectAvatar('');
    return;
  }
  if (!/^https:\/\//i.test(trimmed)) {
    toastStore.error('Укажите корректный HTTPS-адрес изображения');
    return;
  }
  void selectAvatar(trimmed);
}

function handleKeydown(e: KeyboardEvent): void {
  if (e.key === 'Escape') {
    emit('close');
  }
}

watch(
  () => props.character.id,
  () => {
    searchQuery.value = props.character.name;
    titleQuery.value = defaultProjectTitle.value;
    customUrl.value = props.character.avatar_url || '';
    void runSearch();
  }
);

onMounted(() => {
  window.addEventListener('keydown', handleKeydown);
  void runSearch();
});

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeydown);
});
</script>

<template>
  <div
    class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-[2px]"
    @click.self="emit('close')"
  >
    <div
      class="flex max-h-[85vh] w-full max-w-2xl flex-col overflow-hidden rounded-xl border border-border-strong bg-surface shadow-2xl"
      role="dialog"
      aria-modal="true"
      :aria-label="`Галерея портретов: ${character.name}`"
    >
      <!-- Header -->
      <div class="flex items-center justify-between gap-3 border-b border-hairline px-4 py-3">
        <div class="flex min-w-0 items-center gap-2.5">
          <div
            class="flex h-9 w-9 shrink-0 items-center justify-center overflow-hidden rounded-md border border-hairline bg-canvas"
            :style="{ borderLeftColor: character.color_hex || '#3B82F6', borderLeftWidth: '3px' }"
          >
            <img
              v-if="character.avatar_url"
              :src="proxiedImageUrl(character.avatar_url)"
              :alt="character.name"
              class="h-full w-full object-cover"
            />
            <ImageIcon v-else class="h-4 w-4 text-ink-subtle" />
          </div>
          <div class="min-w-0">
            <h3 class="truncate text-sm font-bold text-ink">Портрет: {{ character.name }}</h3>
            <p class="text-[11px] text-ink-muted">Выберите изображение из баз или укажите HTTPS-ссылку</p>
          </div>
        </div>
        <button
          type="button"
          aria-label="Закрыть галерею"
          class="rounded-md border border-hairline bg-canvas p-1.5 text-ink-muted hover:text-ink"
          @click="emit('close')"
        >
          <X class="h-4 w-4" />
        </button>
      </div>

      <!-- Search + alias chips -->
      <div class="space-y-2 border-b border-hairline bg-elevated/40 px-4 py-2.5">
        <form class="flex flex-wrap items-center gap-2" @submit.prevent="runSearch()">
          <div class="relative min-w-[160px] flex-1">
            <Search class="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-ink-subtle" />
            <input
              v-model="searchQuery"
              type="text"
              placeholder="Имя персонажа..."
              class="w-full rounded-md border border-hairline bg-canvas py-1.5 pl-8 pr-3 text-xs text-ink placeholder:text-ink-subtle focus:border-amber focus:outline-none"
            />
          </div>
          <input
            v-model="titleQuery"
            type="text"
            placeholder="Тайтл (аниме / манга / манхва)..."
            title="Фильтр по названию тайтла (аниме, манги, манхвы, сериала)"
            class="min-w-[170px] flex-1 rounded-md border border-hairline bg-canvas px-2.5 py-1.5 text-xs text-ink placeholder:text-ink-subtle focus:border-amber focus:outline-none"
          />
          <button
            type="submit"
            :disabled="loading"
            class="inline-flex items-center gap-1.5 rounded-md bg-amber px-3 py-1.5 text-xs font-bold text-canvas hover:opacity-90 disabled:opacity-50"
          >
            <Loader2 v-if="loading" class="h-3.5 w-3.5 animate-spin" />
            <span>Искать</span>
          </button>
        </form>

        <div v-if="aliases.length > 0" class="flex flex-wrap items-center gap-1">
          <span class="text-[10px] text-ink-subtle">Варианты:</span>
          <button
            v-for="al in aliases.slice(0, 6)"
            :key="al"
            type="button"
            class="rounded border border-hairline bg-canvas px-1.5 py-0.5 text-[10px] text-ink-muted transition-colors hover:border-amber/60 hover:text-ink"
            @click="runSearch(al)"
          >
            {{ al }}
          </button>
        </div>
      </div>

      <!-- Gallery grid -->
      <div class="min-h-0 flex-1 overflow-y-auto p-4">
        <div v-if="loading && galleryItems.length === 0" class="flex flex-col items-center justify-center py-12 text-ink-muted">
          <Loader2 class="mb-2 h-6 w-6 animate-spin text-amber" />
          <span class="text-xs">Поиск портретов и фан-артов (AniDB, AniList, Shikimori, MAL, Kitsu, Danbooru, Safebooru)...</span>
        </div>

        <div v-else-if="galleryItems.length === 0" class="rounded-lg border border-dashed border-hairline px-4 py-10 text-center text-xs text-ink-muted">
          <p v-if="titleQuery.trim()">
            Персонаж «{{ searchQuery }}» не найден в тайтле «{{ titleQuery.trim() }}». Проверьте название аниме/манги/манхвы выше или уточните имя на английском.
          </p>
          <p v-else>
            Картинки не найдены. Попробуйте уточнить имя на английском или вставьте прямую ссылку ниже.
          </p>
        </div>

        <div v-else class="grid grid-cols-3 gap-2.5 sm:grid-cols-4">
          <button
            v-for="item in galleryItems"
            :key="item.avatar"
            type="button"
            :disabled="saving"
            class="group relative flex flex-col overflow-hidden rounded-lg border text-left transition-all hover:border-amber focus:outline-none focus:ring-1 focus:ring-amber"
            :class="
              character.avatar_url === item.avatar
                ? 'border-amber bg-amber/10'
                : 'border-hairline bg-canvas/80'
            "
            @click="selectAvatar(item.avatar || '')"
          >
            <div class="relative aspect-[3/4] w-full overflow-hidden bg-elevated">
              <img
                :src="proxiedImageUrl(item.avatar)"
                :alt="item.name"
                loading="lazy"
                decoding="async"
                class="h-full w-full object-cover transition-transform duration-200 group-hover:scale-105"
              />
              <span
                v-if="item.source"
                class="absolute left-1.5 top-1.5 rounded bg-black/75 px-1.5 py-0.5 text-[9px] font-semibold text-white backdrop-blur-sm"
              >
                {{ item.source }}
              </span>
              <span
                v-if="character.avatar_url === item.avatar"
                class="absolute right-1.5 top-1.5 flex h-5 w-5 items-center justify-center rounded-full bg-amber text-canvas shadow"
              >
                <Check class="h-3 w-3" />
              </span>
            </div>
            <div class="p-1.5">
              <div class="truncate text-[11px] font-semibold text-ink">{{ item.name }}</div>
              <div v-if="item.subtitle" class="truncate text-[9px] text-ink-subtle">
                {{ item.subtitle }}
              </div>
            </div>
          </button>
        </div>
      </div>

      <!-- Footer: custom URL + clear -->
      <div class="flex flex-wrap items-center gap-2 border-t border-hairline bg-elevated/40 px-4 py-2.5">
        <input
          v-model="customUrl"
          type="url"
          placeholder="https://... (прямая ссылка на изображение)"
          class="min-w-[180px] flex-1 rounded border border-hairline bg-canvas px-2.5 py-1 text-[11px] text-ink placeholder:text-ink-subtle focus:border-amber focus:outline-none"
          @keydown.enter.prevent="applyCustomUrl"
        />
        <button
          type="button"
          :disabled="saving"
          class="rounded border border-hairline bg-canvas px-2.5 py-1 text-[11px] font-semibold text-ink hover:border-amber disabled:opacity-50"
          @click="applyCustomUrl"
        >
          Применить URL
        </button>
        <button
          v-if="character.avatar_url"
          type="button"
          :disabled="saving"
          class="inline-flex items-center gap-1 rounded border border-hairline bg-canvas px-2.5 py-1 text-[11px] text-record hover:border-record/60 disabled:opacity-50"
          @click="selectAvatar('')"
        >
          <Trash2 class="h-3 w-3" />
          <span>Убрать</span>
        </button>
      </div>
    </div>
  </div>
</template>
