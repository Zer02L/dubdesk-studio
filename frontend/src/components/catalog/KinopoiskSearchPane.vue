<script setup lang="ts">
import { Film, Loader2, Search, Sparkles, X } from '@lucide/vue';
import type { KPMirrorItem, ProviderStatus } from '../../api/client';

const props = defineProps<{
  query: string;
  mirrors: string[];
  loading: boolean;
  items: KPMirrorItem[];
  statuses: ProviderStatus[];
  selectedId: string;
}>();

const emit = defineEmits<{
  (e: 'update:query', val: string): void;
  (e: 'search'): void;
  (e: 'select', item: KPMirrorItem): void;
}>();

function mirrorLabel(item: KPMirrorItem): string {
  return item.mirror || item.url || 'Зеркала Кинопоиска';
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col bg-surface text-xs">
    <div class="shrink-0 space-y-2 border-b border-hairline bg-canvas p-3">
      <form class="flex gap-1.5" @submit.prevent="emit('search')">
        <div class="relative flex-1">
          <Search class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-ink-subtle" />
          <input
            :value="props.query"
            type="text"
            aria-label="Поиск на зеркалах Кинопоиска"
            placeholder="Название, Kinopoisk ID или ссылка на фильм..."
            class="w-full rounded border border-hairline bg-elevated py-1.5 pr-7 pl-8 text-xs text-ink placeholder:text-ink-subtle"
            @input="emit('update:query', ($event.target as HTMLInputElement).value)"
          />
          <button
            v-if="props.query"
            type="button"
            aria-label="Очистить поиск"
            class="absolute top-1/2 right-1.5 -translate-y-1/2 rounded p-0.5 text-ink-subtle hover:text-ink"
            @click="
              emit('update:query', '');
              emit('search');
            "
          >
            <X class="h-3.5 w-3.5" />
          </button>
        </div>
        <button
          type="submit"
          :disabled="props.loading"
          class="rounded bg-amber px-3 py-1.5 font-bold text-canvas hover:bg-amber/90 disabled:opacity-50"
        >
          {{ props.loading ? '...' : 'Найти' }}
        </button>
      </form>

      <div class="flex flex-wrap items-center gap-1 text-[10px]">
        <span class="text-ink-subtle">Зеркала:</span>
        <span
          v-for="host in props.mirrors"
          :key="host"
          class="rounded border border-hairline bg-elevated px-1.5 py-0.5 font-mono text-ink-muted"
        >
          {{ host }}
        </span>
      </div>
      <div v-if="props.statuses.length" class="flex flex-wrap gap-1">
        <span
          v-for="st in props.statuses"
          :key="st.provider"
          class="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10px]"
          :class="st.ok ? 'bg-teal/15 text-teal' : 'bg-amber/15 text-amber'"
          :title="st.error || `${st.latency_ms} мс`"
        >
          {{ st.provider }}{{ st.count ? ` · ${st.count}` : '' }}
        </span>
      </div>
    </div>

    <div class="min-h-0 flex-1 space-y-1.5 overflow-y-auto p-2">
      <div v-if="props.loading" class="flex items-center justify-center gap-2 py-10 text-ink-muted">
        <Loader2 class="h-4 w-4 animate-spin text-amber" />
        <span>Поиск по зеркалам Кинопоиска…</span>
      </div>

      <div v-else-if="props.items.length === 0" class="px-3 py-8 text-center text-ink-muted">
        <Sparkles class="mx-auto mb-2 h-6 w-6 text-amber/70" />
        <div class="font-medium text-ink">Введите название или Kinopoisk ID</div>
        <div class="mt-1 text-[11px] text-ink-subtle">
          Результаты собираются с kinokino.win, ggpoisk, kinopoisk.cx и kinopoisk.vip. Доступны потоки без хардсаба с
          оригинальной дорожкой и отдельные файлы субтитров.
        </div>
      </div>

      <button
        v-for="item in props.items"
        :key="item.id || item.title"
        type="button"
        class="w-full rounded-lg border p-2.5 text-left transition-colors"
        :class="
          props.selectedId === (item.id || item.title)
            ? 'border-amber bg-amber/10'
            : 'border-hairline bg-elevated/60 hover:border-border-strong hover:bg-hover'
        "
        @click="emit('select', item)"
      >
        <div class="flex items-start gap-2">
          <img
            v-if="item.poster"
            :src="item.poster"
            :alt="item.title"
            class="h-12 w-8 shrink-0 rounded object-cover"
            loading="lazy"
          />
          <div class="min-w-0 flex-1">
            <div class="line-clamp-2 font-medium leading-snug text-ink">{{ item.title }}</div>
            <div class="mt-1 flex flex-wrap items-center gap-1.5 text-[10px]">
              <span v-if="item.year" class="text-ink-muted">{{ item.year }}</span>
              <span class="rounded bg-surface px-1.5 py-0.5 text-ink-muted">
                {{ item.type === 'series' ? 'Сериал' : 'Фильм' }}
              </span>
              <span v-if="item.score" class="font-semibold text-amber">★ {{ item.score }}</span>
              <span class="ml-auto inline-flex items-center gap-1 text-ink-subtle">
                <Film class="h-3 w-3" />
                {{ mirrorLabel(item) }}
              </span>
            </div>
          </div>
        </div>
      </button>
    </div>
  </div>
</template>
