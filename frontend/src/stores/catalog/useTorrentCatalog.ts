import { ref } from 'vue';
import { apiClient, type CatalogItem, type OnlineVideoSource } from '../../api/client';
import { resolveStreamKind } from '../../utils/studioConstants';
import type { useProjectStore } from '../project';
import type { useToastStore } from '../toast';
import { parseTorrentReleaseMeta } from './mediaHelpers';

export interface TorrentSearchItem {
  title: string;
  info_hash: string;
  magnet: string;
  nyaa_url?: string;
  seeders: number;
  size: string;
  category: string;
  quality: string;
  is_clean_raw: boolean;
  trusted: boolean;
  source_tracker?: string;
}

export interface TorrentVideoFile {
  id: number;
  name: string;
  path: string;
  size_bytes: number;
  stream_url: string;
  stream_type: string;
  quality: string;
}

type ProjectStore = ReturnType<typeof useProjectStore>;
type ToastStore = ReturnType<typeof useToastStore>;

export function useTorrentCatalog(opts: {
  projectStore: ProjectStore;
  toastStore: ToastStore;
  getDetailsItem: () => CatalogItem | null | undefined;
}) {
  const { projectStore, toastStore, getDetailsItem } = opts;

  const torrentQuery = ref('');
  const torrentFilter = ref<'raw' | 'clean_web' | 'all'>('raw');
  const torrentTrustedOnly = ref(false);
  const torrentSearching = ref(false);
  const torrentItems = ref<TorrentSearchItem[]>([]);
  const torrserveAvailable = ref(false);
  const selectedTorrent = ref<TorrentSearchItem | null>(null);
  const torrentFiles = ref<TorrentVideoFile[]>([]);
  const torrentFilesLoading = ref(false);
  const torrentFilesError = ref('');
  let torrentSearchSeq = 0;
  let torrentFilesSeq = 0;

  async function searchTorrents(overrideQuery?: string): Promise<void> {
    if (overrideQuery !== undefined) {
      torrentQuery.value = overrideQuery;
    }
    const q = torrentQuery.value.trim();
    if (!q) {
      torrentItems.value = [];
      return;
    }
    const token = ++torrentSearchSeq;
    torrentSearching.value = true;
    try {
      const { data, error } = await apiClient.GET('/api/catalog/torrents/search', {
        params: { query: { q, filter: torrentFilter.value, trusted_only: torrentTrustedOnly.value } },
      });
      if (token !== torrentSearchSeq) return;
      if (error) {
        toastStore.error('Ошибка поиска на Nyaa.si');
        return;
      }
      torrserveAvailable.value = Boolean(data?.torrserve_available);
      torrentItems.value = (data?.items || []) as TorrentSearchItem[];
    } catch {
      if (token === torrentSearchSeq) {
        toastStore.error('Не удалось выполнить поиск на Nyaa.si');
      }
    } finally {
      if (token === torrentSearchSeq) {
        torrentSearching.value = false;
      }
    }
  }

  async function loadTorrentFilesByMagnet(magnetOrHash: string): Promise<void> {
    const raw = magnetOrHash.trim();
    if (!raw) return;
    const token = ++torrentFilesSeq;
    torrentFilesLoading.value = true;
    torrentFilesError.value = '';
    torrentFiles.value = [];
    try {
      const { data, error } = await apiClient.POST('/api/catalog/torrents/files', {
        body: { magnet_or_hash: raw },
      });
      if (token !== torrentFilesSeq) return;
      if (error || !data) {
        torrentFilesError.value = 'Не удалось получить список файлов из TorrServe (проверьте, запущен ли TorrServe)';
        return;
      }
      torrserveAvailable.value = true;
      torrentFiles.value = (data.files || []) as TorrentVideoFile[];
    } catch {
      if (token === torrentFilesSeq) {
        torrentFilesError.value = 'Ошибка соединения с TorrServe';
      }
    } finally {
      if (token === torrentFilesSeq) {
        torrentFilesLoading.value = false;
      }
    }
  }

  async function inspectTorrent(item: TorrentSearchItem): Promise<void> {
    selectedTorrent.value = item;
    if (!torrserveAvailable.value) {
      torrentFiles.value = [];
      torrentFilesError.value = '';
      return;
    }
    await loadTorrentFilesByMagnet(item.magnet || item.info_hash);
  }

  async function playTorrentFile(file: TorrentVideoFile, item?: TorrentSearchItem | null): Promise<void> {
    if (!projectStore.projectId) {
      await projectStore.ensureInitialProject();
    }
    const label = `nyaa.si · ${file.quality || file.stream_type.toUpperCase()} · ${file.name}`;
    const srcCandidate: OnlineVideoSource = {
      id: `nyaa-${file.id}`,
      title: item?.title || file.name,
      provider: 'nyaa_torrserve',
      source_site: 'nyaa.si',
      source_label: 'nyaa.si (TorrServe · Без субт.)',
      stream_url: file.stream_url,
      stream_type: file.stream_type,
      quality: file.quality,
      audio_type: 'original',
      audio_label: 'Оригинал JP',
      language: 'jp',
      subtitle_mode: 'none',
      exact_match: true,
      is_original_audio: true,
      has_subtitles: false,
      has_russian_dub: false,
      proxy_required: false,
      score: 300,
    };
    projectStore.setCatalogVideoSources([srcCandidate], 0);
    await projectStore.persistOnlineVideoSource(
      file.stream_url,
      resolveStreamKind(file.stream_type),
      label,
      false,
      undefined,
      'nyaa.si'
    );
    toastStore.success(`Запущен поток: ${file.name}`);

    // Automatically link subtitles from the MKV track or validated Crunchyroll/external match.
    const parsedMeta = parseTorrentReleaseMeta(file.name, item?.title || '');
    const activeItem = getDetailsItem();
    try {
      const subRes = await projectStore.importBestSubtitles({
        title: parsedMeta.title || activeItem?.title_en || activeItem?.title_ru,
        title_en: activeItem?.title_en || parsedMeta.title,
        title_ru: activeItem?.title_ru,
        imdb_id: activeItem?.imdb_id,
        type: activeItem?.type || 'anime',
        mal_id: activeItem?.mal_id,
        season: parsedMeta.season || 1,
        episode: parsedMeta.episode || 1,
        video_filename: file.name,
      });
      if (subRes.count > 0) {
        toastStore.success(
          `Субтитры синхронизированы: ${subRes.primary_filename || subRes.primary_lang} (${subRes.count} репл.)`
        );
      } else {
        toastStore.info('Субтитры с указанием персонажей (RU/EN) не найдены');
      }
    } catch {
      toastStore.info('Субтитры с указанием персонажей (RU/EN) не найдены');
    }
  }

  return {
    torrentQuery,
    torrentFilter,
    torrentTrustedOnly,
    torrentSearching,
    torrentItems,
    torrserveAvailable,
    selectedTorrent,
    torrentFiles,
    torrentFilesLoading,
    torrentFilesError,
    searchTorrents,
    inspectTorrent,
    loadTorrentFilesByMagnet,
    playTorrentFile,
  };
}
