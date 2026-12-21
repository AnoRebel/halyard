<script setup lang="ts">
// Settings' way to the full changelog (the modal is in ShellDialogs).
import { useI18n } from "#imports";
import { Button } from "@crystal-neuo/vue";
import { ScrollText } from "@lucide/vue";
import { useChangelogOpen } from "../composables/useChangelogOpen";

const { $t } = useI18n();
const open = useChangelogOpen();
</script>

<template>
  <Button variant="secondary" class="self-start" data-testid="open-changelog" @click="open = true">
    <ScrollText :size="16" :stroke-width="1.75" aria-hidden="true" />{{ $t("menu.changelog") }}
  </Button>
</template>
