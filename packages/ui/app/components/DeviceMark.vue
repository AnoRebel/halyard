<script setup lang="ts">
// A device's two flags, derived from its ID: the same device looks the same
// in every list, on every device. Decorative; show the name next to it.
import { deviceFlags } from "../utils/flags";

const props = defineProps<{ id: string }>();
const flags = computed(() => deviceFlags(props.id));
</script>

<template>
  <span class="inline-flex items-center gap-0.5" data-testid="device-mark">
    <SignalFlag v-for="f in flags" :key="f" :flag="f" />
  </span>
</template>
