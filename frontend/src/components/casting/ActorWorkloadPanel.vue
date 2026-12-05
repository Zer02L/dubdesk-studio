<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { AlertTriangle, Plus, Trash2, Users } from '@lucide/vue';
import { apiClient } from '../../api/client';
import { useProjectStore } from '../../stores/project';
import { useToastStore } from '../../stores/toast';
import { formatDurationShort, formatTimecode, GENDER_META, STUDIO_PALETTE } from '../../utils/studioConstants';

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

async function setActorGender(actorId: string, gender: string): Promise<void> {
  if (!projectStore.projectId) return;
  await apiClient.PATCH('/api/actors/{actorId}', {
    params: { path: { actorId } },
    body: { gender },
  });
  await projectStore.refreshProjectSnapshot();
}

async function updateLatency(actorId: string, latencyMs: number): Promise<void> {
  if (!projectStore.projectId) return;
  await apiClient.PATCH('/api/actors/{actorId}', {
    params: { path: { actorId } },
    body: { device_latency_ms: Math.round(latencyMs) },
  });
  await projectStore.refreshProjectSnapshot();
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
      <input
        v-model="actorVoice"
        type="text"
        placeholder="Тембр / амплуа"
        class="min-w-[140px] flex-1 rounded border border-hairline bg-canvas px-2 py-1 text-xs text-ink"
      />
      <button type="submit" class="rounded bg-amber px-3 py-1 text-xs font-bold text-canvas">
        Добавить
      </button>
    </form>

    <!-- Conflicts Banner -->
    <div
      v-if="(projectStore.workload?.all_conflicts.length || 0) > 0"
      class="rounded-lg border border-record/40 bg-record/10 p-2.5"
    >
      <div class="mb-1.5 flex items-center gap-1.5 font-semibold text-record">
        <AlertTriangle class="h-3.5 w-3.5" />
        <span>Быстрое переключение ролей (&lt;0.8с): {{ projectStore.workload?.all_conflicts.length }}</span>
      </div>
      <div class="flex max-h-24 flex-wrap gap-1 overflow-y-auto">
        <button
          v-for="(conf, idx) in projectStore.workload?.all_conflicts || []"
          :key="idx"
          type="button"
          class="rounded border border-record/35 bg-surface px-2 py-0.5 text-[10px] text-ink hover:border-amber"
          @click="emit('jump-to-time', conf.time_ms / 1000)"
        >
          {{ formatTimecode(conf.time_ms) }} · {{ conf.actor_name }}: {{ conf.char_a_name }} → {{ conf.char_b_name }} ({{ conf.gap_ms }}мс)
        </button>
      </div>
    </div>

    <!-- Actor workload cards -->
    <div class="min-h-0 flex-1 space-y-2 overflow-y-auto pr-0.5">
      <div
        v-for="act in actors"
        :key="act.id"
        class="rounded-lg border border-hairline bg-elevated/80 p-3"
      >
        <div class="flex items-start justify-between gap-2">
          <div class="flex min-w-0 items-center gap-2">
            <span
              class="h-3 w-3 shrink-0 rounded-full"
              :style="{ backgroundColor: act.color_hex || '#3B82F6' }"
            />
            <div class="min-w-0">
              <div class="flex items-center gap-1.5">
                <span class="truncate font-display text-sm font-bold text-ink">{{ act.name }}</span>
                <div class="flex overflow-hidden rounded border border-hairline bg-canvas">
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
              <p class="truncate text-[11px] text-ink-muted">{{ act.voice_type || 'Универсальный голос' }}</p>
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
