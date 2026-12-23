<script setup lang="ts">
import { computed, ref } from 'vue';
import {
  AlertCircle,
  AudioLines,
  CheckCircle2,
  Loader2,
  MoreHorizontal,
  Plus,
  RefreshCw,
  Search,
  SkipForward,
  Sparkles,
  Square,
  UserPlus,
  Wand2,
} from '@lucide/vue';
import type { CharacterDTO } from '../../api/client';
import { useDismissible } from '../../composables/useDismissible';
import { useProjectStore } from '../../stores/project';
import { formatTimecode } from '../../utils/studioConstants';
import AnidbCharacterSearchPanel from './AnidbCharacterSearchPanel.vue';
import CharacterAvatarGalleryModal from './CharacterAvatarGalleryModal.vue';
import RoleCharacterRow from './RoleCharacterRow.vue';
import { useCharacterVoiceSamples } from './useCharacterVoiceSamples';
import { useRoleAssignment } from './useRoleAssignment';

const props = withDefaults(
  defineProps<{
    compact?: boolean;
  }>(),
  {
    compact: false,
  }
);

const emit = defineEmits<{
  (e: 'focus-actors'): void;
}>();

const galleryChar = ref<CharacterDTO | null>(null);
const toolsMenuOpen = ref(false);
const toolsBtnRef = ref<HTMLElement | null>(null);
const toolsMenuRef = ref<HTMLElement | null>(null);

useDismissible(toolsMenuOpen, [toolsBtnRef, toolsMenuRef], () => {
  toolsMenuOpen.value = false;
});

const {
  catalogStore,
  charName,
  charRole,
  charGender,
  charNote,
  showAddForm,
  showOnlineSearch,
  balancing,
  classifying,
  charFilter,
  roleTierFilter,
  characters,
  allCharacters,
  actors,
  cueCountByChar,
  inEpisodeCount,
  unassignedCharsCount,
  characterSyncStatus,
  filteredCharacters,
  mainCharacters,
  supportingCharacters,
  visibleCharacters,
  characterSections,
  isMainRole,
  isHighDialogueInEpisode,
  selectCharFilter,
  patchCharacter,
  createCharacter,
  deleteCharacter,
  runAutoClassifyGenders,
  runAutoBalance,
  pullCharacters,
} = useRoleAssignment();

const projectStore = useProjectStore();
const voiceSamples = useCharacterVoiceSamples();
const speakingCharIds = computed(() =>
  characters.value.filter((ch) => (cueCountByChar.value.get(ch.id) || 0) > 0).map((ch) => ch.id)
);

function runToolAction(action: () => void | Promise<void>): void {
  toolsMenuOpen.value = false;
  void action();
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col space-y-2 text-sm">
    <!-- Row 1: Title + sync pill + primary actions + overflow menu -->
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex min-w-0 flex-wrap items-center gap-2">
        <span class="font-display text-sm font-bold tracking-wide text-ink uppercase">
          Персонажи ({{ characters.length }})
        </span>
        <component
          :is="characterSyncStatus.actionable ? 'button' : 'span'"
          :type="characterSyncStatus.actionable ? 'button' : undefined"
          :title="characterSyncStatus.title"
          data-testid="characters-sync-indicator"
          :data-sync-state="characterSyncStatus.state"
          class="inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium transition-colors"
          :class="
            characterSyncStatus.state === 'actual'
              ? 'border-ready/40 bg-ready/15 text-ready'
              : characterSyncStatus.state === 'loading'
                ? 'border-teal/40 bg-teal/15 text-teal'
                : characterSyncStatus.state === 'unverified'
                  ? 'border-hairline bg-elevated text-ink-muted hover:border-teal/50 hover:text-teal'
                  : 'border-amber/45 bg-amber/15 text-amber hover:bg-amber/25'
          "
          @click="characterSyncStatus.actionable ? pullCharacters() : undefined"
        >
          <Loader2 v-if="characterSyncStatus.state === 'loading'" class="h-3 w-3 shrink-0 animate-spin" />
          <CheckCircle2 v-else-if="characterSyncStatus.state === 'actual'" class="h-3 w-3 shrink-0" />
          <AlertCircle v-else class="h-3 w-3 shrink-0" />
          <span>{{ props.compact ? characterSyncStatus.compactLabel : characterSyncStatus.label }}</span>
        </component>
      </div>

      <div class="flex items-center gap-1.5">
        <button
          type="button"
          :disabled="balancing || !actors.length"
          title="Распределить неназначенные роли по актёрам с учётом пола и конфликтов <0.8с"
          class="flex items-center gap-1 rounded-md bg-amber px-2.5 py-1 text-xs font-bold text-canvas hover:bg-amber/90 disabled:opacity-40"
          @click="runAutoBalance(false)"
        >
          <Wand2 class="h-3.5 w-3.5" />
          <span>{{ props.compact ? 'Авто' : 'Автоподбор' }}</span>
        </button>

        <button
          type="button"
          class="flex items-center gap-1 rounded-md border border-hairline bg-elevated px-2 py-1 text-xs font-medium text-amber hover:border-amber/60"
          @click="showAddForm = !showAddForm"
        >
          <Plus class="h-3.5 w-3.5" />
          <span>Роль</span>
        </button>

        <div class="relative">
          <button
            ref="toolsBtnRef"
            type="button"
            data-testid="role-tools-btn"
            aria-label="Дополнительные инструменты ролей"
            aria-haspopup="menu"
            :aria-expanded="toolsMenuOpen"
            title="Ещё инструменты"
            class="flex items-center justify-center rounded-md border border-hairline bg-elevated p-1 text-ink-muted transition-colors hover:border-border-strong hover:text-ink"
            :class="toolsMenuOpen ? 'border-amber/50 text-amber' : ''"
            @click="toolsMenuOpen = !toolsMenuOpen"
          >
            <MoreHorizontal class="h-4 w-4" />
          </button>

          <div
            v-if="toolsMenuOpen"
            ref="toolsMenuRef"
            role="menu"
            data-testid="role-tools-menu"
            class="absolute top-8 right-0 z-30 w-56 rounded-lg border border-border-strong bg-surface p-1 shadow-xl"
          >
            <button
              type="button"
              role="menuitem"
              :disabled="balancing || !actors.length"
              class="flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-left text-xs font-medium text-ink transition-colors hover:bg-elevated disabled:opacity-40"
              @click="runToolAction(() => runAutoBalance(true))"
            >
              <Wand2 class="h-3.5 w-3.5 shrink-0 text-amber" />
              <span>Перераспределить всех</span>
            </button>

            <button
              type="button"
              role="menuitem"
              :disabled="classifying"
              class="flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-left text-xs font-medium text-ink transition-colors hover:bg-elevated disabled:opacity-40"
              @click="runToolAction(runAutoClassifyGenders)"
            >
              <Sparkles class="h-3.5 w-3.5 shrink-0 text-amber" />
              <span>Авто-пол (М / Ж / Уни)</span>
            </button>

            <button
              type="button"
              role="menuitem"
              :disabled="
                !voiceSamples.canPlay.value || speakingCharIds.length === 0 || voiceSamples.batchState.value.active
              "
              :title="
                voiceSamples.disabledReason.value || 'Заранее нарезать по 1 примеру голоса для всех персонажей серии'
              "
              class="flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-left text-xs font-medium text-ink transition-colors hover:bg-elevated disabled:opacity-40"
              @click="runToolAction(() => voiceSamples.prepareAllSamples(speakingCharIds))"
            >
              <AudioLines class="h-3.5 w-3.5 shrink-0 text-teal" />
              <span>Подготовить примеры голосов</span>
            </button>

            <button
              type="button"
              role="menuitem"
              :disabled="catalogStore.charactersLoading"
              class="flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-left text-xs font-medium text-ink transition-colors hover:bg-elevated disabled:opacity-40"
              @click="runToolAction(pullCharacters)"
            >
              <RefreshCw
                class="h-3.5 w-3.5 shrink-0 text-teal"
                :class="catalogStore.charactersLoading ? 'animate-spin' : ''"
              />
              <span>Обновить каст серии</span>
            </button>

            <div class="my-1 h-px bg-hairline" />

            <button
              type="button"
              role="menuitem"
              class="flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-left text-xs font-medium text-ink transition-colors hover:bg-elevated"
              @click="
                runToolAction(() => {
                  showOnlineSearch = !showOnlineSearch;
                })
              "
            >
              <Search class="h-3.5 w-3.5 shrink-0 text-ink-muted" />
              <span>Поиск персонажей вручную</span>
            </button>
          </div>
        </div>
      </div>
    </div>

    <AnidbCharacterSearchPanel
      :open="showOnlineSearch"
      @close="showOnlineSearch = false"
      @imported="showOnlineSearch = false"
    />

    <!-- Loading banner while pulling cast from online DBs -->
    <div
      v-if="catalogStore.charactersLoading"
      class="flex items-center gap-2 rounded-lg border border-teal/35 bg-teal/10 px-2.5 py-1.5 text-xs text-teal"
    >
      <Loader2 class="h-3.5 w-3.5 shrink-0 animate-spin" />
      <span>Подтягиваем каст текущей серии (AniDB · Shikimori · AniList · TVmaze)...</span>
    </div>

    <!-- Unattributed subtitles warning banner -->
    <div
      v-if="voiceSamples.subtitlesUnattributed.value && (projectStore.snapshot?.cues.length || 0) > 0"
      data-testid="voice-samples-unattributed-banner"
      class="flex items-start gap-2 rounded-lg border border-amber/40 bg-amber/10 px-2.5 py-2 text-xs text-amber"
    >
      <AlertCircle class="mt-0.5 h-3.5 w-3.5 shrink-0" />
      <span>
        В загруженных субтитрах нет имён персонажей — примеры голосов недоступны, пока не выбраны субтитры с ролями (ASS
        в «Субтитры команд») или не назначены реплики персонажам на таймлайне.
        <template v-if="voiceSamples.subtitlesLegacyGuessed.value">
          Текущие привязки ролей расставлены автоматически и являются приблизительными.
        </template>
      </span>
    </div>

    <!-- Batch voice sample pre-generation banner -->
    <div
      v-if="voiceSamples.batchState.value.active"
      data-testid="voice-sample-batch-banner"
      class="flex items-center justify-between gap-2 rounded-lg border border-teal/35 bg-teal/10 px-2.5 py-1.5 text-xs text-teal"
    >
      <div class="flex min-w-0 items-center gap-2">
        <Loader2 class="h-3.5 w-3.5 shrink-0 animate-spin" />
        <span class="truncate font-mono-tabular">
          Подготовка голосов: {{ voiceSamples.batchState.value.done }}/{{ voiceSamples.batchState.value.total }}
        </span>
      </div>
      <button
        type="button"
        class="shrink-0 rounded border border-teal/50 bg-canvas/70 px-2 py-0.5 text-[11px] font-semibold text-teal hover:bg-canvas"
        @click="voiceSamples.cancelBatch()"
      >
        Остановить
      </button>
    </div>

    <!-- Active voice sample playback bar -->
    <div
      v-if="voiceSamples.activeSampleMeta.value"
      data-testid="voice-sample-now-playing"
      class="flex items-center gap-2 rounded-lg border border-teal/40 bg-elevated px-2.5 py-1.5 text-xs"
    >
      <button
        type="button"
        title="Остановить пример голоса"
        aria-label="Остановить пример голоса"
        class="flex h-6 w-6 shrink-0 items-center justify-center rounded border border-teal/50 bg-teal/15 text-teal hover:bg-teal/25"
        @click="voiceSamples.stop()"
      >
        <Square class="h-3 w-3 fill-current" />
      </button>
      <span class="shrink-0 font-bold text-ink">{{ voiceSamples.activeSampleMeta.value.charName }}</span>
      <span class="shrink-0 rounded bg-canvas px-1.5 py-0.5 font-mono-tabular text-[11px] text-teal">
        {{ voiceSamples.activeSampleMeta.value.index + 1 }}/{{ voiceSamples.activeSampleMeta.value.total }}
      </span>
      <span class="shrink-0 font-mono-tabular text-[11px] text-ink-muted">
        {{ formatTimecode(voiceSamples.activeSampleMeta.value.startMs) }}
      </span>
      <span class="min-w-0 flex-1 truncate text-ink-muted" :title="voiceSamples.activeSampleMeta.value.text">
        {{ voiceSamples.activeSampleMeta.value.text }}
      </span>
      <button
        v-if="voiceSamples.activeSampleMeta.value.total > 1"
        type="button"
        title="Следующая реплика"
        aria-label="Следующая реплика примера голоса"
        class="flex shrink-0 items-center gap-1 rounded border border-hairline bg-canvas px-2 py-0.5 text-[11px] font-medium text-ink-muted hover:border-teal/50 hover:text-ink"
        @click="
          voiceSamples.cycleSample(
            voiceSamples.activeSampleMeta.value.charId,
            cueCountByChar.get(voiceSamples.activeSampleMeta.value.charId) || voiceSamples.activeSampleMeta.value.total
          )
        "
      >
        <SkipForward class="h-3 w-3" />
        <span>Ещё</span>
      </button>
    </div>

    <!-- Hint banner if no actors exist yet -->
    <div
      v-if="actors.length === 0"
      class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber/35 bg-amber/10 px-2.5 py-1.5 text-xs text-amber"
    >
      <div class="flex min-w-0 flex-1 items-center gap-2">
        <UserPlus class="h-3.5 w-3.5 shrink-0" />
        <span>Добавьте хотя бы одного актёра, чтобы распределить роли вручную или через автоподбор.</span>
      </div>
      <button
        type="button"
        class="shrink-0 rounded-md border border-amber/50 bg-amber/15 px-2 py-0.5 text-xs font-semibold text-amber hover:bg-amber/25 lg:hidden"
        @click="emit('focus-actors')"
      >
        Добавить актёра →
      </button>
    </div>

    <!-- Row 2: Single-line unified scope + role-tier filter strip -->
    <div v-if="allCharacters.length > 0" class="flex flex-wrap items-center justify-between gap-1.5 text-xs">
      <div class="flex flex-wrap items-center gap-1 rounded-md border border-hairline bg-canvas p-0.5">
        <button
          type="button"
          class="rounded px-2 py-1 font-medium transition-colors"
          :class="charFilter === 'episode' ? 'bg-amber/20 text-amber' : 'text-ink-muted hover:text-ink'"
          @click="selectCharFilter('episode')"
        >
          В серии ({{ inEpisodeCount }})
        </button>
        <button
          type="button"
          class="rounded px-2 py-1 font-medium transition-colors"
          :class="charFilter === 'unassigned' ? 'bg-amber/20 text-amber' : 'text-ink-muted hover:text-ink'"
          @click="selectCharFilter('unassigned')"
        >
          Без актёра ({{ unassignedCharsCount }})
        </button>
        <button
          type="button"
          title="Весь каст тайтла (персонажи вне серии не участвуют в автоподборе)"
          class="rounded px-2 py-1 font-medium transition-colors"
          :class="charFilter === 'all' ? 'bg-amber/20 text-amber' : 'text-ink-muted hover:text-ink'"
          @click="selectCharFilter('all')"
        >
          Все ({{ allCharacters.length }})
        </button>
      </div>

      <div
        v-if="
          filteredCharacters.length > 0 &&
          ((mainCharacters.length > 0 && supportingCharacters.length > 0) || roleTierFilter !== 'all')
        "
        class="flex flex-wrap items-center gap-1 rounded-md border border-hairline bg-canvas p-0.5"
      >
        <button
          type="button"
          class="rounded px-2 py-1 font-medium transition-colors"
          :class="roleTierFilter === 'all' ? 'bg-elevated text-ink' : 'text-ink-muted hover:text-ink'"
          @click="roleTierFilter = 'all'"
        >
          Все
        </button>
        <button
          type="button"
          class="rounded px-2 py-1 font-medium transition-colors"
          :class="roleTierFilter === 'main' ? 'bg-amber/20 text-amber' : 'text-ink-muted hover:text-ink'"
          @click="roleTierFilter = 'main'"
        >
          Основные ({{ mainCharacters.length }})
        </button>
        <button
          type="button"
          class="rounded px-2 py-1 font-medium transition-colors"
          :class="roleTierFilter === 'supporting' ? 'bg-teal/20 text-teal' : 'text-ink-muted hover:text-ink'"
          @click="roleTierFilter = 'supporting'"
        >
          Второстеп. ({{ supportingCharacters.length }})
        </button>
      </div>
    </div>

    <!-- Quick create role form -->
    <form
      v-if="showAddForm"
      data-testid="add-role-form"
      class="flex flex-wrap items-center gap-1.5 rounded-lg border border-border-strong bg-elevated p-2"
      @submit.prevent="createCharacter"
    >
      <input
        v-model="charName"
        type="text"
        aria-label="Имя нового персонажа"
        placeholder="Имя персонажа..."
        class="min-w-[140px] flex-1 rounded-md border border-hairline bg-canvas px-2.5 py-1 text-xs text-ink placeholder:text-ink-subtle"
      />
      <select
        v-model="charRole"
        aria-label="Тип роли"
        class="rounded-md border border-hairline bg-canvas px-2 py-1 text-xs text-ink"
      >
        <option value="Main">Главный</option>
        <option value="Supporting">Второстепенный</option>
      </select>
      <select
        v-model="charGender"
        aria-label="Пол персонажа"
        class="rounded-md border border-hairline bg-canvas px-2 py-1 text-xs text-ink"
      >
        <option value="male">Муж (М)</option>
        <option value="female">Жен (Ж)</option>
        <option value="neutral">Уни</option>
      </select>
      <input
        v-model="charNote"
        type="text"
        aria-label="Заметка о персонаже"
        placeholder="Подача / заметка..."
        class="min-w-[130px] flex-1 rounded-md border border-hairline bg-canvas px-2.5 py-1 text-xs text-ink placeholder:text-ink-subtle"
      />
      <button
        type="submit"
        class="rounded-md bg-amber px-3 py-1 text-xs font-bold text-canvas transition-colors hover:bg-amber/90"
      >
        Создать
      </button>
    </form>

    <!-- Characters list -->
    <div class="min-h-0 flex-1 space-y-2.5 overflow-y-auto pr-0.5">
      <div v-for="section in characterSections" :key="section.key" class="space-y-2">
        <div class="flex items-center gap-2 text-[11px] font-bold tracking-wider uppercase">
          <span :class="section.key === 'main' ? 'text-amber' : 'text-ink-muted'">
            {{ section.label }} · {{ section.items.length }}
          </span>
          <span class="h-px flex-1" :class="section.key === 'main' ? 'bg-amber/25' : 'bg-hairline'" />
        </div>

        <div
          :class="
            props.compact
              ? 'grid grid-cols-1 gap-2'
              : 'grid grid-cols-2 gap-2.5 sm:grid-cols-3 xl:grid-cols-4 2xl:grid-cols-5'
          "
        >
          <RoleCharacterRow
            v-for="ch in section.items"
            :key="ch.id"
            :character="ch"
            :actors="actors"
            :cue-count="cueCountByChar.get(ch.id) || 0"
            :is-main="isMainRole(ch.role)"
            :is-high-dialogue="isHighDialogueInEpisode(ch.id)"
            :compact="props.compact"
            :voice-can-play="voiceSamples.canPlay.value"
            :voice-disabled-reason="voiceSamples.disabledReason.value"
            :voice-playing="voiceSamples.playingCharId.value === ch.id"
            :voice-loading="voiceSamples.loadingCharId.value === ch.id"
            :voice-sample-index="voiceSamples.activeIndexByChar.value[ch.id] ?? 0"
            :voice-sample-total="voiceSamples.totalByChar.value[ch.id] ?? 0"
            :voice-progress="voiceSamples.playingCharId.value === ch.id ? voiceSamples.progress.value : 0"
            @open-gallery="galleryChar = $event"
            @set-role="(cid, role) => patchCharacter(cid, { role })"
            @set-gender="(cid, gender) => patchCharacter(cid, { gender })"
            @assign-actor="(cid, actorId) => patchCharacter(cid, { actor_id: actorId })"
            @toggle-mute="(cid, muted) => patchCharacter(cid, { muted })"
            @delete="deleteCharacter"
            @play-voice="voiceSamples.playSample($event)"
            @next-voice="(cid) => voiceSamples.cycleSample(cid, cueCountByChar.get(cid) || 1)"
          />
        </div>
      </div>

      <div
        v-if="visibleCharacters.length === 0"
        class="rounded-lg border border-dashed border-hairline p-6 text-center text-ink-muted"
      >
        <template v-if="allCharacters.length === 0">
          <p>Список ролей пуст. Подтяните персонажей из баз, импортируйте субтитры или выберите серию в каталоге.</p>
          <button
            type="button"
            :disabled="catalogStore.charactersLoading"
            class="mt-3 inline-flex items-center gap-1.5 rounded bg-teal px-3 py-1.5 text-xs font-bold text-canvas hover:opacity-90 disabled:opacity-50"
            @click="pullCharacters"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="catalogStore.charactersLoading ? 'animate-spin' : ''" />
            <span>Подтянуть персонажей</span>
          </button>
        </template>
        <template v-else-if="characters.length === 0">
          <p>В репликах серии пока нет привязанных ролей, но в проекте есть персонажи ({{ allCharacters.length }}).</p>
          <button
            type="button"
            class="mt-3 inline-flex items-center gap-1.5 rounded border border-amber/50 bg-amber/15 px-3 py-1.5 text-xs font-semibold text-amber hover:bg-amber/25"
            @click="selectCharFilter('all')"
          >
            Показать весь каст ({{ allCharacters.length }})
          </button>
        </template>
        <template v-else> Нет персонажей по выбранному фильтру. </template>
      </div>
    </div>

    <CharacterAvatarGalleryModal v-if="galleryChar" :character="galleryChar" @close="galleryChar = null" />
  </div>
</template>
