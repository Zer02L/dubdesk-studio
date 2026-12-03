<script setup lang="ts">
import { ref } from 'vue';
import { Users, Wand2, AlertTriangle, Plus, Trash2 } from '@lucide/vue';
import { apiClient } from '../api/client';
import { useProjectStore } from '../stores/project';
import { useToastStore } from '../stores/toast';
import { formatDurationMs, formatTimecodeSec } from '../utils/timelineMath';

const emit = defineEmits<{
  (e: 'seek', sec: number): void;
}>();

const projectStore = useProjectStore();
const toastStore = useToastStore();

const newActorName = ref('');
const newActorVoice = ref('');
const newCharName = ref('');
const newCharRole = ref<'Main' | 'Supporting'>('Main');
const balancing = ref(false);

async function addActor(): Promise<void> {
  if (!projectStore.projectId || !newActorName.value.trim()) return;
  const name = newActorName.value.trim();
  await apiClient.POST('/api/projects/{id}/actors', {
    params: { path: { id: projectStore.projectId } },
    body: { name, voice_type: newActorVoice.value.trim() },
  });
  newActorName.value = '';
  newActorVoice.value = '';
  await projectStore.openProject(projectStore.projectId);
  toastStore.success(`Актёр «${name}» добавлен`);
}

async function deleteActor(actorId: string): Promise<void> {
  await apiClient.DELETE('/api/actors/{actorId}', { params: { path: { actorId } } });
  if (projectStore.projectId) await projectStore.openProject(projectStore.projectId);
  toastStore.info('Актёр удалён');
}

async function addCharacter(): Promise<void> {
  if (!projectStore.projectId || !newCharName.value.trim()) return;
  const name = newCharName.value.trim();
  await apiClient.POST('/api/projects/{id}/characters', {
    params: { path: { id: projectStore.projectId } },
    body: { name, role: newCharRole.value },
  });
  newCharName.value = '';
  await projectStore.openProject(projectStore.projectId);
  toastStore.success(`Персонаж «${name}» добавлен`);
}

async function assignCharacterActor(charId: string, actorId: string): Promise<void> {
  await apiClient.PATCH('/api/characters/{charId}', {
    params: { path: { charId } },
    body: { actor_id: actorId },
  });
  if (projectStore.projectId) await projectStore.openProject(projectStore.projectId);
}

async function deleteCharacter(charId: string): Promise<void> {
  await apiClient.DELETE('/api/characters/{charId}', { params: { path: { charId } } });
  if (projectStore.projectId) await projectStore.openProject(projectStore.projectId);
  toastStore.info('Персонаж удалён');
}

async function runAutoBalance(reassignAll: boolean): Promise<void> {
  if (!projectStore.projectId) return;
  balancing.value = true;
  try {
    await apiClient.POST('/api/projects/{id}/casting/autobalance', {
      params: { path: { id: projectStore.projectId } },
      body: { reassign_all: reassignAll },
    });
    await projectStore.openProject(projectStore.projectId);
    toastStore.success(reassignAll ? 'Все роли перебалансированы' : 'Свободные роли распределены');
  } finally {
    balancing.value = false;
  }
}
</script>

<template>
  <div class="grid gap-4 lg:grid-cols-12">
    <!-- Left: Actors & Workload Bars -->
    <section class="space-y-4 rounded-lg border border-hairline bg-surface p-4 lg:col-span-5">
      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-hairline pb-3">
        <div class="flex items-center gap-2">
          <Users class="h-4 w-4 shrink-0 text-amber" />
          <h2 class="font-display text-sm font-bold text-ink">Актёры и баланс нагрузки</h2>
        </div>
        <div class="flex gap-1.5 text-xs">
          <button
            type="button"
            :disabled="balancing"
            class="inline-flex items-center gap-1 rounded bg-amber px-2.5 py-1 font-semibold text-canvas hover:opacity-90 disabled:opacity-50"
            @click="runAutoBalance(false)"
          >
            <Wand2 class="h-3.5 w-3.5 shrink-0" />
            <span>Авто-кастинг</span>
          </button>
          <button
            type="button"
            :disabled="balancing"
            class="rounded border border-border-strong bg-elevated px-2.5 py-1 text-ink-muted hover:bg-hover hover:text-ink disabled:opacity-50"
            @click="runAutoBalance(true)"
          >
            Перебалансировать всех
          </button>
        </div>
      </div>

      <!-- Add actor -->
      <form class="flex gap-2 text-xs" @submit.prevent="addActor">
        <input
          v-model="newActorName"
          type="text"
          aria-label="Имя нового актёра"
          placeholder="Имя актёра"
          class="flex-1 rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-ink placeholder:text-ink-subtle"
        />
        <input
          v-model="newActorVoice"
          type="text"
          aria-label="Тембр голоса"
          placeholder="Тембр"
          class="w-36 rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-ink placeholder:text-ink-subtle"
        />
        <button
          type="submit"
          aria-label="Добавить актёра"
          class="inline-flex items-center gap-1 rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-ink hover:bg-hover"
        >
          <Plus class="h-3.5 w-3.5 shrink-0 text-amber" />
          <span>Актёр</span>
        </button>
      </form>

      <!-- Workload cards -->
      <div v-if="projectStore.loading" class="rounded border border-hairline bg-elevated p-4 text-xs text-ink-muted">
        Загрузка состава актёров...
      </div>
      <div v-else-if="projectStore.error" class="rounded border border-record/40 bg-elevated p-4 text-xs text-record">
        {{ projectStore.error }}
        <button type="button" class="ml-2 underline" @click="projectStore.refreshWorkload()">Повторить</button>
      </div>
      <div v-else-if="!projectStore.workload?.workloads.length" class="rounded border border-hairline bg-elevated p-4 text-xs text-ink-muted">
        Добавьте актёров озвучки, чтобы распределить персонажей и проверить конфликты &lt; 0.8 с.
      </div>
      <div v-else class="space-y-2.5">
        <div
          v-for="wl in projectStore.workload.workloads"
          :key="wl.actor.id"
          class="rounded border border-hairline bg-elevated p-3 text-xs"
        >
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-2">
              <span
                class="h-2.5 w-2.5 shrink-0 rounded-full"
                :style="{ backgroundColor: wl.actor.color_hex || 'var(--color-cobalt)' }"
              />
              <div>
                <div class="font-semibold text-ink">{{ wl.actor.name }}</div>
                <div class="text-[11px] text-ink-muted">{{ wl.actor.voice_type || 'Без указания тембра' }}</div>
              </div>
            </div>
            <div class="flex items-center gap-2">
              <span
                class="font-mono-tabular rounded px-2 py-0.5 text-[11px] font-semibold"
                :class="
                  wl.load_status === 'heavy'
                    ? 'bg-record/20 text-record'
                    : wl.load_status === 'free'
                      ? 'bg-canvas text-ink-subtle'
                      : 'bg-ready/20 text-ready'
                "
              >
                {{ wl.share_percent }}% · {{ formatDurationMs(wl.total_duration_ms) }}
              </span>
              <button
                type="button"
                :aria-label="`Удалить актёра ${wl.actor.name}`"
                class="rounded p-1 text-ink-subtle hover:bg-hover hover:text-record"
                @click="deleteActor(wl.actor.id)"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>

          <div class="mt-2 h-1.5 w-full overflow-hidden rounded bg-canvas">
            <div
              class="h-full bg-amber"
              :style="{ width: `${Math.min(100, wl.share_percent)}%` }"
            />
          </div>

          <div class="font-mono-tabular mt-2 flex items-center justify-between text-[11px] text-ink-muted">
            <span>Ролей: {{ wl.character_count }} · Реплик: {{ wl.recorded_count }}/{{ wl.cue_count }}</span>
            <span v-if="wl.conflicts.length" class="text-record">Конфликтов: {{ wl.conflicts.length }}</span>
          </div>
        </div>
      </div>

      <!-- Conflicts (< 0.8s) -->
      <div class="space-y-2 border-t border-hairline pt-3">
        <div class="flex items-center justify-between text-xs">
          <span class="font-semibold text-ink">Конфликты переключения (&lt; 0.8 с)</span>
          <span class="font-mono-tabular text-ink-muted">{{ projectStore.workload?.all_conflicts.length || 0 }}</span>
        </div>

        <div
          v-if="!projectStore.workload?.all_conflicts.length"
          class="rounded border border-hairline bg-elevated px-3 py-2 text-xs text-ready"
        >
          Конфликтов переключения персонажей нет.
        </div>
        <div v-else class="max-h-56 space-y-1.5 overflow-y-auto">
          <button
            v-for="cf in projectStore.workload.all_conflicts"
            :key="cf.id"
            type="button"
            class="flex w-full items-center justify-between gap-2 rounded border border-record/40 bg-elevated px-2.5 py-2 text-left text-xs hover:bg-hover"
            @click="emit('seek', cf.time_ms / 1000)"
          >
            <div class="min-w-0">
              <div class="flex items-center gap-1.5 font-semibold text-ink">
                <AlertTriangle class="h-3.5 w-3.5 shrink-0 text-record" />
                <span>{{ cf.actor_name }}: {{ cf.char_a_name }} → {{ cf.char_b_name }}</span>
              </div>
              <div class="font-mono-tabular text-[11px] text-ink-muted">
                Пауза {{ (cf.gap_ms / 1000).toFixed(2) }} с · {{ formatTimecodeSec(cf.time_ms / 1000) }}
              </div>
            </div>
            <span class="shrink-0 text-[11px] font-semibold text-amber">Перейти</span>
          </button>
        </div>
      </div>
    </section>

    <!-- Right: Characters Matrix -->
    <section class="space-y-4 rounded-lg border border-hairline bg-surface p-4 lg:col-span-7">
      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-hairline pb-3">
        <div>
          <h2 class="font-display text-sm font-bold text-ink">Персонажи и распределение ролей</h2>
          <p class="font-mono-tabular text-xs text-ink-muted">
            Нераспределённых реплик: {{ projectStore.workload?.unassigned_cue_count || 0 }}
          </p>
        </div>
      </div>

      <form class="flex flex-wrap gap-2 text-xs" @submit.prevent="addCharacter">
        <input
          v-model="newCharName"
          type="text"
          aria-label="Имя нового персонажа"
          placeholder="Имя персонажа"
          class="min-w-44 flex-1 rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-ink placeholder:text-ink-subtle"
        />
        <select
          v-model="newCharRole"
          aria-label="Важность роли"
          class="rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-ink"
        >
          <option value="Main">Main</option>
          <option value="Supporting">Supporting</option>
        </select>
        <button
          type="submit"
          class="inline-flex items-center gap-1 rounded border border-border-strong bg-elevated px-3 py-1.5 font-medium text-ink hover:bg-hover"
        >
          <Plus class="h-3.5 w-3.5 shrink-0 text-amber" />
          <span>Добавить персонажа</span>
        </button>
      </form>

      <div v-if="projectStore.loading && !projectStore.snapshot" class="rounded border border-hairline bg-elevated p-4 text-xs text-ink-muted">
        Загрузка списка персонажей...
      </div>
      <div v-else-if="projectStore.error" class="rounded border border-record/40 bg-elevated p-4 text-xs text-record">
        {{ projectStore.error }}
        <button type="button" class="ml-2 underline" @click="projectStore.ensureInitialProject()">Повторить</button>
      </div>
      <div v-else-if="!(projectStore.snapshot?.characters || []).length" class="rounded border border-hairline bg-elevated p-4 text-xs text-ink-muted">
        Персонажи ещё не добавлены. Добавьте вручную выше или импортируйте из «Каталога» / субтитров.
      </div>
      <div v-else class="overflow-x-auto">
        <table class="w-full border-collapse text-left text-xs tabular-nums">
          <thead>
            <tr class="border-b border-hairline text-ink-muted">
              <th class="py-2 pr-3 font-semibold">Персонаж</th>
              <th class="py-2 pr-3 font-semibold">Роль</th>
              <th class="py-2 pr-3 font-semibold">Актёр озвучки</th>
              <th class="py-2 pr-3 font-semibold">Заметка</th>
              <th class="py-2 text-right font-semibold">Действие</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-hairline">
            <tr v-for="ch in projectStore.snapshot?.characters || []" :key="ch.id" class="hover:bg-elevated/60">
              <td class="py-2.5 pr-3 font-semibold text-ink">
                <div class="flex items-center gap-2">
                  <span
                    class="h-2.5 w-2.5 shrink-0 rounded-full"
                    :style="{ backgroundColor: ch.color_hex || 'var(--color-cobalt)' }"
                  />
                  <span>{{ ch.name }}</span>
                </div>
              </td>
              <td class="py-2.5 pr-3 text-ink-muted">{{ ch.role }}</td>
              <td class="py-2.5 pr-3">
                <select
                  :value="ch.actor_id || ''"
                  :aria-label="`Назначить актёра для ${ch.name}`"
                  class="rounded border border-border-strong bg-elevated px-2 py-1 text-ink"
                  @change="assignCharacterActor(ch.id, ($event.target as HTMLSelectElement).value)"
                >
                  <option value="">— Не назначен —</option>
                  <option v-for="a in projectStore.snapshot?.actors || []" :key="a.id" :value="a.id">
                    {{ a.name }}
                  </option>
                </select>
              </td>
              <td class="py-2.5 pr-3 text-ink-muted">{{ ch.note || '—' }}</td>
              <td class="py-2.5 text-right">
                <button
                  type="button"
                  :aria-label="`Удалить персонажа ${ch.name}`"
                  class="rounded p-1 text-ink-subtle hover:bg-hover hover:text-record"
                  @click="deleteCharacter(ch.id)"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>
