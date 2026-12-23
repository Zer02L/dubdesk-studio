<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import type { CatalogItem, KPMirrorItem } from '../api/client';
import {
  type KinopoiskMirrorSource,
  type TorrentSearchItem,
  type TorrentVideoFile,
  useCatalogStore,
} from '../stores/catalog';
import CatalogSearchPane from './catalog/CatalogSearchPane.vue';
import EpisodeDetailsPane from './catalog/EpisodeDetailsPane.vue';
import KinopoiskDetailsPane from './catalog/KinopoiskDetailsPane.vue';
import KinopoiskSearchPane from './catalog/KinopoiskSearchPane.vue';
import TorrentDetailsPane from './catalog/TorrentDetailsPane.vue';
import TorrentSearchPane from './catalog/TorrentSearchPane.vue';

const emit = defineEmits<{
  (e: 'applied-to-studio'): void;
  (e: 'go-to-casting'): void;
}>();

const catalogStore = useCatalogStore();
const browseMode = ref<'catalog' | 'torrents' | 'kinopoisk'>('catalog');
const torrentPane = ref<'list' | 'details'>('list');
const kpPane = ref<'list' | 'details'>('list');
const launchingFileId = ref<number | null>(null);
const launchingKpId = ref<string | null>(null);

const isCatalogMode = computed(() => browseMode.value === 'catalog');
const isCatalogDetailsView = computed(() => isCatalogMode.value && catalogStore.catalogPane === 'details');
const isKinopoiskDetailsView = computed(() => browseMode.value === 'kinopoisk' && kpPane.value === 'details');
const activePane = computed(() =>
  isCatalogMode.value ? catalogStore.catalogPane : browseMode.value === 'torrents' ? torrentPane.value : kpPane.value
);

function inspectItem(item: CatalogItem): void {
  catalogStore.catalogPane = 'details';
  void catalogStore.inspectItem(item);
}

function inspectTorrent(item: TorrentSearchItem): void {
  torrentPane.value = 'details';
  void catalogStore.inspectTorrent(item);
}

function inspectKinopoisk(item: KPMirrorItem): void {
  kpPane.value = 'details';
  void catalogStore.inspectKinopoiskMirror(item);
}

function switchToCatalog(): void {
  browseMode.value = 'catalog';
}

function switchToKinopoisk(): void {
  browseMode.value = 'kinopoisk';
  kpPane.value = 'list';
  if (!catalogStore.kpQuery && catalogStore.query.trim()) {
    void catalogStore.searchKinopoiskMirrors(catalogStore.query.trim());
  }
}

function switchToTorrents(): void {
  browseMode.value = 'torrents';
  torrentPane.value = 'list';
  if (!catalogStore.torrentQuery && catalogStore.query.trim()) {
    void catalogStore.searchTorrents(catalogStore.query.trim());
  }
}

function openTorrentsWithQuery(q: string): void {
  browseMode.value = 'torrents';
  torrentPane.value = 'list';
  const cleaned = q.trim();
  if (cleaned) {
    void catalogStore.searchTorrents(cleaned);
  }
}

async function handlePlayKpSource(source: KinopoiskMirrorSource): Promise<void> {
  if (launchingKpId.value !== null) return;
  launchingKpId.value = source.id;
  try {
    await catalogStore.playKinopoiskMirrorSource(source);
    emit('applied-to-studio');
  } finally {
    launchingKpId.value = null;
  }
}

async function handlePlayTorrentFile(file: TorrentVideoFile): Promise<void> {
  if (launchingFileId.value !== null) return;
  launchingFileId.value = file.id;
  try {
    await catalogStore.playTorrentFile(file, catalogStore.selectedTorrent);
    emit('applied-to-studio');
  } finally {
    launchingFileId.value = null;
  }
}

onMounted(() => {
  if (!catalogStore.hasSearched) {
    void catalogStore.runSearch();
  }
  if (!catalogStore.recommendationsLoaded) {
    void catalogStore.loadRecommendations();
  }
});
</script>

<template>
  <div class="flex h-full min-h-0 flex-1 overflow-hidden lg:grid lg:grid-cols-12">
    <div
      data-testid="catalog-list-pane"
      class="min-h-0 flex-1 flex-col overflow-hidden bg-surface"
      :class="
        isCatalogMode
          ? isCatalogDetailsView
            ? 'hidden'
            : 'flex lg:col-span-12 lg:flex'
          : isKinopoiskDetailsView
            ? 'hidden'
            : activePane === 'list'
              ? 'flex lg:col-span-4 lg:flex lg:flex-initial lg:border-r lg:border-hairline xl:col-span-3'
              : 'hidden lg:col-span-4 lg:flex lg:flex-initial lg:border-r lg:border-hairline xl:col-span-3'
      "
    >
      <div class="shrink-0 border-b border-hairline bg-canvas text-xs">
        <div :class="isCatalogMode ? 'mx-auto w-full max-w-[1440px] px-3 pt-2.5 pb-2 sm:px-4' : 'px-3 pt-2.5 pb-2'">
          <div
            :class="
              isCatalogMode ? 'grid w-full grid-cols-3 gap-1 sm:inline-grid sm:w-[360px]' : 'grid grid-cols-3 gap-1'
            "
          >
            <button
              type="button"
              class="rounded border py-1.5 font-semibold transition-colors"
              :class="
                browseMode === 'catalog'
                  ? 'border-amber bg-amber/20 text-amber'
                  : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
              "
              @click="switchToCatalog"
            >
              Каталог
            </button>
            <button
              type="button"
              class="rounded border py-1.5 font-semibold transition-colors"
              :class="
                browseMode === 'torrents'
                  ? 'border-amber bg-amber/20 text-amber'
                  : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
              "
              @click="switchToTorrents"
            >
              Торренты
            </button>
            <button
              type="button"
              class="rounded border py-1.5 font-semibold transition-colors"
              :class="
                browseMode === 'kinopoisk'
                  ? 'border-amber bg-amber/20 text-amber'
                  : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
              "
              @click="switchToKinopoisk"
            >
              Зеркала КП
            </button>
          </div>
        </div>
      </div>

      <CatalogSearchPane
        v-if="browseMode === 'catalog'"
        v-model:query="catalogStore.query"
        v-model:media-type="catalogStore.mediaType"
        v-model:selected-rec-season="catalogStore.selectedRecSeason"
        :loading="catalogStore.searching"
        :items="catalogStore.items"
        :statuses="catalogStore.statuses"
        :selected-id="catalogStore.selectedId"
        :recommendations="catalogStore.recommendations"
        :recommendation-seasons="catalogStore.recommendationSeasons"
        :recommendations-loading="catalogStore.recommendationsLoading"
        :recommendations-error="catalogStore.recommendationsError"
        @search="catalogStore.runSearch()"
        @retry-recommendations="catalogStore.loadRecommendations(true)"
        @inspect="inspectItem"
      />
      <TorrentSearchPane
        v-else-if="browseMode === 'torrents'"
        v-model:query="catalogStore.torrentQuery"
        v-model:filter="catalogStore.torrentFilter"
        v-model:trusted-only="catalogStore.torrentTrustedOnly"
        :loading="catalogStore.torrentSearching"
        :items="catalogStore.torrentItems"
        :torrserve-available="catalogStore.torrserveAvailable"
        :selected-hash="catalogStore.selectedTorrent?.info_hash || null"
        @search="catalogStore.searchTorrents()"
        @select="inspectTorrent"
      />
      <KinopoiskSearchPane
        v-else
        v-model:query="catalogStore.kpQuery"
        :mirrors="catalogStore.kpMirrors"
        :loading="catalogStore.kpSearching"
        :items="catalogStore.kpItems"
        :statuses="catalogStore.kpStatuses"
        :selected-id="catalogStore.selectedKpItem?.id || catalogStore.selectedKpItem?.title || ''"
        @search="catalogStore.searchKinopoiskMirrors()"
        @select="inspectKinopoisk"
      />
    </div>

    <div
      data-testid="catalog-details-pane"
      class="min-h-0 flex-col overflow-hidden"
      :class="
        isCatalogMode
          ? isCatalogDetailsView
            ? 'flex flex-1 lg:col-span-12'
            : 'hidden'
          : isKinopoiskDetailsView
            ? 'flex flex-1 lg:col-span-12'
            : activePane === 'details'
              ? 'flex flex-1 lg:col-span-8 lg:flex xl:col-span-9'
              : 'hidden lg:col-span-8 lg:flex xl:col-span-9'
      "
    >
      <EpisodeDetailsPane
        v-if="browseMode === 'catalog'"
        :details="catalogStore.details"
        :loading="catalogStore.detailsLoading"
        :show-back-button="true"
        @back="catalogStore.catalogPane = 'list'"
        @go-to-casting="emit('go-to-casting')"
        @applied-to-studio="emit('applied-to-studio')"
        @open-torrents="openTorrentsWithQuery"
      />
      <TorrentDetailsPane
        v-else-if="browseMode === 'torrents'"
        :torrent="catalogStore.selectedTorrent"
        :files="catalogStore.torrentFiles"
        :loading="catalogStore.torrentFilesLoading"
        :error="catalogStore.torrentFilesError"
        :torrserve-available="catalogStore.torrserveAvailable"
        :launching-file-id="launchingFileId"
        :show-back-button="true"
        @back="torrentPane = 'list'"
        @load-magnet="catalogStore.loadTorrentFilesByMagnet($event)"
        @play-file="handlePlayTorrentFile"
      />
      <KinopoiskDetailsPane
        v-else
        :item="catalogStore.selectedKpItem"
        :sources="catalogStore.kpStreams"
        :subtitles="catalogStore.kpSubtitles"
        :players="catalogStore.kpPlayerLinks"
        :statuses="catalogStore.kpStatuses"
        :loading="catalogStore.kpStreamsLoading"
        :launching-id="launchingKpId"
        :show-back-button="true"
        @back="kpPane = 'list'"
        @play-source="handlePlayKpSource"
        @import-subtitle="catalogStore.importKinopoiskMirrorSubtitles($event)"
      />
    </div>
  </div>
</template>
