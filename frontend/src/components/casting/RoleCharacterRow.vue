<script setup lang="ts">
import { computed } from 'vue';
import { Loader2, Play, Square, Trash2, Volume2, VolumeX } from '@lucide/vue';
import { proxiedImageUrl, type ActorDTO, type CharacterDTO } from '../../api/client';
import { GENDER_META } from '../../utils/studioConstants';

const props = withDefaults(
  defineProps<{
    character: CharacterDTO;
    actors: ActorDTO[];
    cueCount: number;
    isMain: boolean;
    isHighDialogue: boolean;
    compact?: boolean;
    voiceCanPlay?: boolean;
    voiceDisabledReason?: string;
    voicePlaying?: boolean;
    voiceLoading?: boolean;
    voiceSampleIndex?: number;
    voiceSampleTotal?: number;
    voiceProgress?: number;
  }>(),
  {
    compact: false,
    voiceCanPlay: false,
    voiceDisabledReason: '',
    voicePlaying: false,
    voiceLoading: false,
    voiceSampleIndex: 0,
    voiceSampleTotal: 0,
    voiceProgress: 0,
  }
);

const emit = defineEmits<{
  (e: 'open-gallery', character: CharacterDTO): void;
  (e: 'set-role', charId: string, role: 'Main' | 'Supporting'): void;
  (e: 'set-gender', charId: string, gender: string): void;
  (e: 'assign-actor', charId: string, actorId: string): void;
  (e: 'toggle-mute', charId: string, muted: boolean): void;
  (e: 'delete', charId: string): void;
  (e: 'play-voice', charId: string): void;
  (e: 'next-voice', charId: string): void;
}>();

const effectiveSampleTotal = computed(() =>
  props.voiceSampleTotal > 0 ? props.voiceSampleTotal : Math.min(3, Math.max(0, props.cueCount))
);

const voicePlayTitle = computed(() => {
  if (props.voiceLoading) return 'Загрузка примера голоса…';
  if (props.voicePlaying) return `Остановить пример голоса: ${props.character.name}`;
  if (!props.voiceCanPlay && props.voiceDisabledReason) return props.voiceDisabledReason;
  return `Прослушать голос: ${props.character.name}`;
});

const assignedActor = computed(() =>
  props.character.actor_id ? props.actors.find((act) => act.id === props.character.actor_id) || null : null
);

const roleTitle = computed(() =>
  props.isMain
    ? 'Перенести во второстепенные'
    : props.isHighDialogue
      ? `Много реплик в серии (${props.cueCount}) — отнесён к основным в серии. Нажмите, чтобы закрепить как Главный`
      : 'Сделать основным персонажем'
);

const roleLabel = computed(() => (props.isMain ? 'Главный' : props.isHighDialogue ? 'Основной' : 'Второстеп.'));

const cardTitle = computed(() =>
  [props.character.name, ...(props.character.aliases || []), props.character.note].filter(Boolean).join(' · ')
);

const metaText = computed(() => props.character.note || props.character.aliases?.join(' · ') || '');
</script>

<template>
  <!-- Compact horizontal card (narrow EditorWorkspace sidebar) -->
  <article
    v-if="props.compact"
    data-testid="character-card"
    class="flex flex-col justify-between rounded-xl border border-l-4 border-hairline bg-elevated/85 p-3 transition-colors hover:border-border-strong"
    :class="props.character.muted ? 'opacity-75' : ''"
    :style="{ borderLeftColor: props.character.color_hex || '#3B82F6' }"
  >
    <div class="flex items-start gap-3">
      <button
        type="button"
        :title="`Открыть галерею портретов: ${props.character.name}`"
        :aria-label="`Открыть галерею портретов ${props.character.name}`"
        class="flex h-14 w-11 shrink-0 cursor-pointer items-center justify-center overflow-hidden rounded-lg border border-hairline bg-canvas transition-colors hover:border-amber"
        @click="emit('open-gallery', props.character)"
      >
        <img
          v-if="props.character.avatar_url"
          :src="proxiedImageUrl(props.character.avatar_url)"
          :alt="props.character.name"
          loading="lazy"
          decoding="async"
          class="h-full w-full object-cover object-top"
        />
        <span v-else class="text-base font-bold text-ink-muted">
          {{ props.character.name.slice(0, 2).toUpperCase() }}
        </span>
      </button>

      <div class="min-w-0 flex-1 space-y-1.5">
        <div class="flex items-start justify-between gap-2">
          <h4 class="line-clamp-2 font-display text-sm leading-snug font-bold text-ink">
            {{ props.character.name }}
          </h4>

          <div class="flex shrink-0 items-center gap-1">
            <button
              type="button"
              :title="props.character.muted ? 'Включить реплики персонажа' : 'Приглушить персонажа'"
              :aria-label="
                props.character.muted
                  ? `Включить реплики ${props.character.name}`
                  : `Приглушить ${props.character.name}`
              "
              class="shrink-0 rounded-md border border-hairline bg-canvas p-1.5 text-ink-muted transition-colors hover:text-ink"
              @click="emit('toggle-mute', props.character.id, !props.character.muted)"
            >
              <VolumeX v-if="props.character.muted" class="h-4 w-4 text-record" />
              <Volume2 v-else class="h-4 w-4" />
            </button>

            <button
              type="button"
              title="Удалить персонажа"
              :aria-label="`Удалить персонажа ${props.character.name}`"
              class="shrink-0 rounded-md border border-hairline bg-canvas p-1.5 text-ink-subtle transition-colors hover:border-record/50 hover:text-record"
              @click="emit('delete', props.character.id)"
            >
              <Trash2 class="h-4 w-4" />
            </button>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            :title="roleTitle"
            class="shrink-0 rounded-md border px-2 py-0.5 text-xs font-semibold transition-colors"
            :class="
              props.isMain
                ? 'border-amber/40 bg-amber/15 text-amber hover:bg-amber/25'
                : props.isHighDialogue
                  ? 'border-amber/35 bg-amber/10 text-amber/90 hover:bg-amber/20'
                  : 'border-hairline bg-surface text-ink-subtle hover:text-ink'
            "
            @click="emit('set-role', props.character.id, props.isMain ? 'Supporting' : 'Main')"
          >
            {{ roleLabel }}
          </button>

          <span class="rounded-md bg-surface px-2 py-0.5 font-mono-tabular text-xs font-medium text-ink-muted">
            {{ props.cueCount }} репл.
          </span>

          <div
            v-if="props.cueCount > 0"
            class="inline-flex items-center overflow-hidden rounded-md border bg-canvas font-mono-tabular text-xs"
            :class="props.voicePlaying ? 'border-teal/60 text-teal' : 'border-hairline text-ink-muted'"
          >
            <button
              type="button"
              data-testid="voice-sample-play"
              :title="voicePlayTitle"
              :aria-label="voicePlayTitle"
              :disabled="!props.voiceCanPlay && !props.voicePlaying && !props.voiceLoading"
              class="flex items-center gap-1 px-2 py-0.5 transition-colors hover:text-teal disabled:opacity-40"
              @click="emit('play-voice', props.character.id)"
            >
              <Loader2 v-if="props.voiceLoading" class="h-3 w-3 animate-spin" />
              <Square v-else-if="props.voicePlaying" class="h-3 w-3 fill-current" />
              <Play v-else class="h-3 w-3 fill-current" />
            </button>
            <button
              v-if="effectiveSampleTotal > 1"
              type="button"
              data-testid="voice-sample-next"
              :title="props.voiceDisabledReason || 'Следующая реплика персонажа'"
              :aria-label="`Следующий пример голоса ${props.character.name}`"
              :disabled="!props.voiceCanPlay && !props.voicePlaying && !props.voiceLoading"
              class="border-l border-hairline px-1.5 py-0.5 text-[11px] font-semibold transition-colors hover:bg-surface hover:text-ink disabled:opacity-40"
              @click="emit('next-voice', props.character.id)"
            >
              {{ props.voiceSampleIndex + 1 }}/{{ effectiveSampleTotal }}
            </button>
          </div>
        </div>

        <p v-if="metaText" :title="metaText" class="line-clamp-2 text-xs leading-relaxed text-ink-muted">
          {{ metaText }}
        </p>
      </div>
    </div>

    <div class="mt-3 flex flex-wrap items-center gap-2 border-t border-hairline/70 pt-3">
      <div class="flex shrink-0 items-center overflow-hidden rounded-md border border-hairline bg-canvas">
        <button
          v-for="g in ['male', 'female', 'neutral']"
          :key="g"
          type="button"
          :title="GENDER_META[g].label"
          class="px-2.5 py-1.5 text-xs font-bold transition-colors"
          :class="(props.character.gender || 'neutral') === g ? GENDER_META[g].cls : 'text-ink-subtle hover:text-ink'"
          @click="emit('set-gender', props.character.id, g)"
        >
          {{ GENDER_META[g].short }}
        </button>
      </div>

      <div class="flex min-w-[140px] flex-1 items-center gap-1.5">
        <span
          v-if="assignedActor"
          class="h-2.5 w-2.5 shrink-0 rounded-full ring-1 ring-white/20"
          :style="{ backgroundColor: assignedActor.color_hex || '#3B82F6' }"
          aria-hidden="true"
        />
        <select
          :value="props.character.actor_id || ''"
          :aria-label="`Актёр для ${props.character.name}`"
          class="min-w-0 flex-1 rounded-md border bg-canvas px-2.5 py-1.5 text-sm font-medium text-ink"
          :class="props.character.actor_id ? 'border-hairline' : 'border-amber/40'"
          @change="emit('assign-actor', props.character.id, ($event.target as HTMLSelectElement).value)"
        >
          <option value="">— Не назначен —</option>
          <option v-for="act in props.actors" :key="act.id" :value="act.id">
            {{ act.name }}
          </option>
        </select>
      </div>
    </div>
  </article>

  <!-- Full vertical portrait card (CastingPanel grid) -->
  <article
    v-else
    data-testid="character-card"
    class="group flex flex-col overflow-hidden rounded-lg border border-hairline bg-elevated/90 transition-colors hover:border-border-strong"
    :class="props.character.muted ? 'opacity-75' : ''"
  >
    <div
      class="h-1 w-full shrink-0"
      :style="{ backgroundColor: props.character.color_hex || '#3B82F6' }"
      aria-hidden="true"
    />

    <!-- Compact portrait header with floating overlay controls -->
    <div class="relative aspect-[4/3.15] w-full shrink-0 overflow-hidden bg-canvas">
      <button
        type="button"
        :title="`Открыть галерею портретов: ${props.character.name}`"
        :aria-label="`Открыть галерею портретов ${props.character.name}`"
        class="flex h-full w-full cursor-pointer items-center justify-center focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-amber"
        @click="emit('open-gallery', props.character)"
      >
        <img
          v-if="props.character.avatar_url"
          :src="proxiedImageUrl(props.character.avatar_url)"
          :alt="props.character.name"
          loading="lazy"
          decoding="async"
          class="h-full w-full object-cover object-top transition-transform duration-200 group-hover:scale-[1.03]"
        />
        <span v-else class="font-display text-2xl font-bold text-ink-muted">
          {{ props.character.name.slice(0, 2).toUpperCase() }}
        </span>
      </button>

      <!-- Top-left: role toggle pill -->
      <button
        type="button"
        :title="roleTitle"
        class="absolute top-1.5 left-1.5 z-10 rounded border bg-canvas/85 px-1.5 py-0.5 text-[11px] leading-tight font-semibold backdrop-blur-xs transition-all"
        :class="
          props.isMain
            ? 'border-amber/60 text-amber hover:bg-canvas'
            : props.isHighDialogue
              ? 'border-amber/45 text-amber/90 hover:bg-canvas'
              : 'border-hairline/80 text-ink-muted opacity-75 group-hover:opacity-100 hover:bg-canvas hover:text-ink'
        "
        @click="emit('set-role', props.character.id, props.isMain ? 'Supporting' : 'Main')"
      >
        {{ roleLabel }}
      </button>

      <!-- Top-right: mute & delete icon buttons -->
      <div
        class="absolute top-1.5 right-1.5 z-10 flex items-center gap-1 transition-opacity"
        :class="props.character.muted ? 'opacity-100' : 'opacity-70 group-hover:opacity-100 focus-within:opacity-100'"
      >
        <button
          type="button"
          :title="props.character.muted ? 'Включить реплики персонажа' : 'Приглушить персонажа'"
          :aria-label="
            props.character.muted ? `Включить реплики ${props.character.name}` : `Приглушить ${props.character.name}`
          "
          class="rounded border border-hairline/80 bg-canvas/85 p-1 text-ink-muted backdrop-blur-xs transition-colors hover:bg-canvas hover:text-ink"
          @click="emit('toggle-mute', props.character.id, !props.character.muted)"
        >
          <VolumeX v-if="props.character.muted" class="h-3.5 w-3.5 text-record" />
          <Volume2 v-else class="h-3.5 w-3.5" />
        </button>

        <button
          type="button"
          title="Удалить персонажа"
          :aria-label="`Удалить персонажа ${props.character.name}`"
          class="rounded border border-hairline/80 bg-canvas/85 p-1 text-ink-subtle backdrop-blur-xs transition-colors hover:border-record/60 hover:bg-canvas hover:text-record"
          @click="emit('delete', props.character.id)"
        >
          <Trash2 class="h-3.5 w-3.5" />
        </button>
      </div>

      <!-- Bottom-left: cue count badge -->
      <span
        class="pointer-events-none absolute bottom-1.5 left-1.5 z-10 rounded border border-hairline/80 bg-canvas/85 px-1.5 py-0.5 font-mono-tabular text-[11px] leading-tight font-semibold text-ink backdrop-blur-xs"
      >
        {{ props.cueCount }} репл.
      </span>

      <!-- Bottom-right: character voice sample pill -->
      <div
        v-if="props.cueCount > 0"
        class="absolute right-1.5 bottom-1.5 z-10 flex items-center overflow-hidden rounded border bg-canvas/85 font-mono-tabular text-[11px] leading-tight font-semibold backdrop-blur-xs transition-colors"
        :class="props.voicePlaying ? 'border-teal/70 text-teal' : 'border-hairline/80 text-ink'"
      >
        <button
          type="button"
          data-testid="voice-sample-play"
          :title="voicePlayTitle"
          :aria-label="voicePlayTitle"
          :disabled="!props.voiceCanPlay && !props.voicePlaying && !props.voiceLoading"
          class="flex items-center justify-center px-1.5 py-0.5 transition-colors hover:bg-canvas hover:text-teal disabled:opacity-40"
          @click="emit('play-voice', props.character.id)"
        >
          <Loader2 v-if="props.voiceLoading" class="h-3 w-3 animate-spin" />
          <Square v-else-if="props.voicePlaying" class="h-3 w-3 fill-current" />
          <Play v-else class="h-3 w-3 fill-current" />
        </button>
        <button
          v-if="effectiveSampleTotal > 1"
          type="button"
          data-testid="voice-sample-next"
          :title="props.voiceDisabledReason || 'Следующая реплика персонажа'"
          :aria-label="`Следующий пример голоса ${props.character.name}`"
          :disabled="!props.voiceCanPlay && !props.voicePlaying && !props.voiceLoading"
          class="border-l border-hairline/70 px-1.5 py-0.5 text-[10px] text-ink-muted transition-colors hover:bg-canvas hover:text-ink disabled:opacity-40"
          @click="emit('next-voice', props.character.id)"
        >
          {{ props.voiceSampleIndex + 1 }}/{{ effectiveSampleTotal }}
        </button>
      </div>

      <!-- GPU-composited voice sample progress bar -->
      <div
        v-if="props.voicePlaying"
        class="pointer-events-none absolute inset-x-0 bottom-0 z-10 h-0.5 bg-canvas/60"
        aria-hidden="true"
      >
        <div
          class="h-full w-full origin-left bg-teal"
          :style="{ transform: `scaleX(${Math.max(0, Math.min(1, props.voiceProgress))})` }"
        />
      </div>
    </div>

    <!-- Compact card body -->
    <div class="flex flex-1 flex-col justify-between space-y-1.5 p-2">
      <div class="min-w-0">
        <h4 :title="cardTitle" class="truncate font-display text-sm leading-snug font-bold text-ink">
          {{ props.character.name }}
        </h4>
        <p v-if="props.character.note" :title="props.character.note" class="truncate text-[11px] text-ink-muted">
          {{ props.character.note }}
        </p>
      </div>

      <div class="space-y-1.5">
        <div class="grid grid-cols-3 overflow-hidden rounded border border-hairline bg-canvas">
          <button
            v-for="g in ['male', 'female', 'neutral']"
            :key="g"
            type="button"
            :title="GENDER_META[g].label"
            class="py-0.5 text-center text-[11px] font-bold transition-colors"
            :class="(props.character.gender || 'neutral') === g ? GENDER_META[g].cls : 'text-ink-subtle hover:text-ink'"
            @click="emit('set-gender', props.character.id, g)"
          >
            {{ GENDER_META[g].short }}
          </button>
        </div>

        <div class="flex items-center gap-1.5">
          <span
            v-if="assignedActor"
            class="h-2 w-2 shrink-0 rounded-full ring-1 ring-white/20"
            :style="{ backgroundColor: assignedActor.color_hex || '#3B82F6' }"
            aria-hidden="true"
          />
          <select
            :value="props.character.actor_id || ''"
            :aria-label="`Актёр для ${props.character.name}`"
            class="min-w-0 flex-1 rounded border bg-canvas px-2 py-1 text-xs font-medium text-ink"
            :class="props.character.actor_id ? 'border-hairline' : 'border-amber/40'"
            @change="emit('assign-actor', props.character.id, ($event.target as HTMLSelectElement).value)"
          >
            <option value="">— Не назначен —</option>
            <option v-for="act in props.actors" :key="act.id" :value="act.id">
              {{ act.name }}
            </option>
          </select>
        </div>
      </div>
    </div>
  </article>
</template>
