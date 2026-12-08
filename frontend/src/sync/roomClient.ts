export interface AnchorState {
  revision: number;
  state: 'paused' | 'playing' | 'arming' | 'recording' | 'waiting_for';
  anchorMediaSec: number;
  anchorServerUtcMs: number;
  rate: number;
  bufferingPolicy: 'strict' | 'free_run';
  waitingFor?: string[];
  videoDeliveryMode: 'hub_hls' | 'direct_cdn' | 'syncplay';
  hostFileFingerprint?: string;
}

export interface RoomParticipant {
  clientId: string;
  displayName: string;
  role: 'host' | 'actor' | 'viewer';
  actorId?: string;
  buffering: boolean;
  fileFingerprint?: string;
  fileMismatch?: boolean;
}

export interface CountdownMessage {
  sessionId: string;
  countdownStartServerMs: number;
  preRollMs: number;
  recordStartMediaSec: number;
  timedOutActors?: string[];
}

export interface DriftCorrection {
  action: 'noop' | 'rate' | 'seek' | 'hold';
  driftMs: number;
  targetRate: number;
  targetMediaSec: number;
}

/**
 * Computes expected media position from an authoritative state-based clock anchor.
 * During pre-roll countdown (serverNowMs < anchorServerUtcMs), holds at anchorMediaSec.
 */
export function computeExpectedMediaSec(anchor: AnchorState, serverNowMs: number): number {
  if (anchor.state !== 'playing') {
    return Math.max(0, anchor.anchorMediaSec);
  }
  if (serverNowMs < anchor.anchorServerUtcMs) {
    return Math.max(0, anchor.anchorMediaSec);
  }
  const elapsedSec = (serverNowMs - anchor.anchorServerUtcMs) / 1000;
  return Math.max(0, anchor.anchorMediaSec + elapsedSec * anchor.rate);
}

/**
 * Three-zone drift controller:
 *  - |drift| < 60 ms: noop (avoid pitch jitter)
 *  - 60 ms <= |drift| <= 350 ms: gentle ±3%..±5% playbackRate nudge
 *  - |drift| > 350 ms: hard seek (+ rtt/2000 compensation)
 */
export function evaluateDriftCorrection(
  currentMediaSec: number,
  expectedMediaSec: number,
  baseRate: number,
  rttMs: number,
  wasRateNudging = false
): DriftCorrection {
  const driftMs = (expectedMediaSec - currentMediaSec) * 1000;
  const absMs = Math.abs(driftMs);

  const lowThreshold = wasRateNudging ? 25 : 60;
  if (absMs < lowThreshold) {
    return { action: 'noop', driftMs, targetRate: baseRate, targetMediaSec: expectedMediaSec };
  }
  if (absMs <= 350) {
    const nudge = Math.min(0.05, Math.max(0.03, absMs / 6000));
    const signed = driftMs > 0 ? baseRate * (1 + nudge) : baseRate * (1 - nudge);
    return {
      action: 'rate',
      driftMs,
      targetRate: Number(signed.toFixed(4)),
      targetMediaSec: expectedMediaSec,
    };
  }
  return {
    action: 'seek',
    driftMs,
    targetRate: baseRate,
    targetMediaSec: Math.max(0, expectedMediaSec + rttMs / 2000),
  };
}

/**
 * Selects the minimum-RTT NTP clock offset sample from a 5-ping burst.
 */
export function selectBestClockSample(
  samples: { rtt: number; offset: number }[]
): { rtt: number; offset: number } | null {
  if (!samples.length) return null;
  let best = samples[0];
  for (const s of samples) {
    if (s.rtt < best.rtt) {
      best = s;
    }
  }
  return best;
}

/**
 * Quick SHA-256 fingerprint over first 64KB + last 64KB + file size for Syncplay release verification.
 */
export async function computeFileQuickFingerprint(file: File): Promise<string> {
  const chunk = 64 * 1024;
  const head = await file.slice(0, Math.min(chunk, file.size)).arrayBuffer();
  const tailStart = Math.max(0, file.size - chunk);
  const tail = await file.slice(tailStart, file.size).arrayBuffer();

  const sizeBytes = new TextEncoder().encode(String(file.size));
  const combined = new Uint8Array(head.byteLength + tail.byteLength + sizeBytes.byteLength);
  combined.set(new Uint8Array(head), 0);
  combined.set(new Uint8Array(tail), head.byteLength);
  combined.set(sizeBytes, head.byteLength + tail.byteLength);

  const hashBuf = await crypto.subtle.digest('SHA-256', combined);
  return Array.from(new Uint8Array(hashBuf))
    .map((b) => b.toString(16).padStart(2, '0'))
    .join('');
}

export interface RoomClientCallbacks {
  onConnected?: (connected: boolean) => void;
  onAnchor?: (anchor: AnchorState) => void;
  onPresence?: (participants: RoomParticipant[]) => void;
  onPrepareRecord?: (prep: { sessionId: string; targetMediaSec: number; armedActorIds?: string[] }) => void;
  onStartCountdown?: (cd: CountdownMessage) => void;
  onSyncplayMismatch?: (info: { expected: string; actual: string }) => void;
  onRenderProgress?: (ev: {
    job_id: string;
    status: string;
    progress: number;
    output_rel_path?: string;
    error_text?: string;
  }) => void;
  onMasterDetected?: (ev: { track_id: string; rel_path: string; name: string }) => void;
  onTakeAdded?: (ev: { session_id: string }) => void;
  onMpvEvent?: (ev: { type: string; pos_sec?: number; paused?: boolean; rate?: number }) => void;
  onClockSync?: (stats: { offsetMs: number; rttMs: number }) => void;
}

export class RoomClient {
  private ws: WebSocket | null = null;
  private projectId = '';
  private callbacks: RoomClientCallbacks;
  private ntpTimer: ReturnType<typeof setInterval> | null = null;
  private pingSamples: { rtt: number; offset: number }[] = [];
  private clockOffsetMs = 0;
  private lastRttMs = 0;

  constructor(callbacks: RoomClientCallbacks) {
    this.callbacks = callbacks;
  }

  localNowMs(): number {
    return performance.timeOrigin + performance.now();
  }

  serverNowMs(): number {
    return this.localNowMs() + this.clockOffsetMs;
  }

  getRttMs(): number {
    return this.lastRttMs;
  }

  getClockOffsetMs(): number {
    return this.clockOffsetMs;
  }

  connect(projectId: string, params: { name: string; role: 'host' | 'actor' | 'viewer'; actorId?: string }): void {
    if (
      this.ws &&
      this.projectId === projectId &&
      (this.ws.readyState === WebSocket.OPEN || this.ws.readyState === WebSocket.CONNECTING)
    ) {
      if (this.ws.readyState === WebSocket.OPEN) {
        this.join(params.name, params.role, params.actorId);
      }
      return;
    }
    this.disconnect();
    this.projectId = projectId;
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const q = new URLSearchParams({
      name: params.name,
      role: params.role,
      actorId: params.actorId || '',
    });
    const url = `${proto}//${window.location.host}/ws/rooms/${encodeURIComponent(projectId)}?${q.toString()}`;
    const ws = new WebSocket(url);
    this.ws = ws;

    ws.onopen = () => {
      this.callbacks.onConnected?.(true);
      this.runNtpBurst();
      this.ntpTimer = setInterval(() => this.runNtpBurst(), 30_000);
    };

    ws.onclose = () => {
      this.callbacks.onConnected?.(false);
      if (this.ntpTimer) {
        clearInterval(this.ntpTimer);
        this.ntpTimer = null;
      }
    };

    ws.onmessage = (event) => {
      try {
        const msg = JSON.parse(String(event.data)) as { type: string; payload?: unknown };
        switch (msg.type) {
          case 'pong': {
            const p = msg.payload as { seq: number; t0: number; t1: number; t2: number };
            const t3 = this.localNowMs();
            const rtt = Math.max(0, t3 - p.t0 - (p.t2 - p.t1));
            const offset = (p.t1 - p.t0 + (p.t2 - t3)) / 2;
            this.pingSamples.push({ rtt, offset });
            if (this.pingSamples.length >= 5) {
              const best = selectBestClockSample(this.pingSamples);
              if (best) {
                this.clockOffsetMs = best.offset;
                this.lastRttMs = best.rtt;
                this.callbacks.onClockSync?.({ offsetMs: Math.round(best.offset), rttMs: Math.round(best.rtt) });
              }
              this.pingSamples = [];
            } else {
              // Fast initial estimate before all 5 pongs finish
              const best = selectBestClockSample(this.pingSamples);
              if (best) {
                this.clockOffsetMs = best.offset;
                this.lastRttMs = best.rtt;
              }
            }
            break;
          }
          case 'anchor_state':
            this.callbacks.onAnchor?.(msg.payload as AnchorState);
            break;
          case 'room_presence':
            this.callbacks.onPresence?.((msg.payload as { participants: RoomParticipant[] }).participants || []);
            break;
          case 'prepare_record':
            this.callbacks.onPrepareRecord?.(
              msg.payload as { sessionId: string; targetMediaSec: number; armedActorIds?: string[] }
            );
            break;
          case 'start_countdown':
            this.callbacks.onStartCountdown?.(msg.payload as CountdownMessage);
            break;
          case 'syncplay_mismatch':
            this.callbacks.onSyncplayMismatch?.(msg.payload as { expected: string; actual: string });
            break;
          case 'render_progress':
            this.callbacks.onRenderProgress?.(msg.payload as never);
            break;
          case 'master_detected':
            this.callbacks.onMasterDetected?.(msg.payload as never);
            break;
          case 'take_added':
            this.callbacks.onTakeAdded?.(msg.payload as never);
            break;
          case 'mpv_event':
            this.callbacks.onMpvEvent?.(msg.payload as never);
            break;
        }
      } catch {
        // Ignore malformed frame
      }
    };
  }

  private runNtpBurst(): void {
    this.pingSamples = [];
    for (let seq = 1; seq <= 5; seq += 1) {
      setTimeout(
        () => {
          this.send('ping', { seq, t0: this.localNowMs() });
        },
        (seq - 1) * 45
      );
    }
  }

  send(type: string, payload: unknown): void {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return;
    this.ws.send(JSON.stringify({ type, payload }));
  }

  join(displayName: string, role: 'host' | 'actor' | 'viewer', actorId?: string): void {
    this.send('join', { displayName, role, actorId: actorId || '' });
  }

  sendTransport(cmd: {
    action: 'play' | 'pause' | 'seek' | 'rate' | 'policy' | 'delivery_mode';
    mediaSec?: number;
    rate?: number;
    bufferingPolicy?: 'strict' | 'free_run';
    videoDeliveryMode?: 'hub_hls' | 'direct_cdn' | 'syncplay';
    fingerprint?: string;
  }): void {
    this.send('transport_cmd', cmd);
  }

  sendBuffering(buffering: boolean): void {
    this.send('buffering', { buffering });
  }

  sendSyncplayFingerprint(fingerprint: string): void {
    this.send('syncplay_fingerprint', { fingerprint });
  }

  sendPrepareRecord(sessionId: string, targetMediaSec: number, armedActorIds: string[]): void {
    this.send('prepare_record', { sessionId, targetMediaSec, armedActorIds });
  }

  sendReadyAck(sessionId: string, actorId: string, ready: boolean): void {
    this.send('ready_ack', { sessionId, actorId, ready });
  }

  disconnect(): void {
    if (this.ntpTimer) {
      clearInterval(this.ntpTimer);
      this.ntpTimer = null;
    }
    if (this.ws) {
      this.ws.close();
      this.ws = null;
    }
  }

  get currentProjectId(): string {
    return this.projectId;
  }
}
