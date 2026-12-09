<script lang="ts">
import type { OnlineVideoSource } from '../../api/client';

export function streamCleanBadge(src: OnlineVideoSource): { label: string; cls: string } {
  if (src.is_original_audio && (!src.subtitle_mode || src.subtitle_mode === 'none') && !src.has_subtitles) {
    return { label: 'Оригинал без сабов', cls: 'border-ready/40 bg-ready/15 text-ready' };
  }
  if (src.is_original_audio) {
    const lang = src.subtitle_mode && src.subtitle_mode !== 'none' ? ` (${src.subtitle_mode.toUpperCase()})` : '';
    return { label: `Вшитые сабы${lang}`, cls: 'border-amber/40 bg-amber/15 text-amber' };
  }
  return { label: 'Озвучка', cls: 'border-hairline bg-canvas text-ink-muted' };
}
</script>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { Loader2, ShieldCheck, Sparkles } from '@lucide/vue';
import { apiClient, normalizeVideosResponse } from '../../api/client';
import { useProjectStore } from '../../stores/project';
import { useToastStore } from '../../stores/toast';
import {
  formatVideoSourceSite,
  isPriorityVideoSource,
  resolveStreamKind,
  streamAvailabilityBadge,
} from '../../utils/studioConstants';
import BaseModal from '../ui/BaseModal.vue';

const props = defineProps<{
  open: boolean;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'sources-loaded', sources: OnlineVideoSource[]): void;
}>();

const projectStore = useProjectStore();
const toastStore = useToastStore();

const loadingOnline = ref(false);
const checkingAvailability = ref(false);
const withoutSubsOnly = ref(false);
const onlineSources = ref<OnlineVideoSource[]>([]);

const rawSources = computed(() =>
  (onlineSources.value.length > 0 ? onlineSources.value : projectStore.catalogVideoSources).filter(
    (src) => !src.has_russian_dub
  )
);
const displayedSources = computed(() => {
  if (!withoutSubsOnly.value) return rawSources.value;
  return rawSources.value.filter((src) => !src.has_subtitles && (!src.subtitle_mode || src.subtitle_mode === 'none'));
});
const availableCount = computed(() => displayedSources.value.filter((s) => s.availability === 'available').length);
const unavailableCount = computed(() => displayedSources.value.filter((s) => s.availability === 'unavailable').length);

watch(
  () => [
    projectStore.projectId,
    projectStore.snapshot?.episode?.mal_id,
    projectStore.snapshot?.episode?.anilibria_id,
    projectStore.snapshot?.episode?.season,
    projectStore.snapshot?.episode?.episode_num,
  ],
  () => {
    onlineSources.value = [];
    emit('sources-loaded', []);
  }
);

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen && displayedSources.value.length === 0) {
      void fetchOnlineVideos();
    }
  }
);

async function fetchOnlineVideos(): Promise<void> {
  const snap = projectStore.snapshot;
  if (!snap) return;
  loadingOnline.value = true;
  try {
    const ep = snap.episode;
    const mediaType = ep?.media_type || (ep?.mal_id || ep?.anilibria_id ? 'anime' : ep?.imdb_id ? 'series' : 'anime');
    const season = mediaType === 'movie' ? 0 : ep?.season || 1;
    const episode = mediaType === 'movie' ? 0 : ep?.episode_num || 1;
    const { data } = await apiClient.GET('/api/catalog/videos', {
      params: {
        query: {
          title: snap.project.title_en || snap.project.title_ru,
          title_en: snap.project.title_en,
          title_ru: snap.project.title_ru,
          imdb_id: ep?.imdb_id,
          mal_id: ep?.mal_id,
          anilibria_id: ep?.anilibria_id,
          season,
          episode,
          type: mediaType,
          original_only: true,
        },
      },
    });
    if (data) {
      const next = normalizeVideosResponse(data).sources.filter((src) => !src.has_russian_dub);
      onlineSources.value = next;
      emit('sources-loaded', next);
    }
  } catch {
    toastStore.error('Не удалось получить список онлайн-потоков');
  } finally {
    loadingOnline.value = false;
  }
}

async function checkAvailability(): Promise<void> {
  if (rawSources.value.length === 0 || checkingAvailability.value) return;
  checkingAvailability.value = true;
  try {
    const { data } = await apiClient.POST('/api/catalog/videos/check', {
      body: { sources: rawSources.value },
    });
    if (data?.sources) {
      const next = normalizeVideosResponse({ sources: data.sources, statuses: [] }).sources.filter(
        (src) => !src.has_russian_dub
      );
      onlineSources.value = next;
      emit('sources-loaded', next);
    }
  } catch {
    toastStore.error('Не удалось проверить доступность потоков');
  } finally {
    checkingAvailability.value = false;
  }
}

function chooseOnlineSource(src: OnlineVideoSource): void {
  const site = formatVideoSourceSite(src.provider, src.source_site, src.stream_url);
  void projectStore.persistOnlineVideoSource(
    src.stream_url,
    resolveStreamKind(src.stream_type),
    `${site || src.source_label} · ${src.quality || src.stream_type.toUpperCase()}`,
    src.proxy_required,
    src.duration_sec ? src.duration_sec * 1000 : undefined,
    site
  );
  emit('close');
  toastStore.success(`Загружен поток: ${site || src.source_label}`);
}
</script>

<template>
  <BaseModal
    :open="open"
    title="Источники серии"
    max-width="2xl"
    close-label="Закрыть список источников"
    body-class="p-4"
    @close="emit('close')"
  >
    <template #icon>
      <Sparkles class="h-4 w-4 shrink-0 text-amber" />
    </template>

    <template #header-extra>
      <div class="flex flex-wrap items-center justify-end gap-2">
        <label class="flex cursor-pointer items-center gap-1 text-[11px] text-ink-muted">
          <input v-model="withoutSubsOnly" type="checkbox" class="accent-ready" />
          <span>Без вшитых сабов</span>
        </label>
        <button
          v-if="rawSources.length > 0"
          type="button"
          :disabled="loadingOnline || checkingAvailability"
          class="inline-flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-0.5 text-[11px] text-ink hover:border-ready/60 disabled:opacity-50"
          @click="checkAvailability"
        >
          <Loader2 v-if="checkingAvailability" class="h-3 w-3 animate-spin text-ready" />
          <ShieldCheck v-else class="h-3 w-3 text-ready" />
          <span>{{ checkingAvailability ? 'Проверка...' : 'Проверить' }}</span>
        </button>
        <button
          type="button"
          class="rounded border border-hairline bg-elevated px-2 py-0.5 text-[11px] text-ink hover:border-amber/60"
          @click="fetchOnlineVideos"
        >
          Обновить
        </button>
      </div>
    </template>

    <div v-if="loadingOnline" class="flex items-center justify-center gap-2 py-8 text-xs text-ink-muted">
      <Loader2 class="h-4 w-4 animate-spin text-amber" />
      <span>Поиск на ru.yummyani.me, yummyanime.tv, anisub.tv, jutsu.tv...</span>
    </div>
    <div v-else-if="displayedSources.length === 0" class="py-8 text-center text-xs text-ink-muted">
      Потоки не найдены. Попробуйте снять фильтр «Без вшитых сабов» или вставьте URL вручную.
    </div>
    <div v-else class="space-y-1.5">
      <div class="flex flex-wrap items-center justify-between gap-2 pb-1 text-[10px] text-ink-muted">
        <span>
          Доступно: <strong class="text-ready">{{ availableCount }}</strong> из {{ displayedSources.length
          }}<template v-if="unavailableCount > 0">
            · Недоступно: <strong class="text-record">{{ unavailableCount }}</strong></template
          >
        </span>
      </div>
      <button
        v-for="src in displayedSources"
        :key="src.id"
        type="button"
        class="w-full rounded border p-2 text-left transition-colors"
        :class="[
          src.stream_url === projectStore.activeVideoUrl
            ? 'border-amber bg-amber/10'
            : 'border-hairline bg-elevated hover:border-amber/60 hover:bg-hover',
          src.availability === 'unavailable' ? 'opacity-65' : '',
        ]"
        @click="chooseOnlineSource(src)"
      >
        <div class="flex flex-wrap items-center justify-between gap-1.5">
          <div class="flex min-w-0 items-center gap-1">
            <span
              class="inline-flex shrink-0 items-center gap-1 rounded border px-1.5 py-0.5 font-mono-tabular text-[9px] font-semibold"
              :class="streamAvailabilityBadge(src).cls"
              :title="streamAvailabilityBadge(src).title"
            >
              <span class="h-1.5 w-1.5 rounded-full" :class="streamAvailabilityBadge(src).dotCls" />
              {{ streamAvailabilityBadge(src).label }}
            </span>
            <span
              class="shrink-0 rounded border border-amber/35 bg-amber/10 px-1.5 py-0.5 font-mono-tabular text-[9px] font-bold text-amber"
            >
              Источник: {{ formatVideoSourceSite(src.provider, src.source_site, src.stream_url) }}
            </span>
            <span
              v-if="isPriorityVideoSource(src.provider, src.source_site)"
              class="shrink-0 rounded bg-teal/15 px-1 py-0.5 text-[9px] font-semibold text-teal"
            >
              Приоритет
            </span>
          </div>
          <div class="flex shrink-0 items-center gap-1">
            <span
              class="rounded border px-1.5 py-0.5 font-mono-tabular text-[9px] font-semibold"
              :class="streamCleanBadge(src).cls"
            >
              {{ streamCleanBadge(src).label }}
            </span>
            <span class="rounded bg-amber/15 px-1.5 py-0.5 font-mono-tabular text-[10px] font-semibold text-amber">
              {{ src.quality || src.stream_type.toUpperCase() }}
            </span>
          </div>
        </div>
        <p class="mt-1 line-clamp-2 text-[11px] text-ink-muted">{{ src.title }}</p>
      </button>
    </div>
  </BaseModal>
</template>
