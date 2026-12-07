<script setup lang="ts">
import {
  Maximize2,
  Pause,
  Play,
  Repeat,
  RotateCcw,
  RotateCw,
  SkipBack,
  SkipForward,
} from '@lucide/vue';
import { formatFullTimecode } from '../../utils/studioConstants';
import VerticalVolumeControl from './VerticalVolumeControl.vue';
import HotkeysPopover from './HotkeysPopover.vue';

defineProps<{
  playing: boolean;
  currentTimeSec: number;
  durationSec: number;
  rate: number;
  volume: number;
  muted: boolean;
  hasSelectedCue: boolean;
  isLoopingSelectedCue: boolean;
  isFullscreen?: boolean;
}>();

const emit = defineEmits<{
  (e: 'toggle-play'): void;
  (e: 'seek-by', deltaSec: number): void;
  (e: 'step-cue', delta: -1 | 1): void;
  (e: 'set-rate', rate: number): void;
  (e: 'update:volume', val: number): void;
  (e: 'toggle-mute'): void;
  (e: 'toggle-loop-cue'): void;
  (e: 'toggle-fullscreen'): void;
}>();

const rates = [0.5, 0.75, 1, 1.25, 1.5, 2];
</script>

<template>
  <div class="flex shrink-0 flex-wrap items-center justify-between gap-2 border-t border-hairline bg-[#111318] px-3 py-1.5 text-xs">
    <!-- Left transport group -->
    <div class="flex items-center gap-1.5">
      <button
        type="button"
        title="Назад 2 сек (J)"
        class="rounded border border-hairline bg-elevated p-1.5 text-ink-muted hover:border-border-strong hover:text-ink transition-colors"
        @click="emit('seek-by', -2)"
      >
        <RotateCcw class="h-3.5 w-3.5" />
      </button>

      <button
        type="button"
        title="Предыдущая реплика ([)"
        class="rounded border border-hairline bg-elevated p-1.5 text-ink-muted hover:border-border-strong hover:text-ink transition-colors"
        @click="emit('step-cue', -1)"
      >
        <SkipBack class="h-3.5 w-3.5" />
      </button>

      <button
        type="button"
        :title="playing ? 'Пауза (Space)' : 'Воспроизведение (Space)'"
        class="flex h-7 w-9 items-center justify-center rounded bg-amber text-canvas hover:bg-amber/90 transition-colors"
        @click="emit('toggle-play')"
      >
        <Pause v-if="playing" class="h-4 w-4 fill-current" />
        <Play v-else class="ml-0.5 h-4 w-4 fill-current" />
      </button>

      <button
        type="button"
        title="Следующая реплика (])"
        class="rounded border border-hairline bg-elevated p-1.5 text-ink-muted hover:border-border-strong hover:text-ink transition-colors"
        @click="emit('step-cue', 1)"
      >
        <SkipForward class="h-3.5 w-3.5" />
      </button>

      <button
        type="button"
        title="Вперёд 2 сек (L)"
        class="rounded border border-hairline bg-elevated p-1.5 text-ink-muted hover:border-border-strong hover:text-ink transition-colors"
        @click="emit('seek-by', 2)"
      >
        <RotateCw class="h-3.5 w-3.5" />
      </button>

      <button
        type="button"
        :disabled="!hasSelectedCue"
        title="Зациклить выбранную реплику (R)"
        class="rounded border p-1.5 transition-colors disabled:opacity-40"
        :class="
          isLoopingSelectedCue
            ? 'border-teal/60 bg-teal/15 text-teal'
            : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
        "
        @click="emit('toggle-loop-cue')"
      >
        <Repeat class="h-3.5 w-3.5" />
      </button>

      <div class="ml-1.5 font-mono-tabular text-[11px] text-ink">
        <span>{{ formatFullTimecode(currentTimeSec * 1000) }}</span>
        <span class="mx-1 text-ink-subtle">/</span>
        <span class="text-ink-muted">{{ formatFullTimecode(durationSec * 1000) }}</span>
      </div>
    </div>

    <!-- Right rate, volume, hotkeys, fullscreen -->
    <div class="flex items-center gap-1.5">
      <div class="hidden items-center overflow-hidden rounded border border-hairline bg-elevated sm:flex">
        <button
          v-for="r in rates"
          :key="r"
          type="button"
          class="px-1.5 py-0.5 font-mono-tabular text-[10px] transition-colors"
          :class="Math.abs(rate - r) < 0.01 ? 'bg-amber/20 font-bold text-amber' : 'text-ink-muted hover:text-ink'"
          @click="emit('set-rate', r)"
        >
          {{ r }}x
        </button>
      </div>

      <VerticalVolumeControl
        :volume="volume"
        :muted="muted"
        @update:volume="emit('update:volume', $event)"
        @toggle-mute="emit('toggle-mute')"
      />

      <HotkeysPopover />

      <button
        type="button"
        :title="isFullscreen ? 'Выйти из кинорежима' : 'Кинорежим (во весь экран)'"
        class="rounded border border-hairline bg-elevated p-1 text-ink-muted hover:border-border-strong hover:text-ink transition-colors"
        @click="emit('toggle-fullscreen')"
      >
        <Maximize2 class="h-3.5 w-3.5" />
      </button>
    </div>
  </div>
</template>
