<script setup lang="ts">
import { CheckCircle2, RefreshCw } from '@lucide/vue';
import { proxiedImageUrl, type CatalogDetails } from '../../api/client';
import { formatCharacterRole, GENDER_META } from '../../utils/studioConstants';

defineProps<{
  characters: CatalogDetails['characters'];
  pulling: boolean;
}>();

const emit = defineEmits<{
  (e: 'pull'): void;
  (e: 'import-all'): void;
}>();
</script>

<template>
  <div class="space-y-3">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <span class="text-ink-muted">Найдено персонажей с профилем пола и псевдонимами: {{ characters.length }}</span>
      <div class="flex flex-wrap items-center gap-1.5">
        <button
          type="button"
          :disabled="pulling"
          class="flex items-center gap-1.5 rounded border border-hairline bg-elevated px-2.5 py-1.5 font-semibold text-ink hover:border-amber/60 disabled:opacity-50"
          @click="emit('pull')"
        >
          <RefreshCw class="h-3.5 w-3.5 text-amber" :class="pulling ? 'animate-spin' : ''" />
          <span>{{ pulling ? 'Поиск...' : 'Подтянуть из баз' }}</span>
        </button>
        <button
          type="button"
          :disabled="characters.length === 0"
          class="flex items-center gap-1.5 rounded bg-teal px-3 py-1.5 font-bold text-canvas hover:opacity-90 disabled:opacity-40"
          @click="emit('import-all')"
        >
          <CheckCircle2 class="h-3.5 w-3.5" />
          <span>Импортировать и перейти к ролям</span>
        </button>
      </div>
    </div>

    <div
      v-if="characters.length === 0"
      class="rounded-lg border border-dashed border-hairline p-8 text-center text-ink-muted"
    >
      Персонажи для этого тайтла пока не найдены в базах. Вы можете добавить роли вручную на шаге «Роли» или
      импортировать их из файла субтитров.
    </div>

    <div v-else class="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
      <div
        v-for="ch in characters"
        :key="ch.id"
        class="flex items-center gap-2.5 rounded-lg border border-hairline bg-surface p-2.5"
      >
        <img
          v-if="ch.avatar"
          :src="proxiedImageUrl(ch.avatar)"
          :alt="ch.name"
          loading="lazy"
          decoding="async"
          class="h-10 w-10 shrink-0 rounded object-cover"
        />
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-1.5">
            <span class="truncate font-semibold text-ink">{{ ch.name }}</span>
            <span
              v-if="ch.gender && GENDER_META[ch.gender]"
              class="rounded border px-1 py-0.2 text-[9px] font-bold"
              :class="GENDER_META[ch.gender].cls"
            >
              {{ GENDER_META[ch.gender].short }}
            </span>
          </div>
          <p class="truncate text-[10px] text-ink-muted">
            {{ formatCharacterRole(ch.role) }}
            {{ (ch.aliases || []).length ? `· ${(ch.aliases || []).slice(0, 2).join(', ')}` : '' }}
          </p>
        </div>
      </div>
    </div>
  </div>
</template>
