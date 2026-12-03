<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import {
  Activity,
  Film,
  FolderPlus,
  MonitorPlay,
  Sparkles,
  Users,
  Download,
  Search,
  Radio,
  Share2,
  Keyboard,
  Trash2,
  X,
} from '@lucide/vue';
import { apiClient } from '../api/client';
import { useProjectStore } from '../stores/project';
import { useRoomStore } from '../stores/room';
import { useSystemStore } from '../stores/system';
import { useToastStore } from '../stores/toast';
import { useTransportStore } from '../stores/transport';

export type StudioTab = 'studio' | 'casting' | 'room' | 'catalog' | 'export';

defineProps<{
  activeTab: StudioTab;
}>();

const emit = defineEmits<{
  (e: 'update:activeTab', tab: StudioTab): void;
  (e: 'open-system', tab: 'network' | 'ffmpeg'): void;
  (e: 'open-hotkeys'): void;
}>();

const projectStore = useProjectStore();
const roomStore = useRoomStore();
const systemStore = useSystemStore();
const toastStore = useToastStore();
const transport = useTransportStore();

const projectMenuOpen = ref(false);
const newTitleRu = ref('');
const newTitleEn = ref('');
const confirmDelete = ref(false);
const projectBusy = ref(false);
const mpvBusy = ref(false);

const conflictCount = computed(() => projectStore.workload?.all_conflicts.length || 0);
const participantCount = computed(() => roomStore.participants.length);

const tabs: { id: StudioTab; label: string; icon: typeof Film }[] = [
  { id: 'studio', label: 'Студия', icon: Film },
  { id: 'casting', label: 'Кастинг', icon: Users },
  { id: 'room', label: 'Комната', icon: Radio },
  { id: 'catalog', label: 'Каталог', icon: Search },
  { id: 'export', label: 'Экспорт', icon: Download },
];

async function handleCreateProject(): Promise<void> {
  if (!newTitleRu.value.trim() || projectBusy.value) return;
  projectBusy.value = true;
  try {
    await projectStore.createNewProject(newTitleRu.value.trim(), newTitleEn.value.trim());
    if (projectStore.projectId) {
      roomStore.connectRoom(projectStore.projectId);
    }
    toastStore.success(`Проект «${newTitleRu.value.trim()}» создан`);
    newTitleRu.value = '';
    newTitleEn.value = '';
    projectMenuOpen.value = false;
  } catch (e) {
    toastStore.error(e instanceof Error ? e.message : 'Ошибка создания проекта');
  } finally {
    projectBusy.value = false;
  }
}

async function handleCreateDemo(): Promise<void> {
  if (projectBusy.value) return;
  projectBusy.value = true;
  try {
    await projectStore.createDemoProject();
    if (projectStore.projectId) {
      roomStore.connectRoom(projectStore.projectId);
    }
    toastStore.success('Демо-проект «Ковбой Бибоп» открыт');
    projectMenuOpen.value = false;
  } finally {
    projectBusy.value = false;
  }
}

async function handleDeleteCurrentProject(): Promise<void> {
  const proj = projectStore.snapshot?.project;
  if (!proj || projectBusy.value) return;
  if (!confirmDelete.value) {
    confirmDelete.value = true;
    return;
  }
  projectBusy.value = true;
  try {
    await projectStore.deleteProject(proj.id);
    if (projectStore.projectId) {
      roomStore.connectRoom(projectStore.projectId);
    }
    toastStore.info(`Проект «${proj.title_ru || proj.title_en}» удалён`);
    confirmDelete.value = false;
    projectMenuOpen.value = false;
  } catch (e) {
    toastStore.error(e instanceof Error ? e.message : 'Не удалось удалить проект');
  } finally {
    projectBusy.value = false;
  }
}

async function handleSelectProject(e: Event): Promise<void> {
  const id = (e.target as HTMLSelectElement).value;
  if (id) {
    await projectStore.openProject(id);
    roomStore.connectRoom(id);
  }
}

async function toggleMpv(): Promise<void> {
  if (!projectStore.projectId || mpvBusy.value) return;
  mpvBusy.value = true;
  try {
    if (transport.externalMpvActive) {
      await apiClient.POST('/api/projects/{id}/mpv/command', {
        params: { path: { id: projectStore.projectId } },
        body: { action: 'stop' },
      });
      transport.externalMpvActive = false;
      toastStore.info('Внешний экран mpv остановлен');
    } else {
      const { error } = await apiClient.POST('/api/projects/{id}/mpv/start', {
        params: { path: { id: projectStore.projectId } },
        body: {},
      });
      if (error) {
        toastStore.error('mpv не найден или не удалось открыть окно');
      } else {
        transport.externalMpvActive = true;
        toastStore.success('Внешний экран mpv запущен');
      }
    }
  } finally {
    mpvBusy.value = false;
  }
}

function onKeyDown(e: KeyboardEvent): void {
  if (projectMenuOpen.value && e.key === 'Escape') {
    projectMenuOpen.value = false;
    confirmDelete.value = false;
  }
}

onMounted(() => window.addEventListener('keydown', onKeyDown));
onBeforeUnmount(() => window.removeEventListener('keydown', onKeyDown));
</script>

<template>
  <header class="sticky top-0 z-30 border-b border-hairline bg-surface px-4 py-2">
    <div class="mx-auto flex max-w-[1680px] flex-wrap items-center justify-between gap-2.5">
      <div class="flex items-center gap-2.5">
        <div class="flex items-center gap-2">
          <div class="flex h-8 w-8 shrink-0 items-center justify-center rounded border border-border-strong bg-elevated text-amber">
            <Film class="h-4 w-4" />
          </div>
          <div class="hidden sm:block">
            <div class="font-display text-sm font-bold tracking-tight text-ink">DubDesk Studio</div>
            <div class="text-[11px] text-ink-muted">Local Studio Hub</div>
          </div>
        </div>

        <div class="flex items-center gap-1.5 border-l border-hairline pl-2.5">
          <label for="project-switcher" class="sr-only">Выбор проекта</label>
          <select
            id="project-switcher"
            :value="projectStore.projectId"
            class="max-w-44 rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-xs font-medium text-ink sm:max-w-56"
            @change="handleSelectProject"
          >
            <option v-if="projectStore.projectsList.length === 0" value="">Нет проектов</option>
            <option v-for="p in projectStore.projectsList" :key="p.id" :value="p.id">
              {{ p.title_ru || p.title_en }}
            </option>
          </select>

          <button
            type="button"
            aria-label="Управление проектами"
            class="inline-flex items-center gap-1 rounded border border-border-strong bg-elevated px-2.5 py-1.5 text-xs font-medium text-ink hover:bg-hover"
            @click="
              confirmDelete = false;
              projectMenuOpen = true;
            "
          >
            <FolderPlus class="h-3.5 w-3.5 shrink-0 text-amber" />
            <span class="hidden md:inline">Проекты</span>
          </button>
        </div>
      </div>

      <nav aria-label="Разделы студии" class="flex flex-wrap items-center gap-1">
        <button
          v-for="tab in tabs"
          :key="tab.id"
          type="button"
          class="inline-flex items-center gap-1.5 rounded px-2.5 py-1.5 text-xs font-semibold transition-colors"
          :class="
            activeTab === tab.id
              ? 'bg-amber text-canvas'
              : 'text-ink-muted hover:bg-hover hover:text-ink'
          "
          @click="emit('update:activeTab', tab.id)"
        >
          <component :is="tab.icon" class="h-3.5 w-3.5 shrink-0" />
          <span>{{ tab.label }}</span>
          <span
            v-if="tab.id === 'casting' && conflictCount > 0"
            class="font-mono-tabular rounded px-1.5 py-0.2 text-[10px] font-bold"
            :class="activeTab === 'casting' ? 'bg-canvas/20 text-canvas' : 'bg-record/20 text-record'"
          >
            {{ conflictCount }}
          </span>
          <span
            v-else-if="tab.id === 'room' && participantCount > 0"
            class="font-mono-tabular rounded px-1.5 py-0.2 text-[10px] font-bold"
            :class="activeTab === 'room' ? 'bg-canvas/20 text-canvas' : 'bg-ready/20 text-ready'"
          >
            {{ participantCount }}
          </span>
        </button>
      </nav>

      <div class="flex flex-wrap items-center gap-1.5 text-xs">
        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded border border-border-strong bg-elevated px-2.5 py-1.5 font-medium text-ink hover:bg-hover"
          :title="roomStore.connected ? 'Сетевые ссылки и статус комнаты' : 'Настройка LAN-доступа и приглашение'"
          @click="emit('open-system', 'network')"
        >
          <Share2 class="h-3.5 w-3.5 shrink-0 text-amber" />
          <span>Пригласить</span>
          <span class="font-mono-tabular text-[11px]" :class="roomStore.connected ? 'text-ready' : 'text-ink-subtle'">
            {{ roomStore.connected ? `${roomStore.rttMs} мс` : 'LAN' }}
          </span>
        </button>

        <button
          v-if="systemStore.health"
          type="button"
          class="inline-flex items-center gap-1.5 rounded border px-2.5 py-1.5 font-medium transition-colors"
          :class="
            systemStore.health.ffmpeg.available
              ? 'border-hairline bg-elevated text-ink-muted hover:bg-hover hover:text-ink'
              : 'border-amber/60 bg-elevated text-amber hover:bg-hover'
          "
          :title="systemStore.health.ffmpeg.install_hint || systemStore.health.ffmpeg.version || 'Настроить FFmpeg'"
          @click="emit('open-system', 'ffmpeg')"
        >
          <Activity class="h-3.5 w-3.5 shrink-0" :class="systemStore.health.ffmpeg.available ? 'text-ready' : 'text-amber'" />
          <span v-if="systemStore.health.ffmpeg.available" class="font-mono-tabular hidden sm:inline">
            {{ systemStore.health.ffmpeg.hw_encoder }}
          </span>
          <span v-else>Нет FFmpeg</span>
        </button>

        <button
          type="button"
          :disabled="mpvBusy || !projectStore.projectId"
          class="inline-flex items-center gap-1.5 rounded border px-2.5 py-1.5 font-medium transition-colors disabled:opacity-50"
          :class="
            transport.externalMpvActive
              ? 'border-amber bg-elevated text-amber'
              : 'border-border-strong bg-elevated text-ink-muted hover:bg-hover hover:text-ink'
          "
          @click="toggleMpv"
        >
          <MonitorPlay class="h-3.5 w-3.5 shrink-0" />
          <span class="hidden md:inline">{{ transport.externalMpvActive ? 'mpv вкл' : 'mpv' }}</span>
        </button>

        <button
          type="button"
          aria-label="Горячие клавиши"
          title="Горячие клавиши (?)"
          class="rounded border border-border-strong bg-elevated p-1.5 text-ink-muted hover:bg-hover hover:text-ink"
          @click="emit('open-hotkeys')"
        >
          <Keyboard class="h-3.5 w-3.5" />
        </button>
      </div>
    </div>
  </header>

  <!-- Project Manager Modal -->
  <div
    v-if="projectMenuOpen"
    class="fixed inset-0 z-50 flex items-center justify-center bg-canvas/80 p-4"
    @click.self="projectMenuOpen = false"
  >
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="projects-modal-title"
      class="w-full max-w-md space-y-4 rounded-lg border border-border-strong bg-surface p-4 text-xs shadow-2xl"
    >
      <div class="flex items-center justify-between border-b border-hairline pb-2.5">
        <h2 id="projects-modal-title" class="font-display text-sm font-bold text-ink">
          Управление проектами
        </h2>
        <button
          type="button"
          aria-label="Закрыть управление проектами"
          class="rounded p-1 text-ink-subtle hover:bg-hover hover:text-ink"
          @click="projectMenuOpen = false"
        >
          <X class="h-4 w-4" />
        </button>
      </div>

      <form class="space-y-2.5" @submit.prevent="handleCreateProject">
        <div class="font-semibold text-ink">Создать новый проект</div>
        <input
          v-model="newTitleRu"
          type="text"
          placeholder="Название (RU), например: Ковбой Бибоп — эп. 1"
          class="w-full rounded border border-border-strong bg-elevated px-3 py-1.5 text-ink placeholder:text-ink-subtle"
        />
        <input
          v-model="newTitleEn"
          type="text"
          placeholder="Оригинальное название (EN / Romaji)"
          class="w-full rounded border border-border-strong bg-elevated px-3 py-1.5 text-ink placeholder:text-ink-subtle"
        />
        <div class="flex flex-wrap items-center justify-between gap-2 pt-1">
          <button
            type="button"
            :disabled="projectBusy"
            class="inline-flex items-center gap-1.5 rounded border border-border-strong bg-elevated px-3 py-1.5 font-medium text-ink hover:bg-hover disabled:opacity-50"
            @click="handleCreateDemo"
          >
            <Sparkles class="h-3.5 w-3.5 shrink-0 text-teal" />
            <span>Открыть демо-проект</span>
          </button>
          <button
            type="submit"
            :disabled="projectBusy || !newTitleRu.trim()"
            class="rounded bg-amber px-3.5 py-1.5 font-bold text-canvas hover:opacity-90 disabled:opacity-50"
          >
            Создать
          </button>
        </div>
      </form>

      <div v-if="projectStore.snapshot" class="border-t border-hairline pt-3">
        <div class="flex items-center justify-between gap-2">
          <div class="min-w-0">
            <div class="text-ink-subtle">Текущий проект</div>
            <div class="truncate font-semibold text-ink">
              {{ projectStore.snapshot.project.title_ru || projectStore.snapshot.project.title_en }}
            </div>
          </div>
          <button
            type="button"
            :disabled="projectBusy"
            class="inline-flex shrink-0 items-center gap-1 rounded border px-2.5 py-1.5 font-semibold transition-colors disabled:opacity-50"
            :class="
              confirmDelete
                ? 'border-record bg-record text-ink'
                : 'border-record/40 text-record hover:bg-hover'
            "
            @click="handleDeleteCurrentProject"
          >
            <Trash2 class="h-3.5 w-3.5 shrink-0" />
            <span>{{ confirmDelete ? 'Подтвердить удаление' : 'Удалить' }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
