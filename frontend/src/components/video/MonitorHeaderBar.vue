<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import {
  Captions,
  CaptionsOff,
  ChevronDown,
  Columns2,
  ExternalLink,
  Film,
  Globe,
  HardDrive,
  Link2,
  Loader2,
  Maximize2,
  MonitorPlay,
  Radio,
  SlidersHorizontal,
  Sparkles,
  Upload,
  X,
} from '@lucide/vue';
import { apiClient, normalizeVideosResponse, type OnlineVideoSource } from '../../api/client';
import { useProjectStore } from '../../stores/project';
import { useToastStore } from '../../stores/toast';
import { useTransportStore } from '../../stores/transport';
import { formatVideoSourceSite, isPriorityVideoSource, resolveStreamKind } from '../../utils/studioConstants';

export type EditorLayoutPreset = 'montage' | 'balanced' | 'watch';

const props = withDefaults(
  defineProps<{
    layoutPreset?: EditorLayoutPreset;
    compactRoomMode?: boolean;
    mpvActive?: boolean;
    syncStatusNote?: string;
    uploadBusy?: boolean;
    audioStreams?: Array<{ index: number; codec_name?: string; language?: string; title?: string }>;
    selectedAudioStream?: number;
  }>(),
  {
    layoutPreset: 'montage',
    compactRoomMode: false,
    mpvActive: false,
    syncStatusNote: '',
    uploadBusy: false,
    audioStreams: () => [],
    selectedAudioStream: 0,
  }
);

const emit = defineEmits<{
  (e: 'update:layoutPreset', val: EditorLayoutPreset): void;
  (e: 'toggle-cinema'): void;
  (e: 'open-video-url'): void;
  (e: 'trigger-upload-video'): void;
  (e: 'trigger-syncplay-local'): void;
  (e: 'toggle-mpv'): void;
  (e: 'select-audio-stream', idx: number): void;
  (e: 'open-subtitle-styler'): void;
}>();

const projectStore = useProjectStore();
const transport = useTransportStore();
const toastStore = useToastStore();

const onlineMenuOpen = ref(false);
const loadingOnline = ref(false);
const withoutSubsOnly = ref(false);
const onlineSources = ref<OnlineVideoSource[]>([]);
const menuRootEl = ref<HTMLElement | null>(null);
const menuPanelEl = ref<HTMLElement | null>(null);
const rawSources = computed(() =>
  (onlineSources.value.length > 0 ? onlineSources.value : projectStore.catalogVideoSources).filter(
    (src) => !src.has_russian_dub
  )
);
const displayedSources = computed(() => {
  if (!withoutSubsOnly.value) return rawSources.value;
  return rawSources.value.filter(
    (src) => !src.has_subtitles && (!src.subtitle_mode || src.subtitle_mode === 'none')
  );
});
const activeOnlineSource = computed(() =>
  rawSources.value.find((src) => src.stream_url === projectStore.activeVideoUrl) || null
);

const videoSourceSite = computed(() => {
  if (projectStore.activeVideoKind === 'syncplay') return 'Syncplay';
  if (projectStore.activeVideoSourceSite) return projectStore.activeVideoSourceSite;
  if (activeOnlineSource.value) {
    return formatVideoSourceSite(
      activeOnlineSource.value.provider,
      activeOnlineSource.value.source_site,
      activeOnlineSource.value.stream_url
    );
  }
  if (projectStore.activeVideoUrl) {
    return formatVideoSourceSite(undefined, undefined, projectStore.activeVideoUrl) || 'Видеофайл';
  }
  return '';
});

function streamCleanBadge(src: OnlineVideoSource): { label: string; cls: string } {
  if (src.is_original_audio && (!src.subtitle_mode || src.subtitle_mode === 'none') && !src.has_subtitles) {
    return { label: 'Оригинал без сабов', cls: 'border-ready/40 bg-ready/15 text-ready' };
  }
  if (src.is_original_audio) {
    const lang = src.subtitle_mode && src.subtitle_mode !== 'none' ? ` (${src.subtitle_mode.toUpperCase()})` : '';
    return { label: `Вшитые сабы${lang}`, cls: 'border-amber/40 bg-amber/15 text-amber' };
  }
  return { label: 'Озвучка', cls: 'border-hairline bg-canvas text-ink-muted' };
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
  }
);

const sourceBadge = computed(() => {
  if (projectStore.activeVideoKind === 'syncplay') {
    return `Syncplay · ${projectStore.localSyncplayFileName || 'Локальный файл'}`;
  }
  if (projectStore.activeVideoLabel) {
    return projectStore.activeVideoLabel;
  }
  if (projectStore.activeVideoUrl) {
    return projectStore.activeVideoKind === 'hls' ? 'HLS-поток' : 'Видеофайл';
  }
  return 'Раскадровка (без видео)';
});

async function fetchOnlineVideos(): Promise<void> {
  const snap = projectStore.snapshot;
  if (!snap) return;
  loadingOnline.value = true;
  try {
    const ep = snap.episode;
    const mediaType =
      ep?.media_type || (ep?.mal_id || ep?.anilibria_id ? 'anime' : ep?.imdb_id ? 'series' : 'anime');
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
      onlineSources.value = normalizeVideosResponse(data).sources.filter((src) => !src.has_russian_dub);
    }
  } catch {
    toastStore.error('Не удалось получить список онлайн-потоков');
  } finally {
    loadingOnline.value = false;
  }
}

function toggleOnlineMenu(): void {
  onlineMenuOpen.value = !onlineMenuOpen.value;
  if (onlineMenuOpen.value && displayedSources.value.length === 0) {
    void fetchOnlineVideos();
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
  onlineMenuOpen.value = false;
  toastStore.success(`Загружен поток: ${site || src.source_label}`);
}

function closeOnlineMenu(): void {
  onlineMenuOpen.value = false;
}

function handleDocClick(e: MouseEvent): void {
  if (!onlineMenuOpen.value || !(e.target instanceof Node)) return;
  if (menuRootEl.value?.contains(e.target) || menuPanelEl.value?.contains(e.target)) return;
  closeOnlineMenu();
}

function handleEscape(e: KeyboardEvent): void {
  if (e.code === 'Escape' && onlineMenuOpen.value) closeOnlineMenu();
}

onMounted(() => {
  document.addEventListener('mousedown', handleDocClick);
  document.addEventListener('keydown', handleEscape);
});
onBeforeUnmount(() => {
  document.removeEventListener('mousedown', handleDocClick);
  document.removeEventListener('keydown', handleEscape);
});
</script>

<template>
  <div class="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-hairline bg-canvas px-3 py-1.5 text-xs">
    <!-- Left: source status & picker -->
    <div class="flex min-w-0 items-center gap-2">
      <div
        :title="sourceBadge"
        class="flex items-center gap-1.5 rounded border border-hairline bg-elevated px-2 py-0.5 text-[11px] text-ink"
      >
        <Film class="h-3.5 w-3.5 shrink-0 text-amber" />
        <span class="max-w-[200px] truncate">{{ sourceBadge }}</span>
      </div>

      <span
        v-if="videoSourceSite"
        :title="`Видео взято с источника: ${videoSourceSite}`"
        class="shrink-0 rounded border border-amber/35 bg-amber/10 px-1.5 py-0.5 font-mono-tabular text-[10px] font-semibold text-amber"
      >
        Источник: {{ videoSourceSite }}
      </span>

      <span
        v-if="activeOnlineSource"
        class="hidden rounded border px-1.5 py-0.5 font-mono-tabular text-[10px] font-semibold sm:inline-block"
        :class="streamCleanBadge(activeOnlineSource).cls"
      >
        {{ streamCleanBadge(activeOnlineSource).label }}
      </span>

      <span
        v-if="syncStatusNote"
        class="hidden rounded bg-teal/15 px-1.5 py-0.5 font-mono-tabular text-[10px] text-teal sm:inline-block"
      >
        {{ syncStatusNote }}
      </span>

      <div v-if="audioStreams.length > 1" class="flex items-center gap-1">
        <select
          :value="selectedAudioStream"
          aria-label="Аудиодорожка оригинала"
          class="rounded border border-hairline bg-elevated px-1.5 py-0.5 text-[11px] text-ink-muted"
          @change="emit('select-audio-stream', Number(($event.target as HTMLSelectElement).value))"
        >
          <option v-for="st in audioStreams" :key="st.index" :value="st.index">
            Звук #{{ st.index + 1 }} ({{ st.language || st.codec_name || 'trk' }})
          </option>
        </select>
      </div>
    </div>

    <!-- Right: online/local video controls & monitor modes -->
    <div class="flex flex-wrap items-center gap-1.5">
      <div v-if="!compactRoomMode" ref="menuRootEl" class="relative">
        <button
          type="button"
          class="flex items-center gap-1 rounded border border-border-strong bg-elevated px-2 py-1 text-[11px] text-ink hover:border-amber/60 hover:bg-hover transition-colors"
          @click="toggleOnlineMenu"
        >
          <Globe class="h-3.5 w-3.5 text-amber" />
          <span>Онлайн-потоки</span>
          <ChevronDown class="h-3 w-3 text-ink-muted" />
        </button>

        <Teleport to="body">
          <div
            v-if="onlineMenuOpen"
            class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs"
            @click.self="closeOnlineMenu"
          >
            <div
              ref="menuPanelEl"
              class="flex max-h-[82vh] w-full max-w-2xl flex-col overflow-hidden rounded-xl border border-border-strong bg-surface p-4 text-xs shadow-2xl"
            >
              <div class="mb-3 flex items-center justify-between gap-3 border-b border-hairline pb-3">
                <span class="flex items-center gap-1.5 font-display text-sm font-semibold text-ink">
                  <Sparkles class="h-4 w-4 text-amber" />
                  Источники серии
                </span>
                <div class="flex flex-wrap items-center justify-end gap-2">
                  <label class="flex cursor-pointer items-center gap-1 text-[11px] text-ink-muted">
                    <input v-model="withoutSubsOnly" type="checkbox" class="accent-ready" />
                    <span>Без вшитых сабов</span>
                  </label>
                  <button
                    type="button"
                    class="rounded border border-hairline bg-elevated px-2 py-0.5 text-[11px] text-ink hover:border-amber/60"
                    @click="fetchOnlineVideos"
                  >
                    Обновить
                  </button>
                  <button
                    type="button"
                    title="Закрыть список источников"
                    aria-label="Закрыть список источников"
                    class="rounded p-1 text-ink-muted hover:bg-hover hover:text-ink"
                    @click="closeOnlineMenu"
                  >
                    <X class="h-4 w-4" />
                  </button>
                </div>
              </div>

              <div class="min-h-0 flex-1 overflow-y-auto pr-1">
                <div v-if="loadingOnline" class="flex items-center justify-center gap-2 py-8 text-xs text-ink-muted">
                  <Loader2 class="h-4 w-4 animate-spin text-amber" />
                  <span>Поиск на anisub.tv, yummyanime.tv, old.yummyani.me, jutsu.tv...</span>
                </div>
                <div v-else-if="displayedSources.length === 0" class="py-8 text-center text-xs text-ink-muted">
                  Потоки не найдены. Попробуйте снять фильтр «Без вшитых сабов» или вставьте URL вручную.
                </div>
                <div v-else class="space-y-1.5">
                  <button
                    v-for="src in displayedSources"
                    :key="src.id"
                    type="button"
                    class="w-full rounded border p-2 text-left transition-colors"
                    :class="
                      src.stream_url === projectStore.activeVideoUrl
                        ? 'border-amber bg-amber/10'
                        : 'border-hairline bg-elevated hover:border-amber/60 hover:bg-hover'
                    "
                    @click="chooseOnlineSource(src)"
                  >
                    <div class="flex flex-wrap items-center justify-between gap-1.5">
                      <div class="flex min-w-0 items-center gap-1">
                        <span class="shrink-0 rounded border border-amber/35 bg-amber/10 px-1.5 py-0.5 font-mono-tabular text-[9px] font-bold text-amber">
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
              </div>
            </div>
          </div>
        </Teleport>
      </div>

      <button
        type="button"
        title="Подключить видео по URL (HLS/MP4)"
        class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted hover:border-amber/50 hover:text-ink transition-colors"
        @click="emit('open-video-url')"
      >
        <Link2 class="h-3.5 w-3.5" />
        <span class="hidden sm:inline">URL</span>
      </button>

      <button
        type="button"
        :disabled="uploadBusy"
        title="Загрузить локальный видеофайл в проект"
        class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted hover:border-amber/50 hover:text-ink transition-colors disabled:opacity-50"
        @click="emit('trigger-upload-video')"
      >
        <Upload class="h-3.5 w-3.5" />
        <span class="hidden xl:inline">{{ uploadBusy ? 'Анализ...' : 'Файл' }}</span>
      </button>

      <button
        type="button"
        title="Syncplay: открыть локальный файл для нулевого джиттера"
        class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted hover:border-teal/60 hover:text-teal transition-colors"
        @click="emit('trigger-syncplay-local')"
      >
        <HardDrive class="h-3.5 w-3.5" />
        <span class="hidden xl:inline">Syncplay</span>
      </button>

      <button
        v-if="!compactRoomMode"
        type="button"
        :title="mpvActive ? 'Остановить внешний mpv' : 'Открыть во внешнем mpv'"
        class="flex items-center gap-1 rounded border px-2 py-1 text-[11px] transition-colors"
        :class="mpvActive ? 'border-ready/60 bg-ready/15 text-ready' : 'border-hairline bg-elevated text-ink-muted hover:border-border-strong hover:text-ink'"
        @click="emit('toggle-mpv')"
      >
        <ExternalLink class="h-3.5 w-3.5" />
        <span class="hidden xl:inline">mpv</span>
      </button>

      <button
        type="button"
        :title="transport.showSubtitles ? 'Скрыть субтитры (S)' : 'Показать субтитры (S)'"
        :aria-label="transport.showSubtitles ? 'Скрыть субтитры' : 'Показать субтитры'"
        class="rounded border px-1.5 py-1 transition-colors"
        :class="transport.showSubtitles ? 'border-amber/50 bg-amber/15 text-amber' : 'border-hairline bg-elevated text-ink-muted hover:text-ink'"
        @click="transport.showSubtitles = !transport.showSubtitles"
      >
        <Captions v-if="transport.showSubtitles" class="h-3.5 w-3.5" />
        <CaptionsOff v-else class="h-3.5 w-3.5" />
      </button>

      <button
        v-if="!compactRoomMode"
        type="button"
        title="Настроить шрифт, цвет и фон субтитров"
        aria-label="Настроить субтитры"
        class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted transition-colors hover:border-amber/50 hover:text-ink"
        @click="emit('open-subtitle-styler')"
      >
        <SlidersHorizontal class="h-3.5 w-3.5 text-amber" />
        <span class="hidden xl:inline">Настроить титры</span>
      </button>

      <button
        type="button"
        title="Ритмо-лента (Rythmo-Band)"
        aria-label="Ритмо-лента"
        class="rounded border px-1.5 py-1 transition-colors"
        :class="transport.showRythmo ? 'border-teal/60 bg-teal/15 text-teal' : 'border-hairline bg-elevated text-ink-muted hover:text-ink'"
        @click="transport.showRythmo = !transport.showRythmo"
      >
        <Radio class="h-3.5 w-3.5" />
      </button>

      <!-- Layout mode selector (only in full Studio editor) -->
      <div v-if="!compactRoomMode" class="hidden items-center overflow-hidden rounded border border-hairline bg-elevated md:flex">
        <button
          type="button"
          title="Монтаж (скрипт + монитор + инспектор + таймлайн)"
          aria-label="Режим Монтаж"
          class="px-1.5 py-1 text-[10px] transition-colors"
          :class="layoutPreset === 'montage' ? 'bg-amber text-canvas font-bold' : 'text-ink-muted hover:text-ink'"
          @click="emit('update:layoutPreset', 'montage')"
        >
          <Columns2 class="h-3.5 w-3.5" />
        </button>
        <button
          type="button"
          title="Большой монитор + компактный таймлайн"
          aria-label="Режим Баланс"
          class="px-1.5 py-1 text-[10px] transition-colors"
          :class="layoutPreset === 'balanced' ? 'bg-amber text-canvas font-bold' : 'text-ink-muted hover:text-ink'"
          @click="emit('update:layoutPreset', 'balanced')"
        >
          <MonitorPlay class="h-3.5 w-3.5" />
        </button>
        <button
          type="button"
          :title="layoutPreset === 'watch' ? 'Выйти из кинорежима' : 'Кинорежим (во весь экран)'"
          aria-label="Режим Кино"
          class="px-1.5 py-1 text-[10px] transition-colors"
          :class="layoutPreset === 'watch' ? 'bg-amber text-canvas font-bold' : 'text-ink-muted hover:text-ink'"
          @click="emit('toggle-cinema')"
        >
          <Maximize2 class="h-3.5 w-3.5" />
        </button>
      </div>
    </div>
  </div>
</template>
