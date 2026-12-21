<script setup lang="ts">
import { ArrowLeft } from "@lucide/vue";
import { Button } from "@crystal-neuo/vue";
import { NuxtLink } from "#components";

const tour = useTour();
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-3xl flex-col gap-6 p-6">
    <Button href="/" :link-as="NuxtLink" variant="ghost" size="sm" class="self-start" data-testid="back-home">
      <ArrowLeft :size="16" :stroke-width="1.75" aria-hidden="true" />{{ $t("workspace.back") }}
    </Button>
    <h1 class="m-0 text-2xl font-semibold">{{ $t("desktop.plugins.title") }}</h1>
    <PluginManager @ready="tour('desktop-plugins')" />
    <ShellDialogs />
  </main>
</template>
