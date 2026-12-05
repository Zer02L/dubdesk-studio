<script setup lang="ts">
import { computed, ref } from 'vue';
import { Download, FileText, FolderArchive, Sparkles, X } from '@lucide/vue';
import { exportDownloadUrl, subtitleExportUrl } from '../api/client';
import { useProjectStore } from '../stores/project';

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
  <div
    v-if="open"
    class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs"
    @click.self="emit('close')"
  >
    <div class="w-full max-w-lg rounded-xl border border-border-strong bg-surface p-5 text-xs shadow-2xl">
      <div class="mb-4 flex items-center justify-between border-b border-hairline pb-3">
        <div class="flex items-center gap-2 font-display text-sm font-bold text-ink">
          <Download class="h-4 w-4 text-amber" />
          <span>Быстрый экспорт проекта</span>
        </div>
        <button
          type="button"
          class="rounded p-1 text-ink-muted hover:bg-hover hover:text-ink"
          @click="emit('close')"
        >
          <X class="h-4 w-4" />
        </button>
      </div>

      <div class="space-y-4">
        <div class="space-y-2">
          <div class="flex items-center justify-between">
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
          <div class="grid grid-cols-3 gap-2">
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
            class="flex w-full items-center justify-center gap-2 rounded bg-amber py-2 font-bold text-canvas hover:bg-amber/90"
            @click="emit('open-daw'); emit('close')"
          >
            <Sparkles class="h-4 w-4" />
            <span>Перейти в студию рендера FFmpeg (MKV/MP4 + нейросеть)</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
