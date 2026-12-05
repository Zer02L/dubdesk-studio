<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { apiClient, uploadAudioTrackMultipart } from '../api/client';
import { useProjectStore } from '../stores/project';
import { useToastStore } from '../stores/toast';
import { useTransportStore } from '../stores/transport';
import TimelineToolbar from './timeline/TimelineToolbar.vue';
import {
  drawTimelineCanvas,
  TIMELINE_LAYOUT,
  type TimelineLane,
  type TimelineMode,
} from './timeline/timelineRenderer';
import { useTimelineInteractions } from './timeline/useTimelineInteractions';

const emit = defineEmits<{
  (e: 'seek', sec: number): void;
  (e: 'open-online-audio'): void;
}>();

const projectStore = useProjectStore();
const transport = useTransportStore();
const toastStore = useToastStore();

const mode = ref<TimelineMode>('characters');
const canvasRef = ref<HTMLCanvasElement | null>(null);
const containerRef = ref<HTMLDivElement | null>(null);
const audioInputEl = ref<HTMLInputElement | null>(null);

const sortedCues = computed(() => {
  const cues = projectStore.snapshot?.cues || [];
  return [...cues].sort((a, b) => a.start_ms - b.start_ms);
});

const charToActor = computed(
  () => new Map((projectStore.snapshot?.characters || []).map((c) => [c.id, c.actor_id || '']))
);

const actorNameById = computed(
  () => new Map((projectStore.snapshot?.actors || []).map((a) => [a.id, a.name]))
);

const lanes = computed<TimelineLane[]>(() => {
  const snap = projectStore.snapshot;
  if (!snap) return [];

  if (mode.value === 'characters') {
    const actors = actorNameById.value;
    return snap.characters.map((ch) => ({
      id: ch.id,
      label: ch.name,
      sub: (ch.actor_id ? actors.get(ch.actor_id) : undefined) || 'Не назначен',
      color: ch.color_hex || '#3B82F6',
      muted: ch.muted,
      solo: ch.solo,
      kind: 'char',
    }));
  }

  if (mode.value === 'actors') {
    return snap.actors.map((a) => ({
      id: a.id,
      label: a.name,
      sub: a.voice_type,
      color: a.color_hex || '#3B82F6',
      muted: false,
      solo: false,
      kind: 'actor',
    }));
  }

  return snap.audio_tracks.map((tr) => ({
    id: tr.id,
    label: tr.name,
    sub: tr.source,
    color: tr.color_hex || '#14B8A6',
    muted: tr.muted,
    solo: tr.solo,
    kind: 'audio',
  }));
});

const canvasHeight = computed(() =>
  Math.max(152, TIMELINE_LAYOUT.rulerHeight + lanes.value.length * TIMELINE_LAYOUT.laneHeight + 12)
);

let rafPending = false;
function scheduleDraw(): void {
  if (rafPending) return;
  rafPending = true;
  requestAnimationFrame(() => {
    rafPending = false;
    draw();
  });
}

async function toggleCharMute(charId: string, nextMuted: boolean): Promise<void> {
  if (!projectStore.projectId) return;
  await apiClient.PATCH('/api/characters/{charId}', {
    params: { path: { charId } },
    body: { muted: nextMuted },
  });
  await projectStore.openProject(projectStore.projectId);
}

const {
  cursorStyle,
  getDragState,
  refreshCanvasRect,
  invalidateCanvasRect,
  handlePointerDown,
  handlePointerMove,
  handlePointerUp,
  handleWheel,
  fitToProject,
} = useTimelineInteractions({
  canvasRef,
  containerRef,
  mode,
  lanes,
  sortedCues,
  charToActor,
  hasSnapshot: () => Boolean(projectStore.snapshot),
  getDurationSec: () => projectStore.durationSec,
  getZoomPxPerSec: () => transport.zoomPxPerSec,
  setZoomPxPerSec: (v) => {
    transport.zoomPxPerSec = v;
  },
  getScrollStartSec: () => transport.scrollStartSec,
  setScrollStartSec: (v) => {
    transport.scrollStartSec = v;
  },
  onSelectCue: (cueId) => {
    projectStore.selectedCueId = cueId;
  },
  onUpdateCueTiming: async (cueId, startMs, endMs) => {
    await projectStore.updateCue(cueId, { start_ms: startMs, end_ms: endMs });
  },
  onToggleLaneMute: (ln) => {
    if (ln.kind === 'char') {
      void toggleCharMute(ln.id, !ln.muted);
    } else if (ln.kind === 'audio') {
      void projectStore.updateTrack(ln.id, { muted: !ln.muted });
    }
  },
  onSeek: (sec) => emit('seek', sec),
  scheduleDraw,
});

function draw(): void {
  const canvas = canvasRef.value;
  const wrap = containerRef.value;
  if (!canvas || !wrap) return;
  const snap = projectStore.snapshot;
  drawTimelineCanvas(canvas, wrap.clientWidth, canvasHeight.value, {
    mode: mode.value,
    lanes: lanes.value,
    sortedCues: sortedCues.value,
    charToActor: charToActor.value,
    audioTracks: snap?.audio_tracks || [],
    peaksCache: projectStore.peaksCache,
    hasSnapshot: Boolean(snap),
    selectedCueId: projectStore.selectedCueId,
    currentTimeSec: transport.currentTimeSec,
    zoomPxPerSec: transport.zoomPxPerSec,
    scrollStartSec: transport.scrollStartSec,
    showWaveform: transport.showWaveform,
    dragState: getDragState(),
  });
}

async function handleAudioUpload(e: Event): Promise<void> {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = '';
  if (!file || !projectStore.projectId) return;
  try {
    await uploadAudioTrackMultipart(projectStore.projectId, file, {
      startMs: Math.round(transport.currentTimeSec * 1000),
      source: 'upload',
    });
    await projectStore.openProject(projectStore.projectId);
    mode.value = 'audio';
    toastStore.success(`Дорожка «${file.name}» добавлена`);
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Ошибка загрузки аудио');
  }
}

async function addCueHere(): Promise<void> {
  if (!projectStore.projectId) return;
  const s = Math.round(transport.currentTimeSec * 1000);
  const { data } = await apiClient.POST('/api/projects/{id}/cues', {
    params: { path: { id: projectStore.projectId } },
    body: {
      character_id: projectStore.snapshot?.characters[0]?.id || '',
      start_ms: s,
      end_ms: s + 2500,
      text: 'Новая реплика',
    },
  });
  if (data) {
    await projectStore.openProject(projectStore.projectId);
    projectStore.selectedCueId = data.id;
  }
}

watch(
  () => [
    transport.currentTimeSec,
    transport.zoomPxPerSec,
    transport.scrollStartSec,
    transport.showWaveform,
    mode.value,
    projectStore.selectedCueId,
    projectStore.snapshot,
    projectStore.peaksCache,
    lanes.value,
  ],
  () => {
    if (transport.autoFollow && transport.playing && containerRef.value) {
      const trackW = Math.max(100, containerRef.value.clientWidth - TIMELINE_LAYOUT.laneLabelWidth);
      const visibleSpanSec = trackW / transport.zoomPxPerSec;
      if (
        transport.currentTimeSec > transport.scrollStartSec + visibleSpanSec * 0.85 ||
        transport.currentTimeSec < transport.scrollStartSec
      ) {
        transport.scrollStartSec = Math.max(0, transport.currentTimeSec - visibleSpanSec * 0.2);
      }
    }
    scheduleDraw();
  }
);

onMounted(() => {
  scheduleDraw();
});
</script>

<template>
  <section class="flex h-full min-h-0 flex-col border-t border-hairline bg-surface">
    <input ref="audioInputEl" type="file" accept="audio/*" class="hidden" @change="handleAudioUpload" />

    <TimelineToolbar
      :mode="mode"
      :audio-track-count="projectStore.snapshot?.audio_tracks.length || 0"
      :conflict-count="projectStore.workload?.all_conflicts.length || 0"
      :first-conflict-ms="projectStore.workload?.all_conflicts[0]?.time_ms || 0"
      :show-waveform="transport.showWaveform"
      :auto-follow="transport.autoFollow"
      :zoom-px-per-sec="transport.zoomPxPerSec"
      @update:mode="mode = $event"
      @add-cue="addCueHere"
      @trigger-audio-upload="audioInputEl?.click()"
      @open-online-audio="emit('open-online-audio')"
      @seek="emit('seek', $event)"
      @shift-cues="projectStore.shiftAllCues($event)"
      @toggle-waveform="transport.showWaveform = !transport.showWaveform"
      @toggle-auto-follow="transport.autoFollow = !transport.autoFollow"
      @zoom-out="transport.zoomPxPerSec = Math.max(8, transport.zoomPxPerSec * 0.8)"
      @zoom-in="transport.zoomPxPerSec = Math.min(180, transport.zoomPxPerSec * 1.25)"
      @fit-to-project="fitToProject"
    />

    <div
      ref="containerRef"
      class="min-h-0 flex-1 overflow-y-auto overflow-x-hidden"
      @scroll="invalidateCanvasRect"
    >
      <div v-if="projectStore.loading && !projectStore.snapshot" class="p-4 text-xs text-ink-muted">
        Загрузка дорожек таймлайна...
      </div>
      <div v-else-if="projectStore.error" class="p-4 text-xs text-record">
        {{ projectStore.error }}
        <button type="button" class="ml-2 underline" @click="projectStore.ensureInitialProject()">Повторить</button>
      </div>
      <div v-else-if="!lanes.length" class="p-4 text-xs text-ink-muted">
        Нет дорожек. Импортируйте субтитры или загрузите аудио-стем.
      </div>
      <canvas
        v-else
        ref="canvasRef"
        class="block touch-none"
        :style="{ cursor: cursorStyle }"
        @pointerenter="refreshCanvasRect"
        @pointerdown="handlePointerDown"
        @pointermove="handlePointerMove"
        @pointerup="handlePointerUp"
        @wheel="handleWheel"
      />
    </div>
  </section>
</template>
