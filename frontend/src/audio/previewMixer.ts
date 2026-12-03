export interface MixableTrack {
  id: string;
  streamUrl: string;
  startSec: number;
  offsetSec: number;
  durationSec: number;
  volume: number;
  muted: boolean;
  solo: boolean;
}

interface ActiveTrackPlayer {
  track: MixableTrack;
  el: HTMLAudioElement;
}

/**
 * Streams lightweight Opus 128kbps proxies (or Range-streamed WAV windows) via HTMLAudioElement
 * instead of decoding 550MB WAVs in RAM via decodeAudioData(), keeping browser memory flat
 * and enforcing a strict LRU cap.
 */
export class DubPreviewMixer {
  private players = new Map<string, ActiveTrackPlayer>();
  private maxCachedPlayers = 12;
  private isPlaying = false;
  private rate = 1.0;

  syncTracks(tracks: MixableTrack[]): void {
    const anySolo = tracks.some((t) => t.solo);
    const keepIds = new Set(tracks.map((t) => t.id));

    for (const [id, p] of this.players.entries()) {
      if (!keepIds.has(id)) {
        p.el.pause();
        p.el.src = '';
        this.players.delete(id);
      }
    }

    for (const t of tracks) {
      let player = this.players.get(t.id);
      if (!player) {
        if (this.players.size >= this.maxCachedPlayers) {
          const oldestKey = this.players.keys().next().value;
          if (oldestKey) {
            const old = this.players.get(oldestKey);
            old?.el.pause();
            if (old) old.el.src = '';
            this.players.delete(oldestKey);
          }
        }
        const el = new Audio();
        el.preload = 'metadata';
        el.src = t.streamUrl;
        player = { track: t, el };
        this.players.set(t.id, player);
      } else {
        if (player.track.streamUrl !== t.streamUrl) {
          player.el.src = t.streamUrl;
        }
        player.track = t;
      }

      const audible = !t.muted && (!anySolo || t.solo);
      player.el.volume = audible ? Math.max(0, Math.min(1, t.volume)) : 0;
      player.el.playbackRate = this.rate;
    }
  }

  updateTransport(mediaSec: number, playing: boolean, playbackRate = 1.0): void {
    this.isPlaying = playing;
    this.rate = playbackRate;

    for (const { track, el } of this.players.values()) {
      const trackStart = track.startSec + track.offsetSec;
      const trackEnd = trackStart + Math.max(0.2, track.durationSec);
      const inside = mediaSec >= trackStart && mediaSec <= trackEnd;

      if (!playing || !inside) {
        if (!el.paused) {
          el.pause();
        }
        continue;
      }

      const targetOffset = Math.max(0, mediaSec - trackStart);
      if (Math.abs(el.currentTime - targetOffset) > 0.18) {
        try {
          el.currentTime = targetOffset;
        } catch {
          // Ignore seek before metadata ready
        }
      }
      el.playbackRate = playbackRate;
      if (el.paused) {
        void el.play().catch(() => {});
      }
    }
  }

  pauseAll(): void {
    this.isPlaying = false;
    for (const { el } of this.players.values()) {
      if (!el.paused) {
        el.pause();
      }
    }
  }

  destroy(): void {
    this.pauseAll();
    for (const { el } of this.players.values()) {
      el.src = '';
    }
    this.players.clear();
  }
}
