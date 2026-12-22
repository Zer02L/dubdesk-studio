<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { Check, ChevronDown, ChevronLeft, ChevronRight, LayoutGrid, List, Loader2, Search } from '@lucide/vue';
import { useCatalogStore } from '../../stores/catalog';
import { useProjectStore } from '../../stores/project';

const props = withDefaults(
  defineProps<{
    open?: boolean;
  }>(),
  {
    open: false,
  }
);

const emit = defineEmits<{
  (e: 'toggle'): void;
  (e: 'close'): void;
}>();

const catalogStore = useCatalogStore();
const projectStore = useProjectStore();

const activeSeasonTab = ref(1);
const viewMode = ref<'grid' | 'list'>('list');
const searchText = ref('');
const manualSeason = ref(1);
const manualEpisode = ref(1);

const currentSeasonNum = computed(() => projectStore.snapshot?.episode?.season || 1);
const currentEpisodeNum = computed(() => projectStore.snapshot?.episode?.episode_num || 1);
const currentEpisodeTag = computed(
  () => `S${String(currentSeasonNum.value).padStart(2, '0')}E${String(currentEpisodeNum.value).padStart(2, '0')}`
);
const currentEpisodeTooltip = computed(() => {
  const title = projectStore.snapshot?.episode?.episode_title;
  return title ? `${currentEpisodeTag.value} · ${title}` : currentEpisodeTag.value;
});
const prevEpisodeTarget = computed(() => catalogStore.getAdjacentEpisode(-1));
const nextEpisodeTarget = computed(() => catalogStore.getAdjacentEpisode(1));
const episodeList = computed(() => catalogStore.episodeList);

const seasonCounts = computed(() => {
  const counts = new Map<number, number>();
  for (const ep of episodeList.value) {
    counts.set(ep.season, (counts.get(ep.season) || 0) + 1);
  }
  return counts;
});

const seasons = computed(() => {
  const keys = [...seasonCounts.value.keys()].sort((a, b) => a - b);
  return keys.length > 0 ? keys : [currentSeasonNum.value];
});

const seasonEpisodes = computed(() => {
  const filtered = episodeList.value.filter((ep) => ep.season === activeSeasonTab.value);
  const q = searchText.value.trim().toLowerCase();
  if (!q) return filtered;
  return filtered.filter((ep) => String(ep.number).includes(q) || ep.title.toLowerCase().includes(q));
});

const totalInActiveSeason = computed(() => seasonCounts.value.get(activeSeasonTab.value) || 0);

function chooseDefaultViewMode(eps: typeof episodeList.value): 'grid' | 'list' {
  if (eps.length > 16) return 'grid';
  const genericCount = eps.filter((e) => /^Серия \d+$/i.test(e.title.trim())).length;
  if (eps.length > 0 && genericCount >= eps.length * 0.7) return 'grid';
  return 'list';
}

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return;
    activeSeasonTab.value = currentSeasonNum.value;
    manualSeason.value = currentSeasonNum.value;
    manualEpisode.value = currentEpisodeNum.value;
    searchText.value = '';
    if (episodeList.value.length === 0) {
      void catalogStore.ensureMatchingDetailsForSnapshot().then(() => {
        if (episodeList.value.length > 0) {
          viewMode.value = chooseDefaultViewMode(episodeList.value.filter((ep) => ep.season === activeSeasonTab.value));
          if (!seasons.value.includes(activeSeasonTab.value)) {
            activeSeasonTab.value = seasons.value[0];
          }
        }
      });
    } else {
      viewMode.value = chooseDefaultViewMode(episodeList.value.filter((ep) => ep.season === activeSeasonTab.value));
    }
  }
);

function handleStepEpisode(delta: -1 | 1): void {
  emit('close');
  void catalogStore.stepEpisode(delta);
}

function handleSelectEpisode(season: number, episodeNum: number): void {
  emit('close');
  if (season === currentSeasonNum.value && episodeNum === currentEpisodeNum.value) return;
  void catalogStore.switchToEpisode(season, episodeNum);
}

function handleManualJump(): void {
  const s = Math.max(1, Math.floor(Number(manualSeason.value) || 1));
  const e = Math.max(1, Math.floor(Number(manualEpisode.value) || 1));
  handleSelectEpisode(s, e);
}
</script>

<template>
  <div class="relative flex shrink-0 items-center rounded border border-hairline bg-elevated/90 text-xs">
    <button
      type="button"
      :disabled="!prevEpisodeTarget || projectStore.catalogLoading"
      :title="
        prevEpisodeTarget
          ? `Предыдущая серия: S${String(prevEpisodeTarget.season).padStart(2, '0')}E${String(prevEpisodeTarget.number).padStart(2, '0')}`
          : 'Нет предыдущей серии'
      "
      aria-label="Предыдущая серия"
      class="flex items-center justify-center rounded-l px-1.5 py-0.5 text-ink-muted transition-colors hover:bg-hover hover:text-ink disabled:cursor-not-allowed disabled:opacity-35"
      @click="handleStepEpisode(-1)"
    >
      <ChevronLeft class="h-3.5 w-3.5" />
    </button>

    <button
      type="button"
      :disabled="projectStore.catalogLoading"
      :title="`${currentEpisodeTooltip} — выбрать сезон и серию`"
      aria-label="Выбрать серию"
      :aria-expanded="props.open"
      class="flex items-center gap-0.5 border-x border-hairline px-2 py-1 font-mono-tabular text-xs font-semibold text-amber transition-colors hover:bg-hover disabled:opacity-50"
      :class="props.open ? 'bg-amber/15' : ''"
      @click="emit('toggle')"
    >
      <span>{{ currentEpisodeTag }}</span>
      <ChevronDown class="h-3.5 w-3.5 text-ink-muted transition-transform" :class="props.open ? 'rotate-180' : ''" />
    </button>

    <button
      type="button"
      :disabled="!nextEpisodeTarget || projectStore.catalogLoading"
      :title="
        nextEpisodeTarget
          ? `Следующая серия: S${String(nextEpisodeTarget.season).padStart(2, '0')}E${String(nextEpisodeTarget.number).padStart(2, '0')}`
          : 'Нет следующей серии'
      "
      aria-label="Следующая серия"
      class="flex items-center justify-center rounded-r px-1.5 py-0.5 text-ink-muted transition-colors hover:bg-hover hover:text-ink disabled:cursor-not-allowed disabled:opacity-35"
      @click="handleStepEpisode(1)"
    >
      <ChevronRight class="h-3.5 w-3.5" />
    </button>

    <div
      v-if="props.open"
      data-testid="episode-switcher-popover"
      class="absolute top-full left-0 z-50 mt-1.5 flex w-[min(390px,92vw)] flex-col overflow-hidden rounded-xl border border-border-strong bg-surface/98 text-xs shadow-2xl backdrop-blur-md"
      @click.stop
    >
      <!-- Header -->
      <div class="flex items-center justify-between gap-2 border-b border-hairline bg-canvas/90 px-3 py-2">
        <div class="min-w-0">
          <p class="truncate font-semibold text-ink">{{ currentEpisodeTooltip }}</p>
        </div>
        <div v-if="episodeList.length > 0" class="flex shrink-0 overflow-hidden rounded border border-hairline">
          <button
            type="button"
            title="Плитки"
            aria-label="Вид плитками"
            class="p-1 transition-colors"
            :class="viewMode === 'grid' ? 'bg-amber text-canvas' : 'bg-elevated text-ink-muted hover:text-ink'"
            @click="viewMode = 'grid'"
          >
            <LayoutGrid class="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            title="Список"
            aria-label="Вид списком"
            class="border-l border-hairline p-1 transition-colors"
            :class="viewMode === 'list' ? 'bg-amber text-canvas' : 'bg-elevated text-ink-muted hover:text-ink'"
            @click="viewMode = 'list'"
          >
            <List class="h-3.5 w-3.5" />
          </button>
        </div>
      </div>

      <!-- Season tabs -->
      <div
        v-if="seasons.length > 1"
        class="no-scrollbar flex gap-1 overflow-x-auto border-b border-hairline px-2.5 py-2"
      >
        <button
          v-for="s in seasons"
          :key="s"
          type="button"
          class="shrink-0 rounded border px-2 py-0.5 font-mono-tabular text-[11px] font-semibold transition-colors"
          :class="
            activeSeasonTab === s
              ? 'border-amber bg-amber/20 text-amber'
              : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
          "
          @click="
            activeSeasonTab = s;
            manualSeason = s;
          "
        >
          Сезон {{ s }}
          <span v-if="seasonCounts.get(s)" class="ml-0.5 opacity-75">({{ seasonCounts.get(s) }})</span>
        </button>
      </div>

      <!-- Search filter when season has many episodes -->
      <div v-if="totalInActiveSeason > 12" class="border-b border-hairline px-2.5 py-1.5">
        <div class="relative">
          <Search class="pointer-events-none absolute top-1/2 left-2 h-3.5 w-3.5 -translate-y-1/2 text-ink-subtle" />
          <input
            v-model="searchText"
            type="text"
            aria-label="Поиск серии"
            placeholder="Номер или название..."
            class="w-full rounded border border-hairline bg-elevated py-1 pr-2 pl-7 text-[11px] text-ink placeholder:text-ink-subtle"
          />
        </div>
      </div>

      <!-- Episodes body -->
      <div class="max-h-64 overflow-y-auto p-2">
        <div
          v-if="catalogStore.matchingDetailsLoading"
          class="flex items-center justify-center gap-2 py-6 text-ink-muted"
        >
          <Loader2 class="h-4 w-4 animate-spin text-amber" />
          <span>Загрузка списка серий...</span>
        </div>

        <div v-else-if="episodeList.length === 0" class="py-5 text-center text-[11px] text-ink-muted">
          Список серий не загружен. Используйте быстрый переход ниже.
        </div>

        <div v-else-if="seasonEpisodes.length === 0" class="py-5 text-center text-[11px] text-ink-muted">
          По фильтру ничего не найдено.
        </div>

        <div v-else-if="viewMode === 'grid'" class="grid grid-cols-6 gap-1 sm:grid-cols-7">
          <button
            v-for="ep in seasonEpisodes"
            :key="`${ep.season}:${ep.number}`"
            type="button"
            :title="`S${String(ep.season).padStart(2, '0')}E${String(ep.number).padStart(2, '0')} · ${ep.title}`"
            class="rounded border py-1.5 text-center font-mono-tabular text-[11px] font-semibold transition-colors"
            :class="
              ep.season === currentSeasonNum && ep.number === currentEpisodeNum
                ? 'border-amber bg-amber text-canvas'
                : 'border-hairline bg-elevated text-ink hover:border-amber/60 hover:bg-hover'
            "
            @click="handleSelectEpisode(ep.season, ep.number)"
          >
            {{ ep.number }}
          </button>
        </div>

        <div v-else class="space-y-0.5">
          <button
            v-for="ep in seasonEpisodes"
            :key="`${ep.season}:${ep.number}`"
            type="button"
            class="flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left transition-colors hover:bg-hover"
            :class="
              ep.season === currentSeasonNum && ep.number === currentEpisodeNum
                ? 'bg-amber/15 font-semibold text-amber'
                : 'text-ink'
            "
            @click="handleSelectEpisode(ep.season, ep.number)"
          >
            <span class="shrink-0 font-mono-tabular text-[11px]"> E{{ String(ep.number).padStart(2, '0') }} </span>
            <span class="min-w-0 flex-1 truncate text-[11px] text-ink-muted">{{ ep.title }}</span>
            <Check
              v-if="ep.season === currentSeasonNum && ep.number === currentEpisodeNum"
              class="h-3.5 w-3.5 shrink-0 text-amber"
            />
          </button>
        </div>
      </div>

      <!-- Manual jump footer -->
      <form
        class="flex items-center gap-1.5 border-t border-hairline bg-canvas/85 px-2.5 py-2 text-[11px]"
        @submit.prevent="handleManualJump"
      >
        <label class="flex items-center gap-1 text-ink-muted">
          <span>С</span>
          <input
            v-model.number="manualSeason"
            type="number"
            min="1"
            aria-label="Номер сезона"
            class="w-12 rounded border border-hairline bg-elevated px-1.5 py-0.5 text-center font-mono-tabular text-ink"
          />
        </label>
        <label class="flex items-center gap-1 text-ink-muted">
          <span>Эп</span>
          <input
            v-model.number="manualEpisode"
            type="number"
            min="1"
            aria-label="Номер серии"
            class="w-14 rounded border border-hairline bg-elevated px-1.5 py-0.5 text-center font-mono-tabular font-bold text-amber"
          />
        </label>
        <button
          type="submit"
          class="ml-auto rounded bg-amber px-2.5 py-1 text-[11px] font-bold text-canvas hover:bg-amber/90"
        >
          Перейти
        </button>
      </form>
    </div>
  </div>
</template>
