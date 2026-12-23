import { onBeforeUnmount, onMounted, ref, watch, type ComputedRef, type Ref } from 'vue';
import { apiClient, type CueDTO } from '../../api/client';
import type { useProjectStore } from '../../stores/project';
import type { useRoomStore } from '../../stores/room';
import type { useToastStore } from '../../stores/toast';
import type { useTransportStore } from '../../stores/transport';
import { detectVideoSubtitleFromElement } from '../../utils/videoSubtitleMatcher';

type ProjectStore = ReturnType<typeof useProjectStore>;
type RoomStore = ReturnType<typeof useRoomStore>;
type ToastStore = ReturnType<typeof useToastStore>;
type TransportStore = ReturnType<typeof useTransportStore>;

interface RoomPlaybackSyncHandle {
  markPendingTransport: () => void;
  reportBuffering: (buffering: boolean) => void;
  playVideoElement: (v: HTMLVideoElement) => void;
  unlockAutoplaySync: () => Promise<void>;
  runDriftLoop: () => void;
}

interface UseVideoTransportOptions {
  videoEl: Ref<HTMLVideoElement | null>;
  resolvedPlaybackUrl: ComputedRef<string>;
  sortedCues: ComputedRef<CueDTO[]>;
  projectStore: ProjectStore;
  roomStore: RoomStore;
  toastStore: ToastStore;
  transport: TransportStore;
  sync: RoomPlaybackSyncHandle;
  consumeQualitySwitchResume?: () => { sec: number; wasPlaying: boolean } | null;
}

/**
 * Owns playback/seek/rate/cue-step/EOF/storyboard-virtual-clock transport handlers,
 * DubPreviewMixer track synchronization, and external mpv commands.
 */
export function useVideoTransport(opts: UseVideoTransportOptions) {
  const {
    videoEl,
    resolvedPlaybackUrl,
    sortedCues,
    projectStore,
    roomStore,
    toastStore,
    transport,
    sync,
    consumeQualitySwitchResume,
  } = opts;

  const selectedAudioStream = ref(0);
  let virtualRafId: number | null = null;
  let lastVirtualTs = 0;
  let unregisterHandlers: (() => void) | null = null;

  function sendMpvCommand(payload: Record<string, unknown>): void {
    if (!transport.externalMpvActive || !projectStore.projectId) return;
    void fetch(`/api/projects/${encodeURIComponent(projectStore.projectId)}/mpv/command`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    });
  }

  function getPlayableDuration(v: HTMLVideoElement | null): number {
    if (v && resolvedPlaybackUrl.value && Number.isFinite(v.duration) && v.duration > 0) {
      return v.duration;
    }
    return projectStore.durationSec;
  }

  function resolveStartSecForPlay(v: HTMLVideoElement | null): number {
    const current = v && resolvedPlaybackUrl.value ? v.currentTime : transport.currentTimeSec;
    const dur = getPlayableDuration(v);
    if (transport.loopCueId && projectStore.snapshot) {
      const lc = projectStore.snapshot.cues.find((c) => c.id === transport.loopCueId);
      if (lc && lc.end_ms > lc.start_ms) {
        const loopStart = Math.max(0, Math.min(dur, lc.start_ms / 1000));
        const loopEnd = Math.min(dur, lc.end_ms / 1000);
        if (loopStart < dur - 0.05 && (current >= loopEnd - 0.05 || (v?.ended ?? false))) {
          return loopStart;
        }
      }
    }
    if ((v?.ended ?? false) || (dur > 0 && current >= dur - 0.05)) {
      return 0;
    }
    return Math.max(0, current);
  }

  function stopVirtualClock(): void {
    if (virtualRafId !== null) {
      cancelAnimationFrame(virtualRafId);
      virtualRafId = null;
    }
  }

  function startVirtualClock(): void {
    stopVirtualClock();
    lastVirtualTs = performance.now();
    const step = (now: number) => {
      if (!transport.playing || resolvedPlaybackUrl.value) {
        virtualRafId = null;
        return;
      }
      const dtSec = Math.min(0.25, Math.max(0, (now - lastVirtualTs) / 1000));
      lastVirtualTs = now;
      let nextSec = transport.currentTimeSec + dtSec * transport.rate;

      if (transport.loopCueId && projectStore.snapshot) {
        const lc = projectStore.snapshot.cues.find((c) => c.id === transport.loopCueId);
        if (lc && nextSec * 1000 >= lc.end_ms) {
          nextSec = lc.start_ms / 1000;
        }
      }

      if (nextSec >= projectStore.durationSec) {
        transport.setTime(0);
        transport.setPlaying(false);
        transport.mixer.updateTransport(0, false, transport.rate);
        virtualRafId = null;
        if (roomStore.connected && roomStore.anchor.state === 'playing') {
          sync.markPendingTransport();
          roomStore.client.sendTransport({ action: 'pause', mediaSec: 0 });
        }
        return;
      }
      transport.setTime(nextSec);
      transport.mixer.updateTransport(nextSec, true, transport.rate);
      virtualRafId = requestAnimationFrame(step);
    };
    virtualRafId = requestAnimationFrame(step);
  }

  function handleLoadedMetadata(): void {
    const v = videoEl.value;
    if (v && Number.isFinite(v.duration) && v.duration > 0) {
      projectStore.mediaDurationSec = v.duration;
    }
    const switchResume = consumeQualitySwitchResume ? consumeQualitySwitchResume() : null;
    if (v) {
      v.playbackRate = transport.rate;
      v.preservesPitch = true;
      const pendingSec = switchResume ? switchResume.sec : transport.currentTimeSec;
      if (pendingSec > 0.1 && Math.abs(v.currentTime - pendingSec) > 0.25 && !roomStore.connected) {
        const maxDur = getPlayableDuration(v);
        v.currentTime = maxDur > 0 ? Math.min(pendingSec, maxDur) : pendingSec;
      }
      if (switchResume?.wasPlaying) {
        sync.playVideoElement(v);
      }
    }
    handleTimeUpdate();
    sync.runDriftLoop();
  }

  function handleVideoError(): void {
    sync.reportBuffering(false);
    if (!resolvedPlaybackUrl.value || projectStore.activeVideoKind === 'hls') return;
    const next = projectStore.tryNextCatalogVideoFallback();
    if (next) {
      toastStore.info(`Переключение на резервный поток: ${next.source_label}`);
      return;
    }
    if (!projectStore.activeVideoProxyRequired && projectStore.activeVideoUrl.startsWith('https://')) {
      projectStore.activeVideoProxyRequired = true;
      return;
    }
    toastStore.error('Не удалось воспроизвести видеопоток. Выберите другой источник в «Онлайн-потоки».');
  }

  function handleTimeUpdate(): void {
    const v = videoEl.value;
    if (!v) return;
    if (transport.loopCueId && projectStore.snapshot && !v.paused) {
      const lc = projectStore.snapshot.cues.find((c) => c.id === transport.loopCueId);
      if (lc && lc.end_ms > lc.start_ms) {
        const maxDur = getPlayableDuration(v);
        const loopStartSec = Math.max(0, Math.min(maxDur, lc.start_ms / 1000));
        const loopEndSec = Math.min(maxDur, lc.end_ms / 1000);
        if (loopStartSec < loopEndSec - 0.05 && v.currentTime >= loopEndSec) {
          seekTo(loopStartSec);
          return;
        }
      }
    }
    transport.setTime(v.currentTime);
    transport.mixer.updateTransport(v.currentTime, !v.paused, v.playbackRate);
  }

  function handlePlayState(isPlay: boolean): void {
    if (isPlay) {
      roomStore.autoplayBlocked = false;
    }
    transport.setPlaying(isPlay);
    const v = videoEl.value;
    if (v) {
      transport.mixer.updateTransport(v.currentTime, isPlay, v.playbackRate);
    }
  }

  function handlePlaying(): void {
    roomStore.autoplayBlocked = false;
    sync.reportBuffering(false);
    handlePlayState(true);
  }

  function handleEnded(): void {
    const v = videoEl.value;
    if (transport.loopCueId && projectStore.snapshot) {
      const lc = projectStore.snapshot.cues.find((c) => c.id === transport.loopCueId);
      if (lc && v && Number.isFinite(v.duration) && v.duration > 0) {
        const startSec = Math.max(0, Math.min(v.duration, lc.start_ms / 1000));
        if (startSec < v.duration - 0.05) {
          seekTo(startSec);
          sync.playVideoElement(v);
          return;
        }
      }
    }
    sync.reportBuffering(false);
    const endSec = v && Number.isFinite(v.duration) && v.duration > 0 ? v.duration : transport.currentTimeSec;
    transport.setPlaying(false);
    transport.setTime(endSec);
    transport.mixer.updateTransport(endSec, false, transport.rate);
    if (roomStore.connected && roomStore.anchor.state === 'playing') {
      sync.markPendingTransport();
      roomStore.client.sendTransport({ action: 'pause', mediaSec: endSec });
    }
  }

  function handleWaiting(): void {
    const v = videoEl.value;
    if (!v || !resolvedPlaybackUrl.value || v.paused || v.ended) return;
    sync.reportBuffering(true);
  }

  function handleCanPlay(): void {
    sync.reportBuffering(false);
  }

  function togglePlay(): void {
    const v = videoEl.value;
    if (!v || !resolvedPlaybackUrl.value) {
      const nextPlaying = !transport.playing;
      const startSec = nextPlaying ? resolveStartSecForPlay(null) : transport.currentTimeSec;
      if (nextPlaying && Math.abs(transport.currentTimeSec - startSec) > 0.01) {
        transport.setTime(startSec);
      }
      transport.setPlaying(nextPlaying);
      transport.mixer.updateTransport(startSec, nextPlaying, transport.rate);
      if (roomStore.connected) {
        sync.markPendingTransport();
        roomStore.client.sendTransport({
          action: nextPlaying ? 'play' : 'pause',
          mediaSec: startSec,
        });
      }
      return;
    }

    if (roomStore.connected && roomStore.autoplayBlocked && roomStore.anchor.state === 'playing') {
      void sync.unlockAutoplaySync();
      return;
    }

    const wantPlay = v.paused || v.ended;
    if (wantPlay) {
      const startSec = resolveStartSecForPlay(v);
      roomStore.autoplayBlocked = false;
      if (Math.abs(v.currentTime - startSec) > 0.02) {
        v.currentTime = startSec;
      }
      transport.setTime(startSec);
      sync.playVideoElement(v);
      if (roomStore.connected) {
        sync.markPendingTransport();
        roomStore.client.sendTransport({ action: 'play', mediaSec: startSec });
      }
      sendMpvCommand({ action: 'pause', paused: false });
    } else {
      const pauseSec = Number.isFinite(v.currentTime) ? v.currentTime : transport.currentTimeSec;
      v.pause();
      sync.reportBuffering(false);
      transport.setPlaying(false);
      transport.setTime(pauseSec);
      transport.mixer.updateTransport(pauseSec, false, transport.rate);
      if (roomStore.connected) {
        sync.markPendingTransport();
        roomStore.client.sendTransport({ action: 'pause', mediaSec: pauseSec });
      }
      sendMpvCommand({ action: 'pause', paused: true });
    }
  }

  function seekTo(sec: number): void {
    const v = videoEl.value;
    const clamped = Math.max(0, Math.min(getPlayableDuration(v), sec));
    transport.setTime(clamped);
    if (v && resolvedPlaybackUrl.value && (v.readyState >= 1 || Number.isFinite(v.duration))) {
      v.currentTime = Number.isFinite(v.duration) && v.duration > 0 ? Math.min(clamped, v.duration) : clamped;
    }
    transport.mixer.updateTransport(clamped, transport.playing, transport.rate);
    if (roomStore.connected) {
      sync.markPendingTransport();
      roomStore.client.sendTransport({ action: 'seek', mediaSec: clamped });
    }
    sendMpvCommand({ action: 'seek', pos_sec: clamped });
  }

  function seekBy(deltaSec: number): void {
    seekTo(transport.currentTimeSec + deltaSec);
  }

  function stepCue(delta: -1 | 1): void {
    const cues = sortedCues.value;
    if (!cues.length) return;
    const idx = cues.findIndex((c) => c.id === projectStore.selectedCueId);
    const nextIdx = idx === -1 ? 0 : Math.max(0, Math.min(cues.length - 1, idx + delta));
    const cue = cues[nextIdx];
    if (cue) {
      projectStore.selectedCueId = cue.id;
      seekTo(cue.start_ms / 1000);
    }
  }

  function setPlaybackRate(r: number): void {
    transport.setRate(r);
    if (videoEl.value) {
      videoEl.value.playbackRate = r;
      videoEl.value.preservesPitch = true;
    }
    if (roomStore.connected) {
      sync.markPendingTransport();
      roomStore.client.sendTransport({ action: 'rate', rate: r });
    }
    sendMpvCommand({ action: 'rate', rate: r });
  }

  async function switchAudioTrack(idx: number): Promise<void> {
    selectedAudioStream.value = idx;
    await projectStore.startHlsStream(idx, transport.currentTimeSec, false);
    toastStore.info(`Переключена аудиодорожка #${idx + 1}`);
  }

  async function toggleExternalMpv(): Promise<void> {
    if (!projectStore.projectId) return;
    if (transport.externalMpvActive) {
      await apiClient.POST('/api/projects/{id}/mpv/command', {
        params: { path: { id: projectStore.projectId } },
        body: { action: 'stop' },
      });
      transport.externalMpvActive = false;
      toastStore.info('Внешний mpv остановлен');
      return;
    }
    const { error: apiErr } = await apiClient.POST('/api/projects/{id}/mpv/start', {
      params: { path: { id: projectStore.projectId } },
      body: {
        pos_sec: transport.currentTimeSec,
        subtitles_enabled: transport.showSubtitles,
      },
    });
    if (apiErr) {
      toastStore.error('Не удалось запустить mpv (проверьте наличие mpv в системе)');
      return;
    }
    transport.externalMpvActive = true;
    toastStore.success('Видео открыто во внешнем mpv');
  }

  watch(
    () => [transport.playing, resolvedPlaybackUrl.value] as const,
    ([playing, url]) => {
      if (playing && !url) startVirtualClock();
      else stopVirtualClock();
    },
    { immediate: true }
  );

  watch(
    () => [transport.volume, transport.muted] as const,
    ([vol, isMuted]) => {
      if (videoEl.value) {
        videoEl.value.volume = isMuted ? 0 : vol;
        videoEl.value.muted = isMuted;
      }
    }
  );

  watch(
    () => projectStore.snapshot?.audio_tracks,
    (tracks) => {
      if (!tracks || !projectStore.projectId) return;
      transport.mixer.syncTracks(
        tracks.map((tr) => ({
          id: tr.id,
          streamUrl: projectStore.trackStreamUrl(tr),
          startSec: tr.start_ms / 1000,
          offsetSec: tr.offset_ms / 1000,
          durationSec: Math.max(1, tr.duration_ms / 1000),
          volume: tr.volume,
          muted: tr.muted,
          solo: tr.solo,
        }))
      );
    },
    { immediate: true }
  );

  onMounted(() => {
    unregisterHandlers = transport.registerHandlers({
      togglePlay,
      seekTo,
      measureVideoSubtitles: (matchOpts) => detectVideoSubtitleFromElement(videoEl.value, matchOpts),
    });
  });

  onBeforeUnmount(() => {
    unregisterHandlers?.();
    stopVirtualClock();
  });

  return {
    selectedAudioStream,
    stopVirtualClock,
    handleLoadedMetadata,
    handleVideoError,
    handleTimeUpdate,
    handlePlayState,
    handlePlaying,
    handleEnded,
    handleWaiting,
    handleCanPlay,
    togglePlay,
    seekTo,
    seekBy,
    stepCue,
    setPlaybackRate,
    switchAudioTrack,
    toggleExternalMpv,
  };
}
