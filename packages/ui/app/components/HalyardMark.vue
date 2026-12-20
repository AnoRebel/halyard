<script setup lang="ts">
// The sail a halyard hoists.
defineProps<{ size?: number }>();
</script>

<template>
  <svg :width="size ?? 32" :height="size ?? 32" viewBox="0 0 32 32" aria-hidden="true">
    <path d="M14 3 L14 24 L4 24 Z" fill="currentColor" />
    <path d="M17 6 L17 24 L28 24 Z" fill="currentColor" opacity="0.6" />
    <path d="M3 27 H29" stroke="currentColor" stroke-width="2" stroke-linecap="round" />
  </svg>
</template>
