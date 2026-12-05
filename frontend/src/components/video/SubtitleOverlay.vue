<script setup lang="ts">
import { computed } from 'vue';
import type { ActorDTO, CharacterDTO, CueDTO, SubtitleStyle } from '../../api/client';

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
  const off = props.styleSpec?.bottomOffset ?? 32;
  return `${Math.max(8, Math.min(180, Math.round(off * 0.45)))}px`;
});

const textStyle = computed(() => {
  const st = props.styleSpec;
  const fontSizePx = Math.max(13, Math.min(34, Math.round((st?.fontSize ?? 42) * 0.44)));
  const primaryColor =
    st?.textColorFromActor && actorColor.value ? actorColor.value : st?.textColor || '#FFFFFF';
  const outlineColor = st?.outlineColor || '#000000';
  const outlineW =
    st?.outlineEnabled !== false ? Math.max(0, Math.min(4, (st?.outlineWidth ?? 2.5) * 0.7)) : 0;
  const shadowColor =
    st?.shadowColorFromActor && actorColor.value ? actorColor.value : st?.shadowColor || '#000000';
  const shadowOffY = st?.shadowEnabled !== false ? Math.max(0, Math.min(6, st?.shadowOffsetY ?? 2)) : 0;
  const bgOpacity = Math.max(0, Math.min(1, st?.bgOpacity ?? 0.55));
  const bgEnabled = st ? st.bgMode !== 'none' : true;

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
  if (shadowOffY > 0) {
    shadows.push(`0 ${shadowOffY.toFixed(1)}px ${((st?.shadowBlur ?? 3) * 1.1).toFixed(1)}px ${shadowColor}`);
  }

  return {
    fontFamily: `'${st?.fontFamily || 'Manrope'}', system-ui, sans-serif`,
    fontSize: `${fontSizePx}px`,
    fontWeight: String(st?.fontWeight || 600),
    letterSpacing: `${st?.letterSpacing ?? 0}px`,
    lineHeight: String(st?.lineHeight ?? 1.25),
    maxWidth: `${st?.maxWidthPercent ?? 88}%`,
    color: primaryColor,
    textShadow: shadows.join(', '),
    backgroundColor: bgEnabled ? `rgba(10, 12, 16, ${bgOpacity})` : 'transparent',
    borderRadius: `${st?.bgRadius ?? 6}px`,
    padding: `${st?.bgPaddingY ?? 6}px ${st?.bgPaddingX ?? 14}px`,
  };
});
</script>

<template>
  <div
    v-if="visible && cue"
    class="pointer-events-none absolute inset-x-0 z-20 flex px-6"
    :class="alignClass"
    :style="{ bottom: containerBottom }"
  >
    <div
      class="backdrop-blur-[2px] transition-all duration-100"
      :style="textStyle"
    >
      <div
        v-if="character && styleSpec?.showSpeakerName !== false"
        class="mb-0.5 flex items-center gap-1.5 text-[11px] font-bold tracking-wide"
        :class="styleSpec?.textAlign === 'left' ? 'justify-start' : styleSpec?.textAlign === 'right' ? 'justify-end' : 'justify-center'"
      >
        <span
          class="inline-block h-2 w-2 rounded-full"
          :style="{ backgroundColor: character.color_hex || '#F59E0B' }"
        />
        <span
          :style="{ color: styleSpec?.speakerColorFromTrack ? character.color_hex || '#F59E0B' : 'rgba(255,255,255,0.92)' }"
        >
          {{ character.name }}
        </span>
        <span v-if="actor" class="text-[10px] font-medium text-amber-300/90">({{ actor.name }})</span>
      </div>
      <div class="whitespace-pre-line">{{ cue.text }}</div>
      <div
        v-if="showSecondary !== false && styleSpec?.showSecondaryLang !== false && cue.secondary_text"
        class="mt-0.5 text-[0.78em] font-normal text-zinc-200/85"
      >
        {{ cue.secondary_text }}
      </div>
    </div>
  </div>
</template>
