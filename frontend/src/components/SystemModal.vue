<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { Copy, Check, Globe, Terminal, ShieldCheck, ShieldAlert, X, RefreshCw } from '@lucide/vue';
import { useProjectStore } from '../stores/project';
import { useSystemStore } from '../stores/system';
import { useToastStore } from '../stores/toast';

const props = defineProps<{
  open: boolean;
  initialTab?: 'network' | 'ffmpeg';
}>();

const emit = defineEmits<{
  (e: 'close'): void;
}>();

const projectStore = useProjectStore();
const systemStore = useSystemStore();
const toastStore = useToastStore();

const tab = ref<'network' | 'ffmpeg'>(props.initialTab || 'network');
const ffmpegInput = ref('');
const ffprobeInput = ref('');
const configuring = ref(false);
const configErr = ref('');
const copiedKey = ref('');

watch(
  () => [props.open, props.initialTab] as const,
  ([isOpen, nextTab]) => {
    if (isOpen) {
      tab.value = nextTab || 'network';
      configErr.value = '';
      ffmpegInput.value = systemStore.health?.ffmpeg.ffmpeg_path || '';
      ffprobeInput.value = systemStore.health?.ffmpeg.ffprobe_path || '';
    }
  },
  { immediate: true }
);

const roomQuerySuffix = computed(() => {
  if (!projectStore.projectId) return '';
  return `/?project=${encodeURIComponent(projectStore.projectId)}&tab=room`;
});

const localInviteUrl = computed(() => {
  if (typeof window === 'undefined') return '';
  return `${window.location.origin}${roomQuerySuffix.value || '/'}`;
});

const lanInviteUrls = computed(() => {
  const urls = systemStore.health?.lan_urls || [];
  return urls.map((base) => `${base.replace(/\/$/, '')}${roomQuerySuffix.value || '/'}`);
});

async function copyText(text: string, key: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text);
    copiedKey.value = key;
    toastStore.success('Скопировано в буфер обмена');
    setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = '';
    }, 1800);
  } catch {
    toastStore.error('Не удалось скопировать в буфер обмена');
  }
}

async function applyFFmpegPaths(): Promise<void> {
  if (configuring.value) return;
  configuring.value = true;
  configErr.value = '';
  try {
    const st = await systemStore.configureFFmpeg({
      ffmpeg_path: ffmpegInput.value.trim(),
      ffprobe_path: ffprobeInput.value.trim(),
      rescan: false,
    });
    ffmpegInput.value = st.ffmpeg_path || '';
    ffprobeInput.value = st.ffprobe_path || '';
    if (st.available) {
      toastStore.success(`FFmpeg активен (${st.hw_encoder})`);
    } else {
      configErr.value = st.install_hint || 'Бинарь FFmpeg/ffprobe не найден по указанному пути';
    }
  } catch (e) {
    configErr.value = e instanceof Error ? e.message : 'Ошибка настройки FFmpeg';
  } finally {
    configuring.value = false;
  }
}

async function autoDetectFFmpeg(): Promise<void> {
  if (configuring.value) return;
  configuring.value = true;
  configErr.value = '';
  try {
    const st = await systemStore.configureFFmpeg({
      ffmpeg_path: '',
      ffprobe_path: '',
      rescan: false,
    });
    ffmpegInput.value = st.ffmpeg_path || '';
    ffprobeInput.value = st.ffprobe_path || '';
    if (st.available) {
      toastStore.success(`FFmpeg найден (${st.source || 'auto'} · ${st.hw_encoder})`);
    } else {
      configErr.value = st.install_hint || 'FFmpeg не найден автоматически';
    }
  } catch (e) {
    configErr.value = e instanceof Error ? e.message : 'Ошибка поиска FFmpeg';
  } finally {
    configuring.value = false;
  }
}

function onKeyDown(e: KeyboardEvent): void {
  if (props.open && e.key === 'Escape') {
    emit('close');
  }
}

onMounted(() => window.addEventListener('keydown', onKeyDown));
onBeforeUnmount(() => window.removeEventListener('keydown', onKeyDown));
</script>

<template>
  <div
    v-if="open"
    class="fixed inset-0 z-50 flex items-center justify-center bg-canvas/80 p-4"
    @click.self="emit('close')"
  >
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="system-modal-title"
      class="w-full max-w-2xl rounded-lg border border-border-strong bg-surface shadow-2xl"
    >
      <div class="flex items-center justify-between border-b border-hairline px-4 py-3">
        <div class="flex items-center gap-3">
          <h2 id="system-modal-title" class="font-display text-sm font-bold text-ink">
            Подключение и система хаба
          </h2>
          <div class="flex gap-1 rounded border border-hairline bg-canvas p-0.5 text-xs">
            <button
              type="button"
              class="rounded px-2.5 py-1 font-semibold transition-colors"
              :class="tab === 'network' ? 'bg-amber text-canvas' : 'text-ink-muted hover:text-ink'"
              @click="tab = 'network'"
            >
              Сеть и приглашение
            </button>
            <button
              type="button"
              class="rounded px-2.5 py-1 font-semibold transition-colors"
              :class="tab === 'ffmpeg' ? 'bg-amber text-canvas' : 'text-ink-muted hover:text-ink'"
              @click="tab = 'ffmpeg'"
            >
              FFmpeg и диагностика
            </button>
          </div>
        </div>

        <button
          type="button"
          aria-label="Закрыть окно настроек"
          class="rounded p-1 text-ink-subtle hover:bg-hover hover:text-ink"
          @click="emit('close')"
        >
          <X class="h-4 w-4" />
        </button>
      </div>

      <div class="max-h-[75vh] overflow-y-auto p-4 text-xs">
        <!-- Tab 1: Network & Invite -->
        <div v-if="tab === 'network'" class="space-y-4">
          <div class="space-y-1.5">
            <div class="font-semibold text-ink">Локальная ссылка на комнату</div>
            <div class="flex items-center gap-2 rounded border border-hairline bg-elevated px-3 py-2">
              <Globe class="h-4 w-4 shrink-0 text-amber" />
              <code class="font-mono-tabular min-w-0 flex-1 truncate text-ink">{{ localInviteUrl }}</code>
              <button
                type="button"
                class="inline-flex shrink-0 items-center gap-1 rounded border border-border-strong bg-canvas px-2.5 py-1 font-medium text-ink hover:bg-hover"
                @click="copyText(localInviteUrl, 'local')"
              >
                <Check v-if="copiedKey === 'local'" class="h-3.5 w-3.5 text-ready" />
                <Copy v-else class="h-3.5 w-3.5 text-amber" />
                <span>Копировать</span>
              </button>
            </div>
          </div>

          <div class="space-y-2">
            <div class="font-semibold text-ink">Ссылки для участников в локальной сети (LAN)</div>
            <div v-if="lanInviteUrls.length" class="space-y-1.5">
              <div
                v-for="(url, idx) in lanInviteUrls"
                :key="url"
                class="flex items-center gap-2 rounded border border-ready/40 bg-elevated px-3 py-2"
              >
                <code class="font-mono-tabular min-w-0 flex-1 truncate text-ink">{{ url }}</code>
                <button
                  type="button"
                  class="inline-flex shrink-0 items-center gap-1 rounded bg-amber px-2.5 py-1 font-semibold text-canvas hover:opacity-90"
                  @click="copyText(url, `lan-${idx}`)"
                >
                  <Check v-if="copiedKey === `lan-${idx}`" class="h-3.5 w-3.5" />
                  <Copy v-else class="h-3.5 w-3.5" />
                  <span>Пригласить</span>
                </button>
              </div>
            </div>

            <div v-else class="space-y-2 rounded border border-hairline bg-elevated p-3 text-ink-muted">
              <p>
                Сейчас сервер слушает только локальный интерфейс
                <code class="font-mono-tabular text-ink">{{ systemStore.health?.listen_addr || '127.0.0.1:8080' }}</code>.
                Чтобы друзья в локальной сети (или через VPN/Radmin/ZeroTier) могли подключиться по ссылке, запустите хаб с флагом
                <code class="font-mono-tabular text-amber">--lan</code>:
              </p>
              <div class="flex items-center justify-between gap-2 rounded border border-border-strong bg-canvas px-3 py-2">
                <code class="font-mono-tabular truncate text-ink">./start.sh --lan --https</code>
                <button
                  type="button"
                  class="inline-flex shrink-0 items-center gap-1 rounded border border-border-strong bg-elevated px-2 py-1 text-ink hover:bg-hover"
                  @click="copyText('./start.sh --lan --https', 'cmd-lan')"
                >
                  <Check v-if="copiedKey === 'cmd-lan'" class="h-3.5 w-3.5 text-ready" />
                  <Copy v-else class="h-3.5 w-3.5 text-amber" />
                  <span>Копировать</span>
                </button>
              </div>
            </div>
          </div>

          <div
            class="flex items-start gap-2 rounded border px-3 py-2.5"
            :class="
              systemStore.health?.tls_enabled
                ? 'border-ready/40 bg-elevated text-ready'
                : 'border-amber/40 bg-elevated text-ink-muted'
            "
          >
            <ShieldCheck v-if="systemStore.health?.tls_enabled" class="mt-0.5 h-4 w-4 shrink-0 text-ready" />
            <ShieldAlert v-else class="mt-0.5 h-4 w-4 shrink-0 text-amber" />
            <div>
              <div class="font-semibold text-ink">
                {{ systemStore.health?.tls_enabled ? 'HTTPS активен (WebRTC / AudioWorklet по LAN разрешён)' : 'Работа по HTTP (без TLS)' }}
              </div>
              <p v-if="!systemStore.health?.tls_enabled" class="mt-0.5 text-[11px] text-ink-muted">
                Браузеры разрешают микрофон на <code class="font-mono-tabular text-ink">127.0.0.1</code> и <code class="font-mono-tabular text-ink">localhost</code> по HTTP, но для других устройств в LAN требуется запуск с <code class="font-mono-tabular text-ink">--https</code> / <code class="font-mono-tabular text-ink">--self-signed-https</code>.
              </p>
            </div>
          </div>
        </div>

        <!-- Tab 2: FFmpeg & System Diagnostics -->
        <div v-else class="space-y-4">
          <div class="rounded border border-hairline bg-elevated p-3">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="flex items-center gap-2">
                <Terminal class="h-4 w-4 shrink-0" :class="systemStore.health?.ffmpeg.available ? 'text-ready' : 'text-amber'" />
                <span class="font-semibold text-ink">
                  {{ systemStore.health?.ffmpeg.available ? 'FFmpeg готов к работе' : 'FFmpeg не найден' }}
                </span>
              </div>
              <div v-if="systemStore.health?.ffmpeg.available" class="font-mono-tabular flex items-center gap-2 text-[11px]">
                <span class="rounded bg-canvas px-2 py-0.5 text-ready">{{ systemStore.health.ffmpeg.hw_encoder }}</span>
                <span v-if="systemStore.health.ffmpeg.source" class="rounded bg-canvas px-2 py-0.5 text-ink-muted">
                  {{ systemStore.health.ffmpeg.source }}
                </span>
              </div>
            </div>

            <p v-if="systemStore.health?.ffmpeg.version" class="font-mono-tabular mt-1.5 text-[11px] text-ink-muted">
              {{ systemStore.health.ffmpeg.version }}
            </p>
            <p v-if="systemStore.health?.ffmpeg.install_hint && !systemStore.health.ffmpeg.available" class="mt-1.5 text-amber">
              {{ systemStore.health.ffmpeg.install_hint }}
            </p>
          </div>

          <form class="space-y-3" @submit.prevent="applyFFmpegPaths">
            <div>
              <label for="cfg-ffmpeg-path" class="mb-1 block font-medium text-ink-muted">
                Путь к бинарю <code class="font-mono-tabular text-ink">ffmpeg</code> или папке <code class="font-mono-tabular text-ink">bin/</code>
              </label>
              <input
                id="cfg-ffmpeg-path"
                v-model="ffmpegInput"
                type="text"
                placeholder="/usr/bin/ffmpeg или /path/to/ffmpeg/bin"
                class="font-mono-tabular w-full rounded border border-border-strong bg-elevated px-3 py-1.5 text-ink placeholder:text-ink-subtle"
              />
            </div>

            <div>
              <label for="cfg-ffprobe-path" class="mb-1 block font-medium text-ink-muted">
                Путь к <code class="font-mono-tabular text-ink">ffprobe</code> (необязательно — ищется рядом автоматически)
              </label>
              <input
                id="cfg-ffprobe-path"
                v-model="ffprobeInput"
                type="text"
                placeholder="Оставьте пустым для автопоиска рядом с ffmpeg"
                class="font-mono-tabular w-full rounded border border-border-strong bg-elevated px-3 py-1.5 text-ink placeholder:text-ink-subtle"
              />
            </div>

            <p v-if="configErr" class="text-record">{{ configErr }}</p>

            <div class="flex flex-wrap items-center justify-between gap-2 pt-1">
              <button
                type="button"
                :disabled="configuring"
                class="inline-flex items-center gap-1.5 rounded border border-border-strong bg-elevated px-3 py-1.5 font-medium text-ink hover:bg-hover disabled:opacity-50"
                @click="autoDetectFFmpeg"
              >
                <RefreshCw class="h-3.5 w-3.5 shrink-0 text-teal" />
                <span>Найти автоматически</span>
              </button>

              <button
                type="submit"
                :disabled="configuring"
                class="rounded bg-amber px-4 py-1.5 font-bold text-canvas hover:opacity-90 disabled:opacity-50"
              >
                {{ configuring ? 'Проверка...' : 'Проверить и сохранить' }}
              </button>
            </div>
          </form>

          <div class="grid gap-2 border-t border-hairline pt-3 text-[11px] text-ink-muted sm:grid-cols-2">
            <div class="rounded bg-elevated px-3 py-2">
              <div class="text-ink-subtle">Каталог данных</div>
              <div class="font-mono-tabular truncate text-ink" :title="systemStore.health?.data_dir">
                {{ systemStore.health?.data_dir || '—' }}
              </div>
            </div>
            <div class="rounded bg-elevated px-3 py-2">
              <div class="text-ink-subtle">Версия хаба · AI Worker</div>
              <div class="font-mono-tabular text-ink">
                {{ systemStore.health?.version || 'dev' }} ·
                {{ systemStore.health?.ai_worker.available ? `AI онлайн (${systemStore.health.ai_worker.device})` : 'AI выкл.' }}
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
