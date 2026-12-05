<script setup lang="ts">
import { onMounted } from 'vue';
import type { CatalogItem } from '../api/client';
import { useCatalogStore } from '../stores/catalog';
import CatalogSearchPane from './catalog/CatalogSearchPane.vue';
import EpisodeDetailsPane from './catalog/EpisodeDetailsPane.vue';

const emit = defineEmits<{
  (e: 'applied-to-studio'): void;
}>();

const catalogStore = useCatalogStore();

function selectAndOpenInStudio(item: CatalogItem): void {
  emit('applied-to-studio');
  void catalogStore.openItemInStudio(item);
}

function inspectItem(item: CatalogItem): void {
  void catalogStore.inspectItem(item);
}

onMounted(() => {
  if (!catalogStore.hasSearched) {
    void catalogStore.runSearch();
  }
});
</script>

<template>
  <div class="grid h-full min-h-0 flex-1 overflow-hidden lg:grid-cols-12">
    <div class="min-h-0 overflow-hidden lg:col-span-4 xl:col-span-3">
      <CatalogSearchPane
        v-model:query="catalogStore.query"
        v-model:media-type="catalogStore.mediaType"
        :loading="catalogStore.searching"
        :items="catalogStore.items"
        :statuses="catalogStore.statuses"
        :selected-id="catalogStore.selectedId"
        @search="catalogStore.runSearch()"
        @select="selectAndOpenInStudio"
        @inspect="inspectItem"
      />
    </div>
    <div class="min-h-0 overflow-hidden lg:col-span-8 xl:col-span-9">
      <EpisodeDetailsPane
        :details="catalogStore.details"
        :loading="catalogStore.detailsLoading"
        @applied-to-studio="emit('applied-to-studio')"
      />
    </div>
  </div>
</template>
