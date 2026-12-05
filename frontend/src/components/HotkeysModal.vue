<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue';
import { Keyboard, X } from '@lucide/vue';

const props = defineProps<{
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

function onKeyDown(e: KeyboardEvent): void {
  if (props.open && e.key === 'Escape') {
    emit('close');
  }
}

onMounted(() => window.addEventListener('keydown', onKeyDown));
onBeforeUnmount(() => window.removeEventListener('keydown', onKeyDown));
</script>

<template>
  <div
    v-if="open"
    class="fixed inset-0 z-50 flex items-center justify-center bg-canvas/80 p-4"
    @click.self="emit('close')"
  >
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="hotkeys-modal-title"
      class="w-full max-w-md rounded-lg border border-border-strong bg-surface shadow-2xl"
    >
      <div class="flex items-center justify-between border-b border-hairline px-4 py-3">
        <div class="flex items-center gap-2">
          <Keyboard class="h-4 w-4 shrink-0 text-amber" />
          <h2 id="hotkeys-modal-title" class="font-display text-sm font-bold text-ink">
            Горячие клавиши студии
          </h2>
        </div>
        <button
          type="button"
          aria-label="Закрыть справку по клавишам"
          class="rounded p-1 text-ink-subtle hover:bg-hover hover:text-ink"
          @click="emit('close')"
        >
          <X class="h-4 w-4" />
        </button>
      </div>

      <div v-if="!shortcuts.length" class="empty-state p-4 text-xs text-ink-muted">
        Список горячих клавиш пуст.
      </div>
      <div v-else class="divide-y divide-hairline px-4 py-2 text-xs">
        <div v-for="item in shortcuts" :key="item.keys" class="flex items-center justify-between gap-3 py-2.5">
          <span class="text-ink-muted">{{ item.desc }}</span>
          <kbd class="font-mono-tabular shrink-0 rounded border border-border-strong bg-elevated px-2 py-0.5 text-[11px] font-semibold text-amber">
            {{ item.keys }}
          </kbd>
        </div>
      </div>
    </div>
  </div>
</template>
