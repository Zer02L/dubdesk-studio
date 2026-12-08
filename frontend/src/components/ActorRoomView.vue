<script setup lang="ts">
import { computed, ref } from 'vue';
import { Mic, Radio, Square, Sliders, AlertTriangle, Wifi, CheckCircle2, Share2 } from '@lucide/vue';
import { apiClient } from '../api/client';
import { useProjectStore } from '../stores/project';
import { useRoomStore } from '../stores/room';
import { useToastStore } from '../stores/toast';
import { useTransportStore } from '../stores/transport';
import VideoMonitor from './VideoMonitor.vue';
import RythmoBand from './RythmoBand.vue';
import RmsMeterBar from './RmsMeterBar.vue';

const projectStore = useProjectStore();
const roomStore = useRoomStore();
const toastStore = useToastStore();
const transport = useTransportStore();

const micError = ref('');
const calibrating = ref(false);
const calibStepText = ref('');
const measuredLatencyMs = ref(0);

const activeActor = computed(
  () => projectStore.snapshot?.actors.find((a) => a.id === roomStore.selectedActorId) || null
);

const upcomingCue = computed(() => {
  const snap = projectStore.snapshot;
  if (!snap) return null;
  const nowMs = transport.currentTimeSec * 1000;
  const myCharIds = new Set(
    snap.characters
      .filter((c) => !roomStore.selectedActorId || c.actor_id === roomStore.selectedActorId)
      .map((c) => c.id)
  );
  return snap.cues.find((c) => myCharIds.has(c.character_id || '') && c.end_ms >= nowMs) || snap.cues[0] || null;
});

async function copyInviteLink(): Promise<void> {
  if (!projectStore.projectId || typeof window === 'undefined') return;
  const url = `${window.location.origin}/?project=${encodeURIComponent(projectStore.projectId)}&tab=room`;
  try {
    await navigator.clipboard.writeText(url);
    toastStore.success('Ссылка на комнату скопирована');
  } catch {
    toastStore.error('Не удалось скопировать ссылку');
  }
}

async function enterStudio(): Promise<void> {
  micError.value = '';
  roomStore.studioEntered = true;
  if (projectStore.projectId && !roomStore.connected) {
    roomStore.connectRoom(projectStore.projectId);
  }
  try {
    await roomStore.ensureRecorderReady();
  } catch (err) {
    micError.value = err instanceof Error ? err.message : 'Нет доступа к микрофону (проверьте HTTPS/разрешения)';
  }
}

async function toggleSpeakerAec(): Promise<void> {
  roomStore.speakerAecMode = !roomStore.speakerAecMode;
  if (roomStore.studioEntered) {
    try {
      await roomStore.ensureRecorderReady();
    } catch {
      // Ignore if mic not permitted
    }
  }
}

function setBufferingPolicy(policy: 'strict' | 'free_run'): void {
  roomStore.client.sendTransport({ action: 'policy', bufferingPolicy: policy });
}

function setDeliveryMode(mode: 'hub_hls' | 'direct_cdn' | 'syncplay'): void {
  roomStore.client.sendTransport({
    action: 'delivery_mode',
    videoDeliveryMode: mode,
    fingerprint: projectStore.localSyncplayFingerprint || undefined,
  });
}

async function handleStartRecord(): Promise<void> {
  try {
    await roomStore.startGroupRecord(transport.currentTimeSec);
    toastStore.info('Запущен Ready-Barrier отсчёт записи');
  } catch (e) {
    toastStore.error(e instanceof Error ? e.message : 'Не удалось запустить запись');
  }
}

async function handleStopRecord(): Promise<void> {
  try {
    await roomStore.stopGroupRecord();
    toastStore.success('Запись остановлена, стемы собраны');
  } catch (e) {
    toastStore.error(e instanceof Error ? e.message : 'Ошибка финализации записи');
  }
}

async function runCalibrationWizard(): Promise<void> {
  if (calibrating.value) return;
  calibrating.value = true;
  micError.value = '';
  try {
    await roomStore.ensureRecorderReady();
    const audioCtx = new AudioContext({ sampleRate: 48000 });
    const clickTimes: number[] = [];
    const peakOffsets: number[] = [];
    let nextClickIdx = 0;

    calibStepText.value = 'Хлопните у микрофона в такт с 4 щелчками метронома (10 сек)...';

    const playClick = (idx: number) => {
      const osc = audioCtx.createOscillator();
      const gain = audioCtx.createGain();
      osc.frequency.value = idx === 0 ? 1200 : 880;
      gain.gain.setValueAtTime(0.35, audioCtx.currentTime);
      gain.gain.exponentialRampToValueAtTime(0.001, audioCtx.currentTime + 0.05);
      osc.connect(gain);
      gain.connect(audioCtx.destination);
      osc.start();
      osc.stop(audioCtx.currentTime + 0.06);
      clickTimes.push(performance.now());
    };

    const start = performance.now();
    await new Promise<void>((resolve) => {
      const timer = setInterval(() => {
        const elapsed = performance.now() - start;
        if (nextClickIdx < 4 && elapsed >= nextClickIdx * 1200) {
          playClick(nextClickIdx);
          nextClickIdx += 1;
        }
        const rms = roomStore.recorderDiag.rms;
        if (rms > 0.12 && clickTimes.length > 0) {
          const lastClick = clickTimes[clickTimes.length - 1];
          const delta = Math.round(performance.now() - lastClick);
          if (delta >= 5 && delta <= 450) {
            peakOffsets.push(delta);
          }
        }
        if (elapsed >= 5500) {
          clearInterval(timer);
          resolve();
        }
      }, 20);
    });
    await audioCtx.close();

    const diagSum = roomStore.recorderDiag.baseLatencyMs + roomStore.recorderDiag.outputLatencyMs;
    const median =
      peakOffsets.length > 0
        ? peakOffsets.sort((a, b) => a - b)[Math.floor(peakOffsets.length / 2)]
        : Math.max(25, diagSum || 35);

    measuredLatencyMs.value = median;
    await persistLatency(median);
    calibStepText.value = `Задержка откалибрована: ${median} мс`;
    toastStore.success(`Задержка откалибрована: ${median} мс`);
  } catch (err) {
    micError.value = err instanceof Error ? err.message : 'Ошибка калибровки';
  } finally {
    calibrating.value = false;
  }
}

async function persistLatency(ms: number): Promise<void> {
  measuredLatencyMs.value = ms;
  localStorage.setItem(`dubdesk_latency_${roomStore.selectedActorId || 'default'}`, String(ms));
  if (roomStore.selectedActorId) {
    await apiClient.PATCH('/api/actors/{actorId}', {
      params: { path: { actorId: roomStore.selectedActorId } },
      body: { device_latency_ms: ms },
    });
    if (projectStore.projectId) {
      await projectStore.openProject(projectStore.projectId);
    }
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-[1440px] space-y-3 sm:space-y-4">
    <!-- Autoplay Unlock Gate -->
    <section
      v-if="!roomStore.studioEntered"
      class="flex flex-col items-center justify-center gap-4 rounded-lg border border-border-strong bg-surface p-4 text-center sm:p-8"
    >
      <Radio class="h-10 w-10 text-amber" />
      <h2 class="font-display text-base font-bold text-ink sm:text-lg">
        Вход в комнату синхронной записи (Double-Ender)
      </h2>
      <p class="max-w-lg text-xs text-ink-muted">
        Один клик разблокирует воспроизведение видео, NTP-синхронизацию часов, AudioWorklet 48 кГц PCM и локальный буфер
        OPFS в браузере.
      </p>
      <div class="flex w-full max-w-xl flex-wrap items-center justify-center gap-2 text-xs">
        <input
          v-model="roomStore.displayName"
          type="text"
          aria-label="Ваше имя в комнате"
          placeholder="Ваше имя"
          class="w-full rounded border border-border-strong bg-elevated px-3 py-2 text-ink sm:w-auto sm:flex-1"
        />
        <select
          v-model="roomStore.role"
          aria-label="Роль в комнате"
          class="w-full rounded border border-border-strong bg-elevated px-3 py-2 text-ink sm:w-auto"
        >
          <option value="host">Режиссёр (Хост)</option>
          <option value="actor">Актёр озвучки</option>
          <option value="viewer">Наблюдатель</option>
        </select>
        <select
          v-model="roomStore.selectedActorId"
          aria-label="Профиль актёра"
          class="w-full rounded border border-border-strong bg-elevated px-3 py-2 text-ink sm:w-auto"
        >
          <option value="">Без привязки к актёру</option>
          <option v-for="a in projectStore.snapshot?.actors || []" :key="a.id" :value="a.id">
            {{ a.name }}
          </option>
        </select>
      </div>
      <div class="flex flex-wrap items-center justify-center gap-2">
        <button
          type="button"
          class="rounded bg-amber px-6 py-2.5 text-sm font-bold text-canvas hover:opacity-90"
          @click="enterStudio"
        >
          Войти в студию
        </button>
        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded border border-border-strong bg-elevated px-4 py-2.5 text-xs font-medium text-ink hover:bg-hover"
          @click="copyInviteLink"
        >
          <Share2 class="h-3.5 w-3.5 shrink-0 text-amber" />
          <span>Скопировать ссылку</span>
        </button>
      </div>
    </section>

    <template v-else>
      <!-- Top Controls Strip -->
      <div
        class="flex flex-wrap items-center justify-between gap-2.5 rounded-lg border border-hairline bg-surface p-2.5 text-xs sm:gap-3 sm:p-3"
      >
        <div class="flex w-full flex-wrap items-center gap-2 lg:w-auto">
          <select
            v-model="roomStore.selectedActorId"
            aria-label="Выберите вашу роль актёра"
            class="w-full rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-ink sm:w-auto"
            @change="roomStore.updatePresence()"
          >
            <option value="">Все реплики</option>
            <option v-for="a in projectStore.snapshot?.actors || []" :key="a.id" :value="a.id">
              Актёр: {{ a.name }}
            </option>
          </select>

          <select
            :value="roomStore.anchor.bufferingPolicy"
            aria-label="Политика буферизации"
            class="w-full rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-ink sm:w-auto"
            @change="setBufferingPolicy(($event.target as HTMLSelectElement).value as 'strict' | 'free_run')"
          >
            <option value="strict">Strict Sync (ждать отстающих)</option>
            <option value="free_run">Free-run (совместный просмотр)</option>
          </select>

          <select
            :value="roomStore.anchor.videoDeliveryMode"
            aria-label="Режим доставки видео"
            class="w-full rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-ink sm:w-auto"
            @change="
              setDeliveryMode(($event.target as HTMLSelectElement).value as 'hub_hls' | 'direct_cdn' | 'syncplay')
            "
          >
            <option value="hub_hls">HLS с хаба хоста</option>
            <option value="direct_cdn">Прямой CDN-поток (0 Мбит/с)</option>
            <option value="syncplay">Syncplay (локальный файл)</option>
          </select>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded border border-border-strong bg-elevated px-3 py-1.5 font-medium text-ink hover:bg-hover"
            @click="copyInviteLink"
          >
            <Share2 class="h-3.5 w-3.5 shrink-0 text-amber" />
            <span>Пригласить</span>
          </button>

          <button
            v-if="!roomStore.isRecording"
            type="button"
            class="inline-flex items-center gap-1.5 rounded bg-record px-3.5 py-1.5 font-bold text-ink hover:opacity-90"
            @click="handleStartRecord"
          >
            <Mic class="h-3.5 w-3.5 shrink-0" />
            <span>Запись с текущей позиции (Ready-Barrier)</span>
          </button>

          <button
            v-else
            type="button"
            class="inline-flex items-center gap-1.5 rounded bg-amber px-3.5 py-1.5 font-bold text-canvas hover:opacity-90"
            @click="handleStopRecord"
          >
            <Square class="h-3.5 w-3.5 shrink-0" />
            <span>Стоп и собрать стемы</span>
          </button>
        </div>
      </div>

      <p
        v-if="roomStore.syncplayWarning"
        class="rounded border border-record/50 bg-elevated px-3 py-2 text-xs text-record"
      >
        {{ roomStore.syncplayWarning }}
      </p>
      <p v-if="micError" class="rounded border border-record/50 bg-elevated px-3 py-2 text-xs text-record">
        {{ micError }}
      </p>

      <div class="grid gap-3 sm:gap-4 lg:grid-cols-12">
        <div class="space-y-3 lg:col-span-8">
          <div class="h-[240px] overflow-hidden rounded-lg border border-hairline sm:h-[340px] lg:h-[440px]">
            <VideoMonitor compact-room-mode />
          </div>
          <RythmoBand
            :cues="projectStore.snapshot?.cues || []"
            :characters="projectStore.snapshot?.characters || []"
            :current-time-sec="transport.currentTimeSec"
            :countdown-left="roomStore.countdownSecLeft"
            :highlight-actor-id="roomStore.selectedActorId || undefined"
            :loading="projectStore.loading && !projectStore.snapshot"
            :error="projectStore.error"
            @retry="projectStore.ensureInitialProject()"
          />
        </div>

        <!-- Right: Teleprompter, Mic Health, OPFS Queue & Calibration -->
        <aside class="space-y-3 lg:col-span-4">
          <section class="rounded-lg border border-hairline bg-surface p-3.5">
            <div class="mb-2 text-xs font-semibold text-ink-muted">Персональный суфлёр</div>
            <div v-if="upcomingCue" class="space-y-1.5 rounded border border-border-strong bg-elevated p-3">
              <div class="text-xs font-bold text-amber">
                {{
                  projectStore.snapshot?.characters.find((c) => c.id === upcomingCue?.character_id)?.name || 'Персонаж'
                }}
              </div>
              <div class="text-base font-bold leading-snug text-ink">{{ upcomingCue.text }}</div>
              <div v-if="upcomingCue.secondary_text" class="text-xs text-ink-muted">
                {{ upcomingCue.secondary_text }}
              </div>
            </div>
            <div v-else class="text-xs text-ink-subtle">Реплик пока нет.</div>
          </section>

          <section class="space-y-3 rounded-lg border border-hairline bg-surface p-3.5 text-xs">
            <div class="flex items-center justify-between">
              <span class="font-semibold text-ink">Микрофон &amp; Double-Ender OPFS</span>
              <span class="font-mono-tabular text-ink-muted">{{ roomStore.recorderDiag.sampleRate }} Гц</span>
            </div>

            <!-- Live RMS Meter -->
            <div class="space-y-1">
              <RmsMeterBar />
              <div class="font-mono-tabular flex justify-between text-[11px] text-ink-muted">
                <span>Буфер OPFS в очереди: {{ roomStore.chunkBacklogCount }}</span>
                <span
                  >Задержка тракта:
                  {{ roomStore.recorderDiag.baseLatencyMs + roomStore.recorderDiag.outputLatencyMs }} мс</span
                >
              </div>
            </div>

            <div
              v-if="roomStore.recorderDiag.bluetoothWarning"
              class="flex items-center gap-2 rounded border border-amber/60 bg-elevated px-2.5 py-2 text-amber"
            >
              <AlertTriangle class="h-4 w-4 shrink-0" />
              <span>Обнаружена высокая задержка (&gt;80 мс, вероятно Bluetooth). Откалибруйте задержку ниже.</span>
            </div>

            <label class="flex items-center gap-2 text-ink-muted">
              <input
                type="checkbox"
                :checked="roomStore.speakerAecMode"
                class="accent-amber"
                @change="toggleSpeakerAec"
              />
              <span>Режим динамиков (включить эхоподавление AEC; для наушников держите выкл.)</span>
            </label>

            <!-- 10-Second Latency Calibration Wizard -->
            <div class="space-y-2 border-t border-hairline pt-2.5">
              <div class="flex items-center justify-between">
                <span class="font-semibold text-ink">Калибровка задержки</span>
                <span class="font-mono-tabular text-amber">
                  {{ activeActor?.device_latency_ms ?? measuredLatencyMs }} мс
                </span>
              </div>
              <div class="flex items-center gap-2">
                <button
                  type="button"
                  :disabled="calibrating"
                  class="inline-flex items-center gap-1.5 rounded border border-border-strong bg-elevated px-2.5 py-1.5 font-medium text-ink hover:bg-hover disabled:opacity-50"
                  @click="runCalibrationWizard"
                >
                  <Sliders class="h-3.5 w-3.5 shrink-0 text-amber" />
                  <span>{{ calibrating ? 'Замер...' : 'Мастер калибровки (10 с)' }}</span>
                </button>
                <input
                  type="number"
                  aria-label="Ручная задержка в миллисекундах"
                  :value="activeActor?.device_latency_ms ?? measuredLatencyMs"
                  class="font-mono-tabular w-20 rounded border border-border-strong bg-elevated px-2 py-1.5 text-ink"
                  @change="persistLatency(Number(($event.target as HTMLInputElement).value))"
                />
              </div>
              <p v-if="calibStepText" class="text-[11px] text-teal">{{ calibStepText }}</p>
            </div>
          </section>

          <!-- Room Participants -->
          <section class="space-y-2 rounded-lg border border-hairline bg-surface p-3.5 text-xs">
            <div class="flex items-center justify-between">
              <span class="font-semibold text-ink">Участники комнаты ({{ roomStore.participants.length }})</span>
              <Wifi class="h-3.5 w-3.5 text-ready" />
            </div>
            <div v-if="!roomStore.participants.length" class="text-ink-subtle">Пока никого нет в сети.</div>
            <div v-else class="space-y-1">
              <div
                v-for="p in roomStore.participants"
                :key="p.clientId"
                class="flex items-center justify-between rounded bg-elevated px-2.5 py-1.5"
              >
                <span class="font-medium text-ink"
                  >{{ p.displayName }} <span class="text-ink-subtle">({{ p.role }})</span></span
                >
                <span v-if="p.buffering" class="text-amber">Буфер...</span>
                <span v-else-if="p.fileMismatch" class="text-record">Файл не совпал</span>
                <CheckCircle2 v-else class="h-3.5 w-3.5 text-ready" />
              </div>
            </div>
          </section>
        </aside>
      </div>
    </template>
  </div>
</template>
