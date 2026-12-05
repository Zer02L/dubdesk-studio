import { ChunkUploadQueue, PendingChunkMeta } from './chunkBuffer';

export interface RecorderDiagnostics {
  sampleRate: number;
  baseLatencyMs: number;
  outputLatencyMs: number;
  bluetoothWarning: boolean;
  rms: number;
  capturing: boolean;
  wakeLockActive: boolean;
}

export class DoubleEnderRecorder {
  private ctx: AudioContext | null = null;
  private stream: MediaStream | null = null;
  private source: MediaStreamAudioSourceNode | null = null;
  private workletNode: AudioWorkletNode | null = null;
  private wakeLock: WakeLockSentinel | null = null;
  private queue: ChunkUploadQueue;

  private activeSessionId = '';
  private activeActorId = '';
  private activeLatencyMs = 0;
  private getMediaSec: () => number;
  private getServerNowMs: () => number;
  private onDiag: (d: RecorderDiagnostics) => void;
  private diag: RecorderDiagnostics = {
    sampleRate: 48000,
    baseLatencyMs: 0,
    outputLatencyMs: 0,
    bluetoothWarning: false,
    rms: 0,
    capturing: false,
    wakeLockActive: false,
  };

  constructor(
    queue: ChunkUploadQueue,
    getMediaSec: () => number,
    getServerNowMs: () => number,
    onDiag: (d: RecorderDiagnostics) => void
  ) {
    this.queue = queue;
    this.getMediaSec = getMediaSec;
    this.getServerNowMs = getServerNowMs;
    this.onDiag = onDiag;
  }

  async init(speakerAecMode = false, deviceId?: string): Promise<RecorderDiagnostics> {
    await this.teardown();

    const audioConstraints: MediaTrackConstraints = {
      echoCancellation: speakerAecMode,
      noiseSuppression: false,
      autoGainControl: false,
      channelCount: 1,
      sampleRate: 48000,
    };
    if (deviceId) {
      audioConstraints.deviceId = { exact: deviceId };
    }

    this.stream = await navigator.mediaDevices.getUserMedia({ audio: audioConstraints });
    this.ctx = new AudioContext({ sampleRate: 48000, latencyHint: 'interactive' });
    if (this.ctx.state === 'suspended') {
      await this.ctx.resume();
    }

    await this.ctx.audioWorklet.addModule('/worklets/double-ender-processor.js');
    this.source = this.ctx.createMediaStreamSource(this.stream);
    this.workletNode = new AudioWorkletNode(this.ctx, 'double-ender-processor', {
      processorOptions: { chunkDurationSec: 2 },
    });

    // Connect through silent gain so AudioWorklet keeps running without monitoring echo
    const silentGain = this.ctx.createGain();
    silentGain.gain.value = 0;
    this.source.connect(this.workletNode);
    this.workletNode.connect(silentGain);
    silentGain.connect(this.ctx.destination);

    this.workletNode.port.onmessage = (ev) => {
      const msg = ev.data;
      if (!msg) return;
      if (msg.type === 'meter') {
        this.diag.rms = msg.rms;
        this.diag.capturing = msg.capturing;
        this.onDiag(this.diag);
      } else if (msg.type === 'chunk') {
        const meta: PendingChunkMeta = {
          sessionId: this.activeSessionId,
          actorId: this.activeActorId,
          seqNo: msg.seqNo,
          sampleRate: msg.sampleRate,
          channels: msg.channels,
          exactSampleOffset: msg.exactSampleOffset,
          mediaPositionAtChunkMs: Math.max(0, Math.round(this.getMediaSec() * 1000)),
          serverUtcEstimatedMs: Math.round(this.getServerNowMs()),
          deviceLatencyMs: this.activeLatencyMs,
          ctxTimeSec: msg.ctxTimeSec,
          sampleCount: msg.sampleCount,
        };
        void this.queue.enqueue(meta, msg.pcmBuffer as ArrayBuffer);
      }
    };

    const baseMs = Math.round((this.ctx.baseLatency || 0) * 1000);
    const outMs = Math.round(((this.ctx as AudioContext & { outputLatency?: number }).outputLatency || 0) * 1000);
    this.diag = {
      sampleRate: this.ctx.sampleRate,
      baseLatencyMs: baseMs,
      outputLatencyMs: outMs,
      bluetoothWarning: baseMs + outMs > 80,
      rms: 0,
      capturing: false,
      wakeLockActive: false,
    };
    this.onDiag(this.diag);
    return this.diag;
  }

  async startCapture(sessionId: string, actorId: string, deviceLatencyMs: number): Promise<void> {
    if (!this.workletNode || !this.ctx) {
      throw new Error('Микрофон не инициализирован');
    }
    if (this.ctx.state === 'suspended') {
      await this.ctx.resume();
    }
    this.activeSessionId = sessionId;
    this.activeActorId = actorId;
    this.activeLatencyMs = deviceLatencyMs;
    this.workletNode.port.postMessage({ type: 'start' });

    if ('wakeLock' in navigator) {
      try {
        this.wakeLock = await navigator.wakeLock.request('screen');
        this.diag = { ...this.diag, wakeLockActive: true };
        this.onDiag(this.diag);
      } catch {
        // WakeLock optional on unsupported browsers
      }
    }
  }

  async stopCapture(): Promise<void> {
    if (this.workletNode) {
      this.workletNode.port.postMessage({ type: 'stop' });
    }
    if (this.wakeLock) {
      await this.wakeLock.release().catch(() => {});
      this.wakeLock = null;
      this.diag = { ...this.diag, wakeLockActive: false, capturing: false };
      this.onDiag(this.diag);
    }
    await this.queue.flush();
  }

  async teardown(): Promise<void> {
    await this.stopCapture();
    this.workletNode?.disconnect();
    this.source?.disconnect();
    this.stream?.getTracks().forEach((t) => t.stop());
    if (this.ctx) {
      await this.ctx.close().catch(() => {});
    }
    this.workletNode = null;
    this.source = null;
    this.stream = null;
    this.ctx = null;
  }
}
