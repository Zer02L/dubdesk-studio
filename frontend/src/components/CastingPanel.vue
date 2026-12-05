<script setup lang="ts">
import { computed } from 'vue';
import { useProjectStore } from '../stores/project';
import RoleAssignmentList from './casting/RoleAssignmentList.vue';
import ActorWorkloadPanel from './casting/ActorWorkloadPanel.vue';

const emit = defineEmits<{
  (e: 'jump-to-time', sec: number): void;
}>();

const projectStore = useProjectStore();
const unassignedCount = computed(
  () => (projectStore.snapshot?.cues || []).filter((c) => {
    const ch = projectStore.snapshot?.characters.find((x) => x.id === c.character_id);
    return !ch?.actor_id;
  }).length
);
</script>

<template>
  <div class="mx-auto flex h-full w-full max-w-[1440px] flex-col gap-4 overflow-y-auto p-4 text-xs">
    <div class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-hairline bg-surface px-4 py-2.5">
      <div>
        <h2 class="font-display text-sm font-bold text-ink">Кастинг, пол персонажей и баланс актёров</h2>
        <p class="text-[11px] text-ink-muted">
          Автоподбор учитывает пол персонажа и тембр актёра, минимизируя быстрые переключения ролей (&lt;0.8с).
        </p>
      </div>
      <div class="flex items-center gap-3 font-mono-tabular text-[11px]">
        <span class="rounded bg-elevated px-2 py-1 text-ink-muted">
          Неназначенных реплик:
          <strong :class="unassignedCount > 0 ? 'text-amber' : 'text-ready'">{{ unassignedCount }}</strong>
        </span>
      </div>
    </div>

    <div class="grid min-h-0 flex-1 gap-4 lg:grid-cols-12">
      <section class="flex min-h-[420px] flex-col rounded-lg border border-hairline bg-surface p-3.5 lg:col-span-7">
        <RoleAssignmentList />
      </section>
      <section class="flex min-h-[420px] flex-col rounded-lg border border-hairline bg-surface p-3.5 lg:col-span-5">
        <ActorWorkloadPanel @jump-to-time="emit('jump-to-time', $event)" />
      </section>
    </div>
  </div>
</template>
