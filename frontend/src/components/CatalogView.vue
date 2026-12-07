<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import type { CatalogItem } from '../api/client';
import { type TorrentSearchItem, type TorrentVideoFile, useCatalogStore } from '../stores/catalog';
import CatalogSearchPane from './catalog/CatalogSearchPane.vue';
import EpisodeDetailsPane from './catalog/EpisodeDetailsPane.vue';
import TorrentDetailsPane from './catalog/TorrentDetailsPane.vue';
import TorrentSearchPane from './catalog/TorrentSearchPane.vue';

const emit = defineEmits<{
  (e: 'applied-to-studio'): void;
  (e: 'go-to-casting'): void;
}>();

const catalogStore = useCatalogStore();
const browseMode = ref<'catalog' | 'torrents'>('catalog');
const torrentPane = ref<'list' | 'details'>('list');
const launchingFileId = ref<number | null>(null);

const isCatalogDetailsView = computed(
  () => browseMode.value === 'catalog' && catalogStore.catalogPane === 'details'
);

function inspectItem(item: CatalogItem): void {
  catalogStore.catalogPane = 'details';
  void catalogStore.inspectItem(item);
}

function inspectTorrent(item: TorrentSearchItem): void {
  torrentPane.value = 'details';
  void catalogStore.inspectTorrent(item);
}

function switchToCatalog(): void {
  browseMode.value = 'catalog';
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
});
</script>

<template>
  <div class="flex h-full min-h-0 flex-1 overflow-hidden lg:grid lg:grid-cols-12">
    <div
      class="min-h-0 flex-1 flex-col overflow-hidden bg-surface lg:col-span-4 lg:border-r lg:border-hairline xl:col-span-3"
      :class="
        isCatalogDetailsView
          ? 'hidden'
          : (browseMode === 'catalog' ? catalogStore.catalogPane : torrentPane) === 'list'
            ? 'flex lg:flex lg:flex-initial'
            : 'hidden lg:flex lg:flex-initial'
      "
    >
      <div class="grid shrink-0 grid-cols-2 gap-1 border-b border-hairline bg-canvas px-3 pt-2.5 pb-2 text-xs">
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
          Торренты (Nyaa)
        </button>
      </div>

      <CatalogSearchPane
        v-if="browseMode === 'catalog'"
        v-model:query="catalogStore.query"
        v-model:media-type="catalogStore.mediaType"
        :loading="catalogStore.searching"
        :items="catalogStore.items"
        :statuses="catalogStore.statuses"
        :selected-id="catalogStore.selectedId"
        @search="catalogStore.runSearch()"
        @inspect="inspectItem"
      />
      <TorrentSearchPane
        v-else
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
    </div>

    <div
      class="min-h-0 flex-col overflow-hidden"
      :class="
        isCatalogDetailsView
          ? 'flex flex-1 lg:col-span-12'
          : (browseMode === 'catalog' ? catalogStore.catalogPane : torrentPane) === 'details'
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
        v-else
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
    </div>
  </div>
</template>
