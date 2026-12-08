<script setup lang="ts">
import { ref } from 'vue';
import { Keyboard } from '@lucide/vue';
import { useDismissible } from '../../composables/useDismissible';

const open = ref(false);
const rootEl = ref<HTMLElement | null>(null);

useDismissible(open, [rootEl], () => {
  open.value = false;
});

const items = [
  { key: 'Space', desc: 'Пауза / Старт' },
  { key: 'J / K / L', desc: '-2с / Пауза / +2с' },
  { key: '← / →', desc: '±100мс (Shift: ±1с)' },
  { key: '[ / ]', desc: 'Пред. / След. реплика' },
  { key: 'N / D', desc: 'Новая / Дубликат реплики' },
  { key: 'R / S / M', desc: 'Цикл / Субтитры / Звук' },
];
</script>

<template>
  <div ref="rootEl" class="relative">
    <button
      type="button"
      title="Горячие клавиши плеера"
      aria-label="Горячие клавиши плеера"
      class="rounded border border-hairline bg-elevated p-1.5 text-ink-muted transition-colors hover:border-border-strong hover:text-ink sm:p-1"
      @click="open = !open"
    >
      <Keyboard class="h-3.5 w-3.5" />
    </button>

    <div
      v-if="open"
      class="absolute bottom-full right-0 z-40 mb-1.5 w-[min(15rem,calc(100vw-1.5rem))] rounded-lg border border-border-strong bg-surface p-2.5 text-[11px] shadow-2xl"
    >
      <div class="mb-1.5 font-display font-semibold text-ink">Клавиши управления</div>
      <div class="space-y-1">
        <div v-for="item in items" :key="item.key" class="flex items-center justify-between gap-2">
          <kbd
            class="rounded border border-hairline bg-elevated px-1.5 py-0.5 font-mono-tabular text-[10px] text-amber"
          >
            {{ item.key }}
          </kbd>
          <span class="text-ink-muted">{{ item.desc }}</span>
        </div>
      </div>
    </div>
  </div>
</template>
