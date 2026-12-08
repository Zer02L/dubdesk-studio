<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { Plus, Users } from '@lucide/vue';
import { apiClient, normalizeWorkload } from '../../api/client';
import { useProjectStore } from '../../stores/project';
import { useToastStore } from '../../stores/toast';
import { ACTOR_VOICE_TYPES, STUDIO_PALETTE } from '../../utils/studioConstants';
import ActorWorkloadCard from './ActorWorkloadCard.vue';
import ConflictTimelineBanner from './ConflictTimelineBanner.vue';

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
const maxCues = computed(() => {
  let mx = 1;
  for (const w of projectStore.workload?.workloads || []) {
    if (w.cue_count > mx) mx = w.cue_count;
  }
  return mx;
});

const openColorActorId = ref<string | null>(null);
const openVoiceActorId = ref<string | null>(null);
const resolvingConflicts = ref(false);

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

async function patchActor(
  actorId: string,
  body: { name?: string; gender?: string; color_hex?: string; voice_type?: string; device_latency_ms?: number }
): Promise<void> {
  if (!projectStore.projectId) return;
  const { error } = await apiClient.PATCH('/api/actors/{actorId}', {
    params: { path: { actorId } },
    body,
  });
  if (error) {
    toastStore.error('Не удалось обновить данные актёра');
    return;
  }
  await projectStore.refreshProjectSnapshot();
}

function toggleColorPicker(actorId: string): void {
  openVoiceActorId.value = null;
  openColorActorId.value = openColorActorId.value === actorId ? null : actorId;
}

function toggleVoiceDropdown(actorId: string): void {
  openColorActorId.value = null;
  openVoiceActorId.value = openVoiceActorId.value === actorId ? null : actorId;
}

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
      <select
        v-model="actorVoice"
        class="min-w-[140px] flex-1 rounded border border-hairline bg-canvas px-2 py-1 text-xs text-ink"
      >
        <option v-for="vt in ACTOR_VOICE_TYPES" :key="vt" :value="vt">{{ vt }}</option>
      </select>
      <button type="submit" class="rounded bg-amber px-3 py-1 text-xs font-bold text-canvas">Добавить</button>
    </form>

    <ConflictTimelineBanner
      :conflicts="conflicts"
      :duration-ms="projectStore.snapshot?.project.duration_ms || 0"
      :actors-count="actors.length"
      :resolving-conflicts="resolvingConflicts"
      @jump-to-time="emit('jump-to-time', $event)"
      @resolve-conflicts="resolveConflictsWithAutoCast"
    />

    <!-- Actor workload cards -->
    <div class="min-h-0 flex-1 space-y-2 overflow-y-auto pr-0.5">
      <ActorWorkloadCard
        v-for="act in actors"
        :key="act.id"
        :actor="act"
        :workload="workloadsByActor.get(act.id)"
        :max-cues="maxCues"
        :color-open="openColorActorId === act.id"
        :voice-open="openVoiceActorId === act.id"
        @toggle-color="toggleColorPicker"
        @toggle-voice="toggleVoiceDropdown"
        @close-popovers="closePopovers"
        @patch-actor="patchActor"
        @delete="deleteActor"
      />
    </div>
  </div>
</template>
