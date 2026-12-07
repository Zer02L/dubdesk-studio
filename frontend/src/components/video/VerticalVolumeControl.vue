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
  if (lastPointerType === 'touch' && window.innerWidth < 640) {
    open.value = !open.value;
    return;
  }
  emit('toggle-mute');
}

function handleWheel(e: WheelEvent): void {
  const delta = e.deltaY < 0 ? 0.05 : -0.05;
  const base = props.muted ? 0 : props.volume;
  const next = Math.max(0, Math.min(1, Math.round((base + delta) * 100) / 100));
  emit('update:volume', next);
}
</script>

<template>
  <div
    ref="rootEl"
    class="relative flex items-center"
    @wheel.prevent="handleWheel"
  >
    <div
      class="flex items-center gap-1.5 rounded border border-hairline bg-elevated p-1.5 text-xs text-ink-muted transition-colors hover:border-border-strong sm:px-2 sm:py-1"
    >
      <button
        type="button"
        :title="muted ? 'Включить звук (M)' : 'Выключить звук (M)'"
        :aria-label="muted ? 'Включить звук' : 'Выключить звук'"
        class="flex shrink-0 items-center text-ink-muted transition-colors hover:text-ink"
        @pointerdown="handlePointerDown"
        @click="handleButtonClick"
      >
        <VolumeX v-if="muted || volume === 0" class="h-3.5 w-3.5 text-rose-400" />
        <Volume2 v-else class="h-3.5 w-3.5 text-ink" />
      </button>

      <input
        type="range"
        min="0"
        max="1"
        step="0.02"
        :value="muted ? 0 : volume"
        aria-label="Громкость оригинала"
        title="Громкость (колёсико мыши или ползунок)"
        class="studio-slider hidden w-16 cursor-pointer accent-amber sm:block md:w-20"
        @input="emit('update:volume', Number(($event.target as HTMLInputElement).value))"
      />

      <span class="hidden w-7 text-right font-mono-tabular text-[10px] text-ink-muted sm:inline">
        {{ muted ? '0%' : `${Math.round(volume * 100)}%` }}
      </span>
    </div>

    <!-- Mobile (< sm) touch popover -->
    <div
      v-if="open"
      class="absolute bottom-full left-1/2 z-40 -translate-x-1/2 pb-1.5 sm:hidden"
    >
      <div class="flex flex-col items-center gap-1.5 rounded-lg border border-border-strong bg-surface p-2 shadow-xl">
        <span class="font-mono-tabular text-[10px] text-amber">
          {{ muted ? '0%' : `${Math.round(volume * 100)}%` }}
        </span>
        <input
          type="range"
          min="0"
          max="1"
          step="0.02"
          :value="muted ? 0 : volume"
          aria-label="Громкость оригинала (мобильный)"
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
  </div>
</template>
