<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  Captions,
  CaptionsOff,
  Columns2,
  ExternalLink,
  Film,
  HardDrive,
  Link2,
  Maximize2,
  MoreHorizontal,
  Radio,
  SlidersHorizontal,
  Upload,
} from '@lucide/vue';
import type { OnlineVideoSource } from '../../api/client';
import { useDismissible } from '../../composables/useDismissible';
import { useProjectStore } from '../../stores/project';
import { useTransportStore } from '../../stores/transport';
import { formatVideoSourceSite } from '../../utils/studioConstants';
import EpisodeSwitcher from './EpisodeSwitcher.vue';
import SubtitleSourcePopover from './SubtitleSourcePopover.vue';
import type { PlayerQualityOption } from './playerQuality';
import VideoSourcePopover, { streamCleanBadge } from './VideoSourcePopover.vue';

export type EditorLayoutPreset = 'simple' | 'montage' | 'watch';
type HeaderPopover = 'episode' | 'video' | 'subtitles' | 'more' | null;

const props = withDefaults(
  defineProps<{
    layoutPreset?: EditorLayoutPreset;
    compactRoomMode?: boolean;
    mpvActive?: boolean;
    syncStatusNote?: string;
    uploadBusy?: boolean;
    audioStreams?: Array<{ index: number; codec_name?: string; language?: string; title?: string }>;
    selectedAudioStream?: number;
    qualityOptions?: PlayerQualityOption[];
    activeQualityId?: string;
    qualityTriggerLabel?: string;
  }>(),
  {
    layoutPreset: 'simple',
    compactRoomMode: false,
    mpvActive: false,
    syncStatusNote: '',
    uploadBusy: false,
    audioStreams: () => [],
    selectedAudioStream: 0,
    qualityOptions: () => [],
    activeQualityId: '',
    qualityTriggerLabel: '',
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
  (e: 'select-quality', option: PlayerQualityOption): void;
  (e: 'open-subtitle-styler'): void;
  (e: 'popover-open-change', open: boolean): void;
}>();

const projectStore = useProjectStore();
const transport = useTransportStore();

const headerEl = ref<HTMLElement | null>(null);
const activePopover = ref<HeaderPopover>(null);
const onlineSources = ref<OnlineVideoSource[]>([]);

const hasOpenPopover = computed(() => activePopover.value !== null);

useDismissible(hasOpenPopover, [headerEl], () => {
  activePopover.value = null;
});

watch(hasOpenPopover, (open) => {
  emit('popover-open-change', open);
});

function togglePopover(target: Exclude<HeaderPopover, null>): void {
  activePopover.value = activePopover.value === target ? null : target;
}

const isSimpleChrome = computed(
  () => !props.compactRoomMode && (props.layoutPreset === 'simple' || props.layoutPreset === 'watch')
);

const showEpisodeSwitcher = computed(() => {
  if (props.compactRoomMode) return false;
  const snap = projectStore.snapshot;
  if (!snap?.episode) return false;
  if (snap.episode.media_type === 'movie') return false;
  return Boolean(
    snap.episode.episode_num ||
    snap.episode.mal_id ||
    snap.episode.imdb_id ||
    snap.episode.anilibria_id ||
    snap.episode.anidb_id
  );
});

const rawSources = computed(() =>
  (onlineSources.value.length > 0 ? onlineSources.value : projectStore.catalogVideoSources).filter(
    (src) => !src.has_russian_dub
  )
);
const activeOnlineSource = computed(
  () =>
    rawSources.value.find(
      (src) =>
        src.stream_url === projectStore.activeVideoUrl ||
        (src.qualities || []).some((q) => q.stream_url === projectStore.activeVideoUrl)
    ) || null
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
</script>

<template>
  <div
    ref="headerEl"
    class="flex shrink-0 flex-wrap items-center justify-between gap-1.5 border-b border-hairline/70 bg-gradient-to-b from-canvas/95 via-canvas/85 to-canvas/70 px-2.5 py-1.5 text-xs backdrop-blur-md sm:gap-2 sm:px-3"
  >
    <!-- Left: episode switcher, source status & audio stream -->
    <div class="flex min-w-0 items-center gap-1.5 sm:gap-2">
      <EpisodeSwitcher
        v-if="showEpisodeSwitcher"
        :open="activePopover === 'episode'"
        @toggle="togglePopover('episode')"
        @close="activePopover = null"
      />

      <div
        :title="sourceBadge"
        class="flex min-w-0 items-center gap-1.5 rounded border border-hairline bg-elevated/90 px-2.5 py-1 text-xs text-ink"
      >
        <Film class="h-3.5 w-3.5 shrink-0 text-amber" />
        <span class="max-w-[140px] truncate sm:max-w-[220px]">{{ sourceBadge }}</span>
      </div>

      <span
        v-if="!isSimpleChrome && videoSourceSite"
        :title="`Видео взято с источника: ${videoSourceSite}`"
        class="hidden shrink-0 rounded border border-amber/35 bg-amber/10 px-2 py-0.5 font-mono-tabular text-xs font-semibold text-amber sm:inline-block"
      >
        Источник: {{ videoSourceSite }}
      </span>

      <span
        v-if="!isSimpleChrome && activeOnlineSource"
        class="hidden rounded border px-2 py-0.5 font-mono-tabular text-xs font-semibold md:inline-block"
        :class="streamCleanBadge(activeOnlineSource).cls"
      >
        {{ streamCleanBadge(activeOnlineSource).label }}
      </span>

      <span
        v-if="!isSimpleChrome && syncStatusNote"
        class="hidden rounded bg-teal/15 px-2 py-0.5 font-mono-tabular text-xs text-teal sm:inline-block"
      >
        {{ syncStatusNote }}
      </span>

      <div v-if="audioStreams.length > 1" class="flex items-center gap-1">
        <select
          :value="selectedAudioStream"
          aria-label="Аудиодорожка оригинала"
          class="max-w-[120px] truncate rounded border border-hairline bg-elevated/90 px-2 py-1 text-xs text-ink-muted sm:max-w-none"
          @change="emit('select-audio-stream', Number(($event.target as HTMLSelectElement).value))"
        >
          <option v-for="st in audioStreams" :key="st.index" :value="st.index">
            Звук #{{ st.index + 1 }} ({{ st.language || st.codec_name || 'trk' }})
          </option>
        </select>
      </div>
    </div>

    <!-- Right: video/subtitle source pickers & monitor modes -->
    <div class="flex items-center gap-1.5">
      <VideoSourcePopover
        v-if="!compactRoomMode"
        :open="activePopover === 'video'"
        :upload-busy="props.uploadBusy"
        :quality-options="props.qualityOptions"
        :active-quality-id="props.activeQualityId"
        :quality-trigger-label="props.qualityTriggerLabel"
        @toggle="togglePopover('video')"
        @close="activePopover = null"
        @sources-loaded="onlineSources = $event"
        @select-quality="emit('select-quality', $event)"
        @open-video-url="emit('open-video-url')"
        @trigger-upload-video="emit('trigger-upload-video')"
        @trigger-syncplay-local="emit('trigger-syncplay-local')"
      />

      <!-- Direct secondary source buttons on xl+ (studio / room mode) -->
      <button
        v-if="!isSimpleChrome"
        type="button"
        title="Подключить видео по URL (HLS/MP4)"
        class="hidden items-center gap-1 rounded border border-hairline bg-elevated/90 px-2 py-1 text-xs text-ink-muted transition-colors hover:border-amber/50 hover:text-ink xl:flex"
        @click="emit('open-video-url')"
      >
        <Link2 class="h-3.5 w-3.5" />
        <span>URL</span>
      </button>

      <button
        v-if="!isSimpleChrome"
        type="button"
        :disabled="uploadBusy"
        title="Загрузить локальный видеофайл в проект"
        class="hidden items-center gap-1 rounded border border-hairline bg-elevated/90 px-2 py-1 text-xs text-ink-muted transition-colors hover:border-amber/50 hover:text-ink disabled:opacity-50 xl:flex"
        @click="emit('trigger-upload-video')"
      >
        <Upload class="h-3.5 w-3.5" />
        <span>{{ uploadBusy ? 'Анализ...' : 'Файл' }}</span>
      </button>

      <button
        v-if="!isSimpleChrome"
        type="button"
        title="Syncplay: открыть локальный файл для нулевого джиттера"
        class="hidden items-center gap-1 rounded border border-hairline bg-elevated/90 px-2 py-1 text-xs text-ink-muted transition-colors hover:border-teal/60 hover:text-teal xl:flex"
        @click="emit('trigger-syncplay-local')"
      >
        <HardDrive class="h-3.5 w-3.5" />
        <span>Syncplay</span>
      </button>

      <button
        v-if="!compactRoomMode && !isSimpleChrome"
        type="button"
        :title="mpvActive ? 'Остановить внешний mpv' : 'Открыть во внешнем mpv'"
        class="hidden items-center gap-1 rounded border px-2 py-1 text-xs transition-colors xl:flex"
        :class="
          mpvActive
            ? 'border-ready/60 bg-ready/15 text-ready'
            : 'border-hairline bg-elevated/90 text-ink-muted hover:border-border-strong hover:text-ink'
        "
        @click="emit('toggle-mpv')"
      >
        <ExternalLink class="h-3.5 w-3.5" />
        <span>mpv</span>
      </button>

      <button
        type="button"
        :title="transport.showSubtitles ? 'Скрыть субтитры (S)' : 'Показать субтитры (S)'"
        :aria-label="transport.showSubtitles ? 'Скрыть субтитры' : 'Показать субтитры'"
        class="rounded border p-1.5 transition-colors"
        :class="
          transport.showSubtitles
            ? 'border-amber/50 bg-amber/15 text-amber'
            : 'border-hairline bg-elevated/90 text-ink-muted hover:text-ink'
        "
        @click="transport.showSubtitles = !transport.showSubtitles"
      >
        <Captions v-if="transport.showSubtitles" class="h-4 w-4" />
        <CaptionsOff v-else class="h-4 w-4" />
      </button>

      <SubtitleSourcePopover
        v-if="!compactRoomMode"
        :open="activePopover === 'subtitles'"
        @toggle="togglePopover('subtitles')"
        @close="activePopover = null"
        @open-subtitle-styler="emit('open-subtitle-styler')"
      />

      <button
        v-if="!compactRoomMode"
        type="button"
        title="Настроить шрифт, цвет и фон субтитров"
        aria-label="Настроить субтитры"
        class="flex items-center gap-1.5 rounded border border-hairline bg-elevated/90 px-2.5 py-1 text-xs text-ink-muted transition-colors hover:border-amber/50 hover:text-ink"
        @click="emit('open-subtitle-styler')"
      >
        <SlidersHorizontal class="h-3.5 w-3.5 text-amber" />
        <span class="hidden lg:inline">Настроить титры</span>
      </button>

      <button
        v-if="!isSimpleChrome"
        type="button"
        title="Ритмо-лента (Rythmo-Band)"
        aria-label="Ритмо-лента"
        class="hidden rounded border px-1.5 py-1 transition-colors xl:block"
        :class="
          transport.showRythmo
            ? 'border-teal/60 bg-teal/15 text-teal'
            : 'border-hairline bg-elevated/90 text-ink-muted hover:text-ink'
        "
        @click="transport.showRythmo = !transport.showRythmo"
      >
        <Radio class="h-3.5 w-3.5" />
      </button>

      <!-- Compact secondary actions menu on < xl (studio / room mode) -->
      <div v-if="!isSimpleChrome" class="relative xl:hidden">
        <button
          type="button"
          title="Дополнительные источники и инструменты"
          aria-label="Дополнительные инструменты плеера"
          class="flex items-center gap-1 rounded border border-hairline bg-elevated/90 px-2 py-1 text-xs text-ink-muted transition-colors hover:border-border-strong hover:text-ink"
          @click="togglePopover('more')"
        >
          <MoreHorizontal class="h-3.5 w-3.5" />
          <span class="hidden sm:inline">Ещё</span>
        </button>

        <div
          v-if="activePopover === 'more'"
          class="absolute top-full right-0 z-50 mt-1.5 w-52 rounded-xl border border-border-strong bg-surface/98 p-1.5 text-xs shadow-2xl backdrop-blur-md"
        >
          <button
            type="button"
            class="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-ink hover:bg-hover"
            @click="
              emit('open-video-url');
              activePopover = null;
            "
          >
            <Link2 class="h-3.5 w-3.5 text-amber" />
            <span>Подключить URL</span>
          </button>
          <button
            type="button"
            :disabled="uploadBusy"
            class="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-ink hover:bg-hover disabled:opacity-50"
            @click="
              emit('trigger-upload-video');
              activePopover = null;
            "
          >
            <Upload class="h-3.5 w-3.5 text-amber" />
            <span>{{ uploadBusy ? 'Анализ...' : 'Загрузить видеофайл' }}</span>
          </button>
          <button
            type="button"
            class="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-ink hover:bg-hover"
            @click="
              emit('trigger-syncplay-local');
              activePopover = null;
            "
          >
            <HardDrive class="h-3.5 w-3.5 text-teal" />
            <span>Syncplay (локальный)</span>
          </button>
          <button
            v-if="!compactRoomMode"
            type="button"
            class="flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left hover:bg-hover"
            :class="mpvActive ? 'text-ready' : 'text-ink'"
            @click="
              emit('toggle-mpv');
              activePopover = null;
            "
          >
            <span class="flex items-center gap-2">
              <ExternalLink class="h-3.5 w-3.5" />
              <span>{{ mpvActive ? 'Остановить mpv' : 'Открыть в mpv' }}</span>
            </span>
          </button>
          <button
            type="button"
            class="flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left hover:bg-hover"
            :class="transport.showRythmo ? 'text-teal' : 'text-ink'"
            @click="
              transport.showRythmo = !transport.showRythmo;
              activePopover = null;
            "
          >
            <span class="flex items-center gap-2">
              <Radio class="h-3.5 w-3.5" />
              <span>Ритмо-лента</span>
            </span>
            <span class="text-xs">{{ transport.showRythmo ? 'ВКЛ' : 'ВЫКЛ' }}</span>
          </button>
        </div>
      </div>

      <!-- Clear labeled mode switcher: Simplified vs Montage -->
      <div
        v-if="!compactRoomMode"
        class="flex items-center overflow-hidden rounded border border-hairline bg-elevated/90 text-xs"
      >
        <button
          type="button"
          title="Упрощённый плеер без лишних панелей"
          aria-label="Упрощённый режим"
          class="px-2.5 py-1 font-semibold transition-colors"
          :class="layoutPreset === 'simple' ? 'bg-amber text-canvas' : 'text-ink-muted hover:text-ink'"
          @click="emit('update:layoutPreset', 'simple')"
        >
          Простой
        </button>
        <button
          type="button"
          title="Полный студийный режим (сценарий, инспектор, таймлайн, Syncplay, mpv)"
          aria-label="Режим монтажа"
          class="flex items-center gap-1 border-l border-hairline px-2.5 py-1 font-semibold transition-colors"
          :class="layoutPreset === 'montage' ? 'bg-amber text-canvas' : 'text-ink-muted hover:text-ink'"
          @click="emit('update:layoutPreset', 'montage')"
        >
          <Columns2 class="h-3.5 w-3.5" />
          <span>Монтаж</span>
        </button>
      </div>

      <!-- Cinema / Fullscreen button -->
      <button
        v-if="!compactRoomMode"
        type="button"
        :title="layoutPreset === 'watch' ? 'Выйти из кинорежима' : 'Кинорежим (во весь экран)'"
        aria-label="Режим Кино"
        class="rounded border p-1.5 transition-colors"
        :class="
          layoutPreset === 'watch'
            ? 'border-amber bg-amber text-canvas'
            : 'border-hairline bg-elevated/90 text-ink-muted hover:text-ink'
        "
        @click="emit('toggle-cinema')"
      >
        <Maximize2 class="h-3.5 w-3.5" />
      </button>
    </div>
  </div>
</template>
