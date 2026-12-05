<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue';
import {
  AudioLines,
  Clock,
  Download,
  Globe,
  Loader2,
  Play,
  Search,
  Square,
  Upload,
  X,
} from '@lucide/vue';
import {
  apiClient,
  normalizeAudioTracksResponse,
  proxiedMediaUrl,
  uploadAudioTrackMultipart,
  type OnlineAudioTrack,
} from '../api/client';
import { useProjectStore } from '../stores/project';
import { useToastStore } from '../stores/toast';
import { formatDurationShort } from '../utils/studioConstants';

const props = defineProps<{
  open: boolean;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
}>();

const projectStore = useProjectStore();
const toastStore = useToastStore();

const tab = ref<'online' | 'timings'>('online');
const loading = ref(false);
const importingId = ref<string | null>(null);
const tracks = ref<OnlineAudioTrack[]>([]);
const queryTitle = ref('');
const shiftMsInput = ref(0);
const playingUrl = ref('');
const audioInputEl = ref<HTMLInputElement | null>(null);

let previewEl: HTMLAudioElement | null = null;

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      queryTitle.value =
        projectStore.snapshot?.project.title_en ||
        projectStore.snapshot?.project.title_ru ||
        'Cowboy Bebop';
      if (tracks.value.length === 0) {
        void searchOnlineAudio();
      }
    } else {
      stopPreview();
    }
  },
  { immediate: true }
);

function stopPreview(): void {
  if (previewEl) {
    previewEl.pause();
    previewEl = null;
  }
  playingUrl.value = '';
}

function togglePreview(tr: OnlineAudioTrack): void {
  if (playingUrl.value === tr.audio_url) {
    stopPreview();
    return;
  }
  stopPreview();
  const mode = tr.kind === 'video-audio' || tr.audio_url.includes('.m3u8') ? 'audio' : 'stream';
  const el = new Audio(proxiedMediaUrl(tr.audio_url, mode));
  previewEl = el;
  playingUrl.value = tr.audio_url;
  el.onended = () => {
    playingUrl.value = '';
  };
  el.onerror = () => {
    playingUrl.value = '';
    toastStore.error('Не удалось воспроизвести предпрослушивание потока');
  };
  void el.play().catch(() => {
    playingUrl.value = '';
  });
}

async function searchOnlineAudio(): Promise<void> {
  const snap = projectStore.snapshot;
  loading.value = true;
  try {
    const ep = snap?.episode;
    const { data } = await apiClient.GET('/api/catalog/audio', {
      params: {
        query: {
          title: queryTitle.value.trim(),
          title_en: queryTitle.value.trim(),
          title_ru: snap?.project.title_ru,
          imdb_id: ep?.imdb_id,
          mal_id: ep?.mal_id,
          anilibria_id: ep?.anilibria_id,
          season: ep?.season || 1,
          episode: ep?.episode_num || 1,
        },
      },
    });
    if (data) {
      tracks.value = normalizeAudioTracksResponse(data).tracks;
    }
  } finally {
    loading.value = false;
  }
}

async function importTrack(tr: OnlineAudioTrack): Promise<void> {
  importingId.value = tr.id;
  try {
    await projectStore.importAudioFromUrl({
      url: tr.audio_url,
      name: tr.title,
      source: tr.provider,
      kind: tr.kind,
    });
    toastStore.success(`Дорожка «${tr.title.slice(0, 32)}» импортирована в проект`);
    emit('close');
  } catch (err) {
    toastStore.error(
      err instanceof Error
        ? err.message
        : 'Для извлечения аудио из онлайн HLS/видео нужен FFmpeg (или загрузите локальный файл)'
    );
  } finally {
    importingId.value = null;
  }
}

async function handleLocalAudioUpload(e: Event): Promise<void> {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = '';
  if (!file || !projectStore.projectId) return;
  try {
    await uploadAudioTrackMultipart(projectStore.projectId, file, { source: 'upload' });
    await projectStore.openProject(projectStore.projectId);
    toastStore.success(`Аудиофайл «${file.name}» добавлен на таймлайн`);
    emit('close');
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Ошибка загрузки аудио');
  }
}

async function applyShift(): Promise<void> {
  if (!shiftMsInput.value) return;
  try {
    await projectStore.shiftAllCues(shiftMsInput.value);
    toastStore.success(`Тайминги всех реплик сдвинуты на ${shiftMsInput.value} мс`);
    shiftMsInput.value = 0;
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Ошибка сдвига');
  }
}

onBeforeUnmount(stopPreview);
</script>

<template>
  <div
    v-if="open"
    class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs"
    @click.self="emit('close')"
  >
    <input ref="audioInputEl" type="file" accept="audio/*" class="hidden" @change="handleLocalAudioUpload" />

    <div class="flex max-h-[85vh] w-full max-w-2xl flex-col rounded-xl border border-border-strong bg-surface text-xs shadow-2xl">
      <div class="flex items-center justify-between border-b border-hairline px-5 py-3">
        <div class="flex items-center gap-2 font-display text-sm font-bold text-ink">
          <AudioLines class="h-4 w-4 text-teal" />
          <span>Онлайн-дорожки и коррекция таймингов</span>
        </div>
        <button
          type="button"
          class="rounded p-1 text-ink-muted hover:bg-hover hover:text-ink"
          @click="emit('close')"
        >
          <X class="h-4 w-4" />
        </button>
      </div>

      <div class="flex border-b border-hairline bg-[#111318] px-5 pt-2">
        <button
          type="button"
          class="border-b-2 px-3 py-2 text-xs font-semibold transition-colors"
          :class="tab === 'online' ? 'border-amber text-amber' : 'border-transparent text-ink-muted hover:text-ink'"
          @click="tab = 'online'"
        >
          Онлайн-аудио и дорожки из видео
        </button>
        <button
          type="button"
          class="border-b-2 px-3 py-2 text-xs font-semibold transition-colors"
          :class="tab === 'timings' ? 'border-amber text-amber' : 'border-transparent text-ink-muted hover:text-ink'"
          @click="tab = 'timings'"
        >
          Файл + Сдвиг таймингов
        </button>
      </div>

      <div class="min-h-0 flex-1 overflow-y-auto p-5">
        <div v-if="tab === 'online'" class="space-y-3">
          <form class="flex gap-2" @submit.prevent="searchOnlineAudio">
            <div class="relative flex-1">
              <Search class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-ink-subtle" />
              <input
                v-model="queryTitle"
                type="text"
                placeholder="Название аниме или фильма..."
                class="w-full rounded border border-hairline bg-elevated py-1.5 pr-2 pl-8 text-xs text-ink"
              />
            </div>
            <button
              type="submit"
              :disabled="loading"
              class="rounded bg-amber px-3.5 py-1.5 font-bold text-canvas hover:bg-amber/90"
            >
              {{ loading ? 'Поиск...' : 'Найти' }}
            </button>
          </form>

          <div v-if="loading" class="flex items-center justify-center gap-2 py-10 text-ink-muted">
            <Loader2 class="h-4 w-4 animate-spin text-amber" />
            <span>Поиск аудиопотоков на Archive.org и видеоисточниках...</span>
          </div>
          <div v-else-if="tracks.length === 0" class="rounded-lg border border-dashed border-hairline p-8 text-center text-ink-muted">
            Аудиодорожки не найдены. Попробуйте другое название или загрузите локальный файл.
          </div>
          <div v-else class="space-y-2">
            <div
              v-for="tr in tracks"
              :key="tr.id"
              class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-hairline bg-elevated/80 p-3"
            >
              <div class="min-w-0 flex-1 space-y-0.5">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span class="rounded bg-teal/15 px-1.5 py-0.2 font-mono-tabular text-[10px] font-bold uppercase text-teal">
                    {{ tr.language }}
                  </span>
                  <span class="rounded bg-canvas px-1.5 py-0.2 text-[10px] text-ink-muted">{{ tr.format }}</span>
                  <span v-if="tr.duration_sec" class="font-mono-tabular text-[10px] text-ink-subtle">
                    {{ formatDurationShort(tr.duration_sec) }}
                  </span>
                </div>
                <p class="truncate font-semibold text-ink">{{ tr.title }}</p>
                <p class="truncate text-[10px] text-ink-muted">{{ tr.source_label }}</p>
              </div>

              <div class="flex shrink-0 items-center gap-1.5">
                <button
                  type="button"
                  class="flex items-center gap-1 rounded border border-hairline bg-canvas px-2.5 py-1.5 text-[11px] text-ink hover:border-amber/60"
                  @click="togglePreview(tr)"
                >
                  <Square v-if="playingUrl === tr.audio_url" class="h-3 w-3 text-rose-400 fill-current" />
                  <Play v-else class="h-3 w-3 text-amber" />
                  <span>{{ playingUrl === tr.audio_url ? 'Стоп' : 'Слушать' }}</span>
                </button>
                <button
                  type="button"
                  :disabled="importingId === tr.id"
                  class="flex items-center gap-1 rounded bg-teal px-2.5 py-1.5 text-[11px] font-bold text-canvas hover:opacity-90 disabled:opacity-50"
                  @click="importTrack(tr)"
                >
                  <Download class="h-3 w-3" />
                  <span>{{ importingId === tr.id ? '...' : 'На таймлайн' }}</span>
                </button>
              </div>
            </div>
          </div>
        </div>

        <div v-else class="space-y-4">
          <div class="rounded-lg border border-hairline bg-elevated p-4">
            <h4 class="mb-1.5 flex items-center gap-1.5 font-display font-bold text-ink">
              <Upload class="h-4 w-4 text-amber" />
              Загрузить локальный аудиофайл (M&amp;E / Вокал / Референс)
            </h4>
            <p class="mb-3 text-[11px] text-ink-muted">
              WAV, MP3, OGG, M4A, FLAC автоматически преобразуются в стемы с формой волны `.peaks`.
            </p>
            <button
              type="button"
              class="rounded bg-amber px-4 py-1.5 font-bold text-canvas hover:bg-amber/90"
              @click="audioInputEl?.click()"
            >
              Выбрать аудиофайл...
            </button>
          </div>

          <div class="rounded-lg border border-hairline bg-elevated p-4">
            <h4 class="mb-1.5 flex items-center gap-1.5 font-display font-bold text-ink">
              <Clock class="h-4 w-4 text-amber" />
              Глобальный сдвиг таймингов всех реплик
            </h4>
            <p class="mb-3 text-[11px] text-ink-muted">
              Удобно, если видео-рип начинается с логотипа/опенинга позже или раньше субтитров.
            </p>
            <div class="flex flex-wrap items-center gap-2">
              <input
                v-model.number="shiftMsInput"
                type="number"
                step="100"
                class="w-32 rounded border border-border-strong bg-canvas px-2.5 py-1.5 font-mono-tabular text-ink"
              />
              <span class="text-ink-muted">мс</span>
              <button
                type="button"
                class="rounded bg-amber px-3.5 py-1.5 font-bold text-canvas hover:bg-amber/90"
                @click="applyShift"
              >
                Применить сдвиг
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
