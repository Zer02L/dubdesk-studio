<script setup lang="ts">
import { computed } from 'vue';
import type { ActorDTO, CharacterDTO, CueDTO, SubtitleStyle } from '../../api/client';
import {
  hexToRgba,
  normalizeSubtitleBgMode,
  normalizeSubtitleBottomOffset,
  normalizeSubtitleFontFamily,
} from '../../utils/studioConstants';

const props = defineProps<{
  cue: CueDTO | null;
  characters: CharacterDTO[];
  actors: ActorDTO[];
  styleSpec: SubtitleStyle | null;
  visible: boolean;
  showSecondary?: boolean;
}>();

const character = computed(() =>
  props.cue?.character_id ? props.characters.find((c) => c.id === props.cue?.character_id) || null : null
);

const actor = computed(() =>
  character.value?.actor_id ? props.actors.find((a) => a.id === character.value?.actor_id) || null : null
);

const actorColor = computed(() => actor.value?.color_hex || character.value?.color_hex || '');

const alignClass = computed(() => {
  const align = props.styleSpec?.textAlign || 'center';
  if (align === 'left') return 'justify-start text-left';
  if (align === 'right') return 'justify-end text-right';
  return 'justify-center text-center';
});

const containerBottom = computed(() => {
  const pct = normalizeSubtitleBottomOffset(props.styleSpec?.bottomOffset);
  return `${pct}%`;
});

const bgMode = computed(() => normalizeSubtitleBgMode(props.styleSpec?.bgMode));

const baseTypography = computed(() => {
  const st = props.styleSpec;
  const fontFamilyName = normalizeSubtitleFontFamily(st?.fontFamily);
  const fontSizePx = Math.max(12, Math.min(44, Math.round((st?.fontSize ?? 28) * 0.56)));
  const primaryColor = st?.textColorFromActor && actorColor.value ? actorColor.value : st?.textColor || '#FFFFFF';
  const outlineColor = st?.outlineColor || '#000000';
  const outlineW = st?.outlineEnabled !== false ? Math.max(0, Math.min(4.5, (st?.outlineWidth ?? 2.2) * 0.72)) : 0;
  const shadowColorRaw = st?.shadowColorFromActor && actorColor.value ? actorColor.value : st?.shadowColor || '#000000';
  const shadowOpacity = st?.shadowOpacity ?? 0.9;
  const shadowColor = hexToRgba(shadowColorRaw, shadowOpacity);
  const shadowEnabled = st?.shadowEnabled !== false;
  const shadowOffX = shadowEnabled ? (st?.shadowOffsetX ?? 0) : 0;
  const shadowOffY = shadowEnabled ? (st?.shadowOffsetY ?? 2) : 0;
  const shadowBlur = shadowEnabled ? (st?.shadowBlur ?? 4) * 1.1 : 0;

  const shadows: string[] = [];
  if (outlineW > 0) {
    const o = `${outlineW.toFixed(1)}px`;
    const no = `-${outlineW.toFixed(1)}px`;
    shadows.push(
      `${o} 0 0 ${outlineColor}`,
      `${no} 0 0 ${outlineColor}`,
      `0 ${o} 0 ${outlineColor}`,
      `0 ${no} 0 ${outlineColor}`,
      `${o} ${o} 0 ${outlineColor}`,
      `${no} ${no} 0 ${outlineColor}`,
      `${o} ${no} 0 ${outlineColor}`,
      `${no} ${o} 0 ${outlineColor}`
    );
  }
  if (shadowEnabled && (shadowOffY !== 0 || shadowOffX !== 0 || shadowBlur > 0)) {
    shadows.push(`${shadowOffX.toFixed(1)}px ${shadowOffY.toFixed(1)}px ${shadowBlur.toFixed(1)}px ${shadowColor}`);
  }

  return {
    fontFamily: `'${fontFamilyName}', system-ui, sans-serif`,
    fontSize: `${fontSizePx}px`,
    fontWeight: String(st?.fontWeight || 600),
    letterSpacing: `${st?.letterSpacing ?? 0}px`,
    lineHeight: String(st?.lineHeight ?? 1.3),
    maxWidth: `${st?.maxWidthPercent ?? 84}%`,
    color: primaryColor,
    textShadow: shadows.join(', '),
  };
});

const boxStyle = computed(() => {
  const st = props.styleSpec;
  const base = baseTypography.value;
  if (bgMode.value !== 'box') {
    return base;
  }
  const bg = hexToRgba(st?.bgColor || '#0B0D12', st?.bgOpacity ?? 0.72);
  const blur = Math.max(0, Math.min(16, st?.bgBlur ?? 2));
  return {
    ...base,
    backgroundColor: bg,
    borderRadius: `${st?.bgRadius ?? 6}px`,
    padding: `${st?.bgPaddingY ?? 6}px ${st?.bgPaddingX ?? 14}px`,
    backdropFilter: blur > 0 ? `blur(${blur}px)` : undefined,
  };
});

const perLineBgStyle = computed(() => {
  const st = props.styleSpec;
  if (bgMode.value !== 'per-line') return undefined;
  const bg = hexToRgba(st?.bgColor || '#090B0E', st?.bgOpacity ?? 0.78);
  return {
    backgroundColor: bg,
    borderRadius: `${st?.bgRadius ?? 4}px`,
    padding: `${Math.max(2, Math.round((st?.bgPaddingY ?? 4) * 0.5))}px ${st?.bgPaddingX ?? 10}px`,
    boxDecorationBreak: 'clone' as const,
  };
});

const primaryLines = computed(() => (props.cue?.text || '').split('\n'));
</script>

<template>
  <div
    v-if="visible && cue"
    class="pointer-events-none absolute inset-x-0 z-20 flex px-6 transition-opacity duration-100"
    :class="alignClass"
    :style="{ bottom: containerBottom }"
  >
    <div :style="boxStyle">
      <div
        v-if="character && styleSpec?.showSpeakerName !== false"
        class="mb-0.5 flex items-center gap-1.5 text-[11px] font-bold tracking-wide"
        :class="
          styleSpec?.textAlign === 'left'
            ? 'justify-start'
            : styleSpec?.textAlign === 'right'
              ? 'justify-end'
              : 'justify-center'
        "
      >
        <span
          class="inline-block h-2 w-2 rounded-full"
          :style="{ backgroundColor: character.color_hex || '#F59E0B' }"
        />
        <span
          :style="{
            color: styleSpec?.speakerColorFromTrack ? character.color_hex || '#F59E0B' : 'rgba(255,255,255,0.92)',
          }"
        >
          {{ character.name }}
        </span>
        <span v-if="actor" class="text-[10px] font-medium text-amber-300/90">({{ actor.name }})</span>
      </div>

      <div v-if="bgMode === 'per-line'" class="space-y-1">
        <div v-for="(line, idx) in primaryLines" :key="idx">
          <span class="inline" :style="perLineBgStyle">{{ line }}</span>
        </div>
      </div>
      <div v-else class="whitespace-pre-line">{{ cue.text }}</div>

      <div
        v-if="showSecondary !== false && styleSpec?.showSecondaryLang !== false && cue.secondary_text"
        class="mt-1 text-[0.78em] font-normal text-ink/90"
      >
        <span v-if="bgMode === 'per-line'" class="inline" :style="perLineBgStyle">{{ cue.secondary_text }}</span>
        <span v-else class="whitespace-pre-line">{{ cue.secondary_text }}</span>
      </div>
    </div>
  </div>
</template>
