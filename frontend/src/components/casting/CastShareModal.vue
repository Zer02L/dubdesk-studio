<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import {
  Check,
  ChevronDown,
  Copy,
  Download,
  ExternalLink,
  Eye,
  EyeOff,
  FileText,
  Image as ImageIcon,
  Loader2,
  Send,
  Share2,
  X,
} from '@lucide/vue';
import { sendDiscordWebhookMultipart, type ActorWorkload } from '../../api/client';
import { useCatalogStore } from '../../stores/catalog';
import { charactersInCurrentEpisode, effectiveCastCharacters, useProjectStore } from '../../stores/project';
import { useToastStore } from '../../stores/toast';
import BaseModal from '../ui/BaseModal.vue';
import {
  buildCastCardFilename,
  buildCastDiscordMarkdown,
  canvasToPngBlob,
  computeCastCardMetrics,
  isValidDiscordWebhookUrl,
  loadCastCardImages,
  renderCastCardToCanvas,
  type CastCardInput,
  type CastCardLayout,
  type CastCardScope,
} from './castCardRenderer';
import { isHighDialogueCharacter, isMainCharacterRole, sortCharactersForCasting } from './useRoleAssignment';

const WEBHOOK_STORAGE_KEY = 'dubdesk_discord_webhook_url';

const props = defineProps<{
  open: boolean;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
}>();

const projectStore = useProjectStore();
const catalogStore = useCatalogStore();
const toastStore = useToastStore();

const layout = ref<CastCardLayout>('cards');
const scope = ref<CastCardScope>('episode');
const showCueCount = ref(true);
const showActorSummary = ref(true);
const showHeader = ref(true);
const showGender = ref(true);
const customNote = ref('');

const discordOpen = ref(false);
const webhookUrl = ref('');
const rememberWebhook = ref(true);
const showWebhookUrl = ref(false);
const includeMarkdownWithWebhook = ref(true);

const rendering = ref(false);
const renderError = ref('');
const previewUrl = ref('');
const pngBlob = ref<Blob | null>(null);
const renderedDims = ref<{ width: number; height: number } | null>(null);
const fileSizeBytes = ref(0);

const copyingImage = ref(false);
const imageCopied = ref(false);
const textCopied = ref(false);
const sendingWebhook = ref(false);

const imageCache = new Map<string, HTMLImageElement | null>();
let renderEpoch = 0;
let noteTimer: ReturnType<typeof setTimeout> | null = null;
let imageCopiedTimer: ReturnType<typeof setTimeout> | null = null;
let textCopiedTimer: ReturnType<typeof setTimeout> | null = null;

function readSavedWebhook(): string {
  try {
    return localStorage.getItem(WEBHOOK_STORAGE_KEY) || '';
  } catch {
    return '';
  }
}

function saveWebhook(url: string): void {
  try {
    if (url) {
      localStorage.setItem(WEBHOOK_STORAGE_KEY, url);
    } else {
      localStorage.removeItem(WEBHOOK_STORAGE_KEY);
    }
  } catch {
    // Ignore storage errors (private mode / quota)
  }
}

function revokePreviewUrl(): void {
  if (previewUrl.value) {
    URL.revokeObjectURL(previewUrl.value);
    previewUrl.value = '';
  }
}

const snap = computed(() => projectStore.snapshot);
const prep = computed(() => catalogStore.episodePrep);

const title = computed(
  () => prep.value?.title || snap.value?.project.title_ru || snap.value?.project.title_en || 'Распределение ролей'
);

const episodeBadge = computed(() => {
  const ep = snap.value?.episode;
  const mediaType = prep.value?.mediaType || ep?.media_type;
  if (mediaType === 'movie') return 'Фильм';
  if (ep && (ep.season || ep.episode_num)) {
    const s = String(ep.season || 1).padStart(2, '0');
    const e = String(ep.episode_num || 1).padStart(2, '0');
    return `S${s}E${e}`;
  }
  return prep.value?.subtitle || '';
});

const subtitle = computed(() => (episodeBadge.value ? `${title.value} · ${episodeBadge.value}` : title.value));
const posterUrl = computed(() => snap.value?.episode?.poster_url || '');
const actors = computed(() => snap.value?.actors || []);
const totalCues = computed(() => (snap.value?.cues || []).length);

const cueCountByChar = computed(() => {
  const map = new Map<string, number>();
  for (const cue of snap.value?.cues || []) {
    if (!cue.character_id) continue;
    map.set(cue.character_id, (map.get(cue.character_id) || 0) + 1);
  }
  return map;
});

const workloadsByActor = computed(() => {
  const map = new Map<string, ActorWorkload>();
  for (const w of projectStore.workload?.workloads || []) {
    map.set(w.actor.id, w);
  }
  return map;
});

const episodeCharacters = computed(() => charactersInCurrentEpisode(snap.value));
const allCharacters = computed(() => snap.value?.characters || []);
const unassignedCharacters = computed(() => effectiveCastCharacters(snap.value).filter((ch) => !ch.actor_id));

const scopedCharacters = computed(() => {
  const base =
    scope.value === 'all'
      ? allCharacters.value
      : scope.value === 'unassigned'
        ? unassignedCharacters.value
        : episodeCharacters.value;
  return sortCharactersForCasting(base, cueCountByChar.value, totalCues.value);
});

const cardInput = computed<CastCardInput>(() => ({
  title: title.value,
  episodeBadge: episodeBadge.value,
  posterUrl: posterUrl.value,
  characters: scopedCharacters.value,
  actors: actors.value,
  cueCountByChar: cueCountByChar.value,
  totalCues: totalCues.value,
  workloadsByActor: workloadsByActor.value,
  isMainFn: (ch) => isMainCharacterRole(ch.role),
  isHighDialogueFn: (charId) => isHighDialogueCharacter(cueCountByChar.value.get(charId) || 0, totalCues.value),
  options: {
    layout: layout.value,
    scope: scope.value,
    showCueCount: showCueCount.value,
    showActorSummary: showActorSummary.value,
    showHeader: showHeader.value,
    showGender: showGender.value,
    customNote: customNote.value,
  },
}));

const estimatedMetrics = computed(() => computeCastCardMetrics(cardInput.value));
const displayDims = computed(() => renderedDims.value || estimatedMetrics.value);
const filename = computed(() => buildCastCardFilename(title.value, episodeBadge.value));

const formattedFileSize = computed(() => {
  const bytes = fileSizeBytes.value;
  if (bytes <= 0) return '';
  if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} КБ`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} МБ`;
});

const webhookTrimmed = computed(() => webhookUrl.value.trim());
const webhookValid = computed(() => isValidDiscordWebhookUrl(webhookTrimmed.value));
const showWebhookError = computed(() => webhookTrimmed.value.length > 0 && !webhookValid.value);

async function renderCard(): Promise<void> {
  if (!props.open) return;
  const epoch = ++renderEpoch;
  const input = cardInput.value;

  if (input.characters.length === 0) {
    rendering.value = false;
    renderError.value = '';
    pngBlob.value = null;
    renderedDims.value = null;
    fileSizeBytes.value = 0;
    revokePreviewUrl();
    return;
  }

  rendering.value = true;
  renderError.value = '';

  try {
    const urls: string[] = [];
    if (input.options.showHeader && input.posterUrl) {
      urls.push(input.posterUrl);
    }
    for (const ch of input.characters) {
      if (ch.avatar_url) urls.push(ch.avatar_url);
    }

    const fontsReady =
      typeof document !== 'undefined' && document.fonts?.ready
        ? Promise.race([document.fonts.ready.catch(() => undefined), new Promise<void>((r) => setTimeout(r, 800))])
        : Promise.resolve();

    const [loadedImages] = await Promise.all([loadCastCardImages(urls, imageCache), fontsReady]);
    if (epoch !== renderEpoch || !props.open) return;

    const canvas = document.createElement('canvas');
    const metrics = renderCastCardToCanvas(canvas, input, loadedImages);
    const blob = await canvasToPngBlob(canvas);
    if (epoch !== renderEpoch || !props.open) return;

    revokePreviewUrl();
    pngBlob.value = blob;
    fileSizeBytes.value = blob.size;
    renderedDims.value = {
      width: Math.round(metrics.width * metrics.dpr),
      height: Math.round(metrics.height * metrics.dpr),
    };
    previewUrl.value = URL.createObjectURL(blob);
  } catch (err) {
    if (epoch !== renderEpoch) return;
    renderError.value = err instanceof Error ? err.message : 'Не удалось сформировать картинку';
  } finally {
    if (epoch === renderEpoch) {
      rendering.value = false;
    }
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) {
      renderEpoch += 1;
      revokePreviewUrl();
      pngBlob.value = null;
      return;
    }
    scope.value = episodeCharacters.value.length > 0 ? 'episode' : 'all';
    showCueCount.value = totalCues.value > 0;
    const saved = readSavedWebhook();
    webhookUrl.value = saved;
    if (saved) {
      discordOpen.value = true;
    }
    imageCopied.value = false;
    textCopied.value = false;
    void renderCard();
  },
  { immediate: true }
);

watch([layout, scope, showCueCount, showActorSummary, showHeader, showGender, scopedCharacters], () => {
  if (!props.open) return;
  void renderCard();
});

watch(customNote, () => {
  if (!props.open) return;
  if (noteTimer) clearTimeout(noteTimer);
  noteTimer = setTimeout(() => {
    void renderCard();
  }, 160);
});

onBeforeUnmount(() => {
  renderEpoch += 1;
  if (noteTimer) clearTimeout(noteTimer);
  if (imageCopiedTimer) clearTimeout(imageCopiedTimer);
  if (textCopiedTimer) clearTimeout(textCopiedTimer);
  revokePreviewUrl();
});

async function copyImageToClipboard(): Promise<void> {
  if (!pngBlob.value || copyingImage.value) return;
  if (
    typeof navigator === 'undefined' ||
    !navigator.clipboard ||
    typeof navigator.clipboard.write !== 'function' ||
    typeof ClipboardItem === 'undefined'
  ) {
    toastStore.info(
      'Буфер обмена картинок недоступен в этом браузере (или по HTTP). Нажмите «Скачать PNG» и перетащите файл в Discord.'
    );
    return;
  }

  copyingImage.value = true;
  try {
    await navigator.clipboard.write([new ClipboardItem({ 'image/png': pngBlob.value })]);
    imageCopied.value = true;
    if (imageCopiedTimer) clearTimeout(imageCopiedTimer);
    imageCopiedTimer = setTimeout(() => {
      imageCopied.value = false;
    }, 2600);
    toastStore.success('Картинка скопирована — вставьте в Discord через Ctrl+V');
  } catch {
    toastStore.error('Не удалось скопировать картинку (возможен лимит HTTP/браузера). Используйте «Скачать PNG».');
  } finally {
    copyingImage.value = false;
  }
}

function downloadPng(): void {
  if (!previewUrl.value || !pngBlob.value) return;
  const link = document.createElement('a');
  link.href = previewUrl.value;
  link.download = filename.value;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
}

function openPreviewInNewTab(): void {
  if (!previewUrl.value) return;
  window.open(previewUrl.value, '_blank', 'noopener,noreferrer');
}

async function copyDiscordMarkdown(): Promise<void> {
  const md = buildCastDiscordMarkdown(cardInput.value);
  if (typeof navigator === 'undefined' || !navigator.clipboard || typeof navigator.clipboard.writeText !== 'function') {
    toastStore.error('Буфер обмена недоступен в этом браузере');
    return;
  }
  try {
    await navigator.clipboard.writeText(md);
    textCopied.value = true;
    if (textCopiedTimer) clearTimeout(textCopiedTimer);
    textCopiedTimer = setTimeout(() => {
      textCopied.value = false;
    }, 2400);
    toastStore.success('Текст списка ролей скопирован для Discord');
  } catch {
    toastStore.error('Не удалось скопировать текст в буфер обмена');
  }
}

async function sendToDiscord(): Promise<void> {
  if (!pngBlob.value || !webhookValid.value || sendingWebhook.value) return;
  sendingWebhook.value = true;
  try {
    const urlToUse = webhookTrimmed.value;
    await sendDiscordWebhookMultipart({
      webhookUrl: urlToUse,
      imageBlob: pngBlob.value,
      filename: filename.value,
      content: includeMarkdownWithWebhook.value ? buildCastDiscordMarkdown(cardInput.value) : undefined,
      username: 'DubDesk Studio',
    });
    if (rememberWebhook.value) {
      saveWebhook(urlToUse);
    } else {
      saveWebhook('');
    }
    toastStore.success('Роли отправлены в канал Discord');
  } catch (err) {
    toastStore.error(err instanceof Error ? err.message : 'Не удалось отправить в Discord');
  } finally {
    sendingWebhook.value = false;
  }
}
</script>

<template>
  <BaseModal
    :open="open"
    title="Поделиться ролями"
    :subtitle="subtitle"
    max-width="5xl"
    body-class="p-0"
    close-label="Закрыть окно отправки ролей"
    @close="emit('close')"
  >
    <template #icon>
      <Share2 class="h-4 w-4 shrink-0 text-amber" />
    </template>

    <div class="flex flex-col lg:min-h-[560px] lg:flex-row">
      <!-- Left preview pane -->
      <div class="flex min-w-0 flex-1 flex-col bg-canvas-deep">
        <div
          class="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-hairline bg-surface/60 px-3.5 py-2 text-xs text-ink-muted"
        >
          <div class="flex flex-wrap items-center gap-2 font-mono-tabular">
            <span>{{ displayDims.width }} × {{ displayDims.height }} px</span>
            <span v-if="formattedFileSize" class="text-ink-subtle">·</span>
            <span v-if="formattedFileSize">{{ formattedFileSize }}</span>
            <span class="text-ink-subtle">·</span>
            <span>{{ scopedCharacters.length }} ролей</span>
          </div>

          <button
            v-if="previewUrl"
            type="button"
            class="inline-flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-xs font-medium text-ink-muted transition-colors hover:border-border-strong hover:text-ink"
            @click="openPreviewInNewTab"
          >
            <ExternalLink class="h-3 w-3" />
            <span>Открыть PNG</span>
          </button>
        </div>

        <div
          class="relative flex min-h-[260px] flex-1 items-start justify-center overflow-auto p-3 sm:p-4 lg:max-h-[72vh]"
        >
          <div
            v-if="rendering && !previewUrl"
            class="flex h-60 flex-col items-center justify-center gap-2 text-sm text-ink-muted"
          >
            <Loader2 class="h-6 w-6 animate-spin text-amber" />
            <span>Собираем картинку с ролями…</span>
          </div>

          <div
            v-else-if="scopedCharacters.length === 0"
            class="flex h-60 flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-hairline px-6 text-center text-sm text-ink-muted"
          >
            <ImageIcon class="h-7 w-7 text-ink-subtle" />
            <span>В выбранном фильтре нет персонажей. Переключите выборку справа.</span>
          </div>

          <div
            v-else-if="renderError"
            class="rounded-lg border border-record/40 bg-record/10 px-4 py-3 text-sm text-record"
          >
            {{ renderError }}
          </div>

          <div v-else-if="previewUrl" class="relative w-full">
            <img
              :src="previewUrl"
              :alt="`Карточка ролей: ${title}`"
              class="mx-auto h-auto max-w-full rounded-lg border border-hairline shadow-2xl transition-opacity"
              :class="rendering ? 'opacity-65' : 'opacity-100'"
            />
            <div
              v-if="rendering"
              class="pointer-events-none absolute top-3 right-3 inline-flex items-center gap-1.5 rounded-md border border-hairline bg-canvas/90 px-2.5 py-1 text-xs font-medium text-amber shadow"
            >
              <Loader2 class="h-3.5 w-3.5 animate-spin" />
              <span>Обновляем…</span>
            </div>
          </div>
        </div>
      </div>

      <!-- Right actions & settings sidebar -->
      <aside
        class="flex w-full shrink-0 flex-col gap-4 border-t border-hairline bg-surface p-4 lg:w-[340px] lg:border-t-0 lg:border-l"
      >
        <!-- Primary actions -->
        <div class="space-y-2">
          <button
            type="button"
            data-testid="copy-cast-image-btn"
            :disabled="!pngBlob || rendering || copyingImage"
            class="flex w-full items-center justify-center gap-2 rounded-lg px-3.5 py-2.5 text-sm font-bold transition-colors disabled:opacity-45"
            :class="imageCopied ? 'bg-ready text-white hover:bg-ready/90' : 'bg-amber text-canvas hover:bg-amber/90'"
            @click="copyImageToClipboard"
          >
            <Check v-if="imageCopied" class="h-4 w-4 shrink-0" />
            <Loader2 v-else-if="copyingImage" class="h-4 w-4 shrink-0 animate-spin" />
            <Copy v-else class="h-4 w-4 shrink-0" />
            <span>{{ imageCopied ? 'Скопировано · Ctrl+V в Discord' : 'Скопировать картинку' }}</span>
          </button>

          <div class="grid grid-cols-2 gap-2">
            <button
              type="button"
              data-testid="download-cast-png-btn"
              :disabled="!pngBlob || rendering"
              class="flex items-center justify-center gap-1.5 rounded-lg border border-hairline bg-elevated px-3 py-2 text-xs font-semibold text-ink transition-colors hover:border-border-strong disabled:opacity-45"
              @click="downloadPng"
            >
              <Download class="h-3.5 w-3.5 shrink-0 text-teal" />
              <span>Скачать PNG</span>
            </button>

            <button
              type="button"
              data-testid="copy-cast-markdown-btn"
              :disabled="scopedCharacters.length === 0"
              class="flex items-center justify-center gap-1.5 rounded-lg border px-3 py-2 text-xs font-semibold transition-colors disabled:opacity-45"
              :class="
                textCopied
                  ? 'border-ready/50 bg-ready/15 text-ready'
                  : 'border-hairline bg-elevated text-ink hover:border-border-strong'
              "
              @click="copyDiscordMarkdown"
            >
              <Check v-if="textCopied" class="h-3.5 w-3.5 shrink-0" />
              <FileText v-else class="h-3.5 w-3.5 shrink-0 text-amber" />
              <span>{{ textCopied ? 'Скопировано' : 'Текст Discord' }}</span>
            </button>
          </div>
        </div>

        <!-- Layout & scope settings -->
        <div class="space-y-3 border-t border-hairline pt-3">
          <div class="space-y-1.5">
            <span class="block text-xs font-semibold text-ink-muted">Формат</span>
            <div class="grid grid-cols-2 gap-1 rounded-lg border border-hairline bg-canvas p-1">
              <button
                type="button"
                data-testid="layout-cards-btn"
                class="rounded-md py-1.5 text-xs font-semibold transition-colors"
                :class="layout === 'cards' ? 'bg-amber text-canvas' : 'text-ink-muted hover:text-ink'"
                @click="layout = 'cards'"
              >
                Карточки ролей
              </button>
              <button
                type="button"
                data-testid="layout-by-actor-btn"
                class="rounded-md py-1.5 text-xs font-semibold transition-colors"
                :class="layout === 'by-actor' ? 'bg-amber text-canvas' : 'text-ink-muted hover:text-ink'"
                @click="layout = 'by-actor'"
              >
                По актёрам
              </button>
            </div>
          </div>

          <div class="space-y-1.5">
            <span class="block text-xs font-semibold text-ink-muted">Роли</span>
            <div class="grid grid-cols-3 gap-1">
              <button
                type="button"
                data-testid="scope-episode-btn"
                class="rounded-md border py-1.5 text-center text-[11px] font-semibold transition-colors"
                :class="
                  scope === 'episode'
                    ? 'border-amber/50 bg-amber/15 text-amber'
                    : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
                "
                @click="scope = 'episode'"
              >
                В серии ({{ episodeCharacters.length }})
              </button>
              <button
                type="button"
                data-testid="scope-unassigned-btn"
                class="rounded-md border py-1.5 text-center text-[11px] font-semibold transition-colors"
                :class="
                  scope === 'unassigned'
                    ? 'border-amber/50 bg-amber/15 text-amber'
                    : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
                "
                @click="scope = 'unassigned'"
              >
                Без ({{ unassignedCharacters.length }})
              </button>
              <button
                type="button"
                data-testid="scope-all-btn"
                class="rounded-md border py-1.5 text-center text-[11px] font-semibold transition-colors"
                :class="
                  scope === 'all'
                    ? 'border-amber/50 bg-amber/15 text-amber'
                    : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
                "
                @click="scope = 'all'"
              >
                Все ({{ allCharacters.length }})
              </button>
            </div>
          </div>

          <div class="grid grid-cols-2 gap-1.5">
            <button
              type="button"
              class="rounded-md border px-2.5 py-1.5 text-left text-xs font-medium transition-colors"
              :class="
                showCueCount
                  ? 'border-teal/45 bg-teal/15 text-teal'
                  : 'border-hairline bg-canvas text-ink-muted hover:text-ink'
              "
              @click="showCueCount = !showCueCount"
            >
              Реплики
            </button>
            <button
              type="button"
              :disabled="layout === 'by-actor'"
              class="rounded-md border px-2.5 py-1.5 text-left text-xs font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-40"
              :class="
                showActorSummary
                  ? 'border-teal/45 bg-teal/15 text-teal'
                  : 'border-hairline bg-canvas text-ink-muted hover:text-ink'
              "
              @click="showActorSummary = !showActorSummary"
            >
              Сводка актёров
            </button>
            <button
              type="button"
              class="rounded-md border px-2.5 py-1.5 text-left text-xs font-medium transition-colors"
              :class="
                showHeader
                  ? 'border-teal/45 bg-teal/15 text-teal'
                  : 'border-hairline bg-canvas text-ink-muted hover:text-ink'
              "
              @click="showHeader = !showHeader"
            >
              Шапка и постер
            </button>
            <button
              type="button"
              class="rounded-md border px-2.5 py-1.5 text-left text-xs font-medium transition-colors"
              :class="
                showGender
                  ? 'border-teal/45 bg-teal/15 text-teal'
                  : 'border-hairline bg-canvas text-ink-muted hover:text-ink'
              "
              @click="showGender = !showGender"
            >
              Пол (М/Ж)
            </button>
          </div>

          <div class="space-y-1">
            <label for="cast-share-note" class="block text-xs font-semibold text-ink-muted"> Подпись / дедлайн </label>
            <div class="relative flex items-center">
              <input
                id="cast-share-note"
                v-model="customNote"
                type="text"
                maxlength="90"
                placeholder="Например: запись до пятницы 20:00"
                class="w-full rounded-md border border-hairline bg-canvas py-1.5 pr-8 pl-2.5 text-xs text-ink placeholder:text-ink-subtle focus:border-amber focus-visible:outline-none"
              />
              <button
                v-if="customNote"
                type="button"
                aria-label="Очистить подпись"
                class="absolute right-1.5 rounded p-1 text-ink-subtle hover:text-ink"
                @click="customNote = ''"
              >
                <X class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
        </div>

        <!-- Collapsible Discord Webhook section -->
        <div class="rounded-lg border border-hairline bg-canvas/70">
          <button
            type="button"
            data-testid="toggle-discord-webhook-btn"
            class="flex w-full items-center justify-between gap-2 px-3 py-2.5 text-left text-xs font-semibold text-ink transition-colors hover:bg-elevated/60"
            @click="discordOpen = !discordOpen"
          >
            <span class="flex items-center gap-2">
              <Send class="h-3.5 w-3.5 text-amber" />
              <span>Отправить в канал Discord</span>
            </span>
            <ChevronDown
              class="h-4 w-4 shrink-0 text-ink-muted transition-transform"
              :class="discordOpen ? 'rotate-180' : ''"
            />
          </button>

          <form
            v-if="discordOpen"
            data-testid="discord-webhook-form"
            class="space-y-2.5 border-t border-hairline p-3"
            @submit.prevent="sendToDiscord"
          >
            <div class="space-y-1">
              <label for="discord-webhook-input" class="block text-[11px] font-medium text-ink-muted">
                Webhook URL канала
              </label>
              <div class="relative flex items-center">
                <input
                  id="discord-webhook-input"
                  v-model="webhookUrl"
                  :type="showWebhookUrl ? 'text' : 'password'"
                  autocomplete="off"
                  spellcheck="false"
                  placeholder="https://discord.com/api/webhooks/..."
                  class="w-full rounded-md border bg-surface py-1.5 pr-8 pl-2.5 font-mono-tabular text-[11px] text-ink placeholder:text-ink-subtle focus-visible:outline-none"
                  :class="showWebhookError ? 'border-record' : 'border-hairline focus:border-amber'"
                />
                <button
                  type="button"
                  :aria-label="showWebhookUrl ? 'Скрыть URL вебхука' : 'Показать URL вебхука'"
                  class="absolute right-1.5 rounded p-1 text-ink-subtle hover:text-ink"
                  @click="showWebhookUrl = !showWebhookUrl"
                >
                  <EyeOff v-if="showWebhookUrl" class="h-3.5 w-3.5" />
                  <Eye v-else class="h-3.5 w-3.5" />
                </button>
              </div>
              <p v-if="showWebhookError" class="text-[11px] text-record">
                Нужна ссылка https://discord.com/api/webhooks/...
              </p>
            </div>

            <div class="space-y-1.5 text-[11px] text-ink-muted">
              <label class="flex cursor-pointer items-center gap-2">
                <input v-model="rememberWebhook" type="checkbox" class="accent-amber" />
                <span>Запомнить вебхук</span>
              </label>
              <label class="flex cursor-pointer items-center gap-2">
                <input v-model="includeMarkdownWithWebhook" type="checkbox" class="accent-amber" />
                <span>Прикрепить список ролей текстом</span>
              </label>
            </div>

            <button
              type="submit"
              data-testid="send-discord-webhook-btn"
              :disabled="!pngBlob || !webhookValid || sendingWebhook || rendering"
              class="flex w-full items-center justify-center gap-1.5 rounded-md bg-teal px-3 py-2 text-xs font-bold text-canvas transition-colors hover:opacity-90 disabled:opacity-45"
            >
              <Loader2 v-if="sendingWebhook" class="h-3.5 w-3.5 animate-spin" />
              <Send v-else class="h-3.5 w-3.5" />
              <span>{{ sendingWebhook ? 'Отправляем…' : 'Отправить в Discord' }}</span>
            </button>

            <p class="text-[11px] leading-snug text-ink-subtle">Discord: Настройки канала → Интеграции → Вебхуки</p>
          </form>
        </div>
      </aside>
    </div>
  </BaseModal>
</template>
