<script setup lang="ts">
import { HardDrive, Loader2, Search, ShieldCheck, Sparkles, X } from '@lucide/vue';
import type { TorrentSearchItem } from '../../stores/catalog';

const props = defineProps<{
  query: string;
  filter: 'raw' | 'clean_web' | 'all';
  trustedOnly: boolean;
  loading: boolean;
  items: TorrentSearchItem[];
  torrserveAvailable: boolean;
  selectedHash: string | null;
}>();

const emit = defineEmits<{
  (e: 'update:query', val: string): void;
  (e: 'update:filter', val: 'raw' | 'clean_web' | 'all'): void;
  (e: 'update:trustedOnly', val: boolean): void;
  (e: 'search'): void;
  (e: 'select', item: TorrentSearchItem): void;
}>();

const filterTabs: Array<{ id: 'raw' | 'clean_web' | 'all'; label: string }> = [
  { id: 'raw', label: 'Только Raw' },
  { id: 'clean_web', label: 'Чистые WEB-DL' },
  { id: 'all', label: 'Все на Nyaa' },
];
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
            aria-label="Поиск аниме на Nyaa.si"
            placeholder="Например: Sousou no Frieren или Frieren 03..."
            class="w-full rounded border border-hairline bg-elevated py-1.5 pr-7 pl-8 text-xs text-ink placeholder:text-ink-subtle"
            @input="emit('update:query', ($event.target as HTMLInputElement).value)"
          />
          <button
            v-if="props.query"
            type="button"
            aria-label="Очистить поиск торрентов"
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
          :disabled="props.loading || !props.query.trim()"
          class="rounded bg-amber px-3 py-1.5 font-bold text-canvas hover:bg-amber/90 disabled:opacity-50"
        >
          {{ props.loading ? '...' : 'Найти' }}
        </button>
      </form>

      <div class="grid grid-cols-3 gap-1">
        <button
          v-for="tab in filterTabs"
          :key="tab.id"
          type="button"
          class="rounded border py-1 text-[11px] font-medium transition-colors"
          :class="
            props.filter === tab.id
              ? 'border-amber bg-amber/20 font-semibold text-amber'
              : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
          "
          @click="
            emit('update:filter', tab.id);
            emit('search');
          "
        >
          {{ tab.label }}
        </button>
      </div>

      <div class="flex items-center justify-between gap-2 text-[10px]">
        <span
          class="inline-flex items-center gap-1 rounded border px-1.5 py-0.5 font-medium"
          :class="
            props.torrserveAvailable ? 'border-teal/40 bg-teal/15 text-teal' : 'border-amber/40 bg-amber/10 text-amber'
          "
        >
          <HardDrive class="h-3 w-3" />
          {{ props.torrserveAvailable ? 'TorrServe онлайн' : 'TorrServe офлайн' }}
        </span>
        <label class="inline-flex cursor-pointer items-center gap-1 text-ink-muted hover:text-ink">
          <input
            type="checkbox"
            :checked="props.trustedOnly"
            class="accent-teal"
            @change="
              emit('update:trustedOnly', ($event.target as HTMLInputElement).checked);
              emit('search');
            "
          />
          <ShieldCheck class="h-3 w-3 text-teal" />
          <span>Только Trusted</span>
        </label>
      </div>
    </div>

    <div class="min-h-0 flex-1 overflow-y-auto p-2 space-y-1.5">
      <div v-if="props.loading" class="flex items-center justify-center gap-2 py-10 text-ink-muted">
        <Loader2 class="h-4 w-4 animate-spin text-amber" />
        <span>Поиск раздач на Nyaa.si...</span>
      </div>

      <div v-else-if="props.items.length === 0" class="px-3 py-8 text-center text-ink-muted">
        <Sparkles class="mx-auto mb-2 h-6 w-6 text-amber/70" />
        <div class="font-medium text-ink">Введите название аниме (EN или Romaji)</div>
        <div class="mt-1 text-[11px] text-ink-subtle">
          Вкладка «Только Raw» ищет чистые исходники без субтитров. «Чистые WEB-DL» добавляет релизы без хардсаба
          (SubsPlease, Erai-raws, VARYG).
        </div>
      </div>

      <button
        v-for="item in props.items"
        :key="item.info_hash"
        type="button"
        class="w-full rounded-lg border p-2.5 text-left transition-colors"
        :class="
          props.selectedHash === item.info_hash
            ? 'border-amber bg-amber/10'
            : 'border-hairline bg-elevated/60 hover:border-border-strong hover:bg-hover'
        "
        @click="emit('select', item)"
      >
        <div class="line-clamp-2 font-medium leading-snug text-ink">{{ item.title }}</div>
        <div class="mt-1.5 flex flex-wrap items-center gap-1.5 text-[10px]">
          <span
            v-if="item.trusted"
            class="inline-flex items-center gap-0.5 rounded bg-teal/20 px-1.5 py-0.5 font-semibold text-teal"
          >
            <ShieldCheck class="h-2.5 w-2.5" />
            Trusted
          </span>
          <span v-if="item.category === 'raw'" class="rounded bg-teal/15 px-1.5 py-0.5 font-semibold text-teal">
            RAW · без субт.
          </span>
          <span
            v-else-if="item.category === 'clean_web'"
            class="rounded bg-cobalt/15 px-1.5 py-0.5 font-semibold text-cobalt"
          >
            WEB-DL · без хардсаба
          </span>
          <span class="rounded bg-surface px-1.5 py-0.5 font-mono text-ink-muted">
            {{ item.quality }}
          </span>
          <span class="rounded bg-surface px-1.5 py-0.5 text-amber font-semibold"> ▲ {{ item.seeders }} сид. </span>
          <span v-if="item.source_tracker" class="rounded bg-surface px-1.5 py-0.5 text-ink-subtle">
            {{ item.source_tracker }}
          </span>
          <span class="ml-auto text-ink-subtle">{{ item.size }}</span>
        </div>
      </button>
    </div>
  </div>
</template>
