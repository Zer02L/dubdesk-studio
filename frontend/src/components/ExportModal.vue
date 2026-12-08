<script setup lang="ts">
import { computed, ref } from 'vue';
import { Download, FileText, FolderArchive, Sparkles } from '@lucide/vue';
import { exportDownloadUrl, subtitleExportUrl } from '../api/client';
import { useProjectStore } from '../stores/project';
import BaseModal from './ui/BaseModal.vue';

defineProps<{
  open: boolean;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'open-daw'): void;
}>();

const projectStore = useProjectStore();
const includeSpeaker = ref(true);

const pid = computed(() => projectStore.projectId);
</script>

<template>
  <BaseModal
    :open="open"
    title="Быстрый экспорт проекта"
    max-width="lg"
    close-label="Закрыть экспорт"
    @close="emit('close')"
  >
    <template #icon>
      <Download class="h-4 w-4 shrink-0 text-amber" />
    </template>

    <div class="space-y-4">
      <div class="space-y-2">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="flex items-center gap-1.5 font-semibold text-ink">
            <FileText class="h-3.5 w-3.5 text-amber" />
            Субтитры и сценарий
          </span>
          <label class="flex cursor-pointer items-center gap-1.5 text-[11px] text-ink-muted">
            <input v-model="includeSpeaker" type="checkbox" class="accent-amber" />
            <span>Имя роли в SRT/VTT</span>
          </label>
        </div>

        <div class="grid grid-cols-2 gap-2 sm:grid-cols-4">
          <a
            v-if="pid"
            :href="subtitleExportUrl(pid, 'ass', includeSpeaker)"
            class="flex items-center justify-center rounded border border-hairline bg-elevated py-2 font-bold text-ink hover:border-amber"
          >
            ASS (Стиль)
          </a>
          <a
            v-if="pid"
            :href="subtitleExportUrl(pid, 'srt', includeSpeaker)"
            class="flex items-center justify-center rounded border border-hairline bg-elevated py-2 font-bold text-ink hover:border-amber"
          >
            SRT
          </a>
          <a
            v-if="pid"
            :href="subtitleExportUrl(pid, 'vtt', includeSpeaker)"
            class="flex items-center justify-center rounded border border-hairline bg-elevated py-2 font-bold text-ink hover:border-amber"
          >
            VTT
          </a>
          <a
            v-if="pid"
            :href="subtitleExportUrl(pid, 'csv', includeSpeaker)"
            class="flex items-center justify-center rounded border border-hairline bg-elevated py-2 font-bold text-ink hover:border-amber"
          >
            CSV Скрипт
          </a>
        </div>
      </div>

      <div class="space-y-2 border-t border-hairline pt-3">
        <span class="flex items-center gap-1.5 font-semibold text-ink">
          <FolderArchive class="h-3.5 w-3.5 text-teal" />
          DAW-проекты и стемы
        </span>
        <div class="grid grid-cols-1 gap-2 sm:grid-cols-3">
          <a
            v-if="pid"
            :href="exportDownloadUrl(pid, 'rpp')"
            class="flex items-center justify-center rounded border border-hairline bg-elevated py-2 font-semibold text-ink hover:border-teal"
          >
            REAPER .RPP
          </a>
          <a
            v-if="pid"
            :href="exportDownloadUrl(pid, 'otio')"
            class="flex items-center justify-center rounded border border-hairline bg-elevated py-2 font-semibold text-ink hover:border-teal"
          >
            OpenTimelineIO
          </a>
          <a
            v-if="pid"
            :href="exportDownloadUrl(pid, 'stems.zip')"
            class="flex items-center justify-center rounded border border-hairline bg-elevated py-2 font-semibold text-ink hover:border-teal"
          >
            Стемы .ZIP
          </a>
        </div>
      </div>

      <div class="border-t border-hairline pt-3">
        <button
          type="button"
          class="flex w-full items-center justify-center gap-2 rounded bg-amber px-3 py-2 font-bold text-canvas hover:bg-amber/90"
          @click="
            emit('open-daw');
            emit('close');
          "
        >
          <Sparkles class="h-4 w-4 shrink-0" />
          <span>Перейти в студию рендера FFmpeg (MKV/MP4 + нейросеть)</span>
        </button>
      </div>
    </div>
  </BaseModal>
</template>
