<script setup lang="ts">
import { Maximize2, Pause, Play, Repeat, RotateCcw, RotateCw, SkipBack, SkipForward } from '@lucide/vue';
import { formatFullTimecode } from '../../utils/studioConstants';
import VerticalVolumeControl from './VerticalVolumeControl.vue';
import HotkeysPopover from './HotkeysPopover.vue';
import QualityPopover from './QualityPopover.vue';
import type { PlayerQualityOption } from './playerQuality';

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
  simpleMode?: boolean;
  qualityOptions?: PlayerQualityOption[];
  activeQualityId?: string;
  qualityTriggerLabel?: string;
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
  (e: 'select-quality', option: PlayerQualityOption): void;
  (e: 'quality-popover-open-change', open: boolean): void;
}>();

const rates = [0.5, 0.75, 1, 1.25, 1.5, 2];
</script>

<template>
  <div
    class="flex shrink-0 flex-wrap items-center justify-between gap-1.5 border-t border-hairline/70 bg-panel/88 px-2.5 py-1.5 text-xs backdrop-blur-md sm:gap-2 sm:px-3"
  >
    <!-- Left transport group -->
    <div class="flex flex-wrap items-center gap-1 sm:gap-1.5">
      <button
        type="button"
        title="Назад 2 сек (J)"
        aria-label="Назад 2 секунды"
        class="rounded border border-hairline bg-elevated p-2 text-ink-muted transition-colors hover:border-border-strong hover:text-ink sm:p-1.5"
        @click="emit('seek-by', -2)"
      >
        <RotateCcw class="h-3.5 w-3.5" />
      </button>

      <button
        v-if="!simpleMode"
        type="button"
        title="Предыдущая реплика ([)"
        aria-label="Предыдущая реплика"
        class="rounded border border-hairline bg-elevated p-2 text-ink-muted transition-colors hover:border-border-strong hover:text-ink sm:p-1.5"
        @click="emit('step-cue', -1)"
      >
        <SkipBack class="h-3.5 w-3.5" />
      </button>

      <button
        type="button"
        :title="playing ? 'Пауза (Space)' : 'Воспроизведение (Space)'"
        :aria-label="playing ? 'Пауза' : 'Воспроизведение'"
        class="flex h-8 w-10 items-center justify-center rounded bg-amber text-canvas transition-colors hover:bg-amber/90 sm:h-7 sm:w-9"
        @click="emit('toggle-play')"
      >
        <Pause v-if="playing" class="h-4 w-4 fill-current" />
        <Play v-else class="ml-0.5 h-4 w-4 fill-current" />
      </button>

      <button
        v-if="!simpleMode"
        type="button"
        title="Следующая реплика (])"
        aria-label="Следующая реплика"
        class="rounded border border-hairline bg-elevated p-2 text-ink-muted transition-colors hover:border-border-strong hover:text-ink sm:p-1.5"
        @click="emit('step-cue', 1)"
      >
        <SkipForward class="h-3.5 w-3.5" />
      </button>

      <button
        type="button"
        title="Вперёд 2 сек (L)"
        aria-label="Вперёд 2 секунды"
        class="rounded border border-hairline bg-elevated p-2 text-ink-muted transition-colors hover:border-border-strong hover:text-ink sm:p-1.5"
        @click="emit('seek-by', 2)"
      >
        <RotateCw class="h-3.5 w-3.5" />
      </button>

      <button
        v-if="!simpleMode"
        type="button"
        :disabled="!hasSelectedCue"
        title="Зациклить выбранную реплику (R)"
        aria-label="Зациклить выбранную реплику"
        class="rounded border p-2 transition-colors disabled:opacity-40 sm:p-1.5"
        :class="
          isLoopingSelectedCue
            ? 'border-teal/60 bg-teal/15 text-teal'
            : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
        "
        @click="emit('toggle-loop-cue')"
      >
        <Repeat class="h-3.5 w-3.5" />
      </button>

      <div class="ml-1 font-mono-tabular text-xs text-ink sm:ml-1.5 sm:text-sm">
        <span>{{ formatFullTimecode(currentTimeSec * 1000) }}</span>
        <span class="mx-0.5 text-ink-subtle sm:mx-1">/</span>
        <span class="text-ink-muted">{{ formatFullTimecode(durationSec * 1000) }}</span>
      </div>
    </div>

    <!-- Right rate, volume, hotkeys, fullscreen -->
    <div class="flex items-center gap-1.5">
      <select
        :value="rate"
        aria-label="Скорость воспроизведения"
        class="rounded border border-hairline bg-elevated px-2 py-1 font-mono-tabular text-xs text-ink"
        :class="simpleMode ? '' : 'sm:hidden'"
        @change="emit('set-rate', Number(($event.target as HTMLSelectElement).value))"
      >
        <option v-for="r in rates" :key="r" :value="r">{{ r }}x</option>
      </select>

      <div
        v-if="!simpleMode"
        class="hidden items-center overflow-hidden rounded border border-hairline bg-elevated sm:flex"
      >
        <button
          v-for="r in rates"
          :key="r"
          type="button"
          class="px-2 py-1 font-mono-tabular text-xs transition-colors"
          :class="Math.abs(rate - r) < 0.01 ? 'bg-amber/20 font-bold text-amber' : 'text-ink-muted hover:text-ink'"
          @click="emit('set-rate', r)"
        >
          {{ r }}x
        </button>
      </div>

      <QualityPopover
        :options="qualityOptions || []"
        :active-id="activeQualityId || ''"
        :trigger-label="qualityTriggerLabel || ''"
        @select="emit('select-quality', $event)"
        @open-change="emit('quality-popover-open-change', $event)"
      />

      <VerticalVolumeControl
        :volume="volume"
        :muted="muted"
        @update:volume="emit('update:volume', $event)"
        @toggle-mute="emit('toggle-mute')"
      />

      <HotkeysPopover v-if="!simpleMode" />

      <button
        type="button"
        :title="isFullscreen ? 'Выйти из кинорежима' : 'Кинорежим (во весь экран)'"
        :aria-label="isFullscreen ? 'Выйти из кинорежима' : 'Кинорежим'"
        class="rounded border border-hairline bg-elevated p-1.5 text-ink-muted transition-colors hover:border-border-strong hover:text-ink sm:p-1"
        @click="emit('toggle-fullscreen')"
      >
        <Maximize2 class="h-3.5 w-3.5" />
      </button>
    </div>
  </div>
</template>
