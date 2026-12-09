<script setup lang="ts">
import { ref } from 'vue';
import { AlertCircle, CheckCircle2, Loader2, Plus, RefreshCw, Search, Sparkles, UserPlus, Wand2 } from '@lucide/vue';
import type { CharacterDTO } from '../../api/client';
import AnidbCharacterSearchPanel from './AnidbCharacterSearchPanel.vue';
import CharacterAvatarGalleryModal from './CharacterAvatarGalleryModal.vue';
import RoleCharacterRow from './RoleCharacterRow.vue';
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
  hiddenCount,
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
</script>

<template>
  <div class="flex h-full min-h-0 flex-col space-y-2.5 text-xs">
    <!-- Action toolbar -->
    <div class="flex flex-wrap items-center justify-between gap-1.5">
      <div class="flex flex-wrap items-center gap-1.5">
        <span class="font-display text-xs font-bold tracking-wide text-ink uppercase">
          Персонажи серии ({{ characters.length }})
        </span>
        <component
          :is="characterSyncStatus.actionable ? 'button' : 'span'"
          :type="characterSyncStatus.actionable ? 'button' : undefined"
          :title="characterSyncStatus.title"
          data-testid="characters-sync-indicator"
          :data-sync-state="characterSyncStatus.state"
          class="inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] font-medium transition-colors"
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
          <Loader2 v-if="characterSyncStatus.state === 'loading'" class="h-2.5 w-2.5 shrink-0 animate-spin" />
          <CheckCircle2 v-else-if="characterSyncStatus.state === 'actual'" class="h-2.5 w-2.5 shrink-0" />
          <AlertCircle v-else class="h-2.5 w-2.5 shrink-0" />
          <span>{{ props.compact ? characterSyncStatus.compactLabel : characterSyncStatus.label }}</span>
        </component>
      </div>

      <div class="flex flex-wrap items-center gap-1">
        <button
          type="button"
          :disabled="classifying"
          title="Определить пол персонажей по имени, заметке и репликам"
          class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] font-medium text-ink-muted hover:border-amber/50 hover:text-ink"
          @click="runAutoClassifyGenders"
        >
          <Sparkles class="h-3 w-3 text-amber" />
          <span>Авто-пол</span>
        </button>

        <button
          type="button"
          :disabled="balancing || !actors.length"
          title="Распределить неназначенные роли по актёрам с учётом пола и конфликтов <0.8с"
          class="flex items-center gap-1 rounded bg-amber px-2.5 py-1 text-[11px] font-bold text-canvas hover:bg-amber/90 disabled:opacity-40"
          @click="runAutoBalance(false)"
        >
          <Wand2 class="h-3 w-3" />
          <span>{{ props.compact ? 'Авто' : 'Автоподбор' }}</span>
        </button>

        <button
          v-if="!props.compact"
          type="button"
          :disabled="balancing || !actors.length"
          class="rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted hover:text-ink disabled:opacity-40"
          @click="runAutoBalance(true)"
        >
          Перераспределить всех
        </button>

        <button
          type="button"
          :disabled="catalogStore.charactersLoading"
          title="Подтянуть каст текущей серии: AniDB/ TVmaze по S/E, иначе персонажи тайтла, отфильтрованные по репликам серии"
          class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] font-medium text-ink-muted hover:border-teal/60 hover:text-teal disabled:opacity-50"
          @click="pullCharacters"
        >
          <RefreshCw class="h-3 w-3 text-teal" :class="catalogStore.charactersLoading ? 'animate-spin' : ''" />
          <span>{{ props.compact ? 'База' : 'Каст серии' }}</span>
        </button>

        <button
          type="button"
          class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-ink-muted hover:border-teal/60 hover:text-teal"
          @click="showOnlineSearch = !showOnlineSearch"
        >
          <Search class="h-3 w-3" />
          <span>{{ props.compact ? 'Поиск' : 'Поиск вручную' }}</span>
        </button>

        <button
          type="button"
          class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-1 text-[11px] text-amber hover:border-amber/60"
          @click="showAddForm = !showAddForm"
        >
          <Plus class="h-3 w-3" />
          <span>Роль</span>
        </button>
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
      class="flex items-center gap-2 rounded-md border border-teal/35 bg-teal/10 px-2.5 py-2 text-[11px] text-teal"
    >
      <Loader2 class="h-3.5 w-3.5 shrink-0 animate-spin" />
      <span>Подтягиваем каст текущей серии (AniDB · Shikimori · AniList · TVmaze)...</span>
    </div>

    <!-- Hint banner if no actors exist yet -->
    <div
      v-if="actors.length === 0"
      class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-amber/35 bg-amber/10 px-2.5 py-2 text-[11px] text-amber"
    >
      <div class="flex min-w-0 flex-1 items-center gap-2">
        <UserPlus class="h-3.5 w-3.5 shrink-0" />
        <span>Добавьте хотя бы одного актёра, чтобы распределить роли вручную или через автоподбор.</span>
      </div>
      <button
        type="button"
        class="shrink-0 rounded border border-amber/50 bg-amber/15 px-2 py-0.5 text-[10px] font-semibold text-amber hover:bg-amber/25 lg:hidden"
        @click="emit('focus-actors')"
      >
        Добавить актёра →
      </button>
    </div>

    <!-- Filter pills: distribution is scoped to the current episode only -->
    <div v-if="allCharacters.length > 0" class="flex flex-wrap items-center gap-1 text-[10px]">
      <button
        type="button"
        class="rounded border px-2 py-0.5 font-medium transition-colors"
        :class="
          charFilter === 'episode'
            ? 'border-amber/50 bg-amber/15 text-amber'
            : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
        "
        @click="selectCharFilter('episode')"
      >
        В этой серии ({{ inEpisodeCount }})
      </button>
      <button
        type="button"
        class="rounded border px-2 py-0.5 font-medium transition-colors"
        :class="
          charFilter === 'unassigned'
            ? 'border-amber/50 bg-amber/15 text-amber'
            : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
        "
        @click="selectCharFilter('unassigned')"
      >
        Без актёра ({{ unassignedCharsCount }})
      </button>
      <button
        type="button"
        class="rounded border px-2 py-0.5 font-medium transition-colors"
        :class="
          charFilter === 'all'
            ? 'border-amber/50 bg-amber/15 text-amber'
            : 'border-hairline bg-elevated text-ink-muted hover:text-ink'
        "
        @click="selectCharFilter('all')"
      >
        Все ({{ allCharacters.length }})
      </button>
      <span v-if="hiddenCount > 0 && inEpisodeCount > 0" class="ml-auto text-[10px] text-ink-subtle">
        Вне серии: {{ hiddenCount }} (не распределяются)
      </span>
    </div>

    <!-- Role tier split pills (Main vs Supporting) -->
    <div v-if="filteredCharacters.length > 0" class="flex flex-wrap items-center gap-1 text-[10px]">
      <button
        type="button"
        class="rounded border px-2 py-0.5 font-medium transition-colors"
        :class="
          roleTierFilter === 'all'
            ? 'border-border-strong bg-elevated text-ink'
            : 'border-hairline bg-surface text-ink-muted hover:text-ink'
        "
        @click="roleTierFilter = 'all'"
      >
        Все роли ({{ filteredCharacters.length }})
      </button>
      <button
        type="button"
        class="rounded border px-2 py-0.5 font-medium transition-colors"
        :class="
          roleTierFilter === 'main'
            ? 'border-amber/50 bg-amber/15 text-amber'
            : 'border-hairline bg-surface text-ink-muted hover:text-ink'
        "
        @click="roleTierFilter = 'main'"
      >
        Основные ({{ mainCharacters.length }})
      </button>
      <button
        type="button"
        class="rounded border px-2 py-0.5 font-medium transition-colors"
        :class="
          roleTierFilter === 'supporting'
            ? 'border-teal/50 bg-teal/15 text-teal'
            : 'border-hairline bg-surface text-ink-muted hover:text-ink'
        "
        @click="roleTierFilter = 'supporting'"
      >
        Второстепенные ({{ supportingCharacters.length }})
      </button>
    </div>

    <!-- Quick create role form -->
    <form
      v-if="showAddForm"
      class="flex flex-wrap items-center gap-1.5 rounded-lg border border-border-strong bg-elevated p-2.5"
      @submit.prevent="createCharacter"
    >
      <input
        v-model="charName"
        type="text"
        placeholder="Имя персонажа..."
        class="min-w-[140px] flex-1 rounded border border-hairline bg-canvas px-2 py-1 text-xs text-ink"
      />
      <select v-model="charRole" class="rounded border border-hairline bg-canvas px-2 py-1 text-xs text-ink">
        <option value="Main">Главный</option>
        <option value="Supporting">Второстепенный</option>
      </select>
      <select v-model="charGender" class="rounded border border-hairline bg-canvas px-2 py-1 text-xs text-ink">
        <option value="male">Муж (М)</option>
        <option value="female">Жен (Ж)</option>
        <option value="neutral">Уни</option>
      </select>
      <input
        v-model="charNote"
        type="text"
        placeholder="Подача / заметка..."
        class="min-w-[130px] flex-1 rounded border border-hairline bg-canvas px-2 py-1 text-xs text-ink"
      />
      <button type="submit" class="rounded bg-amber px-3 py-1 text-xs font-bold text-canvas">Создать</button>
    </form>

    <!-- Characters list -->
    <div class="min-h-0 flex-1 space-y-2.5 overflow-y-auto pr-0.5">
      <div v-for="section in characterSections" :key="section.key" class="space-y-1.5">
        <div
          class="flex items-center justify-between rounded border px-2 py-1 text-[10px] font-bold tracking-wide uppercase"
          :class="
            section.key === 'main'
              ? 'border-amber/30 bg-amber/10 text-amber'
              : 'border-hairline bg-surface text-ink-muted'
          "
        >
          <span>{{ section.label }}</span>
          <span class="font-mono-tabular">{{ section.items.length }}</span>
        </div>

        <RoleCharacterRow
          v-for="ch in section.items"
          :key="ch.id"
          :character="ch"
          :actors="actors"
          :cue-count="cueCountByChar.get(ch.id) || 0"
          :is-main="isMainRole(ch.role)"
          :is-high-dialogue="isHighDialogueInEpisode(ch.id)"
          @open-gallery="galleryChar = $event"
          @set-role="(cid, role) => patchCharacter(cid, { role })"
          @set-gender="(cid, gender) => patchCharacter(cid, { gender })"
          @assign-actor="(cid, actorId) => patchCharacter(cid, { actor_id: actorId })"
          @toggle-mute="(cid, muted) => patchCharacter(cid, { muted })"
          @delete="deleteCharacter"
        />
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
