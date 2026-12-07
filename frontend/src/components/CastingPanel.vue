<script setup lang="ts">
import { computed } from 'vue';
import { ArrowLeft, Film, Mic, Play, Subtitles, Users } from '@lucide/vue';
import { proxiedImageUrl } from '../api/client';
import { useCatalogStore } from '../stores/catalog';
import { charactersInCurrentEpisode, useProjectStore } from '../stores/project';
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

const snap = computed(() => projectStore.snapshot);
const prep = computed(() => catalogStore.episodePrep);

const episodeCast = computed(() => charactersInCurrentEpisode(snap.value));
const assignedRolesCount = computed(() => episodeCast.value.filter((ch) => Boolean(ch.actor_id)).length);
const totalRolesCount = computed(() => episodeCast.value.length);

const unassignedCount = computed(
  () =>
    (snap.value?.cues || []).filter((c) => {
      const ch = snap.value?.characters.find((x) => x.id === c.character_id);
      return !ch?.actor_id;
    }).length
);

const headerTitle = computed(
  () =>
    prep.value?.title ||
    snap.value?.project.title_ru ||
    snap.value?.project.title_en ||
    'Распределение ролей'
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
  <div class="mx-auto flex h-full w-full max-w-[1440px] flex-col gap-3.5 overflow-y-auto p-4 text-xs">
    <!-- Step 2 Header Bar -->
    <div class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-hairline bg-surface px-4 py-3">
      <div class="flex min-w-0 items-center gap-3">
        <button
          type="button"
          class="flex shrink-0 items-center gap-1 rounded border border-hairline bg-elevated px-2.5 py-1.5 text-[11px] font-medium text-ink-muted transition-colors hover:border-border-strong hover:text-ink"
          @click="emit('back-to-catalog')"
        >
          <ArrowLeft class="h-3.5 w-3.5" />
          <span>Каталог</span>
        </button>

        <div
          v-if="snap?.episode?.poster_url"
          class="h-11 w-8 shrink-0 overflow-hidden rounded border border-hairline bg-elevated"
        >
          <img
            :src="proxiedImageUrl(snap.episode.poster_url)"
            :alt="headerTitle"
            loading="lazy"
            decoding="async"
            class="h-full w-full object-cover"
          />
        </div>

        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-2">
            <span class="rounded bg-amber/15 px-1.5 py-0.5 font-mono-tabular text-[10px] font-bold text-amber">
              Шаг 2 · Роли
            </span>
            <h2 class="truncate font-display text-sm font-bold text-ink">
              {{ headerTitle }}
            </h2>
            <span
              v-if="episodeBadge"
              class="rounded border border-hairline bg-elevated px-1.5 py-0.5 font-mono-tabular text-[10px] font-semibold text-ink-muted"
            >
              {{ episodeBadge }}
            </span>
          </div>

          <!-- Preparation status chips -->
          <div class="mt-1.5 flex flex-wrap items-center gap-1.5 font-mono-tabular text-[10px]">
            <span class="flex items-center gap-1 rounded border px-2 py-0.5 font-semibold" :class="videoChip.cls">
              <Film class="h-3 w-3" />
              <span>{{ videoChip.text }}</span>
            </span>

            <span class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-0.5 text-ink-muted">
              <Subtitles class="h-3 w-3 text-teal" />
              <span>Титры: {{ cuesCount }} репл.</span>
            </span>

            <span class="flex items-center gap-1 rounded border border-hairline bg-elevated px-2 py-0.5 text-ink-muted">
              <Users class="h-3 w-3 text-amber" />
              <span>
                Роли:
                <strong :class="assignedRolesCount > 0 ? 'text-ready' : 'text-amber'">
                  {{ assignedRolesCount }}/{{ totalRolesCount }}
                </strong>
              </span>
            </span>

            <span class="rounded bg-elevated px-2 py-0.5 text-ink-muted">
              Без актёра в репликах:
              <strong :class="unassignedCount > 0 ? 'text-amber' : 'text-ready'">{{ unassignedCount }}</strong>
            </span>
          </div>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          class="flex items-center gap-1.5 rounded border border-hairline bg-elevated px-3 py-1.5 text-[11px] font-semibold text-ink-muted transition-colors hover:border-border-strong hover:text-ink"
          @click="emit('go-to-room')"
        >
          <Mic class="h-3.5 w-3.5 text-record" />
          <span>Комната записи</span>
        </button>

        <button
          type="button"
          class="flex items-center gap-1.5 rounded bg-amber px-4 py-1.5 text-xs font-bold text-canvas transition-colors hover:bg-amber/90"
          @click="emit('go-to-player')"
        >
          <Play class="h-3.5 w-3.5 fill-current" />
          <span>Перейти в плеер и к озвучке →</span>
        </button>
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
