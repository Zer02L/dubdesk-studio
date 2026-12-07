<script setup lang="ts">
import { CheckCircle2, Info, AlertCircle, X } from '@lucide/vue';
import { useToastStore, type ToastItem } from '../stores/toast';

const toastStore = useToastStore();

function runAction(item: ToastItem): void {
  item.onAction?.();
  toastStore.dismiss(item.id);
}
</script>

<template>
  <div
    aria-live="polite"
    aria-atomic="false"
    class="pointer-events-none fixed inset-x-3 bottom-[4.5rem] z-50 flex flex-col gap-2 sm:inset-x-auto sm:right-4 sm:bottom-4 sm:w-full sm:max-w-sm"
  >
    <div
      v-for="item in toastStore.items"
      :key="item.id"
      role="status"
      class="pointer-events-auto flex items-start gap-2.5 rounded-lg border bg-elevated px-3 py-2.5 text-xs shadow-lg"
      :class="
        item.kind === 'error'
          ? 'border-record/60 text-ink'
          : item.kind === 'success'
            ? 'border-ready/50 text-ink'
            : 'border-border-strong text-ink'
      "
    >
      <CheckCircle2 v-if="item.kind === 'success'" class="mt-0.5 h-4 w-4 shrink-0 text-ready" />
      <AlertCircle v-else-if="item.kind === 'error'" class="mt-0.5 h-4 w-4 shrink-0 text-record" />
      <Info v-else class="mt-0.5 h-4 w-4 shrink-0 text-amber" />

      <div class="min-w-0 flex-1 space-y-1.5">
        <p class="leading-snug text-ink">{{ item.message }}</p>
        <button
          v-if="item.actionLabel && item.onAction"
          type="button"
          class="rounded bg-amber px-2 py-0.5 text-[11px] font-bold text-canvas hover:opacity-90"
          @click="runAction(item)"
        >
          {{ item.actionLabel }}
        </button>
      </div>

      <button
        type="button"
        aria-label="Закрыть уведомление"
        class="shrink-0 rounded p-0.5 text-ink-subtle hover:bg-hover hover:text-ink"
        @click="toastStore.dismiss(item.id)"
      >
        <X class="h-3.5 w-3.5" />
      </button>
    </div>
  </div>
</template>
