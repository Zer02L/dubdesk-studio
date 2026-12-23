import { ref, type ComputedRef, type Ref } from 'vue';
import { apiClient, type OnlineVideoSource, type ProjectSnapshotDTO, type VideoQualityVariant } from '../../api/client';
import { formatVideoSourceSite, resolveStreamKind } from '../../utils/studioConstants';

export function useProjectVideo(deps: { snapshot: Ref<ProjectSnapshotDTO | null>; projectId: ComputedRef<string> }) {
  const { snapshot, projectId } = deps;

  // Active video stream source (resolved from HLS proxy, online URL, or local Syncplay ObjectURL)
  const activeVideoUrl = ref<string>('');
  const activeVideoKind = ref<'hls' | 'mp4' | 'syncplay' | ''>('');
  const activeVideoLabel = ref<string>('');
  const activeVideoSourceSite = ref<string>('');
  const activeVideoProxyRequired = ref<boolean>(false);
  const activeVideoQualities = ref<VideoQualityVariant[]>([]);
  const activeLocalHlsHeight = ref(0);
  const localSyncplayFileName = ref('');
  const localSyncplayFingerprint = ref('');
  const mediaDurationSec = ref(0);
  const catalogLoading = ref(false);
  const catalogLoadingStatus = ref('');
  const catalogVideoSources = ref<OnlineVideoSource[]>([]);
  const catalogVideoCursor = ref(0);

  function resetVideoState(): void {
    activeVideoUrl.value = '';
    activeVideoKind.value = '';
    activeVideoLabel.value = '';
    activeVideoSourceSite.value = '';
    activeVideoProxyRequired.value = false;
    activeVideoQualities.value = [];
    activeLocalHlsHeight.value = 0;
    mediaDurationSec.value = 0;
  }

  function resolveDefaultVideoSource(): void {
    mediaDurationSec.value = 0;
    activeLocalHlsHeight.value = 0;
    if (!snapshot.value) return;
    const assets = snapshot.value.media_assets || [];
    const latest = assets.find((a) => a.kind === 'online_stream' || a.kind === 'original_video');
    if (latest?.kind === 'online_stream') {
      let parsed: {
        kind?: string;
        label?: string;
        source_site?: string;
        proxy_required?: boolean;
        qualities?: VideoQualityVariant[];
      } = {};
      if (latest.codec_info_json) {
        try {
          parsed = JSON.parse(latest.codec_info_json) as {
            kind?: string;
            label?: string;
            source_site?: string;
            proxy_required?: boolean;
            qualities?: VideoQualityVariant[];
          };
        } catch {
          parsed = {};
        }
      }
      activeVideoQualities.value = Array.isArray(parsed.qualities) ? parsed.qualities : [];
      if (parsed.kind === 'mkv') {
        activeVideoUrl.value = '';
        activeVideoKind.value = 'hls';
        activeVideoLabel.value = parsed.label || 'Онлайн-поток (HLS)';
        activeVideoSourceSite.value = formatVideoSourceSite(undefined, parsed.source_site, latest.rel_path);
        activeVideoProxyRequired.value = false;
        void startHlsStream(0, 0, false);
        return;
      }
      activeVideoUrl.value = latest.rel_path;
      activeVideoKind.value =
        parsed.kind === 'hls' || parsed.kind === 'mp4'
          ? parsed.kind
          : latest.rel_path.toLowerCase().includes('.m3u8')
            ? 'hls'
            : 'mp4';
      activeVideoLabel.value = parsed.label || 'Онлайн-поток';
      activeVideoSourceSite.value = formatVideoSourceSite(undefined, parsed.source_site, latest.rel_path);
      activeVideoProxyRequired.value = Boolean(parsed.proxy_required);
      return;
    }
    if (latest?.kind === 'original_video') {
      activeVideoUrl.value = `/api/projects/${encodeURIComponent(snapshot.value.project.id)}/media/assets/${encodeURIComponent(latest.id)}/stream`;
      activeVideoKind.value = 'mp4';
      activeVideoLabel.value = latest.rel_path.split('/').pop() || 'Локальное видео';
      activeVideoSourceSite.value = 'Локальный файл';
      activeVideoProxyRequired.value = false;
      activeVideoQualities.value = [];
      return;
    }
    resetVideoState();
  }

  function setOnlineVideoSource(
    url: string,
    kind: 'hls' | 'mp4' | 'mkv' | 'syncplay' | '' = '',
    label = '',
    proxyRequired = false,
    sourceSite = '',
    qualities?: VideoQualityVariant[]
  ): void {
    mediaDurationSec.value = 0;
    activeLocalHlsHeight.value = 0;
    if (kind === 'mkv') {
      activeVideoUrl.value = '';
      activeVideoKind.value = 'hls';
    } else {
      activeVideoUrl.value = url;
      if (kind) {
        activeVideoKind.value = kind;
      } else if (!url) {
        activeVideoKind.value = '';
      } else {
        activeVideoKind.value = url.toLowerCase().includes('.m3u8') ? 'hls' : 'mp4';
      }
    }
    activeVideoLabel.value = label;
    if (!url) {
      activeVideoSourceSite.value = '';
      activeVideoQualities.value = [];
    } else if (kind === 'syncplay') {
      activeVideoSourceSite.value = sourceSite || 'Syncplay';
      activeVideoQualities.value = [];
    } else {
      activeVideoSourceSite.value = formatVideoSourceSite(undefined, sourceSite, url);
      activeVideoQualities.value = qualities ? [...qualities] : [];
    }
    activeVideoProxyRequired.value = proxyRequired;
  }

  async function persistOnlineVideoSource(
    url: string,
    kind: 'hls' | 'mp4' | 'mkv' | 'syncplay' | '' = '',
    label = '',
    proxyRequired = false,
    durationMs?: number,
    sourceSite = '',
    qualities?: VideoQualityVariant[]
  ): Promise<void> {
    setOnlineVideoSource(url, kind, label, proxyRequired, sourceSite, qualities);
    const pid = projectId.value;
    if (!pid || !url || (!url.startsWith('https://') && !url.startsWith('http://') && !url.startsWith('/api/proxy/'))) {
      return;
    }
    try {
      const resolvedKind =
        kind === 'mkv'
          ? 'mkv'
          : activeVideoKind.value === 'hls' || activeVideoKind.value === 'mp4'
            ? activeVideoKind.value
            : undefined;
      const { data } = await apiClient.POST('/api/projects/{id}/media/attach-url', {
        params: { path: { id: pid } },
        body: {
          url,
          kind: resolvedKind,
          label: label || undefined,
          source_site: activeVideoSourceSite.value || undefined,
          proxy_required: proxyRequired,
          duration_ms: durationMs && durationMs > 0 ? Math.round(durationMs) : undefined,
          qualities: qualities?.length ? qualities : undefined,
        },
      });
      if (data && snapshot.value?.project.id === pid) {
        snapshot.value = {
          ...snapshot.value,
          media_assets: [data, ...snapshot.value.media_assets.filter((a) => a.id !== data.id)],
        };
      }
      if (kind === 'mkv') {
        await startHlsStream(0, 0, false);
      }
    } catch {
      // Non-fatal persistence failure: video still plays in-memory
    }
  }

  function setCatalogVideoSources(sources: OnlineVideoSource[], activeIndex = 0): void {
    catalogVideoSources.value = sources;
    catalogVideoCursor.value = activeIndex;
  }

  function tryNextCatalogVideoFallback(): OnlineVideoSource | null {
    for (let i = catalogVideoCursor.value + 1; i < catalogVideoSources.value.length; i++) {
      const cand = catalogVideoSources.value[i];
      if (cand?.stream_url && cand.stream_url !== activeVideoUrl.value) {
        catalogVideoCursor.value = i;
        const site = formatVideoSourceSite(cand.provider, cand.source_site, cand.stream_url);
        void persistOnlineVideoSource(
          cand.stream_url,
          resolveStreamKind(cand.stream_type),
          `${site || cand.source_label} (${cand.quality || cand.stream_type.toUpperCase()})`,
          cand.proxy_required,
          cand.duration_sec ? cand.duration_sec * 1000 : undefined,
          site,
          cand.qualities
        );
        return cand;
      }
    }
    return null;
  }

  async function startHlsStream(
    audioTrackIndex = 0,
    startSec = 0,
    lowBitrate720p = false,
    targetHeight = 0
  ): Promise<void> {
    if (!projectId.value) return;
    const { data } = await apiClient.POST('/api/projects/{id}/media/hls/start', {
      params: { path: { id: projectId.value } },
      body: {
        audio_track_index: audioTrackIndex,
        start_sec: startSec,
        low_bitrate_720p: lowBitrate720p,
        target_height: targetHeight > 0 ? targetHeight : undefined,
      },
    });
    if (data?.playlist_url) {
      activeVideoUrl.value = `${data.playlist_url}?v=${Date.now()}`;
      activeVideoKind.value = 'hls';
      activeLocalHlsHeight.value = targetHeight || (lowBitrate720p ? 720 : 0);
    }
  }

  return {
    activeVideoUrl,
    activeVideoKind,
    activeVideoLabel,
    activeVideoSourceSite,
    activeVideoProxyRequired,
    activeVideoQualities,
    activeLocalHlsHeight,
    localSyncplayFileName,
    localSyncplayFingerprint,
    mediaDurationSec,
    catalogLoading,
    catalogLoadingStatus,
    catalogVideoSources,
    catalogVideoCursor,
    resetVideoState,
    resolveDefaultVideoSource,
    setOnlineVideoSource,
    persistOnlineVideoSource,
    setCatalogVideoSources,
    tryNextCatalogVideoFallback,
    startHlsStream,
  };
}
