<script setup lang="ts">
import { computed, ref } from 'vue';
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
  Maximize2,
  MonitorPlay,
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
import OnlineSourcesModal, { streamCleanBadge } from './OnlineSourcesModal.vue';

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

const onlineMenuOpen = ref(false);
const onlineSources = ref<OnlineVideoSource[]>([]);
const moreMenuOpen = ref(false);
const moreBtnRef = ref<HTMLElement | null>(null);
const morePanelRef = ref<HTMLElement | null>(null);

useDismissible(moreMenuOpen, [moreBtnRef, morePanelRef], () => {
  moreMenuOpen.value = false;
});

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
  () => rawSources.value.find((src) => src.stream_url === projectStore.activeVideoUrl) || null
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
    class="flex shrink-0 flex-wrap items-center justify-between gap-1.5 border-b border-hairline bg-canvas px-2.5 py-1.5 text-xs sm:gap-2 sm:px-3"
  >
    <!-- Left: episode switcher, source status & picker -->
    <div class="flex min-w-0 items-center gap-1.5 sm:gap-2">
      <EpisodeSwitcher v-if="showEpisodeSwitcher" />

      <div
        :title="sourceBadge"
        class="flex min-w-0 items-center gap-1.5 rounded border border-hairline bg-elevated px-2 py-0.5 text-[11px] text-ink"
      >
        <Film class="h-3.5 w-3.5 shrink-0 text-amber" />
        <span class="max-w-[120px] truncate sm:max-w-[200px]">{{ sourceBadge }}</span>
      </div>

      <span
        v-if="videoSourceSite"
        :title="`Видео взято с источника: ${videoSourceSite}`"
        class="hidden shrink-0 rounded border border-amber/35 bg-amber/10 px-1.5 py-0.5 font-mono-tabular text-[10px] font-semibold text-amber sm:inline-block"
      >
        Источник: {{ videoSourceSite }}
      </span>

      <span
        v-if="activeOnlineSource"
        class="hidden rounded border px-1.5 py-0.5 font-mono-tabular text-[10px] font-semibold md:inline-block"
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
          class="max-w-[110px] truncate rounded border border-hairline bg-elevated px-1.5 py-0.5 text-[11px] text-ink-muted sm:max-w-none"
          @change="emit('select-audio-stream', Number(($event.target as HTMLSelectElement).value))"
        >
          <option v-for="st in audioStreams" :key="st.index" :value="st.index">
            Звук #{{ st.index + 1 }} ({{ st.language || st.codec_name || 'trk' }})
          </option>
        </select>
      </div>
    </div>

    <!-- Right: online/local video controls & monitor modes -->
    <div class="flex items-center gap-1 sm:gap-1.5">
      <button
        v-if="!compactRoomMode"
        type="button"
        class="flex items-center gap-1 rounded border border-border-strong bg-elevated px-2 py-1 text-[11px] text-ink transition-colors hover:border-amber/60 hover:bg-hover"
        @click="onlineMenuOpen = !onlineMenuOpen"
      >
        <Globe class="h-3.5 w-3.5 text-amber" />
        <span class="hidden sm:inline">Онлайн-потоки</span>
        <span class="sm:hidden">Потоки</span>
        <ChevronDown class="h-3 w-3 text-ink-muted" />
      </button>

      <!-- Direct secondary source buttons on xl+ -->
      <button
        type="button"
        title="Подключить видео по URL (HLS/MP4)"
        class="hidden items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted transition-colors hover:border-amber/50 hover:text-ink xl:flex"
        @click="emit('open-video-url')"
      >
        <Link2 class="h-3.5 w-3.5" />
        <span>URL</span>
      </button>

      <button
        type="button"
        :disabled="uploadBusy"
        title="Загрузить локальный видеофайл в проект"
        class="hidden items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted transition-colors hover:border-amber/50 hover:text-ink disabled:opacity-50 xl:flex"
        @click="emit('trigger-upload-video')"
      >
        <Upload class="h-3.5 w-3.5" />
        <span>{{ uploadBusy ? 'Анализ...' : 'Файл' }}</span>
      </button>

      <button
        type="button"
        title="Syncplay: открыть локальный файл для нулевого джиттера"
        class="hidden items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted transition-colors hover:border-teal/60 hover:text-teal xl:flex"
        @click="emit('trigger-syncplay-local')"
      >
        <HardDrive class="h-3.5 w-3.5" />
        <span>Syncplay</span>
      </button>

      <button
        v-if="!compactRoomMode"
        type="button"
        :title="mpvActive ? 'Остановить внешний mpv' : 'Открыть во внешнем mpv'"
        class="hidden items-center gap-1 rounded border px-2 py-1 text-[11px] transition-colors xl:flex"
        :class="
          mpvActive
            ? 'border-ready/60 bg-ready/15 text-ready'
            : 'border-hairline bg-elevated text-ink-muted hover:border-border-strong hover:text-ink'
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
        class="rounded border p-1 transition-colors sm:px-1.5"
        :class="
          transport.showSubtitles
            ? 'border-amber/50 bg-amber/15 text-amber'
            : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
        "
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
        class="hidden rounded border px-1.5 py-1 transition-colors xl:block"
        :class="
          transport.showRythmo
            ? 'border-teal/60 bg-teal/15 text-teal'
            : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
        "
        @click="transport.showRythmo = !transport.showRythmo"
      >
        <Radio class="h-3.5 w-3.5" />
      </button>

      <!-- Compact secondary actions menu on < xl -->
      <div class="relative xl:hidden">
        <button
          ref="moreBtnRef"
          type="button"
          title="Дополнительные источники и инструменты"
          aria-label="Дополнительные инструменты плеера"
          class="flex items-center gap-1 rounded border border-hairline bg-elevated p-1 text-[11px] text-ink-muted transition-colors hover:border-border-strong hover:text-ink sm:px-2"
          @click="moreMenuOpen = !moreMenuOpen"
        >
          <MoreHorizontal class="h-3.5 w-3.5" />
          <span class="hidden sm:inline">Ещё</span>
        </button>

        <div
          v-if="moreMenuOpen"
          ref="morePanelRef"
          class="absolute top-full right-0 z-40 mt-1.5 w-52 rounded-xl border border-border-strong bg-surface p-1.5 text-xs shadow-2xl"
        >
          <button
            type="button"
            class="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-ink hover:bg-hover"
            @click="
              emit('open-video-url');
              moreMenuOpen = false;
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
              moreMenuOpen = false;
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
              moreMenuOpen = false;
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
              moreMenuOpen = false;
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
              moreMenuOpen = false;
            "
          >
            <span class="flex items-center gap-2">
              <Radio class="h-3.5 w-3.5" />
              <span>Ритмо-лента</span>
            </span>
            <span class="text-[10px]">{{ transport.showRythmo ? 'ВКЛ' : 'ВЫКЛ' }}</span>
          </button>
        </div>
      </div>

      <!-- Mobile cinema button (< md) -->
      <button
        v-if="!compactRoomMode"
        type="button"
        :title="layoutPreset === 'watch' ? 'Выйти из кинорежима' : 'Кинорежим (во весь экран)'"
        aria-label="Режим Кино"
        class="rounded border p-1 transition-colors md:hidden"
        :class="
          layoutPreset === 'watch'
            ? 'border-amber bg-amber text-canvas'
            : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
        "
        @click="emit('toggle-cinema')"
      >
        <Maximize2 class="h-3.5 w-3.5" />
      </button>

      <!-- Layout mode selector (only in full Studio editor, md+) -->
      <div
        v-if="!compactRoomMode"
        class="hidden items-center overflow-hidden rounded border border-hairline bg-elevated md:flex"
      >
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

    <OnlineSourcesModal
      :open="onlineMenuOpen"
      @close="onlineMenuOpen = false"
      @sources-loaded="onlineSources = $event"
    />
  </div>
</template>
