<script setup lang="ts">
import { ref, watch } from 'vue';
import { Film, Globe, Link2, RotateCcw, Upload, X } from '@lucide/vue';
import { uploadMediaMultipart } from '../api/client';
import { useProjectStore } from '../stores/project';
import { useToastStore } from '../stores/toast';
import { formatVideoSourceSite } from '../utils/studioConstants';

const props = defineProps<{
  open: boolean;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
}>();

const projectStore = useProjectStore();
const toastStore = useToastStore();

const urlInput = ref('');
const useProxy = ref(false);
const uploading = ref(false);
const fileInputEl = ref<HTMLInputElement | null>(null);

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      urlInput.value =
        projectStore.activeVideoUrl && !projectStore.activeVideoUrl.startsWith('blob:')
          ? projectStore.activeVideoUrl
          : '';
      useProxy.value = projectStore.activeVideoProxyRequired;
    }
  },
  { immediate: true }
);

function applyUrl(): void {
  const raw = urlInput.value.trim();
  if (!raw) {
    resetToStoryboard();
    return;
  }
  const kind = raw.toLowerCase().includes('.m3u8') ? 'hls' : 'mp4';
  const site = formatVideoSourceSite(undefined, undefined, raw);
  const label = site ? `${site} · ${kind.toUpperCase()}` : kind === 'hls' ? 'HLS по URL' : 'MP4 по URL';
  void projectStore.persistOnlineVideoSource(
    raw,
    kind,
    label,
    useProxy.value,
    undefined,
    site
  );
  toastStore.success(`Видеопоток подключён (${site || 'URL'})`);
  emit('close');
}

function resetToStoryboard(): void {
  projectStore.setOnlineVideoSource('', '', '', false);
  toastStore.info('Включён режим раскадровки серии');
  emit('close');
}

async function handleFile(e: Event): Promise<void> {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = '';
  if (!file || !projectStore.projectId) return;
  uploading.value = true;
  try {
    await uploadMediaMultipart(projectStore.projectId, file);
    await projectStore.openProject(projectStore.projectId);
    await projectStore.startHlsStream(0, 0, false);
    toastStore.success(`Видео «${file.name}» загружено и нарезано в HLS`);
    emit('close');
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Ошибка загрузки видео');
  } finally {
    uploading.value = false;
  }
}
</script>

<template>
  <div
    v-if="open"
    class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs"
    @click.self="emit('close')"
  >
    <input ref="fileInputEl" type="file" accept="video/*,.mkv" class="hidden" @change="handleFile" />

    <div class="w-full max-w-lg rounded-xl border border-border-strong bg-surface p-5 text-xs shadow-2xl">
      <div class="mb-4 flex items-center justify-between border-b border-hairline pb-3">
        <div class="flex items-center gap-2 font-display text-sm font-bold text-ink">
          <Film class="h-4 w-4 text-amber" />
          <span>Источник видео монитора</span>
        </div>
        <button
          type="button"
          class="rounded p-1 text-ink-muted hover:bg-hover hover:text-ink"
          @click="emit('close')"
        >
          <X class="h-4 w-4" />
        </button>
      </div>

      <form class="space-y-3" @submit.prevent="applyUrl">
        <div>
          <label class="mb-1 block text-[11px] font-medium text-ink-muted">
            Прямая ссылка (.m3u8 HLS или .mp4 HTTPS)
          </label>
          <div class="relative">
            <Link2 class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-ink-subtle" />
            <input
              v-model="urlInput"
              type="url"
              placeholder="https://cache.libria.fun/.../master.m3u8"
              class="w-full rounded border border-border-strong bg-elevated py-2 pr-3 pl-8 text-xs text-ink placeholder:text-ink-subtle"
            />
          </div>
        </div>

        <label class="flex cursor-pointer items-center justify-between rounded border border-hairline bg-elevated/70 px-3 py-2 text-[11px] text-ink-muted">
          <span class="flex items-center gap-1.5">
            <Globe class="h-3.5 w-3.5 text-teal" />
            Проксировать через сервер (если блокирует CORS)
          </span>
          <input v-model="useProxy" type="checkbox" class="accent-amber" />
        </label>

        <div class="flex flex-wrap items-center justify-between gap-2 pt-2">
          <div class="flex items-center gap-1.5">
            <button
              type="button"
              :disabled="uploading"
              class="flex items-center gap-1.5 rounded border border-border-strong bg-elevated px-3 py-1.5 font-medium text-ink hover:border-amber/60"
              @click="fileInputEl?.click()"
            >
              <Upload class="h-3.5 w-3.5 text-amber" />
              <span>{{ uploading ? 'Загрузка...' : 'Загрузить файл' }}</span>
            </button>
            <button
              type="button"
              class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2.5 py-1.5 text-ink-muted hover:text-ink"
              @click="resetToStoryboard"
            >
              <RotateCcw class="h-3.5 w-3.5" />
              <span>Раскадровка</span>
            </button>
          </div>

          <button
            type="submit"
            class="rounded bg-amber px-4 py-1.5 font-bold text-canvas hover:bg-amber/90"
          >
            Подключить URL
          </button>
        </div>
      </form>
    </div>
  </div>
</template>
