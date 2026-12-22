<script setup lang="ts">
import { ref, watch } from 'vue';
import { Check, Settings2 } from '@lucide/vue';
import { useDismissible } from '../../composables/useDismissible';
import type { PlayerQualityOption } from './playerQuality';

const props = withDefaults(
  defineProps<{
    options: PlayerQualityOption[];
    activeId: string;
    triggerLabel: string;
  }>(),
  {
    options: () => [],
    activeId: '',
    triggerLabel: '',
  }
);

const emit = defineEmits<{
  (e: 'select', option: PlayerQualityOption): void;
  (e: 'open-change', open: boolean): void;
}>();

const open = ref(false);
const rootEl = ref<HTMLElement | null>(null);

useDismissible(open, [rootEl], () => {
  open.value = false;
});

watch(open, (val) => {
  emit('open-change', val);
});

function chooseOption(opt: PlayerQualityOption): void {
  emit('select', opt);
  open.value = false;
}
</script>

<template>
  <div v-if="props.options.length > 0" ref="rootEl" class="relative shrink-0">
    <button
      type="button"
      aria-label="Выбор качества видео"
      :aria-expanded="open"
      title="Качество видео (FHD – 480p)"
      class="flex items-center gap-1 rounded border px-2 py-1 font-mono-tabular text-xs font-semibold transition-colors"
      :class="
        open
          ? 'border-amber bg-amber/20 text-amber'
          : 'border-hairline bg-elevated text-ink hover:border-amber/60 hover:text-amber'
      "
      @click="open = !open"
    >
      <Settings2 class="h-3.5 w-3.5 shrink-0 text-amber" />
      <span>{{ props.triggerLabel || 'Авто' }}</span>
    </button>

    <div
      v-if="open"
      data-testid="video-quality-popover"
      class="absolute right-0 bottom-full z-50 mb-1.5 w-[min(12.5rem,calc(100vw-1.5rem))] overflow-hidden rounded-xl border border-border-strong bg-surface/98 p-1.5 text-xs shadow-2xl backdrop-blur-md"
      @click.stop
    >
      <div class="px-2 py-1 font-display text-[11px] font-bold text-ink">Качество видео</div>
      <div class="space-y-0.5">
        <button
          v-for="opt in props.options"
          :key="opt.id"
          type="button"
          class="flex w-full items-center justify-between gap-2 rounded-lg px-2 py-1.5 text-left transition-colors"
          :class="opt.id === props.activeId ? 'bg-amber/15 font-semibold text-amber' : 'text-ink hover:bg-hover'"
          @click="chooseOption(opt)"
        >
          <span class="flex items-center gap-1.5">
            <Check v-if="opt.id === props.activeId" class="h-3.5 w-3.5 shrink-0 text-amber" />
            <span v-else class="inline-block h-3.5 w-3.5 shrink-0" />
            <span class="font-mono-tabular">{{ opt.label }}</span>
          </span>
          <span
            v-if="opt.badge"
            class="rounded px-1.5 py-0.5 font-mono-tabular text-[10px] font-semibold"
            :class="opt.id === props.activeId ? 'bg-amber/20 text-amber' : 'bg-elevated text-ink-muted'"
          >
            {{ opt.badge }}
          </span>
        </button>
      </div>
      <div
        v-if="props.options.length === 1"
        class="mt-1 border-t border-hairline px-2 pt-1.5 pb-0.5 text-[10px] leading-snug text-ink-muted"
      >
        Другие разрешения в этом потоке недоступны
      </div>
    </div>
  </div>
</template>
