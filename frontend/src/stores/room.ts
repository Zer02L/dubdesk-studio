import { defineStore } from 'pinia';
import { ref } from 'vue';
import { apiClient, uploadChunkBinary } from '../api/client';
import { ChunkUploadQueue, PersistentChunkStorage } from '../audio/chunkBuffer';
import { DoubleEnderRecorder, type RecorderDiagnostics } from '../audio/recorder';
import {
  RoomClient,
  type AnchorState,
  type CountdownMessage,
  type RoomParticipant,
} from '../sync/roomClient';
import { useProjectStore } from './project';
import { useTransportStore } from './transport';

export const useRoomStore = defineStore('room', () => {
  const connected = ref(false);
  const studioEntered = ref(false); // Autoplay unlock gate ("Войти в студию")
  const autoplayBlocked = ref(false);
  const displayName = ref('Режиссёр');
  const role = ref<'host' | 'actor' | 'viewer'>('host');
  const selectedActorId = ref('');
  const speakerAecMode = ref(false);

  const anchor = ref<AnchorState>({
    revision: 0,
    state: 'paused',
    anchorMediaSec: 0,
    anchorServerUtcMs: Date.now(),
    rate: 1.0,
    bufferingPolicy: 'strict',
    videoDeliveryMode: 'hub_hls',
  });
  const participants = ref<RoomParticipant[]>([]);
  const clockOffsetMs = ref(0);
  const rttMs = ref(0);
  const syncplayWarning = ref('');
  const countdownSecLeft = ref<number | null>(null);
  const activeSessionId = ref('');
  const isRecording = ref(false);
  const chunkBacklogCount = ref(0);
  const renderProgress = ref<{ jobId: string; status: string; progress: number; error?: string } | null>(null);

  const recorderDiag = ref<RecorderDiagnostics>({
    sampleRate: 48000,
    baseLatencyMs: 0,
    outputLatencyMs: 0,
    bluetoothWarning: false,
    rms: 0,
    capturing: false,
    wakeLockActive: false,
  });

  // Callback registered by VideoMonitor to seek/check readiness during Ready-Barrier
  let onPrepareVideoHook: ((targetSec: number) => Promise<boolean>) | null = null;
  let countdownTimer: ReturnType<typeof setInterval> | null = null;

  const chunkQueue = new ChunkUploadQueue(
    new PersistentChunkStorage(),
    uploadChunkBinary,
    (count) => {
      chunkBacklogCount.value = count;
    }
  );

  let recorder: DoubleEnderRecorder | null = null;
  const client = new RoomClient({
    onConnected(val) {
      connected.value = val;
      if (val) {
        void chunkQueue.flush();
      }
    },
    onAnchor(a) {
      anchor.value = a;
    },
    onPresence(list) {
      participants.value = list;
    },
    onClockSync(stats) {
      clockOffsetMs.value = stats.offsetMs;
      rttMs.value = stats.rttMs;
    },
    onSyncplayMismatch(info) {
      syncplayWarning.value = `Несовпадение локального файла с хостом (${info.actual.slice(0, 8)} ≠ ${info.expected.slice(0, 8)})`;
    },
    onRenderProgress(ev) {
      renderProgress.value = {
        jobId: ev.job_id,
        status: ev.status,
        progress: ev.progress,
        error: ev.error_text,
      };
      if (ev.status === 'completed') {
        const projStore = useProjectStore();
        if (projStore.projectId) {
          void projStore.openProject(projStore.projectId);
        }
      }
    },
    onMasterDetected() {
      const projStore = useProjectStore();
      if (projStore.projectId) {
        void projStore.openProject(projStore.projectId);
      }
    },
    onTakeAdded() {
      const projStore = useProjectStore();
      if (projStore.projectId) {
        void projStore.openProject(projStore.projectId);
      }
    },
    async onPrepareRecord(prep) {
      activeSessionId.value = prep.sessionId;
      let ready = true;
      if (onPrepareVideoHook) {
        ready = await onPrepareVideoHook(prep.targetMediaSec);
      }
      if (selectedActorId.value && (!prep.armedActorIds?.length || prep.armedActorIds.includes(selectedActorId.value))) {
        try {
          await ensureRecorderReady();
        } catch {
          ready = false;
        }
        client.sendReadyAck(prep.sessionId, selectedActorId.value, ready);
      }
    },
    onStartCountdown(cd) {
      handleCountdownStart(cd);
    },
    onMpvEvent(ev) {
      if (ev.type === 'seek' && typeof ev.pos_sec === 'number') {
        client.sendTransport({ action: 'seek', mediaSec: ev.pos_sec });
      } else if (ev.type === 'pause' && typeof ev.paused === 'boolean') {
        client.sendTransport({ action: ev.paused ? 'pause' : 'play' });
      } else if (ev.type === 'rate' && typeof ev.rate === 'number') {
        client.sendTransport({ action: 'rate', rate: ev.rate });
      }
    },
  });

  function setPrepareVideoHook(fn: ((targetSec: number) => Promise<boolean>) | null): void {
    onPrepareVideoHook = fn;
  }

  function connectRoom(projectId: string): void {
    if (!projectId) return;
    client.connect(projectId, {
      name: displayName.value,
      role: role.value,
      actorId: selectedActorId.value,
    });
  }

  function updatePresence(): void {
    client.join(displayName.value, role.value, selectedActorId.value);
  }

  async function ensureRecorderReady(): Promise<RecorderDiagnostics> {
    if (!recorder) {
      const transport = useTransportStore();
      recorder = new DoubleEnderRecorder(
        chunkQueue,
        () => transport.currentTimeSec,
        () => client.serverNowMs(),
        (d) => {
          const cur = recorderDiag.value;
          if (cur.sampleRate !== d.sampleRate) cur.sampleRate = d.sampleRate;
          if (cur.baseLatencyMs !== d.baseLatencyMs) cur.baseLatencyMs = d.baseLatencyMs;
          if (cur.outputLatencyMs !== d.outputLatencyMs) cur.outputLatencyMs = d.outputLatencyMs;
          if (cur.bluetoothWarning !== d.bluetoothWarning) cur.bluetoothWarning = d.bluetoothWarning;
          if (cur.capturing !== d.capturing) cur.capturing = d.capturing;
          if (cur.wakeLockActive !== d.wakeLockActive) cur.wakeLockActive = d.wakeLockActive;
          if (cur.rms !== d.rms) cur.rms = d.rms;
        }
      );
    }
    return await recorder.init(speakerAecMode.value);
  }

  function handleCountdownStart(cd: CountdownMessage): void {
    if (countdownTimer) {
      clearInterval(countdownTimer);
      countdownTimer = null;
    }
    activeSessionId.value = cd.sessionId;
    const recordStartServerMs = cd.countdownStartServerMs + cd.preRollMs;
    const preRollCaptureStartMs = recordStartServerMs - 500;
    let captureStarted = false;

    const tick = () => {
      const nowServer = client.serverNowMs();
      const remainingMs = recordStartServerMs - nowServer;
      if (nowServer >= preRollCaptureStartMs && !captureStarted && selectedActorId.value && recorder) {
        captureStarted = true;
        isRecording.value = true;
        const projStore = useProjectStore();
        const actor = projStore.snapshot?.actors.find((a) => a.id === selectedActorId.value);
        void recorder.startCapture(cd.sessionId, selectedActorId.value, actor?.device_latency_ms || 0);
      }
      if (remainingMs <= 0) {
        countdownSecLeft.value = null;
        if (countdownTimer) {
          clearInterval(countdownTimer);
          countdownTimer = null;
        }
        return;
      }
      countdownSecLeft.value = Math.ceil(remainingMs / 800); // 3 - 2 - 1 over 2400ms
    };

    tick();
    countdownTimer = setInterval(tick, 50);
  }

  async function startGroupRecord(targetSec: number): Promise<void> {
    const projStore = useProjectStore();
    if (!projStore.projectId) return;
    const { data, error } = await apiClient.POST('/api/projects/{id}/sessions', {
      params: { path: { id: projStore.projectId } },
      body: {
        room_code: projStore.projectId,
        anchor_media_ms: Math.round(targetSec * 1000),
      },
    });
    if (error || !data) {
      throw new Error('Не удалось создать сессию записи');
    }
    activeSessionId.value = data.id;
    const armed = selectedActorId.value ? [selectedActorId.value] : [];
    client.sendPrepareRecord(data.id, targetSec, armed);
  }

  async function stopGroupRecord(): Promise<void> {
    if (recorder) {
      await recorder.stopCapture();
    }
    isRecording.value = false;
    client.sendTransport({ action: 'pause' });

    if (activeSessionId.value) {
      const sid = activeSessionId.value;
      activeSessionId.value = '';
      await apiClient.POST('/api/sessions/{sessionId}/finalize', {
        params: { path: { sessionId: sid } },
      });
      const projStore = useProjectStore();
      if (projStore.projectId) {
        await projStore.openProject(projStore.projectId);
      }
    }
  }

  return {
    connected,
    studioEntered,
    autoplayBlocked,
    displayName,
    role,
    selectedActorId,
    speakerAecMode,
    anchor,
    participants,
    clockOffsetMs,
    rttMs,
    syncplayWarning,
    countdownSecLeft,
    activeSessionId,
    isRecording,
    chunkBacklogCount,
    renderProgress,
    recorderDiag,
    client,
    chunkQueue,
    setPrepareVideoHook,
    connectRoom,
    updatePresence,
    ensureRecorderReady,
    startGroupRecord,
    stopGroupRecord,
  };
});
