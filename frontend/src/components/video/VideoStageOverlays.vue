<script setup lang="ts">
import { AlertTriangle, Loader2, Upload } from '@lucide/vue';

const props = defineProps<{
  hasVideo: boolean;
  storyboardFrame: { src: string; caption: string };
  uploadStatus: string;
  catalogLoading: boolean;
  catalogLoadingStatus: string;
  autoplayBlocked: boolean;
  dragOver: boolean;
}>();

const emit = defineEmits<{
  (e: 'toggle-play'): void;
  (e: 'open-video-url'): void;
  (e: 'trigger-upload'): void;
  (e: 'unlock-autoplay'): void;
}>();
</script>

<template>
  <!-- Crisp 3-frame Storyboard fallback when no video stream is loaded -->
  <div
    v-if="!props.hasVideo"
    class="relative flex h-full w-full cursor-pointer items-center justify-center overflow-hidden"
    @click="emit('toggle-play')"
  >
    <img
      :src="props.storyboardFrame.src"
      alt="Раскадровка серии"
      loading="lazy"
      decoding="async"
      class="h-full w-full object-cover opacity-55 transition-opacity duration-300"
    />
    <div class="pointer-events-none absolute inset-0 bg-gradient-to-t from-black/80 via-black/25 to-black/60" />

    <div
      class="pointer-events-none absolute top-2.5 left-2.5 flex items-center gap-2 rounded bg-black/65 px-2.5 py-1 text-[11px] text-ink-muted backdrop-blur-xs sm:top-3 sm:left-3"
    >
      <span>{{ props.storyboardFrame.caption }}</span>
    </div>

    <div
      v-if="!props.uploadStatus && !props.catalogLoading"
      class="pointer-events-auto relative z-10 mx-3 flex max-w-[92%] flex-col items-center gap-2 rounded-xl border border-border-strong/70 bg-surface/85 px-4 py-2.5 text-center shadow-2xl backdrop-blur-xs sm:px-5 sm:py-3"
      @click.stop
    >
      <p class="text-xs font-medium text-ink">Видео не прикреплено — активен режим раскадровки</p>
      <div class="flex flex-wrap items-center justify-center gap-2">
        <button
          type="button"
          class="rounded bg-amber px-3 py-1 text-[11px] font-bold text-canvas hover:bg-amber/90"
          @click="emit('open-video-url')"
        >
          Подключить URL / HLS
        </button>
        <button
          type="button"
          class="flex items-center gap-1 rounded border border-border-strong bg-elevated px-2.5 py-1 text-[11px] text-ink hover:border-amber/60"
          @click="emit('trigger-upload')"
        >
          <Upload class="h-3.5 w-3.5 text-amber" />
          Загрузить файл
        </button>
      </div>
    </div>
  </div>

  <!-- Autoplay unblock prompt for guest browsers in LAN Room -->
  <div
    v-if="props.autoplayBlocked"
    class="absolute inset-0 z-30 flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs"
  >
    <button
      type="button"
      class="flex items-center gap-2 rounded-lg bg-amber px-4 py-2 text-xs font-bold text-canvas shadow-xl hover:bg-amber/90"
      @click="emit('unlock-autoplay')"
    >
      <AlertTriangle class="h-4 w-4" />
      Нажмите, чтобы синхронизировать звук и видео с комнатой
    </button>
  </div>

  <div
    v-if="props.catalogLoading"
    class="absolute inset-0 z-30 flex flex-col items-center justify-center gap-2 bg-black/80 p-4 text-center backdrop-blur-xs"
  >
    <Loader2 class="h-6 w-6 animate-spin text-amber" />
    <p class="text-xs font-semibold text-ink">
      {{ props.catalogLoadingStatus || 'Загрузка видео из каталога...' }}
    </p>
  </div>

  <div
    v-if="props.uploadStatus"
    class="absolute inset-0 z-30 flex items-center justify-center bg-black/75 text-xs text-amber"
  >
    {{ props.uploadStatus }}
  </div>

  <div
    v-if="props.dragOver"
    class="pointer-events-none absolute inset-3 z-30 flex items-center justify-center rounded-lg border-2 border-dashed border-amber bg-amber/10 text-xs font-semibold text-amber"
  >
    Отпустите видеофайл для импорта в проект
  </div>
</template>
