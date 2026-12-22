<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue';
import { Film, Loader2, Search, Tv, X } from '@lucide/vue';
import { proxiedImageUrl, type CatalogItem } from '../../api/client';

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
}>();

const emit = defineEmits<{
  (e: 'update:query', val: string): void;
  (e: 'update:mediaType', val: 'all' | 'anime' | 'series' | 'movie'): void;
  (e: 'search'): void;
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
    const primary = sources[0];
    return sources.length > 1
      ? `★ ${primary.score} · ${primary.label} +${sources.length - 1}`
      : `★ ${primary.score} · ${primary.label}`;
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
  <aside class="flex min-h-0 flex-1 flex-col bg-surface text-xs">
    <div class="shrink-0 space-y-2 border-b border-hairline bg-canvas p-3">
      <form class="flex gap-1.5" @submit.prevent="triggerImmediateSearch">
        <div class="relative flex-1">
          <Search class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-ink-subtle" />
          <input
            :value="props.query"
            type="text"
            aria-label="Поиск аниме, сериалов и фильмов"
            placeholder="Аниме, сериал или фильм..."
            class="w-full rounded border border-hairline bg-elevated py-1.5 pr-7 pl-8 text-xs text-ink placeholder:text-ink-subtle"
            @input="handleQueryInput"
          />
          <button
            v-if="props.query"
            type="button"
            aria-label="Очистить поиск"
            class="absolute top-1/2 right-1.5 -translate-y-1/2 rounded p-0.5 text-ink-subtle hover:text-ink"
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
          class="rounded bg-amber px-3 py-1.5 font-bold text-canvas hover:bg-amber/90 disabled:opacity-50"
        >
          {{ props.loading ? '...' : 'Поиск' }}
        </button>
      </form>

      <div class="grid grid-cols-4 gap-1">
        <button
          v-for="tab in typeTabs"
          :key="tab.id"
          type="button"
          class="rounded border py-1 text-[11px] font-medium transition-colors"
          :class="
            props.mediaType === tab.id
              ? 'border-amber bg-amber/20 text-amber font-semibold'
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

      <!-- Provider health pills -->
      <div v-if="props.statuses.length > 0" class="flex flex-wrap gap-1 pt-0.5">
        <span
          v-for="st in props.statuses"
          :key="st.provider"
          :title="st.error || `${st.latency_ms}мс`"
          class="rounded border px-1.5 py-0.5 font-mono-tabular text-[9px]"
          :class="st.ok ? 'border-ready/35 bg-ready/10 text-ready' : 'border-record/40 bg-record/10 text-record'"
        >
          {{ st.provider }} · {{ st.count }}{{ st.cached ? '⚡' : '' }}
        </span>
      </div>
    </div>

    <!-- Search results -->
    <div class="min-h-0 flex-1 space-y-1.5 overflow-y-auto p-2.5">
      <div
        v-if="props.loading && props.items.length === 0"
        class="flex items-center justify-center gap-2 py-12 text-ink-muted"
      >
        <Loader2 class="h-4 w-4 animate-spin text-amber" />
        <span>{{
          props.query.trim()
            ? 'Поиск по Shikimori, AniLibria, Jikan, YummyAnime, Cinemeta...'
            : 'Загрузка топа аниме по оценкам...'
        }}</span>
      </div>

      <div
        v-if="
          !props.query.trim() && props.items.length > 0 && (props.mediaType === 'all' || props.mediaType === 'anime')
        "
        class="px-1 pb-0.5 text-[10px] font-semibold tracking-wide text-ink-subtle uppercase"
      >
        Топ аниме по оценкам
      </div>

      <button
        v-for="item in props.items"
        :key="item.id"
        type="button"
        title="Открыть серии, потоки и персонажей"
        class="flex w-full cursor-pointer gap-2.5 rounded-lg border p-2 text-left transition-colors"
        :class="
          props.selectedId === item.id
            ? 'border-amber bg-amber/10'
            : 'border-hairline bg-elevated/70 hover:border-border-strong hover:bg-hover/60'
        "
        @click="emit('inspect', item)"
      >
        <div class="flex h-16 w-11 shrink-0 items-center justify-center overflow-hidden rounded bg-canvas">
          <img
            v-if="item.poster && !brokenImages.has(item.id)"
            :src="proxiedImageUrl(item.poster)"
            :alt="item.title_ru || item.title_en"
            loading="lazy"
            decoding="async"
            class="h-full w-full object-cover"
            @error="markImgBroken(item.id)"
          />
          <Film v-else-if="item.type === 'movie'" class="h-4 w-4 text-ink-subtle" />
          <Tv v-else class="h-4 w-4 text-ink-subtle" />
        </div>

        <div class="min-w-0 flex-1">
          <div class="flex items-start justify-between gap-1.5">
            <h4 class="line-clamp-1 font-display text-sm font-bold text-ink">
              {{ item.title_ru || item.title_en }}
            </h4>
            <span
              v-if="item.score"
              :title="formatScoreTooltip(item)"
              class="shrink-0 rounded bg-amber/15 px-1.5 py-0.5 font-mono-tabular text-xs font-bold text-amber"
            >
              {{ formatScoreBadge(item) }}
            </span>
          </div>
          <p class="line-clamp-1 text-xs text-ink-muted">{{ item.title_en }}</p>

          <div class="mt-1.5 flex flex-wrap items-center gap-1.5 text-xs text-ink-subtle">
            <span
              class="rounded px-1.5 py-0.5 font-semibold"
              :class="(typeBadgeMeta[item.type] || typeBadgeMeta.anime).cls"
            >
              {{ (typeBadgeMeta[item.type] || typeBadgeMeta.anime).label }}
            </span>
            <span v-if="item.year" class="font-mono-tabular">{{ item.year }}</span>
            <span v-if="item.episodes_count" class="font-mono-tabular">{{ item.episodes_count }} эп.</span>
            <span v-if="item.anilibria_id" class="rounded bg-teal/15 px-1.5 text-teal">HLS</span>
          </div>
        </div>
      </button>

      <div v-if="!props.loading && props.items.length === 0" class="py-12 text-center text-ink-muted">
        Введите название аниме, сериала или фильма для поиска онлайн.
      </div>
    </div>
  </aside>
</template>
