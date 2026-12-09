<script setup lang="ts">
import { computed, ref } from 'vue';
import { ArrowLeft, Film, Mic, Play, Subtitles, Users } from '@lucide/vue';
import { proxiedImageUrl } from '../api/client';
import { useCatalogStore } from '../stores/catalog';
import { effectiveCastCharacters, useProjectStore } from '../stores/project';
import RoleAssignmentList from './casting/RoleAssignmentList.vue';
import ActorWorkloadPanel from './casting/ActorWorkloadPanel.vue';

const emit = defineEmits<{
  (e: 'jump-to-time', sec: number): void;
  (e: 'go-to-player'): void;
  (e: 'go-to-room'): void;
  (e: 'back-to-catalog'): void;
}>();

const projectStore = useProjectStore();
const catalogStore = useCatalogStore();

const mobileSection = ref<'roles' | 'actors'>('roles');

const snap = computed(() => projectStore.snapshot);
const prep = computed(() => catalogStore.episodePrep);

const episodeCast = computed(() => effectiveCastCharacters(snap.value));
const assignedRolesCount = computed(() => episodeCast.value.filter((ch) => Boolean(ch.actor_id)).length);
const totalRolesCount = computed(() => episodeCast.value.length);
const actorsCount = computed(() => snap.value?.actors.length || 0);
const conflictCount = computed(() => projectStore.workload?.all_conflicts.length || 0);

const unassignedCount = computed(
  () =>
    (snap.value?.cues || []).filter((c) => {
      const ch = snap.value?.characters.find((x) => x.id === c.character_id);
      return !ch?.actor_id;
    }).length
);

const headerTitle = computed(
  () => prep.value?.title || snap.value?.project.title_ru || snap.value?.project.title_en || 'Распределение ролей'
);

const episodeBadge = computed(() => {
  const ep = snap.value?.episode;
  const mediaType = prep.value?.mediaType || ep?.media_type;
  if (mediaType === 'movie') return 'Фильм';
  if (ep && (ep.season || ep.episode_num)) {
    const s = String(ep.season || 1).padStart(2, '0');
    const e = String(ep.episode_num || 1).padStart(2, '0');
    return `S${s}E${e}`;
  }
  return prep.value?.subtitle || '';
});

const videoChip = computed(() => {
  const p = prep.value;
  const site = p?.videoSourceSite || projectStore.activeVideoSourceSite;
  const siteTag = site ? ` · Источник: ${site}` : '';
  if (p?.videoStatus === 'loading') {
    return {
      text: 'Поиск оригинала…',
      cls: 'border-amber/40 bg-amber/10 text-amber',
    };
  }
  if (p?.videoStatus === 'clean') {
    return {
      text: (p.videoLabel || 'Оригинал без сабов') + (site && !p.videoLabel?.includes(site) ? siteTag : ''),
      cls: 'border-ready/40 bg-ready/15 text-ready',
    };
  }
  if (p?.videoStatus === 'subbed') {
    return {
      text: (p.videoLabel || 'С вшитыми сабами') + (site && !p.videoLabel?.includes(site) ? siteTag : ''),
      cls: 'border-amber/40 bg-amber/10 text-amber',
    };
  }
  if (p?.videoStatus === 'dub') {
    return {
      text: (p.videoLabel || 'Дубляж') + (site && !p.videoLabel?.includes(site) ? siteTag : ''),
      cls: 'border-hairline bg-elevated text-ink-muted',
    };
  }
  if (projectStore.activeVideoUrl) {
    const base = projectStore.activeVideoLabel || 'Видео готово';
    return {
      text: site && !base.includes(site) ? `${base}${siteTag}` : base,
      cls: 'border-ready/40 bg-ready/15 text-ready',
    };
  }
  return {
    text: 'Видео не выбрано',
    cls: 'border-hairline bg-elevated text-ink-subtle',
  };
});

const cuesCount = computed(() => (snap.value?.cues || []).length);
</script>

<template>
  <div
    class="mx-auto flex h-full min-h-0 w-full max-w-[1440px] flex-col gap-2.5 overflow-y-auto p-2.5 text-xs sm:gap-3.5 sm:p-4 lg:overflow-hidden"
  >
    <!-- Step 2 Header Bar -->
    <div
      class="flex shrink-0 flex-col gap-2.5 rounded-lg border border-hairline bg-surface px-3 py-2.5 sm:gap-3 sm:px-4 sm:py-3 lg:flex-row lg:items-center lg:justify-between"
    >
      <div class="flex min-w-0 flex-1 items-start gap-2.5 sm:items-center sm:gap-3">
        <button
          type="button"
          class="flex shrink-0 items-center gap-1 rounded border border-hairline bg-elevated px-2.5 py-1.5 text-[11px] font-medium text-ink-muted transition-colors hover:border-border-strong hover:text-ink"
          @click="emit('back-to-catalog')"
        >
          <ArrowLeft class="h-3.5 w-3.5" />
          <span class="hidden sm:inline">Каталог</span>
        </button>

        <div
          v-if="snap?.episode?.poster_url"
          class="hidden h-11 w-8 shrink-0 overflow-hidden rounded border border-hairline bg-elevated sm:block"
        >
          <img
            :src="proxiedImageUrl(snap.episode.poster_url)"
            :alt="headerTitle"
            loading="lazy"
            decoding="async"
            class="h-full w-full object-cover"
          />
        </div>

        <div class="min-w-0 flex-1">
          <div class="flex flex-wrap items-center gap-1.5 sm:gap-2">
            <span class="shrink-0 rounded bg-amber/15 px-1.5 py-0.5 font-mono-tabular text-[10px] font-bold text-amber">
              Шаг 2 · Роли
            </span>
            <h2 class="min-w-0 truncate font-display text-sm font-bold text-ink">
              {{ headerTitle }}
            </h2>
            <span
              v-if="episodeBadge"
              class="shrink-0 rounded border border-hairline bg-elevated px-1.5 py-0.5 font-mono-tabular text-[10px] font-semibold text-ink-muted"
            >
              {{ episodeBadge }}
            </span>
          </div>

          <!-- Preparation status chips -->
          <div class="mt-1.5 flex flex-wrap items-center gap-1.5 font-mono-tabular text-[10px]">
            <span
              class="flex min-w-0 max-w-full items-center gap-1 rounded border px-2 py-0.5 font-semibold"
              :class="videoChip.cls"
            >
              <Film class="h-3 w-3 shrink-0" />
              <span class="truncate">{{ videoChip.text }}</span>
            </span>

            <span
              class="flex shrink-0 items-center gap-1 whitespace-nowrap rounded border px-2 py-0.5 font-semibold"
              :class="
                prep?.subtitleStatus === 'loading'
                  ? 'border-amber/40 bg-amber/10 text-amber'
                  : cuesCount === 0
                    ? 'border-record/40 bg-record/10 text-record'
                    : 'border-hairline bg-elevated text-ink-muted'
              "
            >
              <Subtitles class="h-3 w-3 shrink-0" :class="cuesCount > 0 ? 'text-teal' : ''" />
              <span v-if="prep?.subtitleStatus === 'loading'">Поиск субтитров с ролями…</span>
              <span v-else-if="cuesCount === 0">Субтитров нет</span>
              <span v-else>
                Титры: {{ cuesCount }} репл.{{ prep?.subtitleLang ? ` · ${prep.subtitleLang.toUpperCase()}` : '' }}
              </span>
            </span>

            <span
              class="flex shrink-0 items-center gap-1 whitespace-nowrap rounded border border-hairline bg-elevated px-2 py-0.5 text-ink-muted"
            >
              <Users class="h-3 w-3 shrink-0 text-amber" />
              <span>
                Роли:
                <strong :class="assignedRolesCount > 0 ? 'text-ready' : 'text-amber'">
                  {{ assignedRolesCount }}/{{ totalRolesCount }}
                </strong>
              </span>
            </span>

            <span class="shrink-0 whitespace-nowrap rounded bg-elevated px-2 py-0.5 text-ink-muted">
              Без актёра в репликах:
              <strong :class="unassignedCount > 0 ? 'text-amber' : 'text-ready'">{{ unassignedCount }}</strong>
            </span>
          </div>
        </div>
      </div>

      <div class="flex w-full flex-wrap items-center gap-2 lg:w-auto lg:shrink-0">
        <button
          type="button"
          class="flex flex-1 items-center justify-center gap-1.5 whitespace-nowrap rounded border border-hairline bg-elevated px-3 py-1.5 text-[11px] font-semibold text-ink-muted transition-colors hover:border-border-strong hover:text-ink sm:flex-initial"
          @click="emit('go-to-room')"
        >
          <Mic class="h-3.5 w-3.5 shrink-0 text-record" />
          <span>Комната записи</span>
        </button>

        <button
          type="button"
          class="flex flex-1 items-center justify-center gap-1.5 whitespace-nowrap rounded bg-amber px-4 py-1.5 text-xs font-bold text-canvas transition-colors hover:bg-amber/90 sm:flex-initial"
          @click="emit('go-to-player')"
        >
          <Play class="h-3.5 w-3.5 shrink-0 fill-current" />
          <span>Перейти в плеер и к озвучке →</span>
        </button>
      </div>
    </div>

    <!-- No quality speaker-attributed subtitles banner -->
    <div
      v-if="cuesCount === 0 && prep?.subtitleStatus !== 'loading'"
      data-testid="no-subtitles-banner"
      class="flex shrink-0 flex-wrap items-center justify-between gap-2 rounded-lg border border-record/40 bg-record/10 px-3 py-2 text-[11px] text-record"
    >
      <div class="flex items-center gap-2">
        <Subtitles class="h-3.5 w-3.5 shrink-0" />
        <span>
          <strong>Субтитров нет:</strong> качественные субтитры с указанием персонажей (RU или EN) не найдены. Вы можете
          загрузить файл субтитров вручную в плеере или выбрать другую дорожку в каталоге.
        </span>
      </div>
    </div>

    <!-- Mobile/tablet section switcher (< lg) -->
    <div class="grid shrink-0 grid-cols-2 gap-1 rounded-lg border border-hairline bg-surface p-1 lg:hidden">
      <button
        type="button"
        class="flex items-center justify-center gap-1.5 rounded-md py-1.5 text-xs font-semibold transition-colors"
        :class="mobileSection === 'roles' ? 'bg-amber text-canvas' : 'text-ink-muted hover:text-ink'"
        @click="mobileSection = 'roles'"
      >
        <span>Персонажи ({{ totalRolesCount }})</span>
      </button>
      <button
        type="button"
        class="flex items-center justify-center gap-1.5 rounded-md py-1.5 text-xs font-semibold transition-colors"
        :class="mobileSection === 'actors' ? 'bg-amber text-canvas' : 'text-ink-muted hover:text-ink'"
        @click="mobileSection = 'actors'"
      >
        <span>Актёры ({{ actorsCount }})</span>
        <span
          v-if="conflictCount > 0"
          class="rounded px-1 font-mono-tabular text-[10px] font-bold"
          :class="mobileSection === 'actors' ? 'bg-canvas text-record' : 'bg-record/20 text-record'"
        >
          {{ conflictCount }}
        </span>
      </button>
    </div>

    <div class="flex min-h-0 flex-1 flex-col gap-3 lg:grid lg:grid-cols-12 lg:gap-4">
      <section
        class="min-h-[320px] flex-1 flex-col overflow-hidden rounded-lg border border-hairline bg-surface p-3 sm:p-3.5 lg:col-span-7 lg:flex lg:min-h-0"
        :class="mobileSection === 'roles' ? 'flex' : 'hidden lg:flex'"
      >
        <RoleAssignmentList @focus-actors="mobileSection = 'actors'" />
      </section>
      <section
        class="min-h-[320px] flex-1 flex-col overflow-hidden rounded-lg border border-hairline bg-surface p-3 sm:p-3.5 lg:col-span-5 lg:flex lg:min-h-0"
        :class="mobileSection === 'actors' ? 'flex' : 'hidden lg:flex'"
      >
        <ActorWorkloadPanel @jump-to-time="emit('jump-to-time', $event)" />
      </section>
    </div>
  </div>
</template>
