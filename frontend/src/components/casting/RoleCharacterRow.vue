<script setup lang="ts">
import { Trash2, Volume2, VolumeX } from '@lucide/vue';
import { proxiedImageUrl, type ActorDTO, type CharacterDTO } from '../../api/client';
import { GENDER_META } from '../../utils/studioConstants';

defineProps<{
  character: CharacterDTO;
  actors: ActorDTO[];
  cueCount: number;
  isMain: boolean;
  isHighDialogue: boolean;
}>();

const emit = defineEmits<{
  (e: 'open-gallery', character: CharacterDTO): void;
  (e: 'set-role', charId: string, role: 'Main' | 'Supporting'): void;
  (e: 'set-gender', charId: string, gender: string): void;
  (e: 'assign-actor', charId: string, actorId: string): void;
  (e: 'toggle-mute', charId: string, muted: boolean): void;
  (e: 'delete', charId: string): void;
}>();
</script>

<template>
  <div
    class="flex flex-wrap items-center gap-2 rounded-md border border-hairline bg-elevated/80 px-2.5 py-2 transition-colors hover:border-border-strong"
  >
    <button
      type="button"
      :title="`Открыть галерею портретов: ${character.name}`"
      :aria-label="`Открыть галерею портретов ${character.name}`"
      class="flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center overflow-hidden rounded border border-hairline bg-canvas transition-colors hover:border-amber"
      :style="{ borderLeftColor: character.color_hex || '#3B82F6', borderLeftWidth: '3px' }"
      @click="emit('open-gallery', character)"
    >
      <img
        v-if="character.avatar_url"
        :src="proxiedImageUrl(character.avatar_url)"
        :alt="character.name"
        loading="lazy"
        decoding="async"
        class="h-full w-full object-cover"
      />
      <span v-else class="text-[10px] font-bold text-ink-muted">{{ character.name.slice(0, 2).toUpperCase() }}</span>
    </button>

    <div class="min-w-[120px] flex-1">
      <div class="flex items-center gap-1.5">
        <span class="truncate font-semibold text-ink">{{ character.name }}</span>
        <button
          type="button"
          :title="
            isMain
              ? 'Перенести во второстепенные'
              : isHighDialogue
                ? `Много реплик в серии (${cueCount}) — отнесён к основным в серии. Нажмите, чтобы закрепить как Главный`
                : 'Сделать основным персонажем'
          "
          class="shrink-0 rounded border px-1.5 py-0.2 text-[9px] font-semibold transition-colors"
          :class="
            isMain
              ? 'border-amber/40 bg-amber/15 text-amber hover:bg-amber/25'
              : isHighDialogue
                ? 'border-amber/35 bg-amber/10 text-amber/90 hover:bg-amber/20'
                : 'border-hairline bg-surface text-ink-subtle hover:text-ink'
          "
          @click="emit('set-role', character.id, isMain ? 'Supporting' : 'Main')"
        >
          {{ isMain ? 'Главный' : isHighDialogue ? 'Основной в серии' : 'Второстеп.' }}
        </button>
        <span class="rounded bg-surface px-1 py-0.2 font-mono-tabular text-[9px] text-ink-subtle">
          {{ cueCount }} репл.
        </span>
      </div>
      <p
        v-if="character.note || (character.aliases && character.aliases.length)"
        class="truncate text-[10px] text-ink-muted"
      >
        {{ character.note || character.aliases?.join(' · ') }}
      </p>
    </div>

    <div class="flex w-full items-center gap-1.5 sm:w-auto">
      <!-- Compact M / F / U gender buttons -->
      <div class="flex shrink-0 items-center overflow-hidden rounded border border-hairline bg-canvas">
        <button
          v-for="g in ['male', 'female', 'neutral']"
          :key="g"
          type="button"
          :title="GENDER_META[g].label"
          class="px-1.5 py-0.5 text-[10px] font-bold transition-colors"
          :class="(character.gender || 'neutral') === g ? GENDER_META[g].cls : 'text-ink-subtle hover:text-ink'"
          @click="emit('set-gender', character.id, g)"
        >
          {{ GENDER_META[g].short }}
        </button>
      </div>

      <!-- Actor selector -->
      <select
        :value="character.actor_id || ''"
        :aria-label="`Актёр для ${character.name}`"
        class="min-w-0 flex-1 rounded border border-hairline bg-canvas px-2 py-1 text-[11px] text-ink sm:flex-initial sm:max-w-[165px]"
        @change="emit('assign-actor', character.id, ($event.target as HTMLSelectElement).value)"
      >
        <option value="">— Не назначен —</option>
        <option v-for="act in actors" :key="act.id" :value="act.id">
          {{ act.name }}
        </option>
      </select>

      <button
        type="button"
        :title="character.muted ? 'Включить реплики персонажа' : 'Приглушить персонажа'"
        :aria-label="character.muted ? `Включить реплики ${character.name}` : `Приглушить ${character.name}`"
        class="shrink-0 rounded border border-hairline bg-canvas p-1 text-ink-muted hover:text-ink"
        @click="emit('toggle-mute', character.id, !character.muted)"
      >
        <VolumeX v-if="character.muted" class="h-3.5 w-3.5 text-record" />
        <Volume2 v-else class="h-3.5 w-3.5" />
      </button>

      <button
        type="button"
        title="Удалить персонажа"
        :aria-label="`Удалить персонажа ${character.name}`"
        class="shrink-0 rounded border border-hairline bg-canvas p-1 text-ink-subtle hover:border-record/50 hover:text-record"
        @click="emit('delete', character.id)"
      >
        <Trash2 class="h-3.5 w-3.5" />
      </button>
    </div>
  </div>
</template>
