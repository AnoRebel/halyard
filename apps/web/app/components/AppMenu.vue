<script setup lang="ts">
// The menu on every page: the changelog, the documentation, and this build's version.
import { DropdownMenuContent, DropdownMenuItem, DropdownMenuPortal, DropdownMenuRoot, DropdownMenuSeparator, DropdownMenuTrigger } from "reka-ui";

const { $t } = useI18n();
const changelogOpen = ref(false);
const changelog = useChangelog();
const version = useBuildVersion();
const trigger = useTemplateRef<{ $el: HTMLElement }>("trigger");
</script>

<template>
  <div>
    <DropdownMenuRoot>
      <DropdownMenuTrigger ref="trigger" class="rounded border px-3 py-1 text-sm" data-testid="app-menu">{{ $t("menu.open") }}</DropdownMenuTrigger>
      <DropdownMenuPortal>
        <DropdownMenuContent align="end" class="z-50 flex min-w-44 flex-col rounded border bg-white p-1 text-sm text-black shadow dark:bg-neutral-900 dark:text-white">
          <DropdownMenuItem class="cursor-pointer rounded px-2 py-1 data-[highlighted]:bg-neutral-200 dark:data-[highlighted]:bg-neutral-700" data-testid="menu-changelog" @select="changelogOpen = true">
            {{ $t("menu.changelog") }}
          </DropdownMenuItem>
          <DropdownMenuItem as-child>
            <NuxtLink to="/help" class="rounded px-2 py-1 data-[highlighted]:bg-neutral-200 dark:data-[highlighted]:bg-neutral-700" data-testid="menu-help">{{ $t("menu.help") }}</NuxtLink>
          </DropdownMenuItem>
          <DropdownMenuItem as-child>
            <a href="/docs/" class="rounded px-2 py-1 data-[highlighted]:bg-neutral-200 dark:data-[highlighted]:bg-neutral-700">{{ $t("menu.docs") }}</a>
          </DropdownMenuItem>
          <DropdownMenuSeparator class="my-1 h-px bg-neutral-300" />
          <p class="px-2 py-1 text-xs opacity-75" data-testid="app-version">{{ $t("menu.version", { version }) }}</p>
        </DropdownMenuContent>
      </DropdownMenuPortal>
    </DropdownMenuRoot>
    <ChangelogModal v-model:open="changelogOpen" :changelog="changelog" mode="full" :return-focus="trigger?.$el" />
  </div>
</template>
