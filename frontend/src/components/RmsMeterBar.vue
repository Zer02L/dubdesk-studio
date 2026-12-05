<script setup lang="ts">
import { useRoomStore } from '../stores/room';

const roomStore = useRoomStore();
</script>

<template>
  <div class="h-2 w-full overflow-hidden rounded bg-canvas">
    <div
      class="h-full w-full origin-left bg-ready will-change-transform"
      :style="{ transform: `scaleX(${Math.min(1, Math.max(0, roomStore.recorderDiag.rms * 4))})` }"
    />
  </div>
</template>
