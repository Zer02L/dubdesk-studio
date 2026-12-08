<script setup lang="ts">
import { ref } from 'vue';
import { ArrowLeft, Copy, ExternalLink, Film, HardDrive, Link2, Loader2, Play } from '@lucide/vue';
import type { TorrentSearchItem, TorrentVideoFile } from '../../stores/catalog';
import { useToastStore } from '../../stores/toast';

const props = defineProps<{
  torrent: TorrentSearchItem | null;
  files: TorrentVideoFile[];
  loading: boolean;
  error: string;
  torrserveAvailable: boolean;
  launchingFileId?: number | null;
  showBackButton?: boolean;
}>();

const emit = defineEmits<{
  (e: 'play-file', file: TorrentVideoFile): void;
  (e: 'load-magnet', magnetOrHash: string): void;
  (e: 'back'): void;
}>();

const toastStore = useToastStore();
const manualMagnet = ref('');
const fileFilter = ref('');

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '';
  const mb = bytes / (1024 * 1024);
  if (mb >= 1024) return `${(mb / 1024).toFixed(2)} ГБ`;
  return `${Math.round(mb)} МБ`;
}

async function copyMagnet(magnet: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(magnet);
    toastStore.success('Magnet-ссылка скопирована');
  } catch {
    toastStore.error('Не удалось скопировать в буфер обмена');
  }
}

function submitManualMagnet(): void {
  const raw = manualMagnet.value.trim();
  if (!raw) return;
  emit('load-magnet', raw);
}

function filteredFiles(): TorrentVideoFile[] {
  const q = fileFilter.value.trim().toLowerCase();
  if (!q) return props.files;
  return props.files.filter((f) => f.path.toLowerCase().includes(q) || f.name.toLowerCase().includes(q));
}
</script>

<template>
  <section class="flex h-full min-h-0 flex-col bg-canvas text-xs">
    <div
      v-if="showBackButton"
      class="flex shrink-0 items-center border-b border-hairline bg-surface px-3 py-2 lg:hidden"
    >
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded border border-hairline bg-elevated px-2.5 py-1 text-[11px] font-semibold text-ink hover:border-amber/60"
        @click="emit('back')"
      >
        <ArrowLeft class="h-3.5 w-3.5 text-amber" />
        <span>Назад к раздачам</span>
      </button>
    </div>

    <div class="shrink-0 border-b border-hairline bg-surface p-3">
      <form class="flex flex-col gap-2 sm:flex-row sm:items-center" @submit.prevent="submitManualMagnet">
        <div class="relative flex-1">
          <Link2 class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-ink-subtle" />
          <input
            v-model="manualMagnet"
            type="text"
            placeholder="Вставить magnet-ссылку или infohash (40 символов) для RAM-стрима..."
            class="w-full rounded border border-hairline bg-elevated py-1.5 pr-3 pl-8 text-xs text-ink placeholder:text-ink-subtle"
          />
        </div>
        <button
          type="submit"
          :disabled="!manualMagnet.trim() || props.loading"
          class="rounded border border-border-strong bg-elevated px-3 py-1.5 font-semibold text-ink hover:bg-hover disabled:opacity-50"
        >
          Открыть в TorrServe
        </button>
      </form>
    </div>

    <div
      v-if="!props.torrent && props.files.length === 0 && !props.loading"
      class="flex flex-1 flex-col items-center justify-center p-6 text-center text-ink-muted"
    >
      <Film class="mb-2 h-8 w-8 text-ink-subtle" />
      <div class="text-sm font-semibold text-ink">Выберите раздачу слева или вставьте magnet-ссылку</div>
      <div class="mt-1 max-w-md text-[11px] text-ink-subtle">
        TorrServe открывает даже полные сезонники (batch) без скачивания на диск: выберите нужную серию, и .mkv
        автоматически перепакуется в HLS без субтитров.
      </div>
    </div>

    <div v-else class="flex min-h-0 flex-1 flex-col overflow-hidden">
      <div v-if="props.torrent" class="shrink-0 border-b border-hairline bg-surface/60 p-4">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div class="min-w-0 flex-1">
            <h2 class="text-sm font-bold leading-snug text-ink">{{ props.torrent.title }}</h2>
            <div class="mt-1.5 flex flex-wrap items-center gap-2 text-[11px] text-ink-muted">
              <span class="font-semibold text-amber">▲ {{ props.torrent.seeders }} сидов</span>
              <span>• {{ props.torrent.size }}</span>
              <span>• {{ props.torrent.quality }}</span>
              <span class="font-mono text-[10px] text-ink-subtle"
                >Hash: {{ props.torrent.info_hash.slice(0, 12) }}…</span
              >
            </div>
          </div>
          <div class="flex shrink-0 items-center gap-2">
            <button
              type="button"
              class="inline-flex items-center gap-1.5 rounded border border-border-strong bg-elevated px-2.5 py-1.5 font-medium text-ink hover:bg-hover"
              @click="copyMagnet(props.torrent.magnet)"
            >
              <Copy class="h-3.5 w-3.5" />
              Magnet
            </button>
            <a
              v-if="props.torrent.nyaa_url"
              :href="props.torrent.nyaa_url"
              target="_blank"
              rel="noopener noreferrer"
              class="inline-flex items-center gap-1.5 rounded border border-hairline bg-elevated px-2.5 py-1.5 font-medium text-ink-muted hover:text-ink"
            >
              <ExternalLink class="h-3.5 w-3.5" />
              Nyaa
            </a>
          </div>
        </div>
      </div>

      <div v-if="props.loading" class="flex flex-1 items-center justify-center gap-2 text-ink-muted">
        <Loader2 class="h-5 w-5 animate-spin text-amber" />
        <span>Получение списка серий из TorrServe…</span>
      </div>

      <div v-else-if="props.error" class="p-6 text-center text-amber">
        {{ props.error }}
      </div>

      <div v-else-if="!props.torrserveAvailable && props.files.length === 0" class="p-6 text-center">
        <HardDrive class="mx-auto mb-2 h-7 w-7 text-amber" />
        <div class="text-sm font-semibold text-ink">TorrServe не обнаружен на http://127.0.0.1:8090</div>
        <div class="mt-1 text-[11px] text-ink-muted">
          Запустите TorrServe (или задайте <code class="rounded bg-elevated px-1 py-0.5">DUBDESK_TORRSERVE_URL</code>),
          чтобы смотреть серии прямо из раздачи в плеере без скачивания на диск.
        </div>
      </div>

      <div v-else class="flex min-h-0 flex-1 flex-col overflow-hidden p-4">
        <div class="mb-2 flex items-center justify-between gap-2">
          <div class="font-semibold text-ink">Видеофайлы в раздаче ({{ filteredFiles().length }})</div>
          <input
            v-if="props.files.length > 6"
            v-model="fileFilter"
            type="text"
            placeholder="Фильтр по номеру серии..."
            class="w-48 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink placeholder:text-ink-subtle"
          />
        </div>

        <div class="min-h-0 flex-1 space-y-1.5 overflow-y-auto pr-1">
          <div
            v-for="file in filteredFiles()"
            :key="file.id"
            class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-hairline bg-surface px-3 py-2 hover:border-border-strong sm:flex-nowrap sm:gap-3"
          >
            <div class="min-w-0 flex-1">
              <div class="truncate font-medium text-ink" :title="file.path">{{ file.name }}</div>
              <div class="mt-0.5 flex items-center gap-2 text-[10px] text-ink-subtle">
                <span class="rounded bg-elevated px-1.5 py-0.5 font-mono uppercase text-ink-muted">
                  {{ file.stream_type === 'mkv' ? 'MKV → HLS' : 'MP4' }}
                </span>
                <span>{{ file.quality }}</span>
                <span v-if="file.size_bytes">{{ formatBytes(file.size_bytes) }}</span>
              </div>
            </div>
            <button
              type="button"
              :disabled="props.launchingFileId !== null && props.launchingFileId !== undefined"
              class="inline-flex shrink-0 items-center gap-1.5 rounded bg-amber px-3 py-1.5 font-bold text-canvas hover:bg-amber/90 disabled:opacity-60"
              @click="emit('play-file', file)"
            >
              <Loader2 v-if="props.launchingFileId === file.id" class="h-3.5 w-3.5 animate-spin" />
              <Play v-else class="h-3.5 w-3.5 fill-current" />
              {{ props.launchingFileId === file.id ? 'Запуск…' : 'В плеер' }}
            </button>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
