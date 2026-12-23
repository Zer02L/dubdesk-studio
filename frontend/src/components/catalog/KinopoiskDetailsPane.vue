<script setup lang="ts">
import { computed } from 'vue';
import { ArrowLeft, Captions, ExternalLink, Film, Loader2, Play } from '@lucide/vue';
import type { KPMirrorItem, KPMirrorPlayerOption, ProviderStatus, SubtitleTrack } from '../../api/client';
import type { KinopoiskMirrorSource } from '../../stores/catalog';

const props = defineProps<{
  item: KPMirrorItem | null;
  sources: KinopoiskMirrorSource[];
  subtitles: SubtitleTrack[];
  players: KPMirrorPlayerOption[];
  statuses: ProviderStatus[];
  loading: boolean;
  launchingId?: string | null;
  showBackButton?: boolean;
}>();

const emit = defineEmits<{
  (e: 'back'): void;
  (e: 'play-source', source: KinopoiskMirrorSource): void;
  (e: 'import-subtitle', track: SubtitleTrack): void;
}>();

const failedStatuses = computed(() => props.statuses.filter((st) => !st.ok));
</script>

<template>
  <section class="flex h-full min-h-0 flex-col bg-canvas text-xs">
    <div
      v-if="props.showBackButton"
      class="flex shrink-0 items-center border-b border-hairline bg-surface px-3 py-2 lg:hidden"
    >
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded border border-hairline bg-elevated px-2.5 py-1 text-[11px] font-semibold text-ink hover:border-amber/60"
        @click="emit('back')"
      >
        <ArrowLeft class="h-3.5 w-3.5 text-amber" />
        <span>К поиску</span>
      </button>
    </div>

    <div v-if="!props.item" class="flex flex-1 flex-col items-center justify-center p-6 text-center text-ink-muted">
      <Film class="mb-2 h-8 w-8 text-ink-subtle" />
      <div class="text-sm font-semibold text-ink">Выберите тайтл слева</div>
      <div class="mt-1 max-w-md text-[11px] text-ink-subtle">
        Здесь появятся чистые потоки с оригинальной звуковой дорожкой и отдельные файлы субтитров с зеркал Кинопоиска —
        их можно сразу отправить в студию.
      </div>
    </div>

    <template v-else>
      <div class="shrink-0 border-b border-hairline bg-surface/60 p-3">
        <h2 class="text-sm font-bold leading-snug text-ink">{{ props.item.title }}</h2>
        <div class="mt-1 flex flex-wrap items-center gap-2 text-[10px] text-ink-muted">
          <span v-if="props.item.year">{{ props.item.year }}</span>
          <span class="rounded bg-elevated px-1.5 py-0.5">{{ props.item.type === 'series' ? 'Сериал' : 'Фильм' }}</span>
          <span v-if="props.item.id" class="font-mono">KP #{{ props.item.id }}</span>
          <a
            v-if="props.item.url"
            :href="props.item.url"
            target="_blank"
            rel="noopener noreferrer"
            class="inline-flex items-center gap-1 text-amber hover:underline"
          >
            Открыть зеркало <ExternalLink class="h-3 w-3" />
          </a>
        </div>
      </div>

      <div v-if="props.loading" class="flex flex-1 items-center justify-center gap-2 text-ink-muted">
        <Loader2 class="h-5 w-5 animate-spin text-amber" />
        <span>Разбор плееров зеркала…</span>
      </div>

      <div v-else-if="failedStatuses.length" class="shrink-0 border-b border-hairline bg-amber/5 px-3 py-2">
        <div
          v-for="st in failedStatuses.slice(0, 3)"
          :key="`${st.provider}-${st.error}`"
          class="flex items-center gap-1.5 truncate text-[10px] text-amber"
          :title="`${st.provider}: ${st.error}`"
        >
          <span class="shrink-0 font-semibold">{{ st.provider }}</span>
          <span class="truncate">— {{ st.error || 'недоступен' }}</span>
        </div>
        <div v-if="failedStatuses.length > 3" class="mt-0.5 text-[10px] text-ink-subtle">
          и ещё {{ failedStatuses.length - 3 }}
        </div>
      </div>

      <div
        v-else-if="!props.sources.length && !props.subtitles.length && !props.players.length"
        class="p-6 text-center"
      >
        <Film class="mx-auto mb-2 h-7 w-7 text-amber" />
        <div class="text-sm font-semibold text-ink">Плееры не вернули прямой поток</div>
        <div class="mt-1 text-[11px] text-ink-muted">
          Зеркало может требовать браузерный обмен токеном. Попробуйте другую запись или откройте страницу фильма
          напрямую.
        </div>
      </div>

      <div v-else class="min-h-0 flex-1 space-y-4 overflow-y-auto p-3">
        <section v-if="props.sources.length">
          <h3 class="mb-1.5 font-semibold text-ink">
            Видеопотоки без хардсаба · оригинальная озвучка ({{ props.sources.length }})
          </h3>
          <div class="space-y-1.5">
            <div
              v-for="source in props.sources"
              :key="source.id"
              class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-hairline bg-surface px-3 py-2"
            >
              <div class="min-w-0 flex-1">
                <div class="truncate font-medium text-ink">{{ source.source_label }}</div>
                <div class="mt-0.5 flex flex-wrap gap-1.5 text-[10px] text-ink-subtle">
                  <span class="rounded bg-elevated px-1.5 py-0.5 font-mono uppercase">{{ source.stream_type }}</span>
                  <span v-if="source.quality">{{ source.quality }}</span>
                  <span class="rounded bg-teal/15 px-1.5 py-0.5 text-teal">оригинал · без хардсаба</span>
                  <span v-if="source.has_subtitles" class="rounded bg-cobalt/15 px-1.5 py-0.5 text-cobalt">
                    софт-субтитры
                  </span>
                </div>
              </div>
              <button
                type="button"
                :disabled="props.launchingId === source.id"
                class="inline-flex shrink-0 items-center gap-1.5 rounded bg-amber px-2.5 py-1.5 font-bold text-canvas hover:bg-amber/90 disabled:opacity-50"
                @click="emit('play-source', source)"
              >
                <Play class="h-3.5 w-3.5" />
                В плеер
              </button>
            </div>
          </div>
        </section>

        <section v-if="props.subtitles.length">
          <h3 class="mb-1.5 font-semibold text-ink">Файлы субтитров ({{ props.subtitles.length }})</h3>
          <div class="space-y-1.5">
            <div
              v-for="track in props.subtitles"
              :key="track.id"
              class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-hairline bg-surface px-3 py-2"
            >
              <div class="min-w-0 flex-1">
                <div class="truncate text-ink">{{ track.filename }}</div>
                <div class="mt-0.5 text-[10px] text-ink-subtle">{{ track.lang_label }} · {{ track.format }}</div>
              </div>
              <button
                type="button"
                class="inline-flex shrink-0 items-center gap-1.5 rounded border border-border-strong bg-elevated px-2.5 py-1.5 font-medium text-ink hover:bg-hover"
                @click="emit('import-subtitle', track)"
              >
                <Captions class="h-3.5 w-3.5 text-amber" />
                Импортировать
              </button>
            </div>
          </div>
        </section>

        <section v-if="props.players.length">
          <h3 class="mb-1.5 font-semibold text-ink">Плееры зеркала (резерв)</h3>
          <div class="space-y-1">
            <a
              v-for="(player, idx) in props.players"
              :key="`${player.type}-${idx}`"
              :href="player.embed_url || props.item.url"
              target="_blank"
              rel="noopener noreferrer"
              class="flex items-center gap-2 rounded border border-hairline bg-surface px-2.5 py-1.5 text-ink-muted hover:text-ink"
            >
              <span class="font-medium">{{ player.type }}</span>
              <span v-if="player.translation" class="truncate text-[10px] text-ink-subtle">
                {{ player.translation }}
              </span>
              <ExternalLink class="ml-auto h-3 w-3 shrink-0" />
            </a>
          </div>
        </section>
      </div>
    </template>
  </section>
</template>
