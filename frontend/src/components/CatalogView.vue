<script setup lang="ts">
import { onMounted, ref } from 'vue';
import {
  apiClient,
  normalizeCatalogDetails,
  normalizeSearchResponse,
  type CatalogDetails,
  type CatalogItem,
  type ProviderStatus,
} from '../api/client';
import { useToastStore } from '../stores/toast';
import CatalogSearchPane from './catalog/CatalogSearchPane.vue';
import EpisodeDetailsPane from './catalog/EpisodeDetailsPane.vue';

const emit = defineEmits<{
  (e: 'applied-to-studio'): void;
}>();

const toastStore = useToastStore();

const query = ref('Cowboy Bebop');
const mediaType = ref<'all' | 'anime' | 'series' | 'movie'>('all');
const searching = ref(false);
const items = ref<CatalogItem[]>([]);
const statuses = ref<ProviderStatus[]>([]);

const selectedId = ref<string | null>(null);
const detailsLoading = ref(false);
const details = ref<CatalogDetails | null>(null);

async function runSearch(): Promise<void> {
  searching.value = true;
  try {
    const { data, error } = await apiClient.GET('/api/catalog/search', {
      params: {
        query: {
          q: query.value.trim(),
          type: mediaType.value,
          limit: 16,
        },
      },
    });
    if (error || !data) {
      toastStore.error('Не удалось выполнить поиск по каталогу');
      return;
    }
    const norm = normalizeSearchResponse(data);
    items.value = norm.items;
    statuses.value = norm.statuses;
  } finally {
    searching.value = false;
  }
}

async function selectItem(item: CatalogItem): Promise<void> {
  selectedId.value = item.id;
  detailsLoading.value = true;
  try {
    const extId = item.id.includes(':') ? item.id.split(':').slice(1).join(':') : item.id;
    const { data, error } = await apiClient.GET('/api/catalog/details', {
      params: {
        query: {
          provider: item.provider,
          id: item.provider === 'cinemeta' ? item.id : extId,
        },
      },
    });
    if (error || !data) {
      details.value = { item, characters: [], episodes: [] };
      return;
    }
    details.value = normalizeCatalogDetails(data);
  } finally {
    detailsLoading.value = false;
  }
}

onMounted(() => {
  void runSearch();
});
</script>

<template>
  <div class="grid h-full min-h-0 flex-1 overflow-hidden lg:grid-cols-12">
    <div class="min-h-0 overflow-hidden lg:col-span-4 xl:col-span-3">
      <CatalogSearchPane
        v-model:query="query"
        v-model:media-type="mediaType"
        :loading="searching"
        :items="items"
        :statuses="statuses"
        :selected-id="selectedId"
        @search="runSearch"
        @select="selectItem"
      />
    </div>
    <div class="min-h-0 overflow-hidden lg:col-span-8 xl:col-span-9">
      <EpisodeDetailsPane
        :details="details"
        :loading="detailsLoading"
        @applied-to-studio="emit('applied-to-studio')"
      />
    </div>
  </div>
</template>
