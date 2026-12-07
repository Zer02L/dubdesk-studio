<script setup lang="ts">
import { computed } from 'vue';
import { Clapperboard, Film, Radio, Search, Users } from '@lucide/vue';
import { charactersInCurrentEpisode, useProjectStore } from '../stores/project';
import { useRoomStore } from '../stores/room';
import type { StudioTab } from './TopBar.vue';

defineProps<{
  activeTab: StudioTab;
}>();

const emit = defineEmits<{
  (e: 'update:activeTab', tab: StudioTab): void;
}>();

const projectStore = useProjectStore();
const roomStore = useRoomStore();

const conflictCount = computed(() => projectStore.workload?.all_conflicts.length || 0);
const episodeCast = computed(() => charactersInCurrentEpisode(projectStore.snapshot));
const charCount = computed(() => episodeCast.value.length);
const assignedCharCount = computed(() => episodeCast.value.filter((c) => Boolean(c.actor_id)).length);
const participantCount = computed(() => roomStore.participants.length);
const cueCount = computed(() => projectStore.snapshot?.cues.length || 0);

const navItems: Array<{ id: StudioTab; label: string; icon: typeof Film }> = [
  { id: 'catalog', label: 'Каталог', icon: Search },
  { id: 'casting', label: 'Роли', icon: Users },
  { id: 'studio', label: 'Плеер', icon: Film },
  { id: 'room', label: 'Комната', icon: Radio },
  { id: 'export', label: 'DAW', icon: Clapperboard },
];
</script>

<template>
  <nav
    aria-label="Навигация по разделам студии"
    class="safe-pb grid shrink-0 grid-cols-5 border-t border-hairline bg-canvas select-none md:hidden"
  >
    <button
      v-for="item in navItems"
      :key="item.id"
      type="button"
      :aria-current="activeTab === item.id ? 'page' : undefined"
      class="relative flex min-h-[52px] flex-col items-center justify-center gap-0.5 px-1 py-1.5 text-[10px] font-semibold transition-colors"
      :class="activeTab === item.id ? 'text-amber' : 'text-ink-muted hover:text-ink'"
      @click="emit('update:activeTab', item.id)"
    >
      <span
        v-if="activeTab === item.id"
        aria-hidden="true"
        class="absolute top-0 inset-x-3 h-0.5 rounded-b bg-amber"
      />
      <div class="relative flex items-center justify-center">
        <component :is="item.icon" class="h-4 w-4" />
        <span
          v-if="item.id === 'casting' && charCount > 0"
          class="absolute -top-1.5 -right-3 rounded px-1 font-mono-tabular text-[8px] leading-tight font-bold"
          :class="
            conflictCount > 0
              ? 'bg-record text-white'
              : assignedCharCount === charCount
                ? 'bg-ready/25 text-ready'
                : 'bg-elevated text-amber'
          "
        >
          {{ assignedCharCount }}/{{ charCount }}
        </span>
        <span
          v-else-if="item.id === 'room' && participantCount > 0"
          class="absolute -top-1.5 -right-2.5 rounded bg-teal/25 px-1 font-mono-tabular text-[8px] leading-tight font-bold text-teal"
        >
          {{ participantCount }}
        </span>
        <span
          v-else-if="item.id === 'studio' && cueCount > 0"
          class="absolute -top-1 -right-1.5 h-1.5 w-1.5 rounded-full bg-teal"
        />
      </div>
      <span class="truncate">{{ item.label }}</span>
    </button>
  </nav>
</template>
