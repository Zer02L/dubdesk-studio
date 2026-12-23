<script setup lang="ts">
import { AlertTriangle, AudioLines, Clock, Globe, Maximize2, Plus, Upload, Wand2, ZoomIn, ZoomOut } from '@lucide/vue';
import type { TimelineMode } from './timelineRenderer';

const props = defineProps<{
  mode: TimelineMode;
  audioTrackCount: number;
  conflictCount: number;
  firstConflictMs: number;
  showWaveform: boolean;
  autoFollow: boolean;
  zoomPxPerSec: number;
  canAutoBalance?: boolean;
  unassignedCueCount?: number;
  balancing?: boolean;
}>();

const emit = defineEmits<{
  (e: 'update:mode', val: TimelineMode): void;
  (e: 'add-cue'): void;
  (e: 'trigger-audio-upload'): void;
  (e: 'open-online-audio'): void;
  (e: 'auto-balance'): void;
  (e: 'seek', sec: number): void;
  (e: 'shift-cues', deltaMs: number): void;
  (e: 'toggle-waveform'): void;
  (e: 'toggle-auto-follow'): void;
  (e: 'zoom-out'): void;
  (e: 'zoom-in'): void;
  (e: 'fit-to-project'): void;
}>();
</script>

<template>
  <div
    class="no-scrollbar flex shrink-0 items-center justify-between gap-2 overflow-x-auto border-b border-hairline bg-panel px-2.5 py-1.5 sm:flex-wrap sm:px-3"
  >
    <div class="flex shrink-0 items-center gap-1.5">
      <button
        v-for="m in [
          { id: 'characters', label: 'Персонажи' },
          { id: 'actors', label: 'Актёры' },
          { id: 'audio', label: `Аудио (${props.audioTrackCount})` },
        ]"
        :key="m.id"
        type="button"
        class="rounded px-2 py-0.5 text-[11px] font-semibold transition-colors"
        :class="
          props.mode === m.id ? 'bg-amber text-canvas' : 'bg-elevated text-ink-muted hover:bg-hover hover:text-ink'
        "
        @click="emit('update:mode', m.id as TimelineMode)"
      >
        {{ m.label }}
      </button>

      <button
        type="button"
        title="Добавить реплику на курсоре"
        class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-0.5 text-[11px] text-amber hover:border-amber/60"
        @click="emit('add-cue')"
      >
        <Plus class="h-3 w-3" />
        <span class="hidden sm:inline">Реплика</span>
      </button>

      <button
        type="button"
        title="Импортировать локальный аудио-стем"
        class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-0.5 text-[11px] text-ink-muted hover:text-ink"
        @click="emit('trigger-audio-upload')"
      >
        <Upload class="h-3 w-3" />
        <span class="hidden md:inline">WAV/MP3</span>
      </button>

      <button
        type="button"
        title="Найти онлайн-аудиодорожку или сдвинуть тайминги"
        class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-0.5 text-[11px] text-teal hover:border-teal/60"
        @click="emit('open-online-audio')"
      >
        <Globe class="h-3 w-3" />
        <span class="hidden md:inline">Онлайн-звук</span>
      </button>
    </div>

    <div class="flex shrink-0 items-center gap-1.5 text-[11px]">
      <button
        v-if="props.canAutoBalance"
        type="button"
        :disabled="props.balancing"
        title="Автоматически распределить роли без актёра"
        data-testid="timeline-autobalance-btn"
        class="inline-flex items-center gap-1 rounded border border-teal/50 bg-elevated px-2 py-0.5 font-medium text-teal hover:bg-hover disabled:opacity-50"
        @click="emit('auto-balance')"
      >
        <Wand2 class="h-3 w-3 shrink-0" />
        <span>
          {{
            props.balancing
              ? 'Подбор...'
              : props.unassignedCueCount
                ? `Автоподбор (${props.unassignedCueCount})`
                : 'Автоподбор'
          }}
        </span>
      </button>

      <button
        v-if="props.conflictCount > 0"
        type="button"
        class="inline-flex items-center gap-1 rounded border border-record/50 bg-elevated px-2 py-0.5 font-medium text-record hover:bg-hover"
        @click="emit('seek', props.firstConflictMs / 1000)"
      >
        <AlertTriangle class="h-3 w-3 shrink-0" />
        <span class="font-mono-tabular">Конфликтов: {{ props.conflictCount }}</span>
      </button>

      <button
        type="button"
        title="Сдвинуть все тайминги на -250мс"
        class="flex items-center gap-0.5 rounded border border-hairline bg-elevated px-1.5 py-0.5 font-mono-tabular text-[10px] text-ink-muted hover:text-ink"
        @click="emit('shift-cues', -250)"
      >
        <Clock class="h-2.5 w-2.5" />
        -250мс
      </button>
      <button
        type="button"
        title="Сдвинуть все тайминги на +250мс"
        class="rounded border border-hairline bg-elevated px-1.5 py-0.5 font-mono-tabular text-[10px] text-ink-muted hover:text-ink"
        @click="emit('shift-cues', 250)"
      >
        +250мс
      </button>

      <button
        v-if="props.mode === 'audio'"
        type="button"
        class="rounded border px-2 py-0.5 text-[10px] font-medium"
        :class="
          props.showWaveform ? 'border-teal/60 bg-teal/15 text-teal' : 'border-hairline bg-elevated text-ink-muted'
        "
        @click="emit('toggle-waveform')"
      >
        <AudioLines class="inline h-3 w-3" /> Волны
      </button>

      <button
        type="button"
        class="rounded border px-2 py-0.5 font-medium transition-colors"
        :class="
          props.autoFollow
            ? 'border-amber/60 bg-elevated text-amber'
            : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
        "
        @click="emit('toggle-auto-follow')"
      >
        Следить
      </button>

      <button
        type="button"
        aria-label="Уменьшить масштаб таймлайна"
        class="rounded border border-hairline bg-elevated p-1 text-ink-muted hover:text-ink"
        @click="emit('zoom-out')"
      >
        <ZoomOut class="h-3 w-3" />
      </button>
      <span class="font-mono-tabular w-11 text-center text-[10px] text-ink-muted">
        {{ Math.round(props.zoomPxPerSec) }}px
      </span>
      <button
        type="button"
        aria-label="Увеличить масштаб таймлайна"
        class="rounded border border-hairline bg-elevated p-1 text-ink-muted hover:text-ink"
        @click="emit('zoom-in')"
      >
        <ZoomIn class="h-3 w-3" />
      </button>
      <button
        type="button"
        aria-label="Поместить всю серию"
        class="rounded border border-hairline bg-elevated p-1 text-ink-muted hover:text-ink"
        @click="emit('fit-to-project')"
      >
        <Maximize2 class="h-3 w-3" />
      </button>
    </div>
  </div>
</template>
