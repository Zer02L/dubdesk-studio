<script setup lang="ts">
import { computed } from 'vue';
import { Loader2, Play, ShieldCheck } from '@lucide/vue';
import type { OnlineVideoSource, ProviderStatus } from '../../api/client';
import { formatVideoSourceSite, isPriorityVideoSource, streamAvailabilityBadge } from '../../utils/studioConstants';

const props = defineProps<{
  videos: OnlineVideoSource[];
  statuses: ProviderStatus[];
  loading: boolean;
  checkingAvailability?: boolean;
  onlyNoSubtitles: boolean;
  selectionTag: string;
}>();

const emit = defineEmits<{
  (e: 'update:onlyNoSubtitles', val: boolean): void;
  (e: 'reload'): void;
  (e: 'check-availability'): void;
  (e: 'open-torrents'): void;
  (e: 'play-video', src: OnlineVideoSource): void;
}>();

const availableCount = computed(() => props.videos.filter((v) => v.availability === 'available').length);
const unavailableCount = computed(() => props.videos.filter((v) => v.availability === 'unavailable').length);

function streamBadgeMeta(src: OnlineVideoSource): { label: string; cls: string } {
  if (src.is_original_audio) {
    if (!src.subtitle_mode || src.subtitle_mode === 'none') {
      return { label: 'Оригинал · Без субтитров', cls: 'bg-teal/15 text-teal' };
    }
    if (src.subtitle_mode === 'ru') {
      return { label: 'Оригинал · Вшитые RU сабы', cls: 'bg-amber/15 text-amber' };
    }
    return { label: `Оригинал · Вшитые ${src.subtitle_mode.toUpperCase()} сабы`, cls: 'bg-cobalt/15 text-cobalt' };
  }
  if (src.has_russian_dub) {
    return { label: 'RU Озвучка', cls: 'bg-rose/15 text-rose' };
  }
  return { label: src.audio_label || 'Поток', cls: 'bg-elevated text-ink-muted' };
}
</script>

<template>
  <div class="space-y-3">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex flex-wrap items-center gap-2">
        <label
          class="flex cursor-pointer items-center gap-1.5 rounded border border-hairline bg-surface px-2.5 py-1 text-ink"
        >
          <input
            type="checkbox"
            :checked="onlyNoSubtitles"
            class="accent-teal"
            @change="emit('update:onlyNoSubtitles', ($event.target as HTMLInputElement).checked)"
          />
          <span>Только без вшитых субтитров</span>
        </label>
        <button
          type="button"
          :disabled="loading"
          class="rounded bg-amber px-3 py-1 font-bold text-canvas hover:bg-amber/90"
          @click="emit('reload')"
        >
          {{ loading ? 'Поиск...' : 'Искать потоки' }}
        </button>
        <button
          v-if="videos.length > 0"
          type="button"
          :disabled="loading || checkingAvailability"
          class="inline-flex items-center gap-1 rounded border border-hairline bg-surface px-2.5 py-1 font-medium text-ink hover:border-ready/60 disabled:opacity-50"
          @click="emit('check-availability')"
        >
          <Loader2 v-if="checkingAvailability" class="h-3 w-3 animate-spin text-ready" />
          <ShieldCheck v-else class="h-3 w-3 text-ready" />
          <span>{{ checkingAvailability ? 'Проверка...' : 'Проверить' }}</span>
        </button>
        <span
          v-if="videos.length > 0"
          class="rounded border border-hairline bg-canvas px-2 py-1 font-mono-tabular text-[10px] text-ink-muted"
        >
          Доступно: <strong class="text-ready">{{ availableCount }}</strong> / {{ videos.length
          }}<template v-if="unavailableCount > 0">
            · Недоступно: <strong class="text-record">{{ unavailableCount }}</strong></template
          >
        </span>
        <button
          type="button"
          class="rounded border border-border-strong bg-surface px-2.5 py-1 font-medium text-ink-muted hover:text-ink"
          @click="emit('open-torrents')"
        >
          Найти вручную на Nyaa →
        </button>
      </div>

      <div class="flex flex-wrap gap-1">
        <span
          v-for="st in statuses"
          :key="st.provider"
          class="rounded border px-1.5 py-0.5 font-mono-tabular text-[9px]"
          :class="
            isPriorityVideoSource(st.provider) && st.count > 0
              ? 'border-teal/40 bg-teal/10 font-semibold text-teal'
              : 'border-hairline bg-surface text-ink-muted'
          "
        >
          {{ formatVideoSourceSite(st.provider) }}: {{ st.count }}
        </span>
      </div>
    </div>

    <div v-if="loading" class="flex items-center justify-center gap-2 py-10 text-ink-muted">
      <Loader2 class="h-4 w-4 animate-spin text-amber" />
      <span>Поиск на ru.yummyani.me, yummyanime.tv, nyaa.si, anisub.tv, jutsu.tv (оригинал ≥720p)...</span>
    </div>
    <div
      v-else-if="videos.length === 0"
      class="rounded-lg border border-dashed border-hairline p-8 text-center text-ink-muted"
    >
      Потоки для {{ selectionTag }} по выбранным фильтрам не найдены.
    </div>
    <div v-else class="space-y-2">
      <div
        v-for="src in videos"
        :key="src.id"
        class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-hairline bg-surface p-3 hover:border-amber/50"
        :class="src.availability === 'unavailable' ? 'opacity-65' : ''"
      >
        <div class="min-w-0 flex-1 space-y-1">
          <div class="flex flex-wrap items-center gap-1.5">
            <span
              class="inline-flex items-center gap-1 rounded border px-1.5 py-0.5 font-mono-tabular text-[10px] font-semibold"
              :class="streamAvailabilityBadge(src).cls"
              :title="streamAvailabilityBadge(src).title"
            >
              <span class="h-1.5 w-1.5 rounded-full" :class="streamAvailabilityBadge(src).dotCls" />
              {{ streamAvailabilityBadge(src).label }}
            </span>
            <span
              class="rounded border border-amber/35 bg-amber/10 px-1.5 py-0.5 font-mono-tabular text-[10px] font-bold text-amber"
            >
              Источник: {{ formatVideoSourceSite(src.provider, src.source_site, src.stream_url) }}
            </span>
            <span
              v-if="isPriorityVideoSource(src.provider, src.source_site)"
              class="rounded bg-teal/15 px-1.5 py-0.5 text-[10px] font-semibold text-teal"
              title="Источник по умолчанию (YummyAnime, оригинальная озвучка)"
            >
              По умолчанию
            </span>
            <span class="font-semibold text-ink">{{ src.source_label }}</span>
            <span class="rounded bg-amber/15 px-1.5 py-0.5 font-mono-tabular text-[10px] font-bold text-amber">
              {{ src.quality || src.stream_type.toUpperCase() }}
            </span>
            <span class="rounded px-1.5 py-0.5 text-[10px] font-semibold" :class="streamBadgeMeta(src).cls">
              {{ streamBadgeMeta(src).label }}
            </span>
            <span v-if="src.codec" class="rounded bg-elevated px-1.5 py-0.5 text-[10px] text-ink-muted">
              {{ src.codec }}
            </span>
          </div>
          <p class="truncate text-[11px] text-ink-muted">{{ src.title }}</p>
        </div>

        <button
          type="button"
          class="flex shrink-0 items-center gap-1.5 rounded bg-amber px-3 py-1.5 text-xs font-bold text-canvas hover:bg-amber/90"
          @click="emit('play-video', src)"
        >
          <Play class="h-3.5 w-3.5" />
          <span>В плеер</span>
        </button>
      </div>
    </div>
  </div>
</template>
