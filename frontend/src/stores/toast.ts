import { defineStore } from 'pinia';
import { ref } from 'vue';

export type ToastKind = 'success' | 'info' | 'error';

export interface ToastItem {
  id: string;
  kind: ToastKind;
  message: string;
  actionLabel?: string;
  onAction?: () => void;
}

export const useToastStore = defineStore('toast', () => {
  const items = ref<ToastItem[]>([]);
  const timers = new Map<string, ReturnType<typeof setTimeout>>();

  function dismiss(id: string): void {
    const t = timers.get(id);
    if (t) {
      clearTimeout(t);
      timers.delete(id);
    }
    items.value = items.value.filter((item) => item.id !== id);
  }

  function show(
    message: string,
    kind: ToastKind = 'info',
    opts?: { durationMs?: number; actionLabel?: string; onAction?: () => void }
  ): string {
    const id = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    const next: ToastItem = {
      id,
      kind,
      message,
      actionLabel: opts?.actionLabel,
      onAction: opts?.onAction,
    };
    items.value = [...items.value.slice(-4), next];

    const duration = opts?.durationMs ?? (kind === 'error' || opts?.actionLabel ? 6000 : 3800);
    if (duration > 0) {
      timers.set(
        id,
        setTimeout(() => {
          dismiss(id);
        }, duration)
      );
    }
    return id;
  }

  function success(
    message: string,
    opts?: { durationMs?: number; actionLabel?: string; onAction?: () => void }
  ): string {
    return show(message, 'success', opts);
  }

  function info(message: string, opts?: { durationMs?: number; actionLabel?: string; onAction?: () => void }): string {
    return show(message, 'info', opts);
  }

  function error(message: string, opts?: { durationMs?: number; actionLabel?: string; onAction?: () => void }): string {
    return show(message, 'error', opts);
  }

  return { items, show, success, info, error, dismiss };
});
