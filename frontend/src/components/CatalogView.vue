<script setup lang="ts">
import { ref } from 'vue';
import { Search, Film, Subtitles, Users, Link2 } from '@lucide/vue';
import {
  apiClient,
  normalizeCatalogDetails,
  normalizeSearchResponse,
  normalizeSubtitlesResponse,
  proxiedImageUrl,
  type CatalogDetails,
  type CatalogItem,
  type SearchResponse,
  type SubtitleTrack,
} from '../api/client';
import { useProjectStore } from '../stores/project';
import { useToastStore } from '../stores/toast';

const emit = defineEmits<{
  (e: 'open-studio'): void;
}>();

const projectStore = useProjectStore();
const toastStore = useToastStore();

const query = ref('');
const mediaType = ref<'all' | 'anime' | 'series' | 'movie'>('all');
const searching = ref(false);
const searchError = ref('');
const searchResult = ref<SearchResponse | null>(null);
const selectedDetails = ref<CatalogDetails | null>(null);
const subtitleTracks = ref<SubtitleTrack[]>([]);
const statusNote = ref('');
const loadingDetails = ref(false);

async function runSearch(): Promise<void> {
  searching.value = true;
  searchError.value = '';
  statusNote.value = '';
  try {
    const { data, error } = await apiClient.GET('/api/catalog/search', {
      params: {
        query: {
          q: query.value.trim(),
          type: mediaType.value,
          limit: 12,
        },
      },
    });
    if (error || !data) {
      searchError.value = 'Не удалось выполнить поиск по каталогу';
      return;
    }
    searchResult.value = normalizeSearchResponse(data);
  } catch (e) {
    searchError.value = e instanceof Error ? e.message : 'Ошибка поиска по каталогу';
  } finally {
    searching.value = false;
  }
}

async function openDetails(item: CatalogItem): Promise<void> {
  loadingDetails.value = true;
  selectedDetails.value = null;
  subtitleTracks.value = [];
  try {
    const { data } = await apiClient.GET('/api/catalog/details', {
      params: { query: { provider: item.provider, id: item.id } },
    });
    if (data) {
      selectedDetails.value = normalizeCatalogDetails(data);
    }
    const subRes = await apiClient.GET('/api/catalog/subtitles', {
      params: {
        query: {
          title: item.title_en || item.title_ru || '',
          imdb_id: item.imdb_id || '',
          mal_id: item.mal_id || 0,
        },
      },
    });
    subtitleTracks.value = subRes.data ? normalizeSubtitlesResponse(subRes.data).tracks : [];
  } finally {
    loadingDetails.value = false;
  }
}

async function applyMetadataToProject(): Promise<void> {
  if (!projectStore.projectId || !selectedDetails.value) return;
  const it = selectedDetails.value.item;
  await apiClient.PATCH('/api/projects/{id}', {
    params: { path: { id: projectStore.projectId } },
    body: {
      title_ru: it.title_ru || it.title_en,
      title_en: it.title_en,
      mal_id: it.mal_id || 0,
      imdb_id: it.imdb_id || '',
      anilibria_id: it.anilibria_id || 0,
      poster_url: it.poster || '',
    },
  });
  await projectStore.openProject(projectStore.projectId);
  statusNote.value = `Метаданные «${it.title_ru || it.title_en}» применены к проекту.`;
  toastStore.success(statusNote.value);
}

async function importCastCharacters(): Promise<void> {
  if (!projectStore.projectId || !selectedDetails.value?.characters.length) return;
  for (const ch of selectedDetails.value.characters.slice(0, 12)) {
    await apiClient.POST('/api/projects/{id}/characters', {
      params: { path: { id: projectStore.projectId } },
      body: { name: ch.name, role: ch.role || 'Main' },
    });
  }
  await projectStore.openProject(projectStore.projectId);
  statusNote.value = `Импортированы персонажи (${Math.min(12, selectedDetails.value.characters.length)}).`;
  toastStore.success(statusNote.value);
}

async function attachEpisodeStream(hlsUrl: string, durationSec?: number): Promise<void> {
  if (!projectStore.projectId || !hlsUrl) return;
  await apiClient.POST('/api/projects/{id}/media/attach-url', {
    params: { path: { id: projectStore.projectId } },
    body: {
      url: hlsUrl,
      kind: hlsUrl.includes('.m3u8') ? 'hls' : 'mp4',
      duration_ms: (durationSec || 1440) * 1000,
    },
  });
  await projectStore.openProject(projectStore.projectId);
  statusNote.value = 'Онлайн-поток прикреплён к проекту.';
  toastStore.success(statusNote.value, {
    actionLabel: 'Открыть в Студии',
    onAction: () => emit('open-studio'),
  });
}

async function importRemoteSub(url: string, asSecondary = false): Promise<void> {
  if (!projectStore.projectId) return;
  const { error } = await apiClient.POST('/api/projects/{id}/catalog/import-subtitles', {
    params: { path: { id: projectStore.projectId } },
    body: { url, as_secondary: asSecondary },
  });
  if (error) {
    statusNote.value = 'Не удалось загрузить субтитры с внешнего источника';
    toastStore.error(statusNote.value);
    return;
  }
  await projectStore.openProject(projectStore.projectId);
  statusNote.value = 'Субтитры импортированы в проект.';
  toastStore.success(statusNote.value, {
    actionLabel: 'Открыть в Студии',
    onAction: () => emit('open-studio'),
  });
}
</script>

<template>
  <div class="space-y-4">
    <!-- Search Header -->
    <section class="rounded-lg border border-hairline bg-surface p-4">
      <form class="flex flex-wrap items-center gap-2 text-xs" @submit.prevent="runSearch">
        <div class="relative min-w-64 flex-1">
          <Search class="pointer-events-none absolute top-2.5 left-3 h-4 w-4 text-ink-subtle" />
          <input
            v-model="query"
            type="text"
            aria-label="Поиск тайтлов в каталоге"
            placeholder="Поиск тайтлов: Cowboy Bebop, Frieren, Severance..."
            class="w-full rounded border border-border-strong bg-elevated py-2 pr-3 pl-9 text-ink placeholder:text-ink-subtle"
          />
        </div>

        <select
          v-model="mediaType"
          aria-label="Тип каталога"
          class="rounded border border-border-strong bg-elevated px-3 py-2 text-ink"
        >
          <option value="all">Все типы</option>
          <option value="anime">Аниме</option>
          <option value="series">Сериалы</option>
          <option value="movie">Фильмы</option>
        </select>

        <button
          type="submit"
          :disabled="searching"
          class="rounded bg-amber px-4 py-2 font-bold text-canvas hover:opacity-90 disabled:opacity-50"
        >
          {{ searching ? 'Поиск...' : 'Найти' }}
        </button>
      </form>

      <!-- Per-provider isolated status pills -->
      <div v-if="searchResult?.statuses.length" class="mt-3 flex flex-wrap gap-1.5 text-[11px]">
        <span
          v-for="st in searchResult.statuses"
          :key="st.provider"
          class="font-mono-tabular rounded border px-2 py-0.5"
          :class="
            st.ok
              ? 'border-ready/40 bg-elevated text-ready'
              : 'border-record/40 bg-elevated text-record'
          "
          :title="st.error || `${st.count} шт.`"
        >
          {{ st.provider }} · {{ st.ok ? (st.cached ? 'кэш' : `${st.latency_ms}мс`) : 'ошибка' }} ({{ st.count }})
        </span>
      </div>

      <p v-if="statusNote" class="mt-2 text-xs text-teal">{{ statusNote }}</p>
    </section>

    <div class="grid gap-4 lg:grid-cols-12">
      <!-- Results Grid -->
      <section class="rounded-lg border border-hairline bg-surface p-4 lg:col-span-7">
        <div v-if="searching" class="py-8 text-center text-xs text-ink-muted">
          Выполняется поиск по провайдерам...
        </div>
        <div v-else-if="searchError" class="py-8 text-center text-xs text-record">
          <span>{{ searchError }}</span>
          <button type="button" class="ml-2 underline" @click="runSearch">Повторить</button>
        </div>
        <div v-else-if="!searchResult" class="py-8 text-center text-xs text-ink-muted">
          Введите запрос выше для поиска по Shikimori, AniLibria v1, Jikan, Cinemeta и внешним JSON-провайдерам.
        </div>
        <div v-else-if="!searchResult.items.length" class="py-8 text-center text-xs text-ink-muted">
          Ничего не найдено. Попробуйте изменить запрос.
        </div>
        <div v-else class="grid gap-3 sm:grid-cols-2">
          <button
            v-for="item in searchResult.items"
            :key="item.id"
            type="button"
            class="flex gap-3 rounded border border-hairline bg-elevated p-2.5 text-left hover:border-amber hover:bg-hover"
            @click="openDetails(item)"
          >
            <img
              v-if="item.poster"
              :src="proxiedImageUrl(item.poster)"
              :alt="item.title_ru || item.title_en"
              loading="lazy"
              decoding="async"
              class="h-24 w-16 shrink-0 rounded bg-canvas object-cover"
            />
            <div v-else class="flex h-24 w-16 shrink-0 items-center justify-center rounded bg-canvas text-ink-subtle">
              <Film class="h-5 w-5" />
            </div>
            <div class="min-w-0 flex-1 space-y-1 text-xs">
              <div class="line-clamp-2 font-bold text-ink">{{ item.title_ru || item.title_en }}</div>
              <div class="truncate text-[11px] text-ink-muted">{{ item.title_en }}</div>
              <div class="font-mono-tabular flex flex-wrap gap-1.5 text-[10px] text-ink-subtle">
                <span class="rounded bg-canvas px-1.5 py-0.5 text-amber">{{ item.provider }}</span>
                <span v-if="item.year">{{ item.year }}</span>
                <span v-if="item.episodes_count">{{ item.episodes_count }} эп.</span>
              </div>
            </div>
          </button>
        </div>
      </section>

      <!-- Selected Title Details -->
      <aside class="space-y-4 rounded-lg border border-hairline bg-surface p-4 text-xs lg:col-span-5">
        <div v-if="loadingDetails" class="py-8 text-center text-ink-muted">Загрузка метаданных, серий и субтитров...</div>
        <div v-else-if="!selectedDetails" class="py-8 text-center text-ink-muted">
          Выберите тайтл слева, чтобы загрузить каст персонажей, серии и RU/EN субтитры.
        </div>
        <template v-else>
          <div class="space-y-2 border-b border-hairline pb-3">
            <h3 class="font-display text-base font-bold text-ink">
              {{ selectedDetails.item.title_ru || selectedDetails.item.title_en }}
            </h3>
            <div class="flex flex-wrap gap-2">
              <button
                type="button"
                class="rounded bg-amber px-3 py-1.5 font-bold text-canvas hover:opacity-90"
                @click="applyMetadataToProject"
              >
                Привязать к проекту
              </button>
              <button
                v-if="selectedDetails.characters.length"
                type="button"
                class="inline-flex items-center gap-1 rounded border border-border-strong bg-elevated px-3 py-1.5 font-medium text-ink hover:bg-hover"
                @click="importCastCharacters"
              >
                <Users class="h-3.5 w-3.5 shrink-0 text-teal" />
                <span>Импорт персонажей ({{ selectedDetails.characters.length }})</span>
              </button>
            </div>
          </div>

          <div v-if="selectedDetails.episodes.length" class="space-y-1.5">
            <div class="font-semibold text-ink">Серии и HLS-потоки</div>
            <div class="max-h-48 space-y-1 overflow-y-auto">
              <div
                v-for="ep in selectedDetails.episodes"
                :key="ep.number"
                class="flex items-center justify-between gap-2 rounded bg-elevated px-2.5 py-1.5"
              >
                <span class="truncate text-ink">{{ ep.number }}. {{ ep.title }}</span>
                <button
                  v-if="ep.hls_url"
                  type="button"
                  class="inline-flex shrink-0 items-center gap-1 rounded bg-canvas px-2 py-1 text-[11px] font-semibold text-amber hover:bg-hover"
                  @click="attachEpisodeStream(ep.hls_url, ep.duration_sec)"
                >
                  <Link2 class="h-3 w-3 shrink-0" />
                  <span>HLS</span>
                </button>
              </div>
            </div>
          </div>

          <div class="space-y-1.5 border-t border-hairline pt-3">
            <div class="flex items-center gap-1.5 font-semibold text-ink">
              <Subtitles class="h-3.5 w-3.5 shrink-0 text-amber" />
              <span>Найденные субтитры ({{ subtitleTracks.length }})</span>
            </div>
            <div v-if="!subtitleTracks.length" class="text-ink-subtle">Внешние треки не найдены.</div>
            <div v-else class="max-h-44 space-y-1 overflow-y-auto">
              <div
                v-for="tr in subtitleTracks"
                :key="tr.id"
                class="flex items-center justify-between gap-2 rounded bg-elevated px-2.5 py-1.5"
              >
                <div class="min-w-0">
                  <div class="truncate font-medium text-ink">{{ tr.filename }}</div>
                  <div class="text-[10px] text-ink-muted">{{ tr.lang_label }} · {{ tr.source }}</div>
                </div>
                <button
                  type="button"
                  class="shrink-0 rounded bg-canvas px-2 py-1 text-[11px] font-semibold text-teal hover:bg-hover"
                  @click="importRemoteSub(tr.url, false)"
                >
                  Импорт
                </button>
              </div>
            </div>
          </div>
        </template>
      </aside>
    </div>
  </div>
</template>
