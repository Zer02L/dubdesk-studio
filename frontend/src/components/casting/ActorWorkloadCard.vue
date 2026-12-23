<script setup lang="ts">
import { nextTick, ref, watch } from 'vue';
import { Check, ChevronDown, Palette, Pencil, Trash2 } from '@lucide/vue';
import type { ActorDTO, WorkloadReport } from '../../api/client';
import { ACTOR_VOICE_TYPES, formatDurationShort, GENDER_META, STUDIO_PALETTE } from '../../utils/studioConstants';

type ActorWorkload = WorkloadReport['workloads'][number];

const props = defineProps<{
  actor: ActorDTO;
  workload?: ActorWorkload;
  maxCues: number;
  colorOpen: boolean;
  voiceOpen: boolean;
}>();

const emit = defineEmits<{
  (e: 'toggle-color', actorId: string): void;
  (e: 'toggle-voice', actorId: string): void;
  (e: 'close-popovers'): void;
  (
    e: 'patch-actor',
    actorId: string,
    body: { name?: string; gender?: string; color_hex?: string; voice_type?: string; device_latency_ms?: number }
  ): void;
  (e: 'delete', actorId: string): void;
}>();

const editingName = ref(false);
const editingNameDraft = ref('');
const nameInputRef = ref<HTMLInputElement | null>(null);
const customVoiceDraft = ref('');
const latencyOpen = ref(false);

watch(
  () => props.voiceOpen,
  (isOpen) => {
    if (isOpen) {
      customVoiceDraft.value = props.actor.voice_type || '';
    }
  }
);

function startEditName(): void {
  emit('close-popovers');
  editingName.value = true;
  editingNameDraft.value = props.actor.name;
  void nextTick(() => {
    nameInputRef.value?.focus();
    nameInputRef.value?.select();
  });
}

function cancelNameEdit(): void {
  editingName.value = false;
  editingNameDraft.value = '';
}

function commitNameEdit(): void {
  if (!editingName.value) return;
  const nextName = editingNameDraft.value.trim();
  editingName.value = false;
  if (!nextName || nextName === props.actor.name) return;
  emit('patch-actor', props.actor.id, { name: nextName });
}

function selectColor(colorHex: string): void {
  emit('close-popovers');
  emit('patch-actor', props.actor.id, { color_hex: colorHex });
}

function selectVoice(voiceType: string): void {
  const clean = voiceType.trim();
  if (!clean) return;
  emit('close-popovers');
  emit('patch-actor', props.actor.id, { voice_type: clean });
}
</script>

<template>
  <div
    class="relative rounded-lg border border-hairline bg-elevated/85 p-2.5 transition-colors hover:border-border-strong"
  >
    <div class="flex items-start justify-between gap-2">
      <div class="flex min-w-0 flex-1 items-start gap-2">
        <!-- Color picker trigger & popover -->
        <div class="relative mt-1 shrink-0">
          <button
            type="button"
            title="Изменить цвет актёра"
            :aria-label="`Изменить цвет актёра ${actor.name}`"
            class="block h-3 w-3 rounded-full ring-1 ring-white/20 transition-transform hover:scale-125 hover:ring-amber"
            :style="{ backgroundColor: actor.color_hex || '#3B82F6' }"
            @click.stop="emit('toggle-color', actor.id)"
          />
          <div
            v-if="colorOpen"
            class="absolute top-5 left-0 z-30 w-44 max-w-[calc(100vw-3rem)] rounded-lg border border-border-strong bg-surface p-2 shadow-xl"
            @click.stop
          >
            <div class="mb-1.5 flex items-center justify-between text-xs text-ink-subtle">
              <span>Цвет актёра</span>
              <span class="font-mono-tabular uppercase">{{ actor.color_hex || '#3B82F6' }}</span>
            </div>
            <div class="grid grid-cols-4 gap-1.5">
              <button
                v-for="hex in STUDIO_PALETTE"
                :key="hex"
                type="button"
                class="flex h-6 w-full items-center justify-center rounded border transition-transform hover:scale-105"
                :class="
                  (actor.color_hex || '').toLowerCase() === hex.toLowerCase()
                    ? 'border-white ring-1 ring-amber'
                    : 'border-white/15'
                "
                :style="{ backgroundColor: hex }"
                :title="hex"
                @click="selectColor(hex)"
              >
                <Check
                  v-if="(actor.color_hex || '').toLowerCase() === hex.toLowerCase()"
                  class="h-3 w-3 text-white drop-shadow"
                />
              </button>
            </div>
            <label
              class="mt-2 flex cursor-pointer items-center justify-between rounded border border-hairline bg-canvas px-2 py-1 text-xs text-ink-muted hover:border-amber/60 hover:text-ink"
            >
              <span class="flex items-center gap-1">
                <Palette class="h-3 w-3 text-amber" />
                Свой цвет
              </span>
              <input
                type="color"
                :value="actor.color_hex || '#3B82F6'"
                class="h-4 w-5 cursor-pointer border-0 bg-transparent p-0"
                @change="selectColor(($event.target as HTMLInputElement).value)"
              />
            </label>
          </div>
        </div>

        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-1.5">
            <input
              v-if="editingName"
              ref="nameInputRef"
              v-model="editingNameDraft"
              type="text"
              aria-label="Новое имя актёра"
              class="min-w-0 flex-1 rounded border border-amber bg-canvas px-1.5 py-0.5 font-display text-sm font-bold text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-amber"
              @keydown.enter.prevent="commitNameEdit"
              @keydown.escape.prevent="cancelNameEdit"
              @blur="commitNameEdit"
            />
            <template v-else>
              <span
                title="Дважды нажмите, чтобы изменить имя"
                class="cursor-text truncate rounded px-0.5 font-display text-sm font-bold text-ink transition-colors hover:bg-canvas/70"
                @dblclick="startEditName"
              >
                {{ actor.name }}
              </span>
              <button
                type="button"
                title="Переименовать актёра"
                :aria-label="`Переименовать актёра ${actor.name}`"
                class="shrink-0 rounded p-0.5 text-ink-subtle transition-colors hover:bg-canvas hover:text-amber"
                @click="startEditName"
              >
                <Pencil class="h-3 w-3" />
              </button>
            </template>

            <div class="flex shrink-0 overflow-hidden rounded border border-hairline bg-canvas">
              <button
                v-for="g in ['male', 'female', 'neutral']"
                :key="g"
                type="button"
                class="px-1.5 py-0.5 text-[11px] font-bold"
                :class="(actor.gender || 'neutral') === g ? GENDER_META[g].cls : 'text-ink-subtle'"
                @click="emit('patch-actor', actor.id, { gender: g })"
              >
                {{ GENDER_META[g].short }}
              </button>
            </div>
          </div>

          <!-- Voice type dropdown trigger & menu -->
          <div class="relative mt-0.5 inline-block max-w-full">
            <button
              type="button"
              title="Нажмите, чтобы выбрать тембр голоса"
              class="group/voice -ml-1 inline-flex max-w-full items-center gap-1 rounded px-1 py-0.5 text-[11px] text-ink-muted transition-colors hover:bg-canvas/80 hover:text-ink"
              @click.stop="emit('toggle-voice', actor.id)"
            >
              <span class="truncate">{{ actor.voice_type || 'Универсальный голос' }}</span>
              <ChevronDown class="h-3 w-3 shrink-0 opacity-60 transition-opacity group-hover/voice:opacity-100" />
            </button>

            <div
              v-if="voiceOpen"
              class="absolute top-6 left-0 z-30 w-56 max-w-[calc(100vw-3rem)] rounded-lg border border-border-strong bg-surface p-1.5 shadow-xl"
              @click.stop
            >
              <div class="max-h-44 space-y-0.5 overflow-y-auto pr-0.5">
                <button
                  v-for="vt in ACTOR_VOICE_TYPES"
                  :key="vt"
                  type="button"
                  class="flex w-full items-center justify-between rounded px-2 py-1.5 text-left text-xs transition-colors"
                  :class="
                    actor.voice_type === vt
                      ? 'bg-amber/15 font-semibold text-amber'
                      : 'text-ink-muted hover:bg-canvas hover:text-ink'
                  "
                  @click="selectVoice(vt)"
                >
                  <span class="truncate">{{ vt }}</span>
                  <Check v-if="actor.voice_type === vt" class="h-3 w-3 shrink-0 text-amber" />
                </button>
              </div>
              <form
                class="mt-1.5 flex items-center gap-1 border-t border-hairline pt-1.5"
                @submit.prevent="selectVoice(customVoiceDraft)"
              >
                <input
                  v-model="customVoiceDraft"
                  type="text"
                  placeholder="Свой тембр..."
                  class="min-w-0 flex-1 rounded border border-hairline bg-canvas px-2 py-1 text-xs text-ink focus:border-amber focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-amber"
                />
                <button
                  type="submit"
                  class="rounded bg-amber/20 px-2 py-1 text-xs font-semibold text-amber hover:bg-amber/30"
                >
                  ОК
                </button>
              </form>
            </div>
          </div>
        </div>
      </div>

      <div class="flex shrink-0 items-center gap-1">
        <button
          type="button"
          title="Калибровка задержки микрофона"
          :aria-label="`Калибровка задержки микрофона ${actor.name}`"
          class="rounded border px-1.5 py-0.5 font-mono-tabular text-[11px] transition-colors"
          :class="
            actor.device_latency_ms !== 0 || latencyOpen
              ? 'border-amber/45 bg-amber/10 text-amber'
              : 'border-hairline bg-canvas text-ink-subtle hover:border-border-strong hover:text-ink'
          "
          @click="latencyOpen = !latencyOpen"
        >
          {{ actor.device_latency_ms }}мс
        </button>

        <button
          type="button"
          title="Удалить актёра"
          :aria-label="`Удалить актёра ${actor.name}`"
          class="rounded border border-hairline bg-canvas p-1 text-ink-subtle hover:border-record/50 hover:text-record"
          @click="emit('delete', actor.id)"
        >
          <Trash2 class="h-3.5 w-3.5" />
        </button>
      </div>
    </div>

    <div v-if="workload" class="mt-1.5 space-y-1">
      <div class="flex items-center justify-between text-xs">
        <span class="text-ink-muted">
          Ролей: <strong class="text-ink">{{ workload.character_count }}</strong> · Реплик:
          <strong class="text-ink">{{ workload.cue_count }}</strong>
          <template v-if="workload.recorded_count > 0">
            · Записано: <strong class="text-ink">{{ workload.recorded_count }}</strong>
          </template>
        </span>
        <span class="font-mono-tabular text-amber">
          {{ formatDurationShort(workload.total_duration_ms / 1000) }}
        </span>
      </div>

      <div class="h-1 w-full overflow-hidden rounded-full bg-canvas">
        <div
          class="h-full rounded-full transition-[width] duration-150"
          :style="{
            width: `${Math.min(100, Math.round((workload.cue_count / maxCues) * 100))}%`,
            backgroundColor: actor.color_hex || '#F59E0B',
          }"
        />
      </div>

      <div v-if="workload.characters.length > 0" class="flex flex-wrap gap-1 pt-0.5">
        <span
          v-for="ch in workload.characters"
          :key="ch.id"
          class="rounded bg-canvas px-1.5 py-0.5 text-[11px] text-ink-muted"
        >
          {{ ch.name }}
        </span>
      </div>
    </div>

    <div
      v-if="latencyOpen"
      class="mt-1.5 flex items-center justify-between border-t border-hairline/70 pt-1.5 text-xs text-ink-subtle"
    >
      <span>Калибровка задержки мик-а:</span>
      <label class="flex items-center gap-1">
        <input
          type="number"
          step="5"
          :value="actor.device_latency_ms"
          class="w-16 rounded border border-hairline bg-canvas px-1.5 py-0.5 text-right font-mono-tabular text-xs text-ink"
          @change="
            emit('patch-actor', actor.id, {
              device_latency_ms: Math.round(Number(($event.target as HTMLInputElement).value)),
            })
          "
        />
        <span>мс</span>
      </label>
    </div>
  </div>
</template>
