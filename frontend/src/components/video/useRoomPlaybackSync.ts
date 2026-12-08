import { onBeforeUnmount, onMounted, ref, watch, type ComputedRef, type Ref } from 'vue';
import type { useProjectStore } from '../../stores/project';
import type { useRoomStore } from '../../stores/room';
import type { useTransportStore } from '../../stores/transport';
import { computeExpectedMediaSec, evaluateDriftCorrection } from '../../sync/roomClient';

type ProjectStore = ReturnType<typeof useProjectStore>;
type RoomStore = ReturnType<typeof useRoomStore>;
type TransportStore = ReturnType<typeof useTransportStore>;

interface UseRoomPlaybackSyncOptions {
  videoEl: Ref<HTMLVideoElement | null>;
  resolvedPlaybackUrl: ComputedRef<string>;
  projectStore: ProjectStore;
  roomStore: RoomStore;
  transport: TransportStore;
}

/**
 * Coordinates room NTP anchor synchronization, 3-zone drift correction, pre-roll hold,
 * Ready-Barrier video preparation, and autoplay unlock handling.
 */
export function useRoomPlaybackSync(opts: UseRoomPlaybackSyncOptions) {
  const { videoEl, resolvedPlaybackUrl, projectStore, roomStore, transport } = opts;

  const syncStatusNote = ref('');
  let wasRateNudging = false;
  let pendingTargetRev = 0;
  let pendingUntilMs = 0;
  let preRollTimer: ReturnType<typeof setTimeout> | null = null;
  let reportedBuffering = false;
  let driftInterval: ReturnType<typeof setInterval> | null = null;

  function clearPreRollTimer(): void {
    if (preRollTimer !== null) {
      clearTimeout(preRollTimer);
      preRollTimer = null;
    }
  }

  function markPendingTransport(): void {
    if (!roomStore.connected) return;
    pendingTargetRev = Math.max(pendingTargetRev, roomStore.anchor.revision) + 1;
    pendingUntilMs = performance.now() + 1500;
  }

  function isPendingTransport(): boolean {
    if (pendingTargetRev <= 0) return false;
    if (roomStore.anchor.revision >= pendingTargetRev || performance.now() >= pendingUntilMs) {
      pendingTargetRev = 0;
      pendingUntilMs = 0;
      return false;
    }
    return true;
  }

  function reportBuffering(buffering: boolean): void {
    if (reportedBuffering === buffering) return;
    reportedBuffering = buffering;
    if (roomStore.connected) {
      roomStore.client.sendBuffering(buffering);
    }
  }

  function playVideoElement(v: HTMLVideoElement): void {
    v.playbackRate = transport.rate;
    v.preservesPitch = true;
    const p = v.play();
    if (p && typeof p.then === 'function') {
      void p
        .then(() => {
          roomStore.autoplayBlocked = false;
          return undefined;
        })
        .catch((err: unknown) => {
          const errName =
            err instanceof Error
              ? err.name
              : typeof err === 'object' && err !== null && 'name' in err
                ? (err as { name?: unknown }).name
                : undefined;
          if (errName === 'NotAllowedError') {
            roomStore.autoplayBlocked = true;
          }
        });
    }
  }

  async function unlockAutoplaySync(): Promise<void> {
    roomStore.autoplayBlocked = false;
    const v = videoEl.value;
    if (!v) return;
    const expected = computeExpectedMediaSec(roomStore.anchor, roomStore.client.serverNowMs());
    const hasDuration = Number.isFinite(v.duration) && v.duration > 0;
    if (hasDuration && expected >= v.duration - 0.05) {
      v.currentTime = 0;
      transport.setTime(0);
      playVideoElement(v);
      if (roomStore.connected) {
        markPendingTransport();
        roomStore.client.sendTransport({ action: 'play', mediaSec: 0 });
      }
      return;
    }
    if (v.readyState >= 1 || hasDuration) {
      v.currentTime = hasDuration ? Math.min(expected, v.duration) : expected;
    }
    if (roomStore.anchor.state === 'playing') {
      playVideoElement(v);
    }
  }

  function runDriftLoop(): void {
    const v = videoEl.value;
    const anchor = roomStore.anchor;
    if (!roomStore.connected) return;
    if (isPendingTransport()) return;

    const serverNow = roomStore.client.serverNowMs();
    const expected = computeExpectedMediaSec(anchor, serverNow);
    if (anchor.state === 'playing') {
      const preRollRemainingMs = anchor.anchorServerUtcMs - serverNow;
      if (preRollRemainingMs > 150) {
        if (v && !v.paused) v.pause();
        if (v && resolvedPlaybackUrl.value && (v.readyState >= 1 || (Number.isFinite(v.duration) && v.duration > 0))) {
          const hasDur = Number.isFinite(v.duration) && v.duration > 0;
          const target = hasDur ? Math.min(anchor.anchorMediaSec, v.duration) : anchor.anchorMediaSec;
          if (Math.abs(v.currentTime - target) > 0.08) {
            v.currentTime = target;
          }
        }
        clearPreRollTimer();
        preRollTimer = setTimeout(
          () => {
            preRollTimer = null;
            runDriftLoop();
          },
          Math.max(10, preRollRemainingMs + 10)
        );
        return;
      }
      clearPreRollTimer();

      if (!resolvedPlaybackUrl.value || !v) {
        if (expected >= projectStore.durationSec - 0.05) {
          transport.setTime(0);
          transport.setPlaying(false);
          transport.mixer.updateTransport(0, false, transport.rate);
          if (roomStore.role === 'host') {
            markPendingTransport();
            roomStore.client.sendTransport({ action: 'pause', mediaSec: 0 });
          }
          return;
        }
        if (!transport.playing) {
          transport.setTime(expected);
          transport.setPlaying(true);
        }
        return;
      }

      const hasDuration = Number.isFinite(v.duration) && v.duration > 0;
      if (hasDuration && expected >= v.duration - 0.05) {
        if (!v.paused) v.pause();
        if (v.readyState >= 1 && Math.abs(v.currentTime - v.duration) > 0.05) {
          v.currentTime = v.duration;
        }
        roomStore.autoplayBlocked = false;
        reportBuffering(false);
        transport.setPlaying(false);
        transport.setTime(v.duration);
        transport.mixer.updateTransport(v.duration, false, transport.rate);
        if (roomStore.role === 'host') {
          markPendingTransport();
          roomStore.client.sendTransport({ action: 'pause', mediaSec: v.duration });
        }
        return;
      }

      const clampedExpected = hasDuration ? Math.min(expected, Math.max(0, v.duration - 0.05)) : expected;
      if (v.paused && !roomStore.autoplayBlocked) {
        if (v.ended && v.readyState >= 1) {
          v.currentTime = clampedExpected;
        }
        playVideoElement(v);
      }

      if (v.readyState >= 1) {
        const corr = evaluateDriftCorrection(
          v.currentTime,
          clampedExpected,
          anchor.rate,
          roomStore.rttMs,
          wasRateNudging
        );
        if (corr.action === 'seek') {
          const seekTarget = hasDuration
            ? Math.min(corr.targetMediaSec, Math.max(0, v.duration - 0.05))
            : corr.targetMediaSec;
          v.currentTime = seekTarget;
          v.playbackRate = anchor.rate;
          wasRateNudging = false;
          syncStatusNote.value = `Seek (${Math.round(corr.driftMs)} мс)`;
        } else if (corr.action === 'rate') {
          v.preservesPitch = true;
          v.playbackRate = corr.targetRate;
          wasRateNudging = true;
          syncStatusNote.value = `${corr.targetRate.toFixed(2)}x (${Math.round(corr.driftMs)} мс)`;
        } else {
          if (v.playbackRate !== anchor.rate) v.playbackRate = anchor.rate;
          wasRateNudging = false;
          syncStatusNote.value = `Синхрон (${Math.round(corr.driftMs)} мс)`;
        }
      }
      if (transport.rate !== anchor.rate) {
        transport.setRate(anchor.rate);
      }
      transport.setPlaying(!v.paused);
      transport.setTime(Number.isFinite(v.currentTime) ? v.currentTime : clampedExpected);
    } else {
      clearPreRollTimer();
      if (anchor.state === 'paused') {
        roomStore.autoplayBlocked = false;
      }
      if (v && !v.paused) v.pause();
      if (v && resolvedPlaybackUrl.value) {
        const hasDuration = Number.isFinite(v.duration) && v.duration > 0;
        const clampedExpected = hasDuration ? Math.min(expected, v.duration) : expected;
        if (v.readyState >= 1 && Math.abs(v.currentTime - clampedExpected) > 0.1) {
          v.currentTime = clampedExpected;
        }
        transport.setPlaying(false);
        transport.setTime(clampedExpected);
        transport.mixer.updateTransport(clampedExpected, false, transport.rate);
      } else {
        transport.setPlaying(false);
        if (Math.abs(transport.currentTimeSec - expected) > 0.1) {
          transport.setTime(expected);
        }
        transport.mixer.updateTransport(expected, false, transport.rate);
      }
    }
  }

  watch(
    () => roomStore.anchor,
    () => {
      runDriftLoop();
    }
  );

  watch(
    () => [projectStore.projectId, roomStore.connected] as const,
    ([, connected]) => {
      pendingTargetRev = 0;
      pendingUntilMs = 0;
      clearPreRollTimer();
      if (!connected) {
        reportedBuffering = false;
      }
    }
  );

  onMounted(() => {
    roomStore.setPrepareVideoHook(async (targetSec: number) => {
      const v = videoEl.value;
      if (!v || !resolvedPlaybackUrl.value) return true;
      v.pause();
      v.currentTime = targetSec;
      if (v.readyState >= 3) return true;
      return await new Promise<boolean>((resolve) => {
        const done = () => {
          v.removeEventListener('seeked', done);
          resolve(true);
        };
        v.addEventListener('seeked', done, { once: true });
        setTimeout(() => resolve(v.readyState >= 2), 2000);
      });
    });

    driftInterval = setInterval(runDriftLoop, 400);
  });

  onBeforeUnmount(() => {
    reportBuffering(false);
    clearPreRollTimer();
    if (driftInterval) clearInterval(driftInterval);
  });

  return {
    syncStatusNote,
    clearPreRollTimer,
    markPendingTransport,
    reportBuffering,
    playVideoElement,
    unlockAutoplaySync,
    runDriftLoop,
  };
}
