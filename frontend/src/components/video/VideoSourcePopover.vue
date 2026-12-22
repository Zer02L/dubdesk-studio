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
import { Check, ChevronDown, Globe, HardDrive, Link2, Loader2, RefreshCw, ShieldCheck, Upload } from '@lucide/vue';
import { apiClient, normalizeVideosResponse } from '../../api/client';
import { useCatalogStore } from '../../stores/catalog';
import { useProjectStore } from '../../stores/project';
import { useToastStore } from '../../stores/toast';
import {
  formatVideoSourceSite,
  isPriorityVideoSource,
  resolveStreamKind,
  streamAvailabilityBadge,
} from '../../utils/studioConstants';
import type { PlayerQualityOption } from './playerQuality';

const props = withDefaults(
  defineProps<{
    open: boolean;
    uploadBusy?: boolean;
    qualityOptions?: PlayerQualityOption[];
    activeQualityId?: string;
    qualityTriggerLabel?: string;
  }>(),
  {
    uploadBusy: false,
    qualityOptions: () => [],
    activeQualityId: '',
    qualityTriggerLabel: '',
  }
);

const emit = defineEmits<{
  (e: 'toggle'): void;
  (e: 'close'): void;
  (e: 'sources-loaded', sources: OnlineVideoSource[]): void;
  (e: 'select-quality', option: PlayerQualityOption): void;
  (e: 'open-video-url'): void;
  (e: 'trigger-upload-video'): void;
  (e: 'trigger-syncplay-local'): void;
}>();

const catalogStore = useCatalogStore();
const projectStore = useProjectStore();
const toastStore = useToastStore();

const loadingOnline = ref(false);
const checkingAvailability = ref(false);
const withoutSubsOnly = ref(false);
const selectedSite = ref<string>('all');
const onlineSources = ref<OnlineVideoSource[]>([]);

const rawSources = computed(() =>
  (onlineSources.value.length > 0 ? onlineSources.value : projectStore.catalogVideoSources).filter(
    (src) => !src.has_russian_dub
  )
);

const siteCounts = computed(() => {
  const counts = new Map<string, number>();
  for (const src of rawSources.value) {
    const site = formatVideoSourceSite(src.provider, src.source_site, src.stream_url) || src.provider || 'другое';
    counts.set(site, (counts.get(site) || 0) + 1);
  }
  return [...counts.entries()];
});

const displayedSources = computed(() => {
  let list = rawSources.value;
  if (withoutSubsOnly.value) {
    list = list.filter((src) => !src.has_subtitles && (!src.subtitle_mode || src.subtitle_mode === 'none'));
  }
  if (selectedSite.value !== 'all') {
    list = list.filter(
      (src) =>
        (formatVideoSourceSite(src.provider, src.source_site, src.stream_url) || src.provider || 'другое') ===
        selectedSite.value
    );
  }
  return list;
});

const availableCount = computed(() => displayedSources.value.filter((s) => s.availability === 'available').length);
const unavailableCount = computed(() => displayedSources.value.filter((s) => s.availability === 'unavailable').length);

const activeSiteLabel = computed(() => {
  if (projectStore.activeVideoKind === 'syncplay') return 'Syncplay';
  if (projectStore.activeVideoSourceSite) return projectStore.activeVideoSourceSite;
  return '';
});

const triggerQualityLabel = computed(() => props.qualityTriggerLabel || '');

function isSourceActive(src: OnlineVideoSource): boolean {
  const activeUrl = projectStore.activeVideoUrl;
  if (!activeUrl) return false;
  if (src.stream_url === activeUrl) return true;
  return (src.qualities || []).some((q) => q.stream_url === activeUrl);
}

function currentVideoParams() {
  const snap = projectStore.snapshot;
  if (!snap) return null;
  const ep = snap.episode;
  const mediaType = ep?.media_type || (ep?.mal_id || ep?.anilibria_id ? 'anime' : ep?.imdb_id ? 'series' : 'anime');
  return {
    title: snap.project.title_en || snap.project.title_ru,
    title_en: snap.project.title_en,
    title_ru: snap.project.title_ru,
    imdb_id: ep?.imdb_id,
    mal_id: ep?.mal_id,
    anilibria_id: ep?.anilibria_id,
    season: mediaType === 'movie' ? 0 : ep?.season || 1,
    episode: mediaType === 'movie' ? 0 : ep?.episode_num || 1,
    type: mediaType,
    original_only: true,
  };
}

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
    selectedSite.value = 'all';
    emit('sources-loaded', []);
  }
);

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return;
    const params = currentVideoParams();
    if (rawSources.value.length === 0 && params) {
      const cached = catalogStore.getCachedVideos(params);
      if (cached && cached.sources.length > 0) {
        onlineSources.value = cached.sources;
        emit('sources-loaded', cached.sources);
        return;
      }
      void fetchOnlineVideos(false);
    }
  }
);

async function fetchOnlineVideos(force = false): Promise<void> {
  const params = currentVideoParams();
  if (!params) return;
  loadingOnline.value = true;
  try {
    const res = await catalogStore.fetchEpisodeVideos(params, { force });
    onlineSources.value = res.sources;
    emit('sources-loaded', res.sources);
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
      const params = currentVideoParams();
      if (params) {
        catalogStore.setCachedVideos(params, { sources: next, statuses: [] });
      }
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
    site,
    src.qualities
  );
  emit('close');
  toastStore.success(`Загружен поток: ${site || src.source_label}`);
}
</script>

<template>
  <div class="relative shrink-0">
    <button
      type="button"
      aria-label="Выбор источника видео"
      :aria-expanded="props.open"
      title="Выбрать источник видео и качество"
      class="flex items-center gap-1.5 rounded border border-border-strong bg-elevated/90 px-2.5 py-1 text-xs text-ink transition-colors hover:border-amber/60 hover:bg-hover"
      :class="props.open ? 'border-amber bg-amber/15' : ''"
      @click="emit('toggle')"
    >
      <Globe class="h-3.5 w-3.5 shrink-0 text-amber" />
      <span v-if="activeSiteLabel" class="hidden max-w-[125px] truncate sm:inline">{{ activeSiteLabel }}</span>
      <span v-else class="hidden sm:inline">Потоки</span>
      <span
        v-if="triggerQualityLabel"
        class="hidden rounded bg-amber/20 px-1 font-mono-tabular text-[10px] font-bold text-amber md:inline"
      >
        {{ triggerQualityLabel }}
      </span>
      <span class="sm:hidden">Видео</span>
      <ChevronDown class="h-3 w-3 text-ink-muted transition-transform" :class="props.open ? 'rotate-180' : ''" />
    </button>

    <div
      v-if="props.open"
      data-testid="video-source-popover"
      class="absolute top-full right-0 z-50 mt-1.5 flex max-h-[72vh] w-[min(440px,92vw)] flex-col overflow-hidden rounded-xl border border-border-strong bg-surface/98 text-xs shadow-2xl backdrop-blur-md"
      @click.stop
    >
      <!-- Header -->
      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-hairline bg-canvas/90 px-3 py-2">
        <span class="font-display font-bold text-ink">Источник видео</span>
        <div class="flex flex-wrap items-center gap-1.5">
          <label class="flex cursor-pointer items-center gap-1 text-[11px] text-ink-muted">
            <input v-model="withoutSubsOnly" type="checkbox" class="accent-ready" />
            <span>Без сабов</span>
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
            :disabled="loadingOnline"
            class="inline-flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-0.5 text-[11px] text-ink hover:border-amber/60 disabled:opacity-50"
            @click="fetchOnlineVideos(true)"
          >
            <RefreshCw class="h-3 w-3" :class="loadingOnline ? 'animate-spin' : ''" />
            <span>Обновить</span>
          </button>
        </div>
      </div>

      <!-- Quality selector -->
      <div
        v-if="props.qualityOptions.length > 1"
        class="flex flex-wrap items-center gap-1.5 border-b border-hairline bg-elevated/40 px-3 py-1.5 text-[11px]"
      >
        <span class="text-ink-muted">Качество:</span>
        <button
          v-for="opt in props.qualityOptions"
          :key="opt.id"
          type="button"
          class="inline-flex items-center gap-1 rounded border px-2 py-0.5 font-mono-tabular font-semibold transition-colors"
          :class="
            props.activeQualityId === opt.id
              ? 'border-amber bg-amber text-canvas'
              : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
          "
          @click="emit('select-quality', opt)"
        >
          <span>{{ opt.label }}</span>
          <span v-if="opt.badge" class="text-[9px] opacity-80">{{ opt.badge }}</span>
        </button>
      </div>

      <!-- Site filter pills -->
      <div
        v-if="siteCounts.length > 1"
        class="no-scrollbar flex gap-1 overflow-x-auto border-b border-hairline px-3 py-1.5 text-[10px]"
      >
        <button
          type="button"
          class="shrink-0 rounded border px-2 py-0.5 font-semibold transition-colors"
          :class="
            selectedSite === 'all'
              ? 'border-amber bg-amber/20 text-amber'
              : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
          "
          @click="selectedSite = 'all'"
        >
          Все ({{ rawSources.length }})
        </button>
        <button
          v-for="[site, count] in siteCounts"
          :key="site"
          type="button"
          class="shrink-0 rounded border px-2 py-0.5 font-mono-tabular transition-colors"
          :class="
            selectedSite === site
              ? 'border-amber bg-amber/20 font-semibold text-amber'
              : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
          "
          @click="selectedSite = site"
        >
          {{ site }} ({{ count }})
        </button>
      </div>

      <!-- Streams body -->
      <div class="min-h-0 flex-1 overflow-y-auto p-2.5">
        <div v-if="loadingOnline" class="flex items-center justify-center gap-2 py-8 text-xs text-ink-muted">
          <Loader2 class="h-4 w-4 animate-spin text-amber" />
          <span>Поиск на ru.yummyani.me, yummyanime.tv, anisub.tv, jutsu.tv...</span>
        </div>
        <div v-else-if="displayedSources.length === 0" class="py-8 text-center text-xs text-ink-muted">
          Потоки не найдены. Попробуйте снять фильтр или вставьте URL вручную ниже.
        </div>
        <div v-else class="space-y-1.5">
          <div class="flex flex-wrap items-center justify-between gap-2 pb-0.5 text-[10px] text-ink-muted">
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
            class="w-full rounded-lg border p-2 text-left transition-colors"
            :class="[
              isSourceActive(src)
                ? 'border-amber bg-amber/10'
                : 'border-hairline bg-elevated hover:border-amber/60 hover:bg-hover',
              src.availability === 'unavailable' ? 'opacity-65' : '',
            ]"
            @click="chooseOnlineSource(src)"
          >
            <div class="flex flex-wrap items-center justify-between gap-1.5">
              <div class="flex min-w-0 items-center gap-1">
                <Check v-if="isSourceActive(src)" class="h-3.5 w-3.5 shrink-0 text-amber" />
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
                  {{ formatVideoSourceSite(src.provider, src.source_site, src.stream_url) }}
                </span>
                <span
                  v-if="isPriorityVideoSource(src.provider, src.source_site)"
                  class="shrink-0 rounded bg-teal/15 px-1 py-0.5 text-[9px] font-semibold text-teal"
                  title="Источник по умолчанию (YummyAnime, оригинальная озвучка)"
                >
                  По умолчанию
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
      </div>

      <!-- Footer quick actions -->
      <div class="flex flex-wrap items-center gap-1.5 border-t border-hairline bg-canvas/85 px-2.5 py-2 text-[11px]">
        <button
          type="button"
          class="flex flex-1 items-center justify-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-ink hover:border-amber/60"
          @click="
            emit('open-video-url');
            emit('close');
          "
        >
          <Link2 class="h-3 w-3 text-amber" />
          <span>URL / HLS</span>
        </button>
        <button
          type="button"
          :disabled="props.uploadBusy"
          class="flex flex-1 items-center justify-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-ink hover:border-amber/60 disabled:opacity-50"
          @click="
            emit('trigger-upload-video');
            emit('close');
          "
        >
          <Upload class="h-3 w-3 text-amber" />
          <span>{{ props.uploadBusy ? 'Анализ...' : 'Локальный файл' }}</span>
        </button>
        <button
          type="button"
          class="flex flex-1 items-center justify-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-ink hover:border-teal/60 hover:text-teal"
          @click="
            emit('trigger-syncplay-local');
            emit('close');
          "
        >
          <HardDrive class="h-3 w-3 text-teal" />
          <span>Syncplay</span>
        </button>
      </div>
    </div>
  </div>
</template>
