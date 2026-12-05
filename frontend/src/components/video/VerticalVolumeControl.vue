<script setup lang="ts">
import { ref } from 'vue';
import { Volume2, VolumeX } from '@lucide/vue';

const props = defineProps<{
  volume: number;
  muted: boolean;
}>();

const emit = defineEmits<{
  (e: 'update:volume', val: number): void;
  (e: 'toggle-mute'): void;
}>();

const open = ref(false);
</script>

<template>
  <div
    class="relative flex items-center"
    @mouseenter="open = true"
    @mouseleave="open = false"
  >
    <button
      type="button"
      :title="muted ? 'Включить звук (M)' : 'Выключить звук (M)'"
      class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-xs text-ink-muted hover:border-border-strong hover:text-ink transition-colors"
      @click="emit('toggle-mute')"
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
    </div>
  </div>
</template>
