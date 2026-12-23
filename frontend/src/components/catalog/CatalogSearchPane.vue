<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue';
import { Film, Loader2, Search, Tv, X } from '@lucide/vue';
import { proxiedImageUrl, type CatalogItem, type SeasonWindow } from '../../api/client';
import SeasonalRecommendationsRibbon from './SeasonalRecommendationsRibbon.vue';

const props = defineProps<{
  query: string;
  mediaType: 'all' | 'anime' | 'series' | 'movie';
  loading: boolean;
  items: CatalogItem[];
  statuses: Array<{
    provider: string;
    ok: boolean;
    cached: boolean;
    latency_ms: number;
    count: number;
    error?: string;
  }>;
  selectedId: string | null;
  recommendations?: CatalogItem[];
  recommendationSeasons?: SeasonWindow[];
  recommendationsLoading?: boolean;
  recommendationsError?: string;
  selectedRecSeason?: string;
}>();

const emit = defineEmits<{
  (e: 'update:query', val: string): void;
  (e: 'update:mediaType', val: 'all' | 'anime' | 'series' | 'movie'): void;
  (e: 'update:selectedRecSeason', val: string): void;
  (e: 'search'): void;
  (e: 'retry-recommendations'): void;
  (e: 'inspect', item: CatalogItem): void;
}>();

const typeTabs: Array<{ id: 'all' | 'anime' | 'series' | 'movie'; label: string }> = [
  { id: 'all', label: 'Все' },
  { id: 'anime', label: 'Аниме' },
  { id: 'series', label: 'Сериалы' },
  { id: 'movie', label: 'Фильмы' },
];

const typeBadgeMeta: Record<string, { label: string; cls: string }> = {
  anime: { label: 'Аниме', cls: 'bg-amber/15 text-amber' },
  series: { label: 'Сериал', cls: 'bg-teal/15 text-teal' },
  movie: { label: 'Фильм', cls: 'bg-cobalt/15 text-cobalt' },
};

const showRecommendations = computed(
  () => !props.query.trim() && (props.mediaType === 'all' || props.mediaType === 'anime')
);

const failedSearchWarning = computed(() => {
  if (!props.query.trim() || props.loading || props.items.length > 0) return '';
  const failed = props.statuses.filter((st) => !st.ok);
  if (failed.length === 0) return '';
  return `Часть источников временно не ответила (${failed.map((f) => f.provider).join(', ')}). Попробуйте повторить поиск.`;
});

const brokenImages = ref<Set<string>>(new Set());
let searchDebounceTimer: ReturnType<typeof setTimeout> | null = null;

function clearSearchDebounce(): void {
  if (searchDebounceTimer !== null) {
    clearTimeout(searchDebounceTimer);
    searchDebounceTimer = null;
  }
}

function triggerImmediateSearch(): void {
  clearSearchDebounce();
  emit('search');
}

function handleQueryInput(e: Event): void {
  const val = (e.target as HTMLInputElement).value;
  emit('update:query', val);
  clearSearchDebounce();
  const trimmed = val.trim();
  if (trimmed.length >= 2 || trimmed.length === 0) {
    searchDebounceTimer = setTimeout(() => {
      searchDebounceTimer = null;
      emit('search');
    }, 350);
  }
}

onBeforeUnmount(() => {
  clearSearchDebounce();
});

function markImgBroken(id: string): void {
  const next = new Set(brokenImages.value);
  next.add(id);
  brokenImages.value = next;
}

function formatScoreBadge(item: CatalogItem): string {
  const sources = item.score_sources;
  if (sources && sources.length > 0) {
    return `★ ${sources[0].score}`;
  }
  return `★ ${item.score}`;
}

function formatScoreTooltip(item: CatalogItem): string {
  const sources = item.score_sources;
  if (sources && sources.length > 0) {
    return sources.map((s) => `${s.label}: ${s.score}`).join(' · ');
  }
  return item.score ? `Оценка: ${item.score}` : '';
}
</script>

<template>
  <aside class="flex min-h-0 flex-1 flex-col bg-canvas text-xs">
    <!-- Clean single-row search & type toolbar -->
    <div class="shrink-0 border-b border-hairline bg-surface">
      <div
        class="mx-auto flex w-full max-w-[1440px] flex-col gap-2 px-3 py-2.5 sm:flex-row sm:items-center sm:gap-3 sm:px-4"
      >
        <form class="flex min-w-0 flex-1 gap-1.5" @submit.prevent="triggerImmediateSearch">
          <div class="relative min-w-0 flex-1">
            <Search
              class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-ink-subtle"
            />
            <input
              :value="props.query"
              type="text"
              aria-label="Поиск аниме, сериалов и фильмов"
              placeholder="Поиск аниме, сериала или фильма..."
              class="w-full rounded-lg border border-hairline bg-elevated py-2 pr-8 pl-8 text-xs text-ink placeholder:text-ink-subtle focus:border-amber/70 focus:outline-none focus-visible:ring-1 focus-visible:ring-amber/60"
              @input="handleQueryInput"
            />
            <button
              v-if="props.query"
              type="button"
              aria-label="Очистить поиск"
              class="absolute top-1/2 right-2 -translate-y-1/2 rounded p-0.5 text-ink-subtle hover:text-ink"
              @click="
                emit('update:query', '');
                triggerImmediateSearch();
              "
            >
              <X class="h-3.5 w-3.5" />
            </button>
          </div>
          <button
            type="submit"
            :disabled="props.loading"
            class="shrink-0 rounded-lg bg-amber px-4 py-2 text-xs font-bold text-canvas transition-colors hover:bg-amber/90 disabled:opacity-50"
          >
            {{ props.loading ? '...' : 'Найти' }}
          </button>
        </form>

        <div class="grid shrink-0 grid-cols-4 gap-1 sm:w-[320px]">
          <button
            v-for="tab in typeTabs"
            :key="tab.id"
            type="button"
            class="rounded-lg border py-1.5 text-[11px] font-medium transition-colors"
            :class="
              props.mediaType === tab.id
                ? 'border-amber bg-amber/20 font-semibold text-amber'
                : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
            "
            @click="
              emit('update:mediaType', tab.id);
              triggerImmediateSearch();
            "
          >
            {{ tab.label }}
          </button>
        </div>
      </div>
    </div>

    <!-- Scrollable discovery body -->
    <div class="min-h-0 flex-1 overflow-y-auto">
      <div class="mx-auto w-full max-w-[1440px] space-y-6 p-3 sm:p-4">
        <SeasonalRecommendationsRibbon
          v-if="showRecommendations"
          :items="props.recommendations || []"
          :seasons="props.recommendationSeasons || []"
          :selected-season="props.selectedRecSeason || 'all'"
          :loading="Boolean(props.recommendationsLoading)"
          :error="props.recommendationsError || ''"
          @update:selected-season="emit('update:selectedRecSeason', $event)"
          @inspect="emit('inspect', $event)"
          @retry="emit('retry-recommendations')"
        />

        <section class="space-y-2.5">
          <div class="flex items-center justify-between gap-2">
            <h3 class="font-display text-sm font-bold text-ink sm:text-base">
              {{
                props.query.trim()
                  ? 'Результаты поиска'
                  : props.mediaType === 'series'
                    ? 'Сериалы'
                    : props.mediaType === 'movie'
                      ? 'Фильмы'
                      : 'Топ аниме по оценкам'
              }}
            </h3>
            <span v-if="props.items.length > 0" class="font-mono-tabular text-[11px] text-ink-subtle">
              {{ props.items.length }}
            </span>
          </div>

          <div
            v-if="failedSearchWarning"
            class="rounded-xl border border-record/35 bg-record/10 px-3.5 py-2.5 text-xs text-ink"
          >
            {{ failedSearchWarning }}
          </div>

          <div
            v-if="props.loading && props.items.length === 0"
            class="flex items-center justify-center gap-2 py-12 text-ink-muted"
          >
            <Loader2 class="h-4 w-4 animate-spin text-amber" />
            <span>{{ props.query.trim() ? 'Поиск по онлайн-каталогам...' : 'Загрузка топа аниме по оценкам...' }}</span>
          </div>

          <div v-else-if="props.items.length > 0" class="grid grid-cols-1 gap-2.5 md:grid-cols-2 xl:grid-cols-3">
            <button
              v-for="item in props.items"
              :key="item.id"
              type="button"
              title="Открыть серии, потоки и персонажей"
              class="flex w-full cursor-pointer gap-3 rounded-xl border p-2.5 text-left transition-colors"
              :class="
                props.selectedId === item.id
                  ? 'border-amber bg-amber/10'
                  : 'border-hairline bg-surface hover:border-border-strong hover:bg-elevated/80'
              "
              @click="emit('inspect', item)"
            >
              <div class="flex h-20 w-14 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-canvas">
                <img
                  v-if="item.poster && !brokenImages.has(item.id)"
                  :src="proxiedImageUrl(item.poster)"
                  :alt="item.title_ru || item.title_en"
                  loading="lazy"
                  decoding="async"
                  class="h-full w-full object-cover"
                  @error="markImgBroken(item.id)"
                />
                <Film v-else-if="item.type === 'movie'" class="h-5 w-5 text-ink-subtle" />
                <Tv v-else class="h-5 w-5 text-ink-subtle" />
              </div>

              <div class="flex min-w-0 flex-1 flex-col justify-between">
                <div>
                  <div class="flex items-start justify-between gap-2">
                    <h4 class="line-clamp-2 font-display text-sm leading-snug font-bold text-ink">
                      {{ item.title_ru || item.title_en }}
                    </h4>
                    <span
                      v-if="item.score"
                      :title="formatScoreTooltip(item)"
                      class="shrink-0 rounded bg-amber/15 px-1.5 py-0.5 font-mono-tabular text-[11px] font-bold text-amber"
                    >
                      {{ formatScoreBadge(item) }}
                    </span>
                  </div>
                  <p v-if="item.title_en && item.title_ru" class="mt-0.5 line-clamp-1 text-[11px] text-ink-muted">
                    {{ item.title_en }}
                  </p>
                </div>

                <div class="mt-2 flex flex-wrap items-center gap-1.5 text-[11px] text-ink-subtle">
                  <span
                    class="rounded px-1.5 py-0.5 text-[10px] font-semibold"
                    :class="(typeBadgeMeta[item.type] || typeBadgeMeta.anime).cls"
                  >
                    {{ (typeBadgeMeta[item.type] || typeBadgeMeta.anime).label }}
                  </span>
                  <span v-if="item.year" class="font-mono-tabular">{{ item.year }}</span>
                  <span v-if="item.episodes_count" class="font-mono-tabular">{{ item.episodes_count }} эп.</span>
                </div>
              </div>
            </button>
          </div>

          <div
            v-else
            class="rounded-xl border border-dashed border-hairline bg-surface/60 py-12 text-center text-ink-muted"
          >
            {{
              props.query.trim()
                ? 'По этому запросу ничего не найдено. Попробуйте другое название или очистите поиск.'
                : 'Введите название аниме, сериала или фильма для поиска онлайн.'
            }}
          </div>
        </section>
      </div>
    </div>
  </aside>
</template>
