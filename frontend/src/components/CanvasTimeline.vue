<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import {
  AlertTriangle,
  AudioLines,
  Clock,
  Globe,
  Maximize2,
  Plus,
  Upload,
  ZoomIn,
  ZoomOut,
} from '@lucide/vue';
import { apiClient, uploadAudioTrackMultipart, type CueDTO } from '../api/client';
import { useProjectStore } from '../stores/project';
import { useToastStore } from '../stores/toast';
import { useTransportStore } from '../stores/transport';
import { selectPeakLevel } from '../audio/peaks';
import { filterVisibleCues, formatTimecodeSec } from '../utils/timelineMath';

type TimelineMode = 'characters' | 'actors' | 'audio';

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

const laneLabelWidth = 176;
const rulerHeight = 24;
const laneHeight = 38;

type DragAction =
  | { kind: 'scrub' }
  | {
      kind: 'cue-move' | 'cue-resize-left' | 'cue-resize-right';
      cueId: string;
      origStartMs: number;
      origEndMs: number;
      downSec: number;
      curStartMs: number;
      curEndMs: number;
    };

let dragState: DragAction | null = null;
let pointerDownX = 0;
let pointerDragged = false;
const cursorStyle = ref('crosshair');

const sortedCues = computed(() => {
  const cues = projectStore.snapshot?.cues || [];
  return [...cues].sort((a, b) => a.start_ms - b.start_ms);
});

const charToActor = computed(
  () => new Map((projectStore.snapshot?.characters || []).map((c) => [c.id, c.actor_id || '']))
);

let cachedCanvasRect: DOMRect | null = null;
function refreshCanvasRect(): DOMRect | null {
  cachedCanvasRect = canvasRef.value?.getBoundingClientRect() ?? null;
  return cachedCanvasRect;
}
function getCanvasRect(): DOMRect | null {
  return cachedCanvasRect ?? refreshCanvasRect();
}
function invalidateCanvasRect(): void {
  cachedCanvasRect = null;
}

const lanes = computed(() => {
  const snap = projectStore.snapshot;
  if (!snap) return [];

  if (mode.value === 'characters') {
    return snap.characters.map((ch) => ({
      id: ch.id,
      label: ch.name,
      sub: snap.actors.find((a) => a.id === ch.actor_id)?.name || 'Не назначен',
      color: ch.color_hex || '#3B82F6',
      muted: ch.muted,
      solo: ch.solo,
      kind: 'char' as const,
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
      kind: 'actor' as const,
    }));
  }

  return snap.audio_tracks.map((tr) => ({
    id: tr.id,
    label: tr.name,
    sub: tr.source,
    color: tr.color_hex || '#14B8A6',
    muted: tr.muted,
    solo: tr.solo,
    kind: 'audio' as const,
  }));
});

const canvasHeight = computed(() => Math.max(152, rulerHeight + lanes.value.length * laneHeight + 12));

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

  // Ruler
  ctx.fillStyle = '#14171D';
  ctx.fillRect(0, 0, width, rulerHeight);
  ctx.strokeStyle = '#252A35';
  ctx.beginPath();
  ctx.moveTo(0, rulerHeight);
  ctx.lineTo(width, rulerHeight);
  ctx.stroke();

  const stepSec = pxPerSec > 45 ? 2 : pxPerSec > 20 ? 5 : 10;
  const firstTick = Math.floor(viewStartSec / stepSec) * stepSec;
  ctx.font = '10px "JetBrains Mono", monospace';
  ctx.fillStyle = '#9BA4B5';
  for (let s = firstTick; s <= viewEndSec + stepSec; s += stepSec) {
    if (s < 0) continue;
    const x = laneLabelWidth + (s - viewStartSec) * pxPerSec;
    if (x < laneLabelWidth || x > width) continue;
    ctx.strokeStyle = '#252A35';
    ctx.beginPath();
    ctx.moveTo(x, rulerHeight - 5);
    ctx.lineTo(x, height);
    ctx.stroke();
    ctx.fillText(formatTimecodeSec(s).slice(0, 5), x + 4, 16);
  }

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

  // Virtualized cue blocks (with live drag preview)
  if (snap && mode.value !== 'audio') {
    const actorByChar = charToActor.value;
    const visibleCues = filterVisibleCues(sortedCues.value, viewStartMs, viewEndMs);

    for (const cue of visibleCues) {
      let laneId = cue.character_id || '';
      if (mode.value === 'actors') {
        laneId = actorByChar.get(cue.character_id || '') || '';
      }
      const laneIdx = laneIdxById.get(laneId);
      if (laneIdx === undefined) continue;

      let startMs = cue.start_ms;
      let endMs = cue.end_ms;
      if (dragState && dragState.kind !== 'scrub' && dragState.cueId === cue.id) {
        startMs = dragState.curStartMs;
        endMs = dragState.curEndMs;
      }

      const x1 = laneLabelWidth + (startMs / 1000 - viewStartSec) * pxPerSec;
      const x2 = laneLabelWidth + (endMs / 1000 - viewStartSec) * pxPerSec;
      const clampedX = Math.max(laneLabelWidth, x1);
      const w = Math.max(4, Math.min(width, x2) - clampedX);
      const y = rulerHeight + laneIdx * laneHeight + 5;
      const h = laneHeight - 10;

      const isSelected = projectStore.selectedCueId === cue.id;
      const color = lanes.value[laneIdx]?.color || '#3B82F6';
      ctx.fillStyle = color;
      ctx.globalAlpha = isSelected ? 0.92 : 0.72;
      ctx.fillRect(clampedX, y, w, h);
      ctx.globalAlpha = 1;

      if (isSelected) {
        ctx.strokeStyle = '#F59E0B';
        ctx.lineWidth = 1.5;
        ctx.strokeRect(clampedX, y, w, h);
      }

      if (w > 26) {
        ctx.save();
        ctx.beginPath();
        ctx.rect(clampedX + 4, y, Math.max(0, w - 8), h);
        ctx.clip();
        ctx.fillStyle = '#0D0F13';
        ctx.font = '600 10px "Manrope", sans-serif';
        ctx.fillText(cue.text, clampedX + 6, y + h / 2 + 3.5);
        ctx.restore();
      }
    }
  }

  // Binary .peaks waveforms on audio tracks
  if (snap && mode.value === 'audio' && transport.showWaveform) {
    for (const tr of snap.audio_tracks) {
      const laneIdx = laneIdxById.get(tr.id);
      if (laneIdx === undefined) continue;
      const y = rulerHeight + laneIdx * laneHeight + 4;
      const h = laneHeight - 8;
      const trStartSec = tr.start_ms / 1000;
      const trEndSec = trStartSec + Math.max(1, tr.duration_ms / 1000);
      if (trEndSec < viewStartSec || trStartSec > viewEndSec) continue;

      const xStart = Math.max(laneLabelWidth, laneLabelWidth + (trStartSec - viewStartSec) * pxPerSec);
      const xEnd = Math.min(width, laneLabelWidth + (trEndSec - viewStartSec) * pxPerSec);
      const barSpan = Math.max(2, xEnd - xStart);

      ctx.fillStyle = tr.muted ? 'rgba(100,116,139,0.16)' : 'rgba(20, 184, 166, 0.16)';
      ctx.fillRect(xStart, y, barSpan, h);

      const peakFile = tr.peaks_rel_path ? projectStore.peaksCache[tr.peaks_rel_path] : null;
      if (peakFile) {
        const lvl = selectPeakLevel(peakFile, pxPerSec);
        if (lvl) {
          ctx.fillStyle = tr.muted ? '#64748B' : tr.color_hex || '#14B8A6';
          const midY = y + h / 2;
          const bucketsPerSec = peakFile.sampleRate / Math.max(1, lvl.samplesPerBucket);
          const bucketsPerPx = Math.max(1, Math.round(bucketsPerSec / pxPerSec));
          for (let px = 0; px < barSpan; px++) {
            const audioSec = (xStart + px - laneLabelWidth) / pxPerSec + viewStartSec - trStartSec + tr.offset_ms / 1000;
            const bucket = Math.floor(audioSec * bucketsPerSec);
            if (bucket < 0 || bucket >= lvl.min.length) continue;
            let maxAbs = 0;
            const endB = Math.min(lvl.max.length, bucket + bucketsPerPx);
            for (let b = bucket; b < endB; b++) {
              const a = Math.max(Math.abs(lvl.min[b]), Math.abs(lvl.max[b])) / 32768;
              if (a > maxAbs) maxAbs = a;
            }
            const barH = Math.max(1, maxAbs * (h * 0.45));
            ctx.fillRect(xStart + px, midY - barH, 1, barH * 2);
          }
        }
      }
    }
  }

  // Left track headers background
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
    ctx.fillRect(6, y + 7, 3.5, laneHeight - 14);
    ctx.fillStyle = ln.muted ? '#6C7486' : '#E6EAF2';
    ctx.font = '600 11px "Manrope", sans-serif';
    ctx.fillText(ln.label.slice(0, 17), 15, y + 16);
    ctx.fillStyle = '#9BA4B5';
    ctx.font = '10px "Manrope", sans-serif';
    ctx.fillText((ln.sub || '').slice(0, 21), 15, y + 29);

    if (ln.muted || ln.solo) {
      ctx.fillStyle = ln.solo ? '#F59E0B' : '#DC2626';
      ctx.font = 'bold 9px "JetBrains Mono", monospace';
      ctx.fillText(ln.solo ? 'S' : 'M', laneLabelWidth - 14, y + 15);
    }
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
    ctx.fillRect(playX - 4, 0, 8, 9);
  }
}

function hitTestCue(
  e: MouseEvent,
  providedRect?: DOMRect
): { cue: CueDTO; zone: 'left' | 'right' | 'body'; sec: number } | null {
  const canvas = canvasRef.value;
  const snap = projectStore.snapshot;
  if (!canvas || !snap || mode.value === 'audio') return null;
  const rect = providedRect ?? getCanvasRect();
  if (!rect) return null;
  const x = e.clientX - rect.left;
  const y = e.clientY - rect.top;
  if (x < laneLabelWidth || y < rulerHeight) return null;

  const pxPerSec = transport.zoomPxPerSec;
  const sec = Math.max(0, transport.scrollStartSec + (x - laneLabelWidth) / pxPerSec);
  const laneIdx = Math.floor((y - rulerHeight) / laneHeight);
  const lane = lanes.value[laneIdx];
  if (!lane) return null;

  const actorByChar = charToActor.value;
  const padSec = Math.max(0.5, 8 / Math.max(1, pxPerSec));
  const candidates = filterVisibleCues(
    sortedCues.value,
    Math.max(0, (sec - padSec) * 1000),
    (sec + padSec) * 1000
  );
  for (const cue of candidates) {
    const matchesLane =
      mode.value === 'characters'
        ? cue.character_id === lane.id
        : actorByChar.get(cue.character_id || '') === lane.id;
    if (!matchesLane) continue;
    const x1 = laneLabelWidth + (cue.start_ms / 1000 - transport.scrollStartSec) * pxPerSec;
    const x2 = laneLabelWidth + (cue.end_ms / 1000 - transport.scrollStartSec) * pxPerSec;
    if (x >= x1 - 4 && x <= x2 + 4) {
      let zone: 'left' | 'right' | 'body' = 'body';
      if (x2 - x1 >= 12) {
        if (Math.abs(x - x1) <= 6) zone = 'left';
        else if (Math.abs(x - x2) <= 6) zone = 'right';
      }
      return { cue, zone, sec };
    }
  }
  return null;
}

function handlePointerDown(e: PointerEvent): void {
  const canvas = canvasRef.value;
  if (!canvas) return;
  const rect = refreshCanvasRect();
  if (!rect) return;
  const x = e.clientX - rect.left;
  const y = e.clientY - rect.top;

  // Toggle Mute on left header click if Shift-clicked or M area
  if (x < laneLabelWidth && y >= rulerHeight) {
    const laneIdx = Math.floor((y - rulerHeight) / laneHeight);
    const ln = lanes.value[laneIdx];
    if (ln && ln.kind === 'char') {
      void toggleCharMute(ln.id, !ln.muted);
    } else if (ln && ln.kind === 'audio') {
      void projectStore.updateTrack(ln.id, { muted: !ln.muted });
    }
    return;
  }

  pointerDownX = e.clientX;
  pointerDragged = false;
  canvas.setPointerCapture(e.pointerId);

  const hit = hitTestCue(e, rect);
  if (hit && y >= rulerHeight) {
    projectStore.selectedCueId = hit.cue.id;
    const kind =
      hit.zone === 'left'
        ? 'cue-resize-left'
        : hit.zone === 'right'
          ? 'cue-resize-right'
          : 'cue-move';
    dragState = {
      kind,
      cueId: hit.cue.id,
      origStartMs: hit.cue.start_ms,
      origEndMs: hit.cue.end_ms,
      downSec: hit.sec,
      curStartMs: hit.cue.start_ms,
      curEndMs: hit.cue.end_ms,
    };
    scheduleDraw();
    return;
  }

  const sec = Math.max(
    0,
    Math.min(projectStore.durationSec, transport.scrollStartSec + (x - laneLabelWidth) / transport.zoomPxPerSec)
  );
  dragState = { kind: 'scrub' };
  emit('seek', sec);
}

function handlePointerMove(e: PointerEvent): void {
  const canvas = canvasRef.value;
  if (!canvas) return;
  const rect = getCanvasRect();
  if (!rect) return;
  const x = e.clientX - rect.left;

  if (!dragState) {
    const hit = hitTestCue(e, rect);
    if (hit) {
      cursorStyle.value = hit.zone === 'body' ? 'grab' : 'ew-resize';
    } else {
      cursorStyle.value = x < laneLabelWidth ? 'pointer' : 'crosshair';
    }
    return;
  }

  if (Math.abs(e.clientX - pointerDownX) > 3) {
    pointerDragged = true;
  }

  const sec = Math.max(
    0,
    Math.min(projectStore.durationSec, transport.scrollStartSec + (x - laneLabelWidth) / transport.zoomPxPerSec)
  );
  if (dragState.kind === 'scrub') {
    emit('seek', sec);
    return;
  }

  const deltaMs = Math.round((sec - dragState.downSec) * 1000);
  const dur = Math.max(150, dragState.origEndMs - dragState.origStartMs);
  if (dragState.kind === 'cue-move') {
    dragState.curStartMs = Math.max(0, dragState.origStartMs + deltaMs);
    dragState.curEndMs = dragState.curStartMs + dur;
  } else if (dragState.kind === 'cue-resize-left') {
    dragState.curStartMs = Math.max(0, Math.min(dragState.origEndMs - 150, dragState.origStartMs + deltaMs));
  } else if (dragState.kind === 'cue-resize-right') {
    dragState.curEndMs = Math.max(dragState.origStartMs + 150, dragState.origEndMs + deltaMs);
  }
  scheduleDraw();
}

async function handlePointerUp(e: PointerEvent): Promise<void> {
  const canvas = canvasRef.value;
  if (!dragState) return;
  const finalState = dragState;
  dragState = null;
  if (canvas?.hasPointerCapture(e.pointerId)) {
    canvas.releasePointerCapture(e.pointerId);
  }

  if (finalState.kind !== 'scrub') {
    if (
      pointerDragged &&
      (finalState.curStartMs !== finalState.origStartMs || finalState.curEndMs !== finalState.origEndMs)
    ) {
      await projectStore.updateCue(finalState.cueId, {
        start_ms: finalState.curStartMs,
        end_ms: finalState.curEndMs,
      });
    } else if (!pointerDragged) {
      emit('seek', finalState.origStartMs / 1000);
    }
  }
  scheduleDraw();
}

async function toggleCharMute(charId: string, nextMuted: boolean): Promise<void> {
  if (!projectStore.projectId) return;
  await apiClient.PATCH('/api/characters/{charId}', {
    params: { path: { charId } },
    body: { muted: nextMuted },
  });
  await projectStore.openProject(projectStore.projectId);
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

function handleWheel(e: WheelEvent): void {
  if (e.ctrlKey || e.metaKey) {
    e.preventDefault();
    const factor = e.deltaY < 0 ? 1.15 : 0.87;
    transport.zoomPxPerSec = Math.max(8, Math.min(180, transport.zoomPxPerSec * factor));
  } else {
    const deltaSec = ((e.deltaX || e.deltaY) / transport.zoomPxPerSec) * 0.6;
    transport.scrollStartSec = Math.max(0, Math.min(projectStore.durationSec, transport.scrollStartSec + deltaSec));
  }
  scheduleDraw();
}

function fitToProject(): void {
  const wrap = containerRef.value;
  if (!wrap) return;
  const trackW = Math.max(100, wrap.clientWidth - laneLabelWidth);
  transport.scrollStartSec = 0;
  transport.zoomPxPerSec = Math.max(6, Math.min(180, trackW / Math.max(10, projectStore.durationSec)));
  scheduleDraw();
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
      const trackW = Math.max(100, containerRef.value.clientWidth - laneLabelWidth);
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

let resizeObs: ResizeObserver | null = null;
onMounted(() => {
  if (containerRef.value && typeof ResizeObserver !== 'undefined') {
    resizeObs = new ResizeObserver(() => {
      invalidateCanvasRect();
      scheduleDraw();
    });
    resizeObs.observe(containerRef.value);
  }
  window.addEventListener('resize', invalidateCanvasRect);
  scheduleDraw();
});

onBeforeUnmount(() => {
  resizeObs?.disconnect();
  window.removeEventListener('resize', invalidateCanvasRect);
});
</script>

<template>
  <section class="flex h-full min-h-0 flex-col border-t border-hairline bg-surface">
    <input ref="audioInputEl" type="file" accept="audio/*" class="hidden" @change="handleAudioUpload" />

    <div class="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-hairline bg-[#111318] px-3 py-1.5">
      <div class="flex flex-wrap items-center gap-1.5">
        <button
          v-for="m in [
            { id: 'characters', label: 'Персонажи' },
            { id: 'actors', label: 'Актёры' },
            { id: 'audio', label: `Аудио (${projectStore.snapshot?.audio_tracks.length || 0})` },
          ]"
          :key="m.id"
          type="button"
          class="rounded px-2 py-0.5 text-[11px] font-semibold transition-colors"
          :class="mode === m.id ? 'bg-amber text-canvas' : 'bg-elevated text-ink-muted hover:bg-hover hover:text-ink'"
          @click="mode = m.id as TimelineMode"
        >
          {{ m.label }}
        </button>

        <button
          type="button"
          title="Добавить реплику на курсоре"
          class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-0.5 text-[11px] text-amber hover:border-amber/60"
          @click="addCueHere"
        >
          <Plus class="h-3 w-3" />
          <span class="hidden sm:inline">Реплика</span>
        </button>

        <button
          type="button"
          title="Импортировать локальный аудио-стем"
          class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-0.5 text-[11px] text-ink-muted hover:text-ink"
          @click="audioInputEl?.click()"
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

      <div class="flex flex-wrap items-center gap-1.5 text-[11px]">
        <button
          v-if="(projectStore.workload?.all_conflicts.length || 0) > 0"
          type="button"
          class="inline-flex items-center gap-1 rounded border border-record/50 bg-elevated px-2 py-0.5 font-medium text-record hover:bg-hover"
          @click="emit('seek', (projectStore.workload?.all_conflicts[0].time_ms || 0) / 1000)"
        >
          <AlertTriangle class="h-3 w-3 shrink-0" />
          <span class="font-mono-tabular">Конфликтов: {{ projectStore.workload?.all_conflicts.length }}</span>
        </button>

        <button
          type="button"
          title="Сдвинуть все тайминги на -250мс"
          class="flex items-center gap-0.5 rounded border border-hairline bg-elevated px-1.5 py-0.5 font-mono-tabular text-[10px] text-ink-muted hover:text-ink"
          @click="projectStore.shiftAllCues(-250)"
        >
          <Clock class="h-2.5 w-2.5" />
          -250мс
        </button>
        <button
          type="button"
          title="Сдвинуть все тайминги на +250мс"
          class="rounded border border-hairline bg-elevated px-1.5 py-0.5 font-mono-tabular text-[10px] text-ink-muted hover:text-ink"
          @click="projectStore.shiftAllCues(250)"
        >
          +250мс
        </button>

        <button
          v-if="mode === 'audio'"
          type="button"
          class="rounded border px-2 py-0.5 text-[10px] font-medium"
          :class="transport.showWaveform ? 'border-teal/60 bg-teal/15 text-teal' : 'border-hairline bg-elevated text-ink-muted'"
          @click="transport.showWaveform = !transport.showWaveform"
        >
          <AudioLines class="inline h-3 w-3" /> Волны
        </button>

        <button
          type="button"
          class="rounded border px-2 py-0.5 font-medium transition-colors"
          :class="
            transport.autoFollow
              ? 'border-amber/60 bg-elevated text-amber'
              : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
          "
          @click="transport.autoFollow = !transport.autoFollow"
        >
          Следить
        </button>

        <button
          type="button"
          aria-label="Уменьшить масштаб таймлайна"
          class="rounded border border-hairline bg-elevated p-1 text-ink-muted hover:text-ink"
          @click="transport.zoomPxPerSec = Math.max(8, transport.zoomPxPerSec * 0.8)"
        >
          <ZoomOut class="h-3 w-3" />
        </button>
        <span class="font-mono-tabular w-11 text-center text-[10px] text-ink-muted">
          {{ Math.round(transport.zoomPxPerSec) }}px
        </span>
        <button
          type="button"
          aria-label="Увеличить масштаб таймлайна"
          class="rounded border border-hairline bg-elevated p-1 text-ink-muted hover:text-ink"
          @click="transport.zoomPxPerSec = Math.min(180, transport.zoomPxPerSec * 1.25)"
        >
          <ZoomIn class="h-3 w-3" />
        </button>
        <button
          type="button"
          aria-label="Поместить всю серию"
          class="rounded border border-hairline bg-elevated p-1 text-ink-muted hover:text-ink"
          @click="fitToProject"
        >
          <Maximize2 class="h-3 w-3" />
        </button>
      </div>
    </div>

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
