<script setup lang="ts">
import { onMounted, ref } from 'vue';
import type { CatalogItem } from '../api/client';
import { type TorrentVideoFile, useCatalogStore } from '../stores/catalog';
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
const launchingFileId = ref<number | null>(null);

function inspectItem(item: CatalogItem): void {
  void catalogStore.inspectItem(item);
}

function switchToTorrents(): void {
  browseMode.value = 'torrents';
  if (!catalogStore.torrentQuery && catalogStore.query.trim()) {
    void catalogStore.searchTorrents(catalogStore.query.trim());
  }
}

function openTorrentsWithQuery(q: string): void {
  browseMode.value = 'torrents';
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
  <div class="grid h-full min-h-0 flex-1 overflow-hidden lg:grid-cols-12">
    <div class="flex min-h-0 flex-col overflow-hidden border-r border-hairline bg-surface lg:col-span-4 xl:col-span-3">
      <div class="grid shrink-0 grid-cols-2 gap-1 border-b border-hairline bg-canvas px-3 pt-2.5 pb-2 text-xs">
        <button
          type="button"
          class="rounded border py-1.5 font-semibold transition-colors"
          :class="
            browseMode === 'catalog'
              ? 'border-amber bg-amber/20 text-amber'
              : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
          "
          @click="browseMode = 'catalog'"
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
        @select="catalogStore.inspectTorrent($event)"
      />
    </div>
    <div class="min-h-0 overflow-hidden lg:col-span-8 xl:col-span-9">
      <EpisodeDetailsPane
        v-if="browseMode === 'catalog'"
        :details="catalogStore.details"
        :loading="catalogStore.detailsLoading"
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
        @load-magnet="catalogStore.loadTorrentFilesByMagnet($event)"
        @play-file="handlePlayTorrentFile"
      />
    </div>
  </div>
</template>
