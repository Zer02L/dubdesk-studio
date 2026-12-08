<script setup lang="ts">
import { Keyboard } from '@lucide/vue';
import BaseModal from './ui/BaseModal.vue';

defineProps<{
  open: boolean;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
}>();

const shortcuts = [
  { keys: 'Space / K', desc: 'Воспроизведение / Пауза' },
  { keys: 'J / L', desc: 'Перемотка на -2 с / +2 с' },
  { keys: '← / →', desc: 'Шаг ±100 мс (Shift: ±1 с)' },
  { keys: '[ / ]', desc: 'Предыдущая / следующая реплика' },
  { keys: 'N / D', desc: 'Новая / дубликат реплики' },
  { keys: 'M / S / R', desc: 'Звук / Субтитры / Цикл реплики' },
  { keys: 'Alt + 1..5', desc: 'Шаги: 1 Каталог · 2 Роли · 3 Плеер · 4 Комната · 5 DAW' },
  { keys: 'Ctrl + Enter', desc: 'Сохранить реплику в инспекторе' },
  { keys: 'Ctrl + Колесо', desc: 'Масштаб таймлайна' },
  { keys: '?', desc: 'Открыть / закрыть эту справку' },
];
</script>

<template>
  <BaseModal
    :open="open"
    title="Горячие клавиши студии"
    max-width="md"
    close-label="Закрыть справку по клавишам"
    body-class="px-4 py-2"
    @close="emit('close')"
  >
    <template #icon>
      <Keyboard class="h-4 w-4 shrink-0 text-amber" />
    </template>

    <div v-if="!shortcuts.length" class="empty-state py-4 text-xs text-ink-muted">Список горячих клавиш пуст.</div>
    <div v-else class="divide-y divide-hairline text-xs">
      <div v-for="item in shortcuts" :key="item.keys" class="flex items-center justify-between gap-3 py-2.5">
        <span class="text-ink-muted">{{ item.desc }}</span>
        <kbd
          class="font-mono-tabular shrink-0 rounded border border-border-strong bg-elevated px-2 py-0.5 text-[11px] font-semibold text-amber"
        >
          {{ item.keys }}
        </kbd>
      </div>
    </div>
  </BaseModal>
</template>
