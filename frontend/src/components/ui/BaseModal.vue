<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, useId } from 'vue';
import { X } from '@lucide/vue';

const props = withDefaults(
  defineProps<{
    open: boolean;
    title: string;
    subtitle?: string;
    maxWidth?: 'md' | 'lg' | '2xl' | '5xl';
    closeLabel?: string;
    bodyClass?: string;
  }>(),
  {
    subtitle: '',
    maxWidth: 'lg',
    closeLabel: 'Закрыть окно',
    bodyClass: 'p-4 sm:p-5',
  }
);

const emit = defineEmits<{
  (e: 'close'): void;
}>();

const titleId = useId();

const widthClass = computed(() => {
  if (props.maxWidth === 'md') return 'sm:max-w-md';
  if (props.maxWidth === '2xl') return 'sm:max-w-2xl';
  if (props.maxWidth === '5xl') return 'sm:max-w-5xl';
  return 'sm:max-w-lg';
});

function onKeyDown(e: KeyboardEvent): void {
  if (props.open && e.key === 'Escape') {
    emit('close');
  }
}

onMounted(() => window.addEventListener('keydown', onKeyDown));
onBeforeUnmount(() => window.removeEventListener('keydown', onKeyDown));
</script>

<template>
  <Teleport to="body">
    <div
      v-if="open"
      class="fixed inset-0 z-50 flex items-end justify-center bg-black/75 p-0 backdrop-blur-xs sm:items-center sm:p-4"
      @click.self="emit('close')"
    >
      <div
        role="dialog"
        aria-modal="true"
        :aria-labelledby="titleId"
        class="safe-pb flex max-h-[92dvh] w-full flex-col overflow-hidden rounded-t-2xl border border-border-strong bg-surface text-xs shadow-2xl sm:max-h-[85vh] sm:rounded-xl"
        :class="widthClass"
      >
        <div class="flex shrink-0 items-center justify-between gap-3 border-b border-hairline px-4 py-3 sm:px-5">
          <div class="flex min-w-0 flex-1 items-center gap-2.5">
            <slot name="icon" />
            <div class="min-w-0 flex-1">
              <h2 :id="titleId" class="truncate font-display text-sm font-bold text-ink">
                {{ title }}
              </h2>
              <p v-if="subtitle" class="truncate text-[11px] text-ink-muted">
                {{ subtitle }}
              </p>
            </div>
            <slot name="header-extra" />
          </div>

          <button
            type="button"
            :aria-label="closeLabel"
            class="shrink-0 rounded p-1.5 text-ink-muted transition-colors hover:bg-hover hover:text-ink focus-visible:ring-2 focus-visible:ring-amber"
            @click="emit('close')"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <slot name="subheader" />

        <div class="min-h-0 flex-1 overflow-y-auto" :class="bodyClass">
          <slot />
        </div>

        <slot name="footer" />
      </div>
    </div>
  </Teleport>
</template>
