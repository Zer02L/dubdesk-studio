<script setup lang="ts">
import { ref } from 'vue';
import { Volume2, VolumeX } from '@lucide/vue';
import { useDismissible } from '../../composables/useDismissible';

const props = defineProps<{
  volume: number;
  muted: boolean;
}>();

const emit = defineEmits<{
  (e: 'update:volume', val: number): void;
  (e: 'toggle-mute'): void;
}>();

const open = ref(false);
const rootEl = ref<HTMLElement | null>(null);
let lastPointerType = 'mouse';

useDismissible(open, [rootEl], () => {
  open.value = false;
});

function handlePointerDown(e: PointerEvent): void {
  lastPointerType = e.pointerType || 'mouse';
}

function handleButtonClick(): void {
  if (lastPointerType === 'touch') {
    open.value = !open.value;
    return;
  }
  emit('toggle-mute');
}
</script>

<template>
  <div
    ref="rootEl"
    class="relative flex items-center"
    @mouseenter="open = true"
    @mouseleave="open = false"
  >
    <button
      type="button"
      :title="muted ? 'Включить звук (M)' : 'Выключить звук (M)'"
      :aria-label="muted ? 'Включить звук' : 'Выключить звук'"
      class="flex items-center gap-1 rounded border border-hairline bg-elevated p-1.5 text-xs text-ink-muted transition-colors hover:border-border-strong hover:text-ink sm:px-2 sm:py-1"
      @pointerdown="handlePointerDown"
      @click="handleButtonClick"
    >
      <VolumeX v-if="muted || volume === 0" class="h-3.5 w-3.5 text-rose-400" />
      <Volume2 v-else class="h-3.5 w-3.5 text-ink" />
      <span class="hidden font-mono-tabular text-[10px] sm:inline">
        {{ muted ? '0%' : `${Math.round(volume * 100)}%` }}
      </span>
    </button>

    <div
      v-if="open"
      class="absolute bottom-full left-1/2 z-40 mb-1.5 flex -translate-x-1/2 flex-col items-center gap-1.5 rounded-lg border border-border-strong bg-surface p-2 shadow-xl"
    >
      <span class="font-mono-tabular text-[10px] text-amber">
        {{ muted ? '0%' : `${Math.round(volume * 100)}%` }}
      </span>
      <input
        type="range"
        min="0"
        max="1"
        step="0.02"
        :value="muted ? 0 : volume"
        aria-label="Громкость оригинала"
        class="studio-slider h-20 w-4 cursor-pointer [writing-mode:vertical-lr] [direction:rtl]"
        @input="emit('update:volume', Number(($event.target as HTMLInputElement).value))"
      />
      <button
        type="button"
        class="rounded border border-hairline bg-elevated px-1.5 py-0.5 text-[10px] font-medium text-ink-muted hover:text-ink"
        @click="emit('toggle-mute')"
      >
        {{ muted ? 'Вкл' : 'Тихо' }}
      </button>
    </div>
  </div>
</template>
