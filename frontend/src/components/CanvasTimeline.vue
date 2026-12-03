<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { ZoomIn, ZoomOut, AlertTriangle, Maximize2 } from '@lucide/vue';
import { useProjectStore } from '../stores/project';
import { useTransportStore } from '../stores/transport';
import { selectPeakLevel } from '../audio/peaks';
import { filterVisibleCues, formatTimecodeSec } from '../utils/timelineMath';

type TimelineMode = 'characters' | 'actors' | 'audio';

const emit = defineEmits<{
  (e: 'seek', sec: number): void;
}>();

const projectStore = useProjectStore();
const transport = useTransportStore();

const mode = ref<TimelineMode>('characters');
const canvasRef = ref<HTMLCanvasElement | null>(null);
const containerRef = ref<HTMLDivElement | null>(null);

const laneLabelWidth = 176;
const rulerHeight = 26;
const laneHeight = 42;

const isScrubbing = ref(false);
let pointerDownX = 0;
let pointerDragged = false;

const sortedCues = computed(() => {
  const cues = projectStore.snapshot?.cues || [];
  return [...cues].sort((a, b) => a.start_ms - b.start_ms);
});

const lanes = computed(() => {
  const snap = projectStore.snapshot;
  if (!snap) return [];

  if (mode.value === 'characters') {
    return snap.characters.map((ch) => ({
      id: ch.id,
      label: ch.name,
      sub: snap.actors.find((a) => a.id === ch.actor_id)?.name || 'Не назначен',
      color: ch.color_hex || '#3B82F6',
      kind: 'char' as const,
    }));
  }

  if (mode.value === 'actors') {
    return snap.actors.map((a) => ({
      id: a.id,
      label: a.name,
      sub: a.voice_type,
      color: a.color_hex || '#3B82F6',
      kind: 'actor' as const,
    }));
  }

  return snap.audio_tracks.map((tr) => ({
    id: tr.id,
    label: tr.name,
    sub: tr.source,
    color: tr.color_hex || '#14B8A6',
    kind: 'audio' as const,
  }));
});

const canvasHeight = computed(() => Math.max(200, rulerHeight + lanes.value.length * laneHeight + 16));

let rafPending = false;
function scheduleDraw(): void {
  if (rafPending) return;
  rafPending = true;
  requestAnimationFrame(() => {
    rafPending = false;
    draw();
  });
}

function draw(): void {
  const canvas = canvasRef.value;
  const wrap = containerRef.value;
  if (!canvas || !wrap) return;

  const dpr = window.devicePixelRatio || 1;
  const width = Math.max(480, wrap.clientWidth);
  const height = canvasHeight.value;
  if (canvas.width !== Math.round(width * dpr) || canvas.height !== Math.round(height * dpr)) {
    canvas.width = Math.round(width * dpr);
    canvas.height = Math.round(height * dpr);
    canvas.style.width = `${width}px`;
    canvas.style.height = `${height}px`;
  }

  const ctx = canvas.getContext('2d');
  if (!ctx) return;
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);

  ctx.fillStyle = '#0D0F13';
  ctx.fillRect(0, 0, width, height);

  const pxPerSec = transport.zoomPxPerSec;
  const viewStartSec = Math.max(0, transport.scrollStartSec);
  const trackAreaW = Math.max(100, width - laneLabelWidth);
  const viewEndSec = viewStartSec + trackAreaW / pxPerSec;
  const viewStartMs = viewStartSec * 1000;
  const viewEndMs = viewEndSec * 1000;

  // Draw ruler
  ctx.fillStyle = '#14171D';
  ctx.fillRect(0, 0, width, rulerHeight);
  ctx.strokeStyle = '#252A35';
  ctx.beginPath();
  ctx.moveTo(0, rulerHeight);
  ctx.lineTo(width, rulerHeight);
  ctx.stroke();

  const stepSec = pxPerSec > 45 ? 2 : pxPerSec > 20 ? 5 : 10;
  const firstTick = Math.floor(viewStartSec / stepSec) * stepSec;
  ctx.font = '11px "JetBrains Mono", monospace';
  ctx.fillStyle = '#9BA4B5';
  for (let s = firstTick; s <= viewEndSec + stepSec; s += stepSec) {
    if (s < 0) continue;
    const x = laneLabelWidth + (s - viewStartSec) * pxPerSec;
    if (x < laneLabelWidth || x > width) continue;
    ctx.strokeStyle = '#252A35';
    ctx.beginPath();
    ctx.moveTo(x, rulerHeight - 6);
    ctx.lineTo(x, height);
    ctx.stroke();
    ctx.fillText(formatTimecodeSec(s).slice(0, 5), x + 4, 17);
  }

  // Draw lane backgrounds and headers
  const snap = projectStore.snapshot;
  const laneIdxById = new Map<string, number>();
  lanes.value.forEach((ln, idx) => {
    laneIdxById.set(ln.id, idx);
    const y = rulerHeight + idx * laneHeight;
    ctx.fillStyle = idx % 2 === 0 ? '#11141A' : '#0F1217';
    ctx.fillRect(laneLabelWidth, y, trackAreaW, laneHeight);

    ctx.strokeStyle = '#1E232E';
    ctx.beginPath();
    ctx.moveTo(0, y + laneHeight);
    ctx.lineTo(width, y + laneHeight);
    ctx.stroke();
  });

  // Virtualized cue blocks
  if (snap && mode.value !== 'audio') {
    const charToActor = new Map(snap.characters.map((c) => [c.id, c.actor_id || '']));
    const visibleCues = filterVisibleCues(sortedCues.value, viewStartMs, viewEndMs);

    for (const cue of visibleCues) {
      let laneId = cue.character_id || '';
      if (mode.value === 'actors') {
        laneId = charToActor.get(cue.character_id || '') || '';
      }
      const laneIdx = laneIdxById.get(laneId);
      if (laneIdx === undefined) continue;

      const x1 = laneLabelWidth + (cue.start_ms / 1000 - viewStartSec) * pxPerSec;
      const x2 = laneLabelWidth + (cue.end_ms / 1000 - viewStartSec) * pxPerSec;
      const clampedX = Math.max(laneLabelWidth, x1);
      const w = Math.max(4, Math.min(width, x2) - clampedX);
      const y = rulerHeight + laneIdx * laneHeight + 6;
      const h = laneHeight - 12;

      const isSelected = projectStore.selectedCueId === cue.id;
      const color = lanes.value[laneIdx].color;

      ctx.fillStyle = isSelected ? '#F59E0B' : color;
      ctx.globalAlpha = isSelected ? 0.92 : 0.28;
      ctx.fillRect(clampedX, y, w, h);
      ctx.globalAlpha = 1;

      ctx.strokeStyle = isSelected ? '#FFFFFF' : color;
      ctx.lineWidth = isSelected ? 1.5 : 1;
      ctx.strokeRect(clampedX + 0.5, y + 0.5, w - 1, h - 1);

      if (w > 46) {
        ctx.save();
        ctx.beginPath();
        ctx.rect(clampedX + 4, y, w - 8, h);
        ctx.clip();
        ctx.fillStyle = isSelected ? '#0D0F13' : '#E6EAF2';
        ctx.font = '11px "Manrope", sans-serif';
        ctx.fillText(cue.text, clampedX + 6, y + 19);
        ctx.restore();
      }
    }
  }

  // Audio waveform tracks from binary DDPK mipmaps
  if (snap && mode.value === 'audio') {
    for (let idx = 0; idx < snap.audio_tracks.length; idx += 1) {
      const tr = snap.audio_tracks[idx];
      const y = rulerHeight + idx * laneHeight + 4;
      const h = laneHeight - 8;
      const startSec = (tr.start_ms + tr.offset_ms) / 1000;
      const durSec = Math.max(0.5, tr.duration_ms / 1000);
      const x1 = laneLabelWidth + (startSec - viewStartSec) * pxPerSec;
      const w = Math.max(6, durSec * pxPerSec);
      const drawStart = Math.max(laneLabelWidth, x1);
      const drawEnd = Math.min(width, x1 + w);
      if (drawEnd <= drawStart) continue;

      ctx.fillStyle = '#1B1F28';
      ctx.fillRect(drawStart, y, drawEnd - drawStart, h);
      ctx.strokeStyle = tr.muted ? '#6C7486' : tr.color_hex || '#14B8A6';
      ctx.strokeRect(drawStart + 0.5, y + 0.5, drawEnd - drawStart - 1, h - 1);

      const peakFile = tr.peaks_rel_path ? projectStore.peaksCache[tr.peaks_rel_path] : undefined;
      const level = peakFile ? selectPeakLevel(peakFile, pxPerSec) : null;
      if (peakFile && level) {
        const midY = y + h / 2;
        const secPerBucket = level.samplesPerBucket / peakFile.sampleRate;
        ctx.fillStyle = tr.muted ? '#6C7486' : tr.color_hex || '#14B8A6';
        for (let px = Math.floor(drawStart); px < Math.ceil(drawEnd); px += 2) {
          const trackTimeSec = viewStartSec + (px - laneLabelWidth) / pxPerSec - startSec;
          const bIdx = Math.floor(trackTimeSec / secPerBucket);
          if (bIdx < 0 || bIdx >= level.max.length) continue;
          const amp = Math.max(Math.abs(level.min[bIdx]), Math.abs(level.max[bIdx])) / 32768;
          const barH = Math.max(2, amp * (h - 6));
          ctx.fillRect(px, midY - barH / 2, 1.5, barH);
        }
      }
    }
  }

  // Conflict markers (<0.8s)
  const conflicts = projectStore.workload?.all_conflicts || [];
  for (const cf of conflicts) {
    const x = laneLabelWidth + (cf.time_ms / 1000 - viewStartSec) * pxPerSec;
    if (x < laneLabelWidth || x > width) continue;
    ctx.fillStyle = '#DC2626';
    ctx.fillRect(x - 1, rulerHeight, 2, height - rulerHeight);
    ctx.fillRect(x - 4, rulerHeight - 8, 8, 8);
  }

  // Left lane label column
  ctx.fillStyle = '#14171D';
  ctx.fillRect(0, rulerHeight, laneLabelWidth, height - rulerHeight);
  ctx.strokeStyle = '#252A35';
  ctx.beginPath();
  ctx.moveTo(laneLabelWidth, 0);
  ctx.lineTo(laneLabelWidth, height);
  ctx.stroke();

  lanes.value.forEach((ln, idx) => {
    const y = rulerHeight + idx * laneHeight;
    ctx.fillStyle = ln.color;
    ctx.fillRect(8, y + 10, 4, laneHeight - 20);
    ctx.fillStyle = '#E6EAF2';
    ctx.font = '600 12px "Manrope", sans-serif';
    ctx.fillText(ln.label.slice(0, 18), 18, y + 18);
    ctx.fillStyle = '#9BA4B5';
    ctx.font = '11px "Manrope", sans-serif';
    ctx.fillText((ln.sub || '').slice(0, 22), 18, y + 33);
  });

  // Playhead needle
  const playX = laneLabelWidth + (transport.currentTimeSec - viewStartSec) * pxPerSec;
  if (playX >= laneLabelWidth && playX <= width) {
    ctx.strokeStyle = '#F59E0B';
    ctx.lineWidth = 2;
    ctx.beginPath();
    ctx.moveTo(playX, 0);
    ctx.lineTo(playX, height);
    ctx.stroke();
    ctx.fillStyle = '#F59E0B';
    ctx.fillRect(playX - 4, 0, 8, 10);
  }
}

function clientXToSec(clientX: number): number | null {
  const canvas = canvasRef.value;
  if (!canvas) return null;
  const rect = canvas.getBoundingClientRect();
  const x = clientX - rect.left;
  if (x < laneLabelWidth) return null;
  return Math.max(0, Math.min(projectStore.durationSec, transport.scrollStartSec + (x - laneLabelWidth) / transport.zoomPxPerSec));
}

function handlePointerDown(e: PointerEvent): void {
  const sec = clientXToSec(e.clientX);
  if (sec === null) return;
  isScrubbing.value = true;
  pointerDownX = e.clientX;
  pointerDragged = false;
  canvasRef.value?.setPointerCapture(e.pointerId);
  emit('seek', sec);
}

function handlePointerMove(e: PointerEvent): void {
  if (!isScrubbing.value) return;
  if (Math.abs(e.clientX - pointerDownX) > 4) {
    pointerDragged = true;
  }
  const sec = clientXToSec(e.clientX);
  if (sec !== null) {
    emit('seek', sec);
  }
}

function handlePointerUp(e: PointerEvent): void {
  if (!isScrubbing.value) return;
  isScrubbing.value = false;
  if (canvasRef.value?.hasPointerCapture(e.pointerId)) {
    canvasRef.value.releasePointerCapture(e.pointerId);
  }
  if (!pointerDragged) {
    selectCueAtPointer(e);
  }
}

function selectCueAtPointer(e: MouseEvent): void {
  const canvas = canvasRef.value;
  const snap = projectStore.snapshot;
  if (!canvas || !snap || mode.value === 'audio') return;
  const rect = canvas.getBoundingClientRect();
  const x = e.clientX - rect.left;
  const y = e.clientY - rect.top;
  if (x < laneLabelWidth || y < rulerHeight) return;

  const sec = Math.max(0, transport.scrollStartSec + (x - laneLabelWidth) / transport.zoomPxPerSec);
  const laneIdx = Math.floor((y - rulerHeight) / laneHeight);
  const lane = lanes.value[laneIdx];
  if (!lane) return;

  const charToActor = new Map(snap.characters.map((c) => [c.id, c.actor_id || '']));
  const ms = sec * 1000;
  const hit = sortedCues.value.find((c) => {
    if (ms < c.start_ms || ms > c.end_ms) return false;
    if (mode.value === 'characters') return c.character_id === lane.id;
    return charToActor.get(c.character_id || '') === lane.id;
  });
  if (hit) {
    projectStore.selectedCueId = hit.id;
  }
}

function handleWheel(e: WheelEvent): void {
  if (e.ctrlKey || e.metaKey) {
    e.preventDefault();
    const factor = e.deltaY < 0 ? 1.15 : 0.87;
    transport.zoomPxPerSec = Math.max(8, Math.min(180, transport.zoomPxPerSec * factor));
  } else {
    const deltaSec = ((e.deltaX || e.deltaY) / transport.zoomPxPerSec) * 0.6;
    transport.scrollStartSec = Math.max(0, Math.min(projectStore.durationSec, transport.scrollStartSec + deltaSec));
  }
}

function fitToProject(): void {
  const wrap = containerRef.value;
  const width = Math.max(480, wrap?.clientWidth || 960);
  const trackW = Math.max(160, width - laneLabelWidth - 24);
  transport.zoomPxPerSec = Math.max(8, Math.min(180, trackW / Math.max(10, projectStore.durationSec)));
  transport.scrollStartSec = 0;
}

watch(
  () => transport.currentTimeSec,
  (sec) => {
    if (!transport.autoFollow || !transport.playing) return;
    const wrap = containerRef.value;
    if (!wrap) return;
    const trackW = Math.max(120, wrap.clientWidth - laneLabelWidth);
    const visibleDur = trackW / transport.zoomPxPerSec;
    if (sec < transport.scrollStartSec || sec > transport.scrollStartSec + visibleDur * 0.85) {
      transport.scrollStartSec = Math.max(0, sec - visibleDur * 0.15);
    }
  }
);

let resizeObs: ResizeObserver | null = null;
watch(
  () => [
    transport.currentTimeSec,
    transport.zoomPxPerSec,
    transport.scrollStartSec,
    mode.value,
    projectStore.selectedCueId,
    projectStore.snapshot,
    projectStore.peaksCache,
    projectStore.workload,
  ],
  scheduleDraw,
  { deep: true }
);

onMounted(() => {
  if (containerRef.value) {
    resizeObs = new ResizeObserver(scheduleDraw);
    resizeObs.observe(containerRef.value);
  }
  scheduleDraw();
});

onBeforeUnmount(() => {
  resizeObs?.disconnect();
});
</script>

<template>
  <section class="rounded-lg border border-hairline bg-surface">
    <div class="flex flex-wrap items-center justify-between gap-2 border-b border-hairline px-3 py-2">
      <div class="flex flex-wrap items-center gap-1.5">
        <button
          v-for="m in [
            { id: 'characters', label: 'По персонажам' },
            { id: 'actors', label: 'По актёрам' },
            { id: 'audio', label: 'Аудиодорожки' },
          ]"
          :key="m.id"
          type="button"
          class="rounded px-2.5 py-1 text-xs font-semibold transition-colors"
          :class="mode === m.id ? 'bg-amber text-canvas' : 'bg-elevated text-ink-muted hover:bg-hover hover:text-ink'"
          @click="mode = m.id as TimelineMode"
        >
          {{ m.label }}
        </button>

        <span class="font-mono-tabular ml-2 text-xs text-ink-muted">
          Реплик: {{ sortedCues.length }}
        </span>
      </div>

      <div class="flex flex-wrap items-center gap-1.5 text-xs">
        <button
          v-if="(projectStore.workload?.all_conflicts.length || 0) > 0"
          type="button"
          class="inline-flex items-center gap-1 rounded border border-record/50 bg-elevated px-2.5 py-1 font-medium text-record hover:bg-hover"
          @click="emit('seek', (projectStore.workload?.all_conflicts[0].time_ms || 0) / 1000)"
        >
          <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
          <span class="font-mono-tabular">Конфликтов &lt;0.8с: {{ projectStore.workload?.all_conflicts.length }}</span>
        </button>

        <button
          type="button"
          class="rounded border px-2.5 py-1 font-medium transition-colors"
          :class="
            transport.autoFollow
              ? 'border-amber/60 bg-elevated text-amber'
              : 'border-border-strong bg-elevated text-ink-muted hover:bg-hover hover:text-ink'
          "
          @click="transport.autoFollow = !transport.autoFollow"
        >
          Автопрокрутка
        </button>

        <button
          type="button"
          aria-label="Уменьшить масштаб таймлайна"
          class="rounded border border-border-strong bg-elevated p-1 text-ink-muted hover:bg-hover hover:text-ink"
          @click="transport.zoomPxPerSec = Math.max(8, transport.zoomPxPerSec * 0.8)"
        >
          <ZoomOut class="h-3.5 w-3.5" />
        </button>
        <span class="font-mono-tabular w-14 text-center text-ink-muted">
          {{ Math.round(transport.zoomPxPerSec) }} px/с
        </span>
        <button
          type="button"
          aria-label="Увеличить масштаб таймлайна"
          class="rounded border border-border-strong bg-elevated p-1 text-ink-muted hover:bg-hover hover:text-ink"
          @click="transport.zoomPxPerSec = Math.min(180, transport.zoomPxPerSec * 1.25)"
        >
          <ZoomIn class="h-3.5 w-3.5" />
        </button>
        <button
          type="button"
          aria-label="Поместить всю серию на экран"
          title="Поместить всю серию"
          class="rounded border border-border-strong bg-elevated p-1 text-ink-muted hover:bg-hover hover:text-ink"
          @click="fitToProject"
        >
          <Maximize2 class="h-3.5 w-3.5" />
        </button>
      </div>
    </div>

    <div ref="containerRef" class="w-full overflow-hidden">
      <div v-if="projectStore.loading && !projectStore.snapshot" class="p-6 text-xs text-ink-muted">
        Загрузка дорожек таймлайна...
      </div>
      <div v-else-if="projectStore.error" class="p-6 text-xs text-record">
        {{ projectStore.error }}
        <button type="button" class="ml-2 underline" @click="projectStore.ensureInitialProject()">Повторить</button>
      </div>
      <div v-else-if="!lanes.length" class="p-6 text-xs text-ink-muted">
        Нет дорожек для отображения. Импортируйте субтитры или запишите аудио в комнате.
      </div>
      <canvas
        ref="canvasRef"
        class="block touch-none"
        :class="isScrubbing ? 'cursor-grabbing' : 'cursor-crosshair'"
        @pointerdown="handlePointerDown"
        @pointermove="handlePointerMove"
        @pointerup="handlePointerUp"
        @pointercancel="handlePointerUp"
        @wheel="handleWheel"
      />
    </div>

    <!-- Compact Audio Track Mixer when in Audio mode -->
    <div
      v-if="mode === 'audio' && (projectStore.snapshot?.audio_tracks.length || 0) > 0"
      class="grid gap-2 border-t border-hairline px-3 py-2.5 text-xs sm:grid-cols-2 lg:grid-cols-3"
    >
      <div
        v-for="tr in projectStore.snapshot?.audio_tracks || []"
        :key="tr.id"
        class="flex items-center justify-between gap-2 rounded border border-hairline bg-elevated px-2.5 py-1.5"
      >
        <div class="flex min-w-0 items-center gap-2">
          <span class="h-2.5 w-2.5 shrink-0 rounded-full" :style="{ backgroundColor: tr.color_hex || 'var(--color-teal)' }" />
          <span class="truncate font-medium text-ink">{{ tr.name }}</span>
        </div>
        <div class="flex shrink-0 items-center gap-1.5">
          <button
            type="button"
            class="rounded border px-1.5 py-0.5 text-[10px] font-bold"
            :class="tr.muted ? 'border-record bg-record text-ink' : 'border-border-strong bg-canvas text-ink-muted hover:text-ink'"
            @click="projectStore.updateTrack(tr.id, { muted: !tr.muted })"
          >
            M
          </button>
          <button
            type="button"
            class="rounded border px-1.5 py-0.5 text-[10px] font-bold"
            :class="tr.solo ? 'border-amber bg-amber text-canvas' : 'border-border-strong bg-canvas text-ink-muted hover:text-ink'"
            @click="projectStore.updateTrack(tr.id, { solo: !tr.solo })"
          >
            S
          </button>
          <input
            type="range"
            min="0"
            max="1.5"
            step="0.05"
            :value="tr.volume"
            :aria-label="`Громкость ${tr.name}`"
            class="studio-slider w-16"
            @change="projectStore.updateTrack(tr.id, { volume: Number(($event.target as HTMLInputElement).value) })"
          />
        </div>
      </div>
    </div>
  </section>
</template>
