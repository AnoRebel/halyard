<script setup lang="ts">
onMounted(() => useTour()("receive"));
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-xl flex-col gap-6 p-6">
    <NuxtLink to="/" class="flex items-center gap-2 text-sail-text no-underline!"><HalyardMark :size="28" /><span class="font-semibold">{{ $t("app.name") }}</span></NuxtLink>
    <h1 class="text-2xl font-semibold">{{ $t("receive.title") }}</h1>
    <ReceivePanel />
    <ServerNotice />
  </main>
</template>
