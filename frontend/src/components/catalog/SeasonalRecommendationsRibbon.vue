<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { ChevronLeft, ChevronRight, RefreshCw, Tv } from '@lucide/vue';
import { proxiedImageUrl, type CatalogItem, type SeasonWindow } from '../../api/client';

const props = defineProps<{
  items: CatalogItem[];
  seasons: SeasonWindow[];
  selectedSeason: string;
  loading: boolean;
  error: string;
}>();

const emit = defineEmits<{
  (e: 'update:selectedSeason', key: string): void;
  (e: 'inspect', item: CatalogItem): void;
  (e: 'retry'): void;
}>();

const trackEl = ref<HTMLElement | null>(null);
const canScrollLeft = ref(false);
const canScrollRight = ref(false);
const brokenImages = ref<Set<string>>(new Set());
let resizeObserver: ResizeObserver | null = null;

const seasonCounts = computed(() => {
  const counts: Record<string, number> = {};
  for (const item of props.items) {
    if (!item.season_key) continue;
    counts[item.season_key] = (counts[item.season_key] || 0) + 1;
  }
  return counts;
});

const visibleItems = computed(() => {
  if (!props.selectedSeason || props.selectedSeason === 'all') {
    return props.items;
  }
  return props.items.filter((item) => item.season_key === props.selectedSeason);
});

function updateScrollEdges(): void {
  const el = trackEl.value;
  if (!el) {
    canScrollLeft.value = false;
    canScrollRight.value = false;
    return;
  }
  canScrollLeft.value = el.scrollLeft > 4;
  canScrollRight.value = el.scrollLeft + el.clientWidth < el.scrollWidth - 4;
}

function scrollByStep(direction: -1 | 1): void {
  const el = trackEl.value;
  if (!el) return;
  const step = Math.max(280, Math.round(el.clientWidth * 0.75));
  el.scrollBy({ left: direction * step, behavior: 'smooth' });
}

function markImgBroken(id: string): void {
  const next = new Set(brokenImages.value);
  next.add(id);
  brokenImages.value = next;
}

watch(
  () => [props.selectedSeason, visibleItems.value.length],
  () => {
    const el = trackEl.value;
    if (el) {
      el.scrollLeft = 0;
    }
    requestAnimationFrame(updateScrollEdges);
  }
);

watch(trackEl, (el) => {
  resizeObserver?.disconnect();
  resizeObserver = null;
  if (!el) return;
  updateScrollEdges();
  if (typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(updateScrollEdges);
    resizeObserver.observe(el);
  }
});

onMounted(() => {
  requestAnimationFrame(updateScrollEdges);
});

onBeforeUnmount(() => {
  resizeObserver?.disconnect();
  resizeObserver = null;
});
</script>

<template>
  <section class="space-y-2.5" aria-label="Недавно полностью вышли">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex flex-wrap items-center gap-2.5">
        <h3 class="font-display text-sm font-bold text-ink sm:text-base">Недавно полностью вышли</h3>

        <div v-if="props.seasons.length > 0" class="no-scrollbar flex max-w-full items-center gap-1 overflow-x-auto">
          <button
            type="button"
            class="shrink-0 rounded-full border px-2.5 py-0.5 text-[11px] font-medium transition-colors"
            :class="
              props.selectedSeason === 'all'
                ? 'border-amber bg-amber/20 font-semibold text-amber'
                : 'border-hairline bg-surface text-ink-muted hover:border-border-strong hover:text-ink'
            "
            @click="emit('update:selectedSeason', 'all')"
          >
            Все
            <span v-if="props.items.length > 0" class="ml-1 font-mono-tabular opacity-75">{{
              props.items.length
            }}</span>
          </button>

          <button
            v-for="s in props.seasons"
            :key="s.key"
            type="button"
            class="shrink-0 rounded-full border px-2.5 py-0.5 text-[11px] font-medium transition-colors"
            :class="
              props.selectedSeason === s.key
                ? 'border-amber bg-amber/20 font-semibold text-amber'
                : 'border-hairline bg-surface text-ink-muted hover:border-border-strong hover:text-ink'
            "
            @click="emit('update:selectedSeason', s.key)"
          >
            {{ s.label }}
            <span v-if="seasonCounts[s.key]" class="ml-1 font-mono-tabular opacity-75">{{ seasonCounts[s.key] }}</span>
          </button>
        </div>
      </div>

      <div v-if="!props.loading && visibleItems.length > 0" class="flex items-center gap-1">
        <button
          type="button"
          :disabled="!canScrollLeft"
          aria-label="Прокрутить влево"
          class="rounded border border-hairline bg-surface p-1 text-ink-muted transition-colors hover:border-amber/60 hover:text-ink disabled:cursor-default disabled:opacity-35"
          @click="scrollByStep(-1)"
        >
          <ChevronLeft class="h-4 w-4" />
        </button>
        <button
          type="button"
          :disabled="!canScrollRight"
          aria-label="Прокрутить вправо"
          class="rounded border border-hairline bg-surface p-1 text-ink-muted transition-colors hover:border-amber/60 hover:text-ink disabled:cursor-default disabled:opacity-35"
          @click="scrollByStep(1)"
        >
          <ChevronRight class="h-4 w-4" />
        </button>
      </div>
    </div>

    <!-- Loading skeleton -->
    <div v-if="props.loading && props.items.length === 0" class="no-scrollbar flex gap-3 overflow-x-auto pb-2">
      <div
        v-for="idx in 6"
        :key="idx"
        class="w-[148px] shrink-0 overflow-hidden rounded-xl border border-hairline bg-surface sm:w-[164px]"
      >
        <div class="aspect-[2/3] w-full animate-pulse bg-elevated" />
        <div class="space-y-1.5 p-2">
          <div class="h-3.5 w-5/6 animate-pulse rounded bg-elevated" />
          <div class="h-3 w-1/2 animate-pulse rounded bg-elevated" />
        </div>
      </div>
    </div>

    <!-- Error state -->
    <div
      v-else-if="props.error && props.items.length === 0"
      class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-record/35 bg-record/10 px-3.5 py-3 text-xs text-ink"
    >
      <span>{{ props.error }}</span>
      <button
        type="button"
        class="inline-flex items-center gap-1 rounded border border-hairline bg-elevated px-2.5 py-1 text-[11px] font-semibold text-ink hover:border-amber/60"
        @click="emit('retry')"
      >
        <RefreshCw class="h-3 w-3 text-amber" />
        <span>Повторить</span>
      </button>
    </div>

    <!-- Empty / filtered empty state -->
    <div
      v-else-if="visibleItems.length === 0"
      class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-dashed border-hairline bg-surface/60 px-4 py-5 text-xs text-ink-muted"
    >
      <span>
        {{
          props.selectedSeason !== 'all'
            ? 'За выбранный сезон завершённые тайтлы не найдены.'
            : 'Подборка недавно вышедших аниме пока пуста.'
        }}
      </span>
      <button
        v-if="props.selectedSeason !== 'all'"
        type="button"
        class="rounded border border-hairline bg-elevated px-2.5 py-1 text-[11px] font-semibold text-amber hover:border-amber/60"
        @click="emit('update:selectedSeason', 'all')"
      >
        Показать все сезоны
      </button>
    </div>

    <!-- Horizontal scrollable poster ribbon -->
    <div
      v-else
      ref="trackEl"
      data-testid="seasonal-recommendations-ribbon"
      class="no-scrollbar flex snap-x snap-mandatory gap-3 overflow-x-auto scroll-smooth pb-2"
      @scroll="updateScrollEdges"
    >
      <button
        v-for="item in visibleItems"
        :key="item.id"
        type="button"
        data-testid="recommendation-card"
        title="Открыть серии, потоки и персонажей"
        class="group flex w-[148px] shrink-0 snap-start flex-col overflow-hidden rounded-xl border border-hairline bg-surface text-left transition-colors hover:border-amber/70 hover:bg-elevated/90 sm:w-[164px]"
        @click="emit('inspect', item)"
      >
        <div class="relative aspect-[2/3] w-full overflow-hidden bg-canvas">
          <img
            v-if="item.poster && !brokenImages.has(item.id)"
            :src="proxiedImageUrl(item.poster)"
            :alt="item.title_ru || item.title_en"
            loading="lazy"
            decoding="async"
            class="h-full w-full object-cover transition-transform duration-200 group-hover:scale-[1.03]"
            @error="markImgBroken(item.id)"
          />
          <div v-else class="flex h-full w-full items-center justify-center text-ink-subtle">
            <Tv class="h-6 w-6" />
          </div>

          <span
            v-if="item.season_label"
            class="absolute top-1.5 left-1.5 rounded bg-canvas-deep/85 px-1.5 py-0.5 text-[10px] font-medium text-ink backdrop-blur-sm"
          >
            {{ item.season_label }}
          </span>
          <span
            v-if="item.score"
            class="absolute top-1.5 right-1.5 rounded bg-canvas-deep/85 px-1.5 py-0.5 font-mono-tabular text-[10px] font-bold text-amber backdrop-blur-sm"
          >
            ★ {{ item.score }}
          </span>
        </div>

        <div class="flex flex-1 flex-col justify-between gap-1 p-2">
          <h4 class="line-clamp-2 font-display text-xs leading-snug font-bold text-ink">
            {{ item.title_ru || item.title_en }}
          </h4>
          <div class="flex items-center justify-between gap-1 font-mono-tabular text-[10px] text-ink-subtle">
            <span v-if="item.episodes_count">{{ item.episodes_count }} эп.</span>
            <span v-else>{{ item.year || 'ТВ' }}</span>
            <span class="font-medium text-amber/80 opacity-0 transition-opacity group-hover:opacity-100">
              Выбрать →
            </span>
          </div>
        </div>
      </button>
    </div>
  </section>
</template>
