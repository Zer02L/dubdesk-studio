<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { AlertTriangle, Check, ChevronDown, ChevronLeft, ChevronRight, Palette, Pencil, Plus, Trash2, Users, Wand2 } from '@lucide/vue';
import { apiClient, normalizeWorkload } from '../../api/client';
import { useProjectStore } from '../../stores/project';
import { useToastStore } from '../../stores/toast';
import {
  ACTOR_VOICE_TYPES,
  formatDurationShort,
  formatTimecode,
  GENDER_META,
  STUDIO_PALETTE,
} from '../../utils/studioConstants';

const emit = defineEmits<{
  (e: 'jump-to-time', sec: number): void;
}>();

const projectStore = useProjectStore();
const toastStore = useToastStore();

const actorName = ref('');
const actorVoice = ref('Тенор · универсальный');
const actorGender = ref('male');
const actors = computed(() => projectStore.snapshot?.actors || []);
const showAddActor = ref(actors.value.length === 0);

watch(
  () => actors.value.length,
  (len) => {
    if (len === 0) showAddActor.value = true;
  }
);
const workloadsByActor = computed(() => {
  const m = new Map<string, NonNullable<typeof projectStore.workload>['workloads'][number]>();
  for (const w of projectStore.workload?.workloads || []) {
    m.set(w.actor.id, w);
  }
  return m;
});

const conflicts = computed(() => projectStore.workload?.all_conflicts || []);
const activeConflictIdx = ref(0);

watch(
  () => conflicts.value.length,
  (len) => {
    if (len === 0 || activeConflictIdx.value >= len) {
      activeConflictIdx.value = 0;
    }
  }
);

const conflictTimelineDurationMs = computed(() => {
  const projDur = projectStore.snapshot?.project.duration_ms || 0;
  let maxConf = 0;
  for (const c of conflicts.value) {
    if (c.time_ms > maxConf) maxConf = c.time_ms;
  }
  return Math.max(projDur, maxConf, 1);
});

const activeConflict = computed(() => conflicts.value[activeConflictIdx.value] || null);

function conflictPositionPct(timeMs: number): number {
  const pct = (timeMs / conflictTimelineDurationMs.value) * 100;
  return Math.max(1.5, Math.min(98.5, pct));
}

function stepConflict(delta: number): void {
  const len = conflicts.value.length;
  if (len === 0) return;
  activeConflictIdx.value = (activeConflictIdx.value + delta + len) % len;
}

const maxCues = computed(() => {
  let mx = 1;
  for (const w of projectStore.workload?.workloads || []) {
    if (w.cue_count > mx) mx = w.cue_count;
  }
  return mx;
});

async function createActor(): Promise<void> {
  const name = actorName.value.trim();
  if (!name || !projectStore.projectId) return;
  const color = STUDIO_PALETTE[actors.value.length % STUDIO_PALETTE.length];
  await apiClient.POST('/api/projects/{id}/actors', {
    params: { path: { id: projectStore.projectId } },
    body: {
      name,
      voice_type: actorVoice.value.trim() || 'Универсальный',
      gender: actorGender.value,
      color_hex: color,
    },
  });
  actorName.value = '';
  showAddActor.value = false;
  await projectStore.refreshProjectSnapshot();
  toastStore.success(`Актёр «${name}» добавлен`);
}

const editingNameActorId = ref<string | null>(null);
const editingNameDraft = ref('');
const nameInputRef = ref<HTMLInputElement | HTMLInputElement[] | null>(null);

const openColorActorId = ref<string | null>(null);
const openVoiceActorId = ref<string | null>(null);
const customVoiceDraft = ref('');

function closePopovers(): void {
  openColorActorId.value = null;
  openVoiceActorId.value = null;
}

function handleWindowKeydown(e: KeyboardEvent): void {
  if (e.key === 'Escape') {
    closePopovers();
  }
}

onMounted(() => {
  window.addEventListener('click', closePopovers);
  window.addEventListener('keydown', handleWindowKeydown);
});

onBeforeUnmount(() => {
  window.removeEventListener('click', closePopovers);
  window.removeEventListener('keydown', handleWindowKeydown);
});

async function patchActor(
  actorId: string,
  body: { name?: string; gender?: string; color_hex?: string; voice_type?: string; device_latency_ms?: number }
): Promise<boolean> {
  if (!projectStore.projectId) return false;
  const { error } = await apiClient.PATCH('/api/actors/{actorId}', {
    params: { path: { actorId } },
    body,
  });
  if (error) {
    toastStore.error('Не удалось обновить данные актёра');
    return false;
  }
  await projectStore.refreshProjectSnapshot();
  return true;
}

async function setActorGender(actorId: string, gender: string): Promise<void> {
  await patchActor(actorId, { gender });
}

async function updateLatency(actorId: string, latencyMs: number): Promise<void> {
  await patchActor(actorId, { device_latency_ms: Math.round(latencyMs) });
}

function startEditName(actorId: string, currentName: string): void {
  closePopovers();
  editingNameActorId.value = actorId;
  editingNameDraft.value = currentName;
  void nextTick(() => {
    const el = Array.isArray(nameInputRef.value) ? nameInputRef.value[0] : nameInputRef.value;
    el?.focus();
    el?.select();
  });
}

function cancelNameEdit(): void {
  editingNameActorId.value = null;
  editingNameDraft.value = '';
}

async function commitNameEdit(actorId: string, originalName: string): Promise<void> {
  if (editingNameActorId.value !== actorId) return;
  const nextName = editingNameDraft.value.trim();
  editingNameActorId.value = null;
  if (!nextName || nextName === originalName) return;
  await patchActor(actorId, { name: nextName });
}

function toggleColorPicker(actorId: string): void {
  openVoiceActorId.value = null;
  openColorActorId.value = openColorActorId.value === actorId ? null : actorId;
}

async function selectActorColor(actorId: string, colorHex: string): Promise<void> {
  openColorActorId.value = null;
  await patchActor(actorId, { color_hex: colorHex });
}

function toggleVoiceDropdown(actorId: string, currentVoice: string): void {
  openColorActorId.value = null;
  if (openVoiceActorId.value === actorId) {
    openVoiceActorId.value = null;
    return;
  }
  openVoiceActorId.value = actorId;
  customVoiceDraft.value = currentVoice || '';
}

async function selectActorVoice(actorId: string, voiceType: string): Promise<void> {
  const clean = voiceType.trim();
  if (!clean) return;
  openVoiceActorId.value = null;
  await patchActor(actorId, { voice_type: clean });
}

const resolvingConflicts = ref(false);

async function resolveConflictsWithAutoCast(): Promise<void> {
  if (!projectStore.projectId || resolvingConflicts.value || actors.value.length === 0) return;
  resolvingConflicts.value = true;
  try {
    const { data, error } = await apiClient.POST('/api/projects/{id}/casting/autobalance', {
      params: { path: { id: projectStore.projectId } },
      body: { reassign_all: true },
    });
    if (error || !data) {
      toastStore.error('Не удалось выполнить умный автоподбор');
      return;
    }
    projectStore.workload = normalizeWorkload(data.workload);
    await projectStore.refreshProjectSnapshot();
    const remaining = (data.workload.all_conflicts || []).length;
    if (remaining === 0) {
      toastStore.success('Умный автоподбор: все конфликты переключения устранены');
    } else {
      toastStore.info(`Умный автоподбор завершён: осталось конфл. ${remaining}`);
    }
  } finally {
    resolvingConflicts.value = false;
  }
}

async function deleteActor(actorId: string): Promise<void> {
  if (!projectStore.projectId) return;
  await apiClient.DELETE('/api/actors/{actorId}', {
    params: { path: { actorId } },
  });
  await projectStore.refreshProjectSnapshot();
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col space-y-2.5 text-xs">
    <div class="flex items-center justify-between gap-2">
      <div class="flex items-center gap-1.5">
        <Users class="h-3.5 w-3.5 text-amber" />
        <span class="font-display text-xs font-bold tracking-wide text-ink uppercase">
          Актёры и нагрузка ({{ actors.length }})
        </span>
      </div>
      <button
        type="button"
        class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-amber hover:border-amber/60"
        @click="showAddActor = !showAddActor"
      >
        <Plus class="h-3 w-3" />
        <span>Актёр</span>
      </button>
    </div>

    <form
      v-if="showAddActor"
      class="flex flex-wrap items-center gap-1.5 rounded-lg border border-border-strong bg-elevated p-2.5"
      @submit.prevent="createActor"
    >
      <input
        v-model="actorName"
        type="text"
        placeholder="Имя актёра..."
        class="min-w-[130px] flex-1 rounded border border-hairline bg-canvas px-2 py-1 text-xs text-ink"
      />
      <select v-model="actorGender" class="rounded border border-hairline bg-canvas px-2 py-1 text-xs text-ink">
        <option value="male">Муж (М)</option>
        <option value="female">Жен (Ж)</option>
        <option value="neutral">Уни</option>
      </select>
      <select v-model="actorVoice" class="min-w-[140px] flex-1 rounded border border-hairline bg-canvas px-2 py-1 text-xs text-ink">
        <option v-for="vt in ACTOR_VOICE_TYPES" :key="vt" :value="vt">{{ vt }}</option>
      </select>
      <button type="submit" class="rounded bg-amber px-3 py-1 text-xs font-bold text-canvas">
        Добавить
      </button>
    </form>

    <!-- Conflicts Banner (minimalist timeline) -->
    <div
      v-if="conflicts.length > 0"
      class="rounded-lg border border-record/40 bg-record/10 px-2.5 py-2"
    >
      <div class="mb-1.5 flex items-center justify-between gap-2">
        <div class="flex items-center gap-1.5 text-[11px] font-semibold text-record">
          <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
          <span>Быстрое переключение (&lt;0.8с): {{ conflicts.length }}</span>
        </div>
        <button
          type="button"
          :disabled="resolvingConflicts || actors.length < 2"
          title="Перераспределить роли с учётом пола, тембра и устранения пауз <0.8с"
          class="flex shrink-0 items-center gap-1 rounded border border-amber/50 bg-amber/15 px-2 py-0.5 text-[10px] font-semibold text-amber transition-colors hover:bg-amber/25 disabled:opacity-40"
          @click="resolveConflictsWithAutoCast"
        >
          <Wand2 class="h-3 w-3" />
          <span>{{ resolvingConflicts ? 'Подбор...' : 'Устранить автоподбором' }}</span>
        </button>
      </div>

      <!-- Visual timeline track -->
      <div
        class="relative h-6 w-full overflow-hidden rounded border border-hairline bg-canvas-deep"
        aria-label="Таймлайн конфликтов переключения ролей"
      >
        <div class="pointer-events-none absolute inset-y-0 left-1/4 w-px bg-hairline/40" />
        <div class="pointer-events-none absolute inset-y-0 left-1/2 w-px bg-hairline/40" />
        <div class="pointer-events-none absolute inset-y-0 left-3/4 w-px bg-hairline/40" />
        <div class="pointer-events-none absolute inset-x-0 top-1/2 h-px -translate-y-1/2 bg-hairline/60" />

        <button
          v-for="(conf, idx) in conflicts"
          :key="`${conf.time_ms}-${conf.actor_id}-${idx}`"
          type="button"
          :title="`${formatTimecode(conf.time_ms)} · ${conf.actor_name}: ${conf.char_a_name} → ${conf.char_b_name} (${conf.gap_ms}мс)`"
          :aria-label="`Конфликт ${formatTimecode(conf.time_ms)}: ${conf.actor_name}`"
          class="absolute top-1/2 flex h-5 w-2.5 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-sm transition-transform focus-visible:outline-none"
          :style="{ left: `${conflictPositionPct(conf.time_ms)}%` }"
          @mouseenter="activeConflictIdx = idx"
          @focus="activeConflictIdx = idx"
          @click="
            activeConflictIdx = idx;
            emit('jump-to-time', conf.time_ms / 1000);
          "
        >
          <span
            class="h-3.5 w-1 rounded-full transition-all"
            :class="[
              conf.gap_ms <= 0 ? 'bg-record' : 'bg-amber',
              activeConflictIdx === idx ? 'h-4 w-1.5 ring-2 ring-amber/70' : 'opacity-80 hover:opacity-100',
            ]"
          />
        </button>
      </div>

      <!-- Compact active conflict readout + prev/next stepper -->
      <div v-if="activeConflict" class="mt-1.5 flex items-center justify-between gap-2 text-[10px]">
        <button
          type="button"
          class="flex min-w-0 flex-1 items-center gap-1.5 truncate text-left text-ink hover:text-amber"
          title="Перейти к этому моменту в плеере"
          @click="emit('jump-to-time', activeConflict.time_ms / 1000)"
        >
          <span class="shrink-0 rounded bg-surface px-1.5 py-0.5 font-mono-tabular font-bold text-amber">
            {{ formatTimecode(activeConflict.time_ms) }}
          </span>
          <span class="truncate">
            <strong class="font-semibold">{{ activeConflict.actor_name }}</strong>:
            {{ activeConflict.char_a_name }} → {{ activeConflict.char_b_name }}
            <span class="font-mono-tabular text-ink-muted">({{ activeConflict.gap_ms }}мс)</span>
          </span>
        </button>

        <div v-if="conflicts.length > 1" class="flex shrink-0 items-center gap-0.5 font-mono-tabular text-ink-muted">
          <button
            type="button"
            aria-label="Предыдущий конфликт"
            class="rounded border border-hairline bg-surface p-0.5 hover:border-amber/60 hover:text-ink"
            @click="stepConflict(-1)"
          >
            <ChevronLeft class="h-3 w-3" />
          </button>
          <span class="px-1">{{ activeConflictIdx + 1 }}/{{ conflicts.length }}</span>
          <button
            type="button"
            aria-label="Следующий конфликт"
            class="rounded border border-hairline bg-surface p-0.5 hover:border-amber/60 hover:text-ink"
            @click="stepConflict(1)"
          >
            <ChevronRight class="h-3 w-3" />
          </button>
        </div>
      </div>
    </div>

    <!-- Actor workload cards -->
    <div class="min-h-0 flex-1 space-y-2 overflow-y-auto pr-0.5">
      <div
        v-for="act in actors"
        :key="act.id"
        class="relative rounded-lg border border-hairline bg-elevated/80 p-3 transition-colors hover:border-border-strong"
      >
        <div class="flex items-start justify-between gap-2">
          <div class="flex min-w-0 flex-1 items-start gap-2.5">
            <!-- Color picker trigger & popover -->
            <div class="relative mt-1 shrink-0">
              <button
                type="button"
                title="Изменить цвет актёра"
                :aria-label="`Изменить цвет актёра ${act.name}`"
                class="block h-3.5 w-3.5 rounded-full ring-1 ring-white/20 transition-transform hover:scale-125 hover:ring-amber"
                :style="{ backgroundColor: act.color_hex || '#3B82F6' }"
                @click.stop="toggleColorPicker(act.id)"
              />
              <div
                v-if="openColorActorId === act.id"
                class="absolute top-5 left-0 z-30 w-44 max-w-[calc(100vw-3rem)] rounded-lg border border-border-strong bg-surface p-2 shadow-xl"
                @click.stop
              >
                <div class="mb-1.5 flex items-center justify-between text-[10px] text-ink-subtle">
                  <span>Цвет актёра</span>
                  <span class="font-mono-tabular uppercase">{{ act.color_hex || '#3B82F6' }}</span>
                </div>
                <div class="grid grid-cols-4 gap-1.5">
                  <button
                    v-for="hex in STUDIO_PALETTE"
                    :key="hex"
                    type="button"
                    class="flex h-6 w-full items-center justify-center rounded border transition-transform hover:scale-105"
                    :class="(act.color_hex || '').toLowerCase() === hex.toLowerCase() ? 'border-white ring-1 ring-amber' : 'border-white/15'"
                    :style="{ backgroundColor: hex }"
                    :title="hex"
                    @click="selectActorColor(act.id, hex)"
                  >
                    <Check
                      v-if="(act.color_hex || '').toLowerCase() === hex.toLowerCase()"
                      class="h-3 w-3 text-white drop-shadow"
                    />
                  </button>
                </div>
                <label class="mt-2 flex cursor-pointer items-center justify-between rounded border border-hairline bg-canvas px-2 py-1 text-[10px] text-ink-muted hover:border-amber/60 hover:text-ink">
                  <span class="flex items-center gap-1">
                    <Palette class="h-3 w-3 text-amber" />
                    Свой цвет
                  </span>
                  <input
                    type="color"
                    :value="act.color_hex || '#3B82F6'"
                    class="h-4 w-5 cursor-pointer border-0 bg-transparent p-0"
                    @change="selectActorColor(act.id, ($event.target as HTMLInputElement).value)"
                  />
                </label>
              </div>
            </div>

            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-1.5">
                <input
                  v-if="editingNameActorId === act.id"
                  ref="nameInputRef"
                  v-model="editingNameDraft"
                  type="text"
                  aria-label="Новое имя актёра"
                  class="min-w-0 flex-1 rounded border border-amber bg-canvas px-1.5 py-0.5 font-display text-sm font-bold text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-amber"
                  @keydown.enter.prevent="commitNameEdit(act.id, act.name)"
                  @keydown.escape.prevent="cancelNameEdit"
                  @blur="commitNameEdit(act.id, act.name)"
                />
                <template v-else>
                  <span
                    title="Дважды нажмите, чтобы изменить имя"
                    class="cursor-text truncate rounded px-0.5 font-display text-sm font-bold text-ink transition-colors hover:bg-canvas/70"
                    @dblclick="startEditName(act.id, act.name)"
                  >
                    {{ act.name }}
                  </span>
                  <button
                    type="button"
                    title="Переименовать актёра"
                    :aria-label="`Переименовать актёра ${act.name}`"
                    class="shrink-0 rounded p-0.5 text-ink-subtle transition-colors hover:bg-canvas hover:text-amber"
                    @click="startEditName(act.id, act.name)"
                  >
                    <Pencil class="h-3 w-3" />
                  </button>
                </template>

                <div class="flex shrink-0 overflow-hidden rounded border border-hairline bg-canvas">
                  <button
                    v-for="g in ['male', 'female', 'neutral']"
                    :key="g"
                    type="button"
                    class="px-1 py-0.2 text-[9px] font-bold"
                    :class="(act.gender || 'neutral') === g ? GENDER_META[g].cls : 'text-ink-subtle'"
                    @click="setActorGender(act.id, g)"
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
                  class="group/voice inline-flex max-w-full items-center gap-1 rounded px-1 py-0.5 -ml-1 text-[11px] text-ink-muted transition-colors hover:bg-canvas/80 hover:text-ink"
                  @click.stop="toggleVoiceDropdown(act.id, act.voice_type)"
                >
                  <span class="truncate">{{ act.voice_type || 'Универсальный голос' }}</span>
                  <ChevronDown class="h-3 w-3 shrink-0 opacity-60 transition-opacity group-hover/voice:opacity-100" />
                </button>

                <div
                  v-if="openVoiceActorId === act.id"
                  class="absolute top-6 left-0 z-30 w-56 max-w-[calc(100vw-3rem)] rounded-lg border border-border-strong bg-surface p-1.5 shadow-xl"
                  @click.stop
                >
                  <div class="max-h-44 space-y-0.5 overflow-y-auto pr-0.5">
                    <button
                      v-for="vt in ACTOR_VOICE_TYPES"
                      :key="vt"
                      type="button"
                      class="flex w-full items-center justify-between rounded px-2 py-1 text-left text-[11px] transition-colors"
                      :class="act.voice_type === vt ? 'bg-amber/15 font-semibold text-amber' : 'text-ink-muted hover:bg-canvas hover:text-ink'"
                      @click="selectActorVoice(act.id, vt)"
                    >
                      <span class="truncate">{{ vt }}</span>
                      <Check v-if="act.voice_type === vt" class="h-3 w-3 shrink-0 text-amber" />
                    </button>
                  </div>
                  <form
                    class="mt-1.5 flex items-center gap-1 border-t border-hairline pt-1.5"
                    @submit.prevent="selectActorVoice(act.id, customVoiceDraft)"
                  >
                    <input
                      v-model="customVoiceDraft"
                      type="text"
                      placeholder="Свой тембр..."
                      class="min-w-0 flex-1 rounded border border-hairline bg-canvas px-1.5 py-0.5 text-[11px] text-ink focus:border-amber focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-amber"
                    />
                    <button
                      type="submit"
                      class="rounded bg-amber/20 px-1.5 py-0.5 text-[10px] font-semibold text-amber hover:bg-amber/30"
                    >
                      ОК
                    </button>
                  </form>
                </div>
              </div>
            </div>
          </div>

          <button
            type="button"
            title="Удалить актёра"
            :aria-label="`Удалить актёра ${act.name}`"
            class="rounded border border-hairline bg-canvas p-1 text-ink-subtle hover:border-record/50 hover:text-record"
            @click="deleteActor(act.id)"
          >
            <Trash2 class="h-3.5 w-3.5" />
          </button>
        </div>

        <template v-if="workloadsByActor.get(act.id)">
          <div class="mt-2.5 space-y-1.5">
            <div class="flex items-center justify-between text-[11px]">
              <span class="text-ink-muted">
                Ролей: <strong class="text-ink">{{ workloadsByActor.get(act.id)!.character_count }}</strong> ·
                Реплик: <strong class="text-ink">{{ workloadsByActor.get(act.id)!.cue_count }}</strong> ·
                Записано: <strong class="text-ink">{{ workloadsByActor.get(act.id)!.recorded_count }}</strong>
              </span>
              <span class="font-mono-tabular text-amber">
                {{ formatDurationShort(workloadsByActor.get(act.id)!.total_duration_ms / 1000) }}
              </span>
            </div>

            <div class="h-1.5 w-full overflow-hidden rounded-full bg-canvas">
              <div
                class="h-full rounded-full transition-[width] duration-150"
                :style="{
                  width: `${Math.min(100, Math.round((workloadsByActor.get(act.id)!.cue_count / maxCues) * 100))}%`,
                  backgroundColor: act.color_hex || '#F59E0B',
                }"
              />
            </div>

            <div v-if="workloadsByActor.get(act.id)!.characters.length > 0" class="flex flex-wrap gap-1 pt-0.5">
              <span
                v-for="ch in workloadsByActor.get(act.id)!.characters"
                :key="ch.id"
                class="rounded bg-canvas px-1.5 py-0.5 text-[10px] text-ink-muted"
              >
                {{ ch.name }}
              </span>
            </div>
          </div>
        </template>

        <div class="mt-2 flex items-center justify-between border-t border-hairline/70 pt-2 text-[10px] text-ink-subtle">
          <span>Калибровка задержки мик-а:</span>
          <label class="flex items-center gap-1">
            <input
              type="number"
              step="5"
              :value="act.device_latency_ms"
              class="w-16 rounded border border-hairline bg-canvas px-1.5 py-0.5 text-right font-mono-tabular text-ink"
              @change="updateLatency(act.id, Number(($event.target as HTMLInputElement).value))"
            />
            <span>мс</span>
          </label>
        </div>
      </div>
    </div>
  </div>
</template>
