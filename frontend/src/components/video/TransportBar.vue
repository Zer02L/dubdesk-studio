<script setup lang="ts">
import { Clock, Maximize2, Pause, Play, Repeat, RotateCcw, RotateCw, Rows3, SkipBack, SkipForward } from '@lucide/vue';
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
  cueCount?: number;
  subtitleShiftMs?: number;
  showFullscreenTimeline?: boolean;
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
  (e: 'shift-cues', deltaMs: number): void;
  (e: 'reset-cue-shift'): void;
  (e: 'toggle-fullscreen-timeline'): void;
  (e: 'select-quality', option: PlayerQualityOption): void;
  (e: 'quality-popover-open-change', open: boolean): void;
}>();

const rates = [0.5, 0.75, 1, 1.25, 1.5, 2];

function formatShiftBadge(ms = 0): string {
  if (ms === 0) return '0с';
  const sec = (ms / 1000).toFixed(1).replace(/\.0$/, '');
  return `${ms > 0 ? '+' : ''}${sec}с`;
}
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

      <div
        v-if="(cueCount || 0) > 0"
        data-testid="player-sub-shift-controls"
        class="ml-1 flex items-center overflow-hidden rounded border border-hairline bg-elevated sm:ml-2"
      >
        <button
          type="button"
          data-testid="player-shift-minus-500"
          title="Субтитры раньше на 0.5 сек"
          aria-label="Сдвинуть субтитры раньше на 0.5 секунды"
          class="hidden border-r border-hairline px-1.5 py-1 font-mono-tabular text-[11px] text-ink-muted transition-colors hover:bg-canvas hover:text-ink sm:inline-flex"
          @click="emit('shift-cues', -500)"
        >
          -0.5с
        </button>
        <button
          type="button"
          data-testid="player-shift-minus-100"
          title="Субтитры раньше на 0.1 сек"
          aria-label="Сдвинуть субтитры раньше на 0.1 секунды"
          class="border-r border-hairline px-1.5 py-1 font-mono-tabular text-[11px] text-ink-muted transition-colors hover:bg-canvas hover:text-ink"
          @click="emit('shift-cues', -100)"
        >
          -0.1с
        </button>
        <button
          type="button"
          data-testid="player-shift-reset"
          :disabled="(subtitleShiftMs || 0) === 0"
          :title="(subtitleShiftMs || 0) !== 0 ? 'Сбросить сдвиг субтитров к 0с' : 'Сдвиг субтитров'"
          aria-label="Сбросить сдвиг субтитров"
          class="inline-flex items-center gap-1 border-r border-hairline px-1.5 py-1 font-mono-tabular text-[11px] transition-colors disabled:cursor-default disabled:opacity-75"
          :class="
            (subtitleShiftMs || 0) !== 0 ? 'bg-amber/15 font-semibold text-amber hover:bg-amber/25' : 'text-ink-muted'
          "
          @click="emit('reset-cue-shift')"
        >
          <Clock class="h-3 w-3 shrink-0" />
          <span>{{ formatShiftBadge(subtitleShiftMs) }}</span>
        </button>
        <button
          type="button"
          data-testid="player-shift-plus-100"
          title="Субтитры позже на 0.1 сек"
          aria-label="Сдвинуть субтитры позже на 0.1 секунды"
          class="border-r border-hairline px-1.5 py-1 font-mono-tabular text-[11px] text-ink-muted transition-colors hover:bg-canvas hover:text-ink"
          @click="emit('shift-cues', 100)"
        >
          +0.1с
        </button>
        <button
          type="button"
          data-testid="player-shift-plus-500"
          title="Субтитры позже на 0.5 сек"
          aria-label="Сдвинуть субтитры позже на 0.5 секунды"
          class="hidden px-1.5 py-1 font-mono-tabular text-[11px] text-ink-muted transition-colors hover:bg-canvas hover:text-ink sm:inline-flex"
          @click="emit('shift-cues', 500)"
        >
          +0.5с
        </button>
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
        data-testid="toggle-fullscreen-timeline-btn"
        :aria-pressed="showFullscreenTimeline !== false"
        aria-label="Таймлайн актёров в полноэкранном режиме"
        :title="
          showFullscreenTimeline !== false
            ? 'Таймлайн актёров при наведении в полноэкранном режиме: включён'
            : 'Таймлайн актёров при наведении в полноэкранном режиме: выключен'
        "
        class="inline-flex items-center gap-1 rounded border px-1.5 py-1.5 text-[11px] transition-colors sm:py-1"
        :class="
          showFullscreenTimeline !== false
            ? 'border-amber/60 bg-amber/15 text-amber hover:bg-amber/25'
            : 'border-hairline bg-elevated text-ink-muted hover:border-border-strong hover:text-ink'
        "
        @click="emit('toggle-fullscreen-timeline')"
      >
        <Rows3 class="h-3.5 w-3.5 shrink-0" />
        <span class="hidden lg:inline">Таймлайн</span>
      </button>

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
