import { ref } from 'vue';
import {
  apiClient,
  normalizeKPMirrorSearchResponse,
  normalizeKPMirrorStreamResponse,
  proxiedMediaUrl,
  type KPMirrorItem,
  type KPMirrorSearchResponse,
  type KPMirrorStreamResponse,
  type OnlineVideoSource,
  type ProviderStatus,
  type SubtitleTrack,
} from '../../api/client';
import { formatVideoSourceSite, resolveStreamKind } from '../../utils/studioConstants';
import type { useProjectStore } from '../project';
import type { useToastStore } from '../toast';

type ProjectStore = ReturnType<typeof useProjectStore>;
type ToastStore = ReturnType<typeof useToastStore>;

export interface KinopoiskMirrorSource extends OnlineVideoSource {
  proxied_url: string;
}

/**
 * Isolated "Зеркала Кинопоиска" catalog function. Search fan-out and stream
 * resolution live in the backend adapter; this composable only keeps UI state
 * and hands a chosen clean original-audio stream + subtitle files to the studio.
 */
export function useKinopoiskMirrors(opts: { projectStore: ProjectStore; toastStore: ToastStore }) {
  const { projectStore, toastStore } = opts;

  const kpQuery = ref('');
  const kpSearching = ref(false);
  const kpItems = ref<KPMirrorItem[]>([]);
  const kpMirrors = ref<string[]>([]);
  const kpStatuses = ref<ProviderStatus[]>([]);
  const selectedKpItem = ref<KPMirrorItem | null>(null);
  const kpStreamsLoading = ref(false);
  const kpStreams = ref<KinopoiskMirrorSource[]>([]);
  const kpSubtitles = ref<SubtitleTrack[]>([]);
  const kpPlayerLinks = ref<KPMirrorStreamResponse['players']>([]);
  let kpSearchSeq = 0;
  let kpStreamsSeq = 0;

  async function searchKinopoiskMirrors(overrideQuery?: string): Promise<void> {
    if (overrideQuery !== undefined) kpQuery.value = overrideQuery;
    const q = kpQuery.value.trim();
    const token = ++kpSearchSeq;
    kpSearching.value = true;
    try {
      const { data, error } = await apiClient.GET('/api/catalog/kinopoisk/search', {
        params: { query: { q, limit: 16 } },
      });
      if (token !== kpSearchSeq) return;
      if (error || !data) {
        toastStore.error('Не удалось выполнить поиск по зеркалам Кинопоиска');
        return;
      }
      const norm: KPMirrorSearchResponse = normalizeKPMirrorSearchResponse(data);
      kpItems.value = norm.items;
      kpMirrors.value = norm.mirrors;
      kpStatuses.value = norm.statuses;
    } catch {
      if (token === kpSearchSeq) toastStore.error('Ошибка соединения с зеркалами Кинопоиска');
    } finally {
      if (token === kpSearchSeq) kpSearching.value = false;
    }
  }

  async function inspectKinopoiskMirror(item: KPMirrorItem, season = 0, episode = 0): Promise<void> {
    selectedKpItem.value = item;
    kpStreams.value = [];
    kpSubtitles.value = [];
    kpPlayerLinks.value = [];
    const token = ++kpStreamsSeq;
    kpStreamsLoading.value = true;
    try {
      const { data, error } = await apiClient.GET('/api/catalog/kinopoisk/streams', {
        params: { query: { id: item.id, title: item.id ? '' : item.title, type: item.type, season, episode } },
      });
      if (token !== kpStreamsSeq) return;
      if (error || !data) {
        toastStore.error('Не удалось получить потоки с зеркала Кинопоиска');
        return;
      }
      const norm = normalizeKPMirrorStreamResponse(data);
      kpStreams.value = norm.sources.map((s) => ({ ...s, proxied_url: proxiedMediaUrl(s.stream_url) }));
      kpSubtitles.value = norm.subtitles;
      kpPlayerLinks.value = norm.players;
      kpStatuses.value = norm.statuses;
    } catch {
      if (token === kpStreamsSeq) toastStore.error('Ошибка соединения с плеером зеркала');
    } finally {
      if (token === kpStreamsSeq) kpStreamsLoading.value = false;
    }
  }

  async function playKinopoiskMirrorSource(source: KinopoiskMirrorSource): Promise<void> {
    if (!projectStore.projectId) await projectStore.ensureInitialProject();
    if (!projectStore.projectId) {
      toastStore.error('Сначала создайте проект');
      return;
    }
    const site = formatVideoSourceSite(source.provider, source.source_site, source.stream_url);
    projectStore.setCatalogVideoSources(kpStreams.value, kpStreams.value.indexOf(source));
    await projectStore.persistOnlineVideoSource(
      source.proxied_url || source.stream_url,
      resolveStreamKind(source.stream_type),
      source.source_label || `Зеркала Кинопоиска · ${source.quality || 'поток'}`,
      source.proxy_required,
      source.duration_sec ? source.duration_sec * 1000 : undefined,
      site
    );
    toastStore.success(`Запущен поток: ${source.source_label || site}`);
  }

  async function importKinopoiskMirrorSubtitles(track: SubtitleTrack, asSecondary = false): Promise<void> {
    if (!projectStore.projectId) await projectStore.ensureInitialProject();
    if (!projectStore.projectId) {
      toastStore.error('Сначала создайте проект');
      return;
    }
    try {
      const ok = await projectStore.importSubtitlesFromUrl(track.url, asSecondary);
      if (ok) {
        toastStore.success(`Субтитры импортированы: ${track.lang_label || track.lang}`);
      } else {
        toastStore.error('Не удалось скачать файл субтитров с зеркала');
      }
    } catch {
      toastStore.error('Не удалось импортировать субтитры с зеркала');
    }
  }

  return {
    kpQuery,
    kpSearching,
    kpItems,
    kpMirrors,
    kpStatuses,
    selectedKpItem,
    kpStreamsLoading,
    kpStreams,
    kpSubtitles,
    kpPlayerLinks,
    searchKinopoiskMirrors,
    inspectKinopoiskMirror,
    playKinopoiskMirrorSource,
    importKinopoiskMirrorSubtitles,
  };
}
