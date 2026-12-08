<script setup lang="ts">
import { computed, ref } from 'vue';
import { ChevronDown, ChevronLeft, ChevronRight } from '@lucide/vue';
import { useDismissible } from '../../composables/useDismissible';
import { useCatalogStore } from '../../stores/catalog';
import { useProjectStore } from '../../stores/project';

const catalogStore = useCatalogStore();
const projectStore = useProjectStore();

const episodeMenuOpen = ref(false);
const episodeBtnRef = ref<HTMLElement | null>(null);
const episodeMenuRef = ref<HTMLElement | null>(null);

useDismissible(episodeMenuOpen, [episodeBtnRef, episodeMenuRef], () => {
  episodeMenuOpen.value = false;
});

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

function handleStepEpisode(delta: -1 | 1): void {
  episodeMenuOpen.value = false;
  void catalogStore.stepEpisode(delta);
}

function handleSelectEpisode(season: number, episodeNum: number): void {
  episodeMenuOpen.value = false;
  if (season === currentSeasonNum.value && episodeNum === currentEpisodeNum.value) return;
  void catalogStore.switchToEpisode(season, episodeNum);
}
</script>

<template>
  <div class="relative flex shrink-0 items-center rounded border border-hairline bg-elevated text-[11px]">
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
      v-if="episodeList.length > 1"
      ref="episodeBtnRef"
      type="button"
      :disabled="projectStore.catalogLoading"
      :title="`${currentEpisodeTooltip} — выбрать серию`"
      aria-label="Выбрать серию"
      class="flex items-center gap-0.5 border-x border-hairline px-2 py-0.5 font-mono-tabular text-[11px] font-semibold text-amber transition-colors hover:bg-hover disabled:opacity-50"
      @click="episodeMenuOpen = !episodeMenuOpen"
    >
      <span>{{ currentEpisodeTag }}</span>
      <ChevronDown class="h-3 w-3 text-ink-muted" />
    </button>
    <span
      v-else
      :title="currentEpisodeTooltip"
      class="border-x border-hairline px-2 py-0.5 font-mono-tabular text-[11px] font-semibold text-amber"
    >
      {{ currentEpisodeTag }}
    </span>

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
      v-if="episodeMenuOpen && episodeList.length > 1"
      ref="episodeMenuRef"
      class="absolute top-full left-0 z-40 mt-1.5 max-h-64 w-64 overflow-y-auto rounded-xl border border-border-strong bg-surface p-1 text-xs shadow-2xl"
    >
      <button
        v-for="ep in episodeList"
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
        <span class="shrink-0 font-mono-tabular text-[11px]">
          S{{ String(ep.season).padStart(2, '0') }}E{{ String(ep.number).padStart(2, '0') }}
        </span>
        <span class="min-w-0 flex-1 truncate text-[11px] text-ink-muted">{{ ep.title }}</span>
      </button>
    </div>
  </div>
</template>
