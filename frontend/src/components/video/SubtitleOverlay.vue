<script setup lang="ts">
import { computed } from 'vue';
import type { ActorDTO, CharacterDTO, CueDTO, SubtitleStyle } from '../../api/client';
import {
  hexToRgba,
  normalizeSubtitleBgMode,
  normalizeSubtitleBottomOffset,
  normalizeSubtitleFontFamily,
} from '../../utils/studioConstants';

const props = withDefaults(
  defineProps<{
    cue: CueDTO | null;
    characters: CharacterDTO[];
    actors: ActorDTO[];
    styleSpec: SubtitleStyle | null;
    visible: boolean;
    showSecondary?: boolean;
    stageWidth?: number;
    stageHeight?: number;
    videoAspect?: number;
    controlsLiftPx?: number;
  }>(),
  {
    controlsLiftPx: 0,
  }
);

const REFERENCE_PLAYER_HEIGHT = 1080;

const videoMetrics = computed(() => {
  const h = props.stageHeight ?? 0;
  const w = props.stageWidth ?? 0;
  if (h <= 0) {
    return { effectiveHeight: 0, effectiveWidth: 0, letterboxY: 0, letterboxX: 0, scale: 0.45 };
  }
  const aspect = props.videoAspect && props.videoAspect > 0 ? props.videoAspect : 16 / 9;
  const effectiveHeight = w > 0 ? Math.min(h, w / aspect) : h;
  const effectiveWidth = w > 0 ? Math.min(w, h * aspect) : h * aspect;
  const letterboxY = Math.max(0, (h - effectiveHeight) / 2);
  const letterboxX = w > 0 ? Math.max(0, (w - effectiveWidth) / 2) : 0;
  const scale = Math.max(0.18, Math.min(2, effectiveHeight / REFERENCE_PLAYER_HEIGHT));
  return { effectiveHeight, effectiveWidth, letterboxY, letterboxX, scale };
});

const playerScale = computed(() => videoMetrics.value.scale);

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

const effectiveControlsLiftPx = computed(() =>
  props.styleSpec?.matchOriginalVideo ? 0 : Math.max(0, props.controlsLiftPx || 0)
);

const containerStyle = computed(() => {
  const pct = normalizeSubtitleBottomOffset(props.styleSpec?.bottomOffset);
  const lift = effectiveControlsLiftPx.value;
  const vm = videoMetrics.value;
  const sidePad = Math.max(8, Math.round(48 * vm.scale));
  if (vm.effectiveHeight > 0) {
    const bottomPx = vm.letterboxY + (pct / 100) * vm.effectiveHeight + lift;
    return {
      bottom: `${bottomPx.toFixed(1)}px`,
      paddingLeft: `${Math.round(vm.letterboxX + sidePad)}px`,
      paddingRight: `${Math.round(vm.letterboxX + sidePad)}px`,
    };
  }
  return {
    bottom: lift > 0 ? `calc(${containerBottom.value} + ${lift}px)` : containerBottom.value,
    paddingLeft: `${sidePad}px`,
    paddingRight: `${sidePad}px`,
  };
});

const bgMode = computed(() => normalizeSubtitleBgMode(props.styleSpec?.bgMode));

const scaledFontSizePx = computed(() => {
  const raw = props.styleSpec?.fontSize ?? 28;
  return Math.max(10, Math.round(raw * 1.8 * playerScale.value));
});

const baseTypography = computed(() => {
  const st = props.styleSpec;
  const s = playerScale.value;
  const fontFamilyName = normalizeSubtitleFontFamily(st?.fontFamily);
  const fontSizePx = scaledFontSizePx.value;
  const primaryColor = st?.textColorFromActor && actorColor.value ? actorColor.value : st?.textColor || '#FFFFFF';
  const outlineColor = st?.outlineColor || '#000000';
  const outlineW = st?.outlineEnabled !== false ? Math.max(0, (st?.outlineWidth ?? 2.2) * 1.15 * s) : 0;
  const shadowColorRaw = st?.shadowColorFromActor && actorColor.value ? actorColor.value : st?.shadowColor || '#000000';
  const shadowOpacity = st?.shadowOpacity ?? 0.9;
  const shadowColor = hexToRgba(shadowColorRaw, shadowOpacity);
  const shadowEnabled = st?.shadowEnabled !== false;
  const shadowOffX = shadowEnabled ? (st?.shadowOffsetX ?? 0) * 1.5 * s : 0;
  const shadowOffY = shadowEnabled ? (st?.shadowOffsetY ?? 2) * 1.5 * s : 0;
  const shadowBlur = shadowEnabled ? (st?.shadowBlur ?? 4) * 1.5 * s : 0;

  const shadows: string[] = [];
  if (outlineW > 0) {
    const o = `${outlineW.toFixed(2)}px`;
    const no = `-${outlineW.toFixed(2)}px`;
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
    shadows.push(`${shadowOffX.toFixed(2)}px ${shadowOffY.toFixed(2)}px ${shadowBlur.toFixed(2)}px ${shadowColor}`);
  }

  return {
    fontFamily: `'${fontFamilyName}', system-ui, sans-serif`,
    fontSize: `${fontSizePx}px`,
    fontWeight: String(st?.fontWeight || 600),
    letterSpacing: `${((st?.letterSpacing ?? 0) * 1.5 * s).toFixed(2)}px`,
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
  const s = playerScale.value;
  const bg = hexToRgba(st?.bgColor || '#0B0D12', st?.bgOpacity ?? 0.72);
  const blur = Math.max(0, Math.min(24, (st?.bgBlur ?? 2) * 1.5 * s));
  const padY = Math.max(2, Math.round((st?.bgPaddingY ?? 6) * 1.5 * s));
  const padX = Math.max(4, Math.round((st?.bgPaddingX ?? 14) * 1.5 * s));
  const radius = Math.max(1, Math.round((st?.bgRadius ?? 6) * 1.5 * s));
  return {
    ...base,
    backgroundColor: bg,
    borderRadius: `${radius}px`,
    padding: `${padY}px ${padX}px`,
    backdropFilter: blur > 0 ? `blur(${blur.toFixed(1)}px)` : undefined,
  };
});

const perLineBgStyle = computed(() => {
  const st = props.styleSpec;
  if (bgMode.value !== 'per-line') return undefined;
  const s = playerScale.value;
  const bg = hexToRgba(st?.bgColor || '#090B0E', st?.bgOpacity ?? 0.78);
  const padY = Math.max(1, Math.round((st?.bgPaddingY ?? 4) * 0.75 * s));
  const padX = Math.max(3, Math.round((st?.bgPaddingX ?? 10) * 1.5 * s));
  const radius = Math.max(1, Math.round((st?.bgRadius ?? 4) * 1.5 * s));
  return {
    backgroundColor: bg,
    borderRadius: `${radius}px`,
    padding: `${padY}px ${padX}px`,
    boxDecorationBreak: 'clone' as const,
  };
});

const speakerRowStyle = computed(() => {
  const fs = scaledFontSizePx.value;
  return {
    fontSize: `${Math.max(9, Math.round(fs * 0.58))}px`,
    marginBottom: `${Math.max(2, Math.round(fs * 0.14))}px`,
    gap: `${Math.max(4, Math.round(fs * 0.25))}px`,
  };
});

const speakerDotStyle = computed(() => {
  const size = Math.max(5, Math.round(scaledFontSizePx.value * 0.35));
  return {
    width: `${size}px`,
    height: `${size}px`,
    backgroundColor: character.value?.color_hex || '#F59E0B',
  };
});

const actorLabelStyle = computed(() => ({
  fontSize: `${Math.max(8, Math.round(scaledFontSizePx.value * 0.52))}px`,
}));

const primaryLines = computed(() => (props.cue?.text || '').split('\n'));
</script>

<template>
  <div
    v-if="visible && cue"
    class="pointer-events-none absolute inset-x-0 z-20 flex transition-[bottom,opacity] duration-200"
    :class="alignClass"
    :style="containerStyle"
  >
    <div :style="boxStyle">
      <div
        v-if="character && styleSpec?.showSpeakerName !== false"
        class="flex items-center font-bold tracking-wide"
        :style="speakerRowStyle"
        :class="
          styleSpec?.textAlign === 'left'
            ? 'justify-start'
            : styleSpec?.textAlign === 'right'
              ? 'justify-end'
              : 'justify-center'
        "
      >
        <span class="inline-block shrink-0 rounded-full" :style="speakerDotStyle" />
        <span
          :style="{
            color: styleSpec?.speakerColorFromTrack ? character.color_hex || '#F59E0B' : 'rgba(255,255,255,0.92)',
          }"
        >
          {{ character.name }}
        </span>
        <span v-if="actor" class="font-medium text-amber-300/90" :style="actorLabelStyle">({{ actor.name }})</span>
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
