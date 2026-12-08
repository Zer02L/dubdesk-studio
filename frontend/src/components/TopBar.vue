<script setup lang="ts">
import { computed, ref } from 'vue';
import {
  Activity,
  AudioLines,
  Clapperboard,
  Download,
  Film,
  FolderPlus,
  Keyboard,
  Link2,
  MoreVertical,
  Radio,
  Search,
  Share2,
  Sparkles,
  Trash2,
  Users,
  X,
} from '@lucide/vue';
import { useDismissible } from '../composables/useDismissible';
import { charactersInCurrentEpisode, useProjectStore } from '../stores/project';
import { useRoomStore } from '../stores/room';
import { useSystemStore } from '../stores/system';
import { useToastStore } from '../stores/toast';

export type StudioTab = 'studio' | 'catalog' | 'casting' | 'room' | 'export';

defineProps<{
  activeTab: StudioTab;
}>();

const emit = defineEmits<{
  (e: 'update:activeTab', tab: StudioTab): void;
  (e: 'open-video-url'): void;
  (e: 'open-online-audio'): void;
  (e: 'open-export'): void;
  (e: 'open-system', tab: 'network' | 'ffmpeg'): void;
  (e: 'open-hotkeys'): void;
}>();

const projectStore = useProjectStore();
const roomStore = useRoomStore();
const systemStore = useSystemStore();
const toastStore = useToastStore();

const projectMenuOpen = ref(false);
const projectMenuBtnRef = ref<HTMLElement | null>(null);
const projectMenuElRef = ref<HTMLElement | null>(null);
const mobileToolsOpen = ref(false);
const mobileToolsBtnRef = ref<HTMLElement | null>(null);
const mobileToolsElRef = ref<HTMLElement | null>(null);

const newTitleRu = ref('');
const newTitleEn = ref('');
const confirmDelete = ref(false);
const projectBusy = ref(false);

useDismissible(projectMenuOpen, [projectMenuBtnRef, projectMenuElRef], () => {
  projectMenuOpen.value = false;
  confirmDelete.value = false;
});
useDismissible(mobileToolsOpen, [mobileToolsBtnRef, mobileToolsElRef], () => {
  mobileToolsOpen.value = false;
});

const conflictCount = computed(() => projectStore.workload?.all_conflicts.length || 0);
const cueCount = computed(() => projectStore.snapshot?.cues.length || 0);
const episodeCast = computed(() => charactersInCurrentEpisode(projectStore.snapshot));
const charCount = computed(() => episodeCast.value.length);
const assignedCharCount = computed(() => episodeCast.value.filter((c) => Boolean(c.actor_id)).length);
const participantCount = computed(() => roomStore.participants.length);
const episodeBadge = computed(() => {
  const ep = projectStore.snapshot?.episode;
  if (!ep) return '';
  if (ep.media_type === 'movie' || (!ep.episode_num && !ep.season)) return 'Фильм';
  return `S${String(ep.season || 1).padStart(2, '0')}E${String(ep.episode_num || 1).padStart(2, '0')}`;
});

const tabs: Array<{ id: StudioTab; label: string; icon: typeof Film; step?: string; dividerBefore?: boolean }> = [
  { id: 'catalog', label: 'Каталог', icon: Search, step: '1' },
  { id: 'casting', label: 'Роли', icon: Users, step: '2' },
  { id: 'studio', label: 'Плеер', icon: Film, step: '3' },
  { id: 'room', label: 'Комната', icon: Radio, dividerBefore: true },
  { id: 'export', label: 'DAW', icon: Clapperboard },
];

async function handleCreateProject(): Promise<void> {
  if (!newTitleRu.value.trim() || projectBusy.value) return;
  projectBusy.value = true;
  try {
    await projectStore.createNewProject(newTitleRu.value.trim(), newTitleEn.value.trim());
    if (projectStore.projectId) roomStore.connectRoom(projectStore.projectId);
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
    if (projectStore.projectId) roomStore.connectRoom(projectStore.projectId);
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
    if (projectStore.projectId) roomStore.connectRoom(projectStore.projectId);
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

async function copyLanInvite(): Promise<void> {
  const lan = systemStore.health?.lan_urls?.[0] || window.location.origin;
  const pid = projectStore.projectId;
  const invite = pid ? `${lan}/?project=${encodeURIComponent(pid)}&tab=room` : lan;
  try {
    await navigator.clipboard.writeText(invite);
    toastStore.success('Ссылка для входа актёров в LAN скопирована');
  } catch {
    emit('open-system', 'network');
  }
}
</script>

<template>
  <header
    class="relative z-30 flex h-12 shrink-0 items-center justify-between gap-2 border-b border-hairline bg-canvas px-2.5 select-none sm:px-3"
  >
    <!-- Left Zone: Brand + Project Switcher + Episode Badge -->
    <div class="flex min-w-0 flex-1 items-center gap-1.5 sm:gap-2 md:flex-initial">
      <div class="flex shrink-0 items-center gap-1.5 pr-0.5 sm:pr-1">
        <div class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md bg-amber text-canvas shadow">
          <Clapperboard class="h-4 w-4" />
        </div>
        <span class="hidden font-display text-sm font-extrabold tracking-tight text-ink sm:inline"> DubDesk </span>
      </div>

      <select
        :value="projectStore.projectId"
        aria-label="Активный проект"
        class="min-w-0 flex-1 truncate rounded border border-hairline bg-elevated px-2 py-1 text-xs font-medium text-ink md:flex-initial md:max-w-[210px]"
        @change="handleSelectProject"
      >
        <option v-for="p in projectStore.projectsList" :key="p.id" :value="p.id">
          {{ p.title_ru || p.title_en }}
        </option>
      </select>

      <span
        v-if="episodeBadge"
        class="hidden rounded border border-hairline bg-elevated px-1.5 py-0.5 font-mono-tabular text-[10px] font-bold text-amber xl:inline-block"
      >
        {{ episodeBadge }}
      </span>

      <button
        ref="projectMenuBtnRef"
        type="button"
        aria-label="Создать или удалить проект"
        title="Создать / удалить проект"
        class="shrink-0 rounded border border-hairline bg-elevated p-1.5 text-ink-muted transition-colors hover:border-amber/60 hover:text-amber"
        @click="
          projectMenuOpen = !projectMenuOpen;
          confirmDelete = false;
        "
      >
        <FolderPlus class="h-3.5 w-3.5" />
      </button>
    </div>

    <!-- Center Zone: 3-Step Workflow + Collaboration Tabs (md+) -->
    <nav class="hidden h-full items-stretch gap-1 overflow-x-auto md:flex">
      <template v-for="tab in tabs" :key="tab.id">
        <span v-if="tab.dividerBefore" aria-hidden="true" class="my-2.5 mx-1 w-px shrink-0 bg-hairline" />
        <button
          type="button"
          class="relative flex shrink-0 items-center gap-1.5 border-b-2 px-2.5 text-xs font-semibold transition-colors lg:px-3"
          :class="activeTab === tab.id ? 'border-amber text-amber' : 'border-transparent text-ink-muted hover:text-ink'"
          @click="emit('update:activeTab', tab.id)"
        >
          <span
            v-if="tab.step"
            class="inline-flex h-4 w-4 items-center justify-center rounded-full font-mono-tabular text-[10px] font-bold"
            :class="activeTab === tab.id ? 'bg-amber text-canvas' : 'bg-elevated text-ink-muted'"
          >
            {{ tab.step }}
          </span>
          <component :is="tab.icon" v-else class="h-3.5 w-3.5" />
          <span>{{ tab.label }}</span>

          <span
            v-if="tab.id === 'studio' && cueCount > 0"
            class="hidden rounded bg-elevated px-1 py-0.2 font-mono-tabular text-[9px] text-ink-muted lg:inline"
          >
            {{ cueCount }}
          </span>
          <span
            v-else-if="tab.id === 'casting' && charCount > 0"
            class="hidden items-center gap-1 rounded bg-elevated px-1 py-0.2 font-mono-tabular text-[9px] lg:inline-flex"
            :class="conflictCount > 0 ? 'text-record' : assignedCharCount === charCount ? 'text-ready' : 'text-amber'"
          >
            {{ assignedCharCount }}/{{ charCount }}
          </span>
          <span
            v-else-if="tab.id === 'room' && participantCount > 0"
            class="rounded bg-teal/20 px-1 py-0.2 font-mono-tabular text-[9px] text-teal"
          >
            {{ participantCount }}
          </span>
        </button>
      </template>
    </nav>

    <!-- Right Zone: Tools & Amber Export CTA -->
    <div class="flex shrink-0 items-center gap-1.5">
      <button
        type="button"
        title="Подключить видео по URL или файлу"
        class="hidden items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted hover:border-amber/60 hover:text-ink md:flex"
        @click="emit('open-video-url')"
      >
        <Link2 class="h-3.5 w-3.5 text-amber" />
        <span class="hidden xl:inline">Видео URL</span>
      </button>

      <button
        type="button"
        title="Онлайн-аудио и сдвиг таймингов"
        class="hidden items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted hover:border-teal/60 hover:text-teal md:flex"
        @click="emit('open-online-audio')"
      >
        <AudioLines class="h-3.5 w-3.5 text-teal" />
        <span class="hidden xl:inline">Аудио</span>
      </button>

      <button
        type="button"
        aria-label="Скопировать LAN-приглашение для актёров"
        title="Скопировать LAN-приглашение для актёров"
        class="hidden rounded border border-hairline bg-elevated p-1.5 text-ink-muted hover:border-teal/60 hover:text-teal md:block"
        @click="copyLanInvite"
      >
        <Share2 class="h-3.5 w-3.5" />
      </button>

      <button
        type="button"
        aria-label="Сеть, FFmpeg и диагностика системы"
        title="Сеть, FFmpeg и диагностика системы"
        class="hidden rounded border border-hairline bg-elevated p-1.5 text-ink-muted hover:border-border-strong hover:text-ink md:block"
        @click="emit('open-system', 'network')"
      >
        <Activity class="h-3.5 w-3.5" :class="systemStore.health?.ffmpeg.available ? 'text-ready' : 'text-amber'" />
      </button>

      <button
        type="button"
        aria-label="Справка по горячим клавишам"
        title="Справка по горячим клавишам (?)"
        class="hidden rounded border border-hairline bg-elevated p-1.5 text-ink-muted hover:border-border-strong hover:text-ink md:block"
        @click="emit('open-hotkeys')"
      >
        <Keyboard class="h-3.5 w-3.5" />
      </button>

      <!-- Mobile tools overflow trigger -->
      <div class="relative md:hidden">
        <button
          ref="mobileToolsBtnRef"
          type="button"
          aria-label="Инструменты студии"
          class="rounded border border-hairline bg-elevated p-1.5 text-ink-muted hover:border-border-strong hover:text-ink"
          @click="mobileToolsOpen = !mobileToolsOpen"
        >
          <MoreVertical class="h-3.5 w-3.5" />
        </button>

        <div
          v-if="mobileToolsOpen"
          ref="mobileToolsElRef"
          class="absolute top-full right-0 z-50 mt-1.5 w-56 rounded-xl border border-border-strong bg-surface p-1.5 text-xs shadow-2xl"
        >
          <button
            type="button"
            class="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-ink hover:bg-hover"
            @click="
              emit('open-video-url');
              mobileToolsOpen = false;
            "
          >
            <Link2 class="h-3.5 w-3.5 text-amber" />
            <span>Видео по URL / файлу</span>
          </button>
          <button
            type="button"
            class="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-ink hover:bg-hover"
            @click="
              emit('open-online-audio');
              mobileToolsOpen = false;
            "
          >
            <AudioLines class="h-3.5 w-3.5 text-teal" />
            <span>Онлайн-аудио и сдвиг</span>
          </button>
          <button
            type="button"
            class="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-ink hover:bg-hover"
            @click="
              void copyLanInvite();
              mobileToolsOpen = false;
            "
          >
            <Share2 class="h-3.5 w-3.5 text-teal" />
            <span>Скопировать LAN-ссылку</span>
          </button>
          <button
            type="button"
            class="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-ink hover:bg-hover"
            @click="
              emit('open-system', 'network');
              mobileToolsOpen = false;
            "
          >
            <Activity class="h-3.5 w-3.5" :class="systemStore.health?.ffmpeg.available ? 'text-ready' : 'text-amber'" />
            <span>Сеть и FFmpeg</span>
          </button>
          <button
            type="button"
            class="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-ink hover:bg-hover"
            @click="
              emit('open-hotkeys');
              mobileToolsOpen = false;
            "
          >
            <Keyboard class="h-3.5 w-3.5 text-ink-muted" />
            <span>Горячие клавиши</span>
          </button>
        </div>
      </div>

      <button
        type="button"
        aria-label="Открыть быстрый экспорт"
        class="flex items-center gap-1.5 rounded bg-amber px-2.5 py-1 text-xs font-bold text-canvas transition-colors hover:bg-amber/90 sm:px-3"
        @click="emit('open-export')"
      >
        <Download class="h-3.5 w-3.5" />
        <span class="hidden sm:inline">Экспорт</span>
      </button>
    </div>

    <!-- Project Create / Manage Popover -->
    <div
      v-if="projectMenuOpen"
      ref="projectMenuElRef"
      class="absolute top-full left-3 z-50 mt-1.5 w-[min(20rem,calc(100vw-1.5rem))] rounded-xl border border-border-strong bg-surface p-3.5 text-xs shadow-2xl"
    >
      <div class="mb-2.5 flex items-center justify-between border-b border-hairline pb-2">
        <span class="font-display font-bold text-ink">Управление проектами</span>
        <button
          type="button"
          aria-label="Закрыть панель проектов"
          class="text-ink-muted hover:text-ink"
          @click="projectMenuOpen = false"
        >
          <X class="h-4 w-4" />
        </button>
      </div>

      <form class="space-y-2" @submit.prevent="handleCreateProject">
        <input
          v-model="newTitleRu"
          type="text"
          placeholder="Название (напр. Дандадан — 1 серия)"
          class="w-full rounded border border-hairline bg-elevated px-2.5 py-1.5 text-xs text-ink"
        />
        <input
          v-model="newTitleEn"
          type="text"
          placeholder="English / Romaji (для каталога и сабов)"
          class="w-full rounded border border-hairline bg-elevated px-2.5 py-1.5 text-xs text-ink"
        />
        <div class="flex gap-1.5 pt-1">
          <button
            type="submit"
            :disabled="projectBusy || !newTitleRu.trim()"
            class="flex-1 rounded bg-amber py-1.5 font-bold text-canvas hover:bg-amber/90 disabled:opacity-40"
          >
            Создать
          </button>
          <button
            type="button"
            :disabled="projectBusy"
            class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2.5 py-1.5 text-ink hover:border-amber/60"
            @click="handleCreateDemo"
          >
            <Sparkles class="h-3.5 w-3.5 text-amber" />
            <span>Демо</span>
          </button>
        </div>
      </form>

      <div v-if="projectStore.snapshot" class="mt-3 border-t border-hairline pt-2.5">
        <button
          type="button"
          :disabled="projectBusy"
          class="flex w-full items-center justify-center gap-1.5 rounded border py-1.5 text-[11px] font-semibold transition-colors"
          :class="
            confirmDelete
              ? 'border-record bg-record text-white'
              : 'border-hairline bg-elevated text-rose-400 hover:border-record/50'
          "
          @click="handleDeleteCurrentProject"
        >
          <Trash2 class="h-3.5 w-3.5" />
          <span>{{ confirmDelete ? 'Нажмите ещё раз для удаления' : 'Удалить текущий проект' }}</span>
        </button>
      </div>
    </div>
  </header>
</template>
