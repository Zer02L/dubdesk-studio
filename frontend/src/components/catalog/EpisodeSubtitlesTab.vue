<script setup lang="ts">
import { Download, Loader2, Sparkles } from '@lucide/vue';
import type { ProviderStatus, SubtitleTrack } from '../../api/client';

defineProps<{
  subtitles: SubtitleTrack[];
  statuses: ProviderStatus[];
  loading: boolean;
  importing: boolean;
  selectionTag: string;
}>();

const emit = defineEmits<{
  (e: 'auto-import'): void;
  (e: 'reload'): void;
  (e: 'import-track', url: string, asSecondary: boolean): void;
}>();
</script>

<template>
  <div class="space-y-3">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          :disabled="importing"
          class="flex items-center gap-1.5 rounded bg-amber px-3.5 py-1.5 font-bold text-canvas hover:bg-amber/90 disabled:opacity-50"
          @click="emit('auto-import')"
        >
          <Sparkles class="h-3.5 w-3.5" />
          <span>{{ importing ? 'Импорт...' : 'Авто-импорт лучших RU + EN' }}</span>
        </button>
        <button
          type="button"
          :disabled="loading"
          class="rounded border border-hairline bg-surface px-3 py-1.5 text-ink hover:border-amber/60"
          @click="emit('reload')"
        >
          {{ loading ? 'Поиск...' : 'Обновить список' }}
        </button>
      </div>

      <div class="flex flex-wrap gap-1">
        <span
          v-for="st in statuses"
          :key="st.provider"
          class="rounded border border-hairline bg-surface px-1.5 py-0.5 font-mono-tabular text-[9px] text-ink-muted"
        >
          {{ st.provider }}: {{ st.count }}
        </span>
      </div>
    </div>

    <div v-if="loading" class="flex items-center justify-center gap-2 py-10 text-ink-muted">
      <Loader2 class="h-4 w-4 animate-spin text-amber" />
      <span>Поиск на Anime365, AniSub.tv, OpenSubtitles, SubtitleCat...</span>
    </div>
    <div
      v-else-if="subtitles.length === 0"
      class="rounded-lg border border-dashed border-hairline p-8 text-center text-ink-muted"
    >
      Внешние субтитры для {{ selectionTag }} не найдены.
    </div>
    <div v-else class="space-y-1.5">
      <div
        v-for="sub in subtitles"
        :key="sub.id"
        class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-hairline bg-surface px-3 py-2"
      >
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-1.5">
            <span
              class="rounded px-1.5 py-0.2 font-mono-tabular text-[10px] font-bold uppercase"
              :class="sub.lang === 'ru' ? 'bg-teal/20 text-teal' : 'bg-cobalt/20 text-cobalt'"
            >
              {{ sub.lang }}
            </span>
            <span class="truncate font-semibold text-ink">{{ sub.filename }}</span>
          </div>
          <p class="mt-0.5 text-[10px] text-ink-muted">{{ sub.source }}</p>
        </div>

        <div class="flex shrink-0 items-center gap-1.5">
          <button
            type="button"
            :disabled="importing"
            class="flex items-center gap-1 rounded bg-amber/20 px-2.5 py-1 text-[11px] font-semibold text-amber hover:bg-amber/30"
            @click="emit('import-track', sub.url, false)"
          >
            <Download class="h-3 w-3" />
            <span>Основной</span>
          </button>
          <button
            type="button"
            :disabled="importing"
            class="rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted hover:text-ink"
            @click="emit('import-track', sub.url, true)"
          >
            + 2-й яз
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
