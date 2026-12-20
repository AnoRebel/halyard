<script setup lang="ts">
// A halyard:// link the app was opened with. A link only shows what it asks
// for; nothing happens until the user confirms on the screen it opens (the
// pairing, receive and drop screens come with the transfer screens).
import { Alert, Button, Card } from "@crystal-neuo/vue";
import { Events } from "@wailsio/runtime";
import { Service as Links } from "#bindings/links";
import type { Opened } from "#bindings/links";

const opened = ref<Opened | null>(null);
const host = (u?: string) => {
  try {
    return new URL(u ?? "").host;
  } catch {
    return "";
  }
};

let off: (() => void) | undefined;
onMounted(async () => {
  off = Events.On("halyard:link", (ev) => (opened.value = ev.data as Opened));
  opened.value ??= await Links.Pending();
});
onBeforeUnmount(() => off?.());
</script>

<template>
  <Card v-if="opened" size="sm" data-testid="link-panel">
    <Alert v-if="opened.error" variant="danger" live data-testid="link-error">
      {{ $t("desktop.link.error", { error: opened.error }) }}
    </Alert>
    <template v-else-if="opened.link">
      <p class="font-semibold" data-testid="link-ask">
        <template v-if="opened.link.kind === 'pair'">{{ $t("desktop.link.pair") }}</template>
        <template v-else-if="opened.link.kind === 'receive'">
          {{ $t("desktop.link.receive", { code: opened.link.code ?? "", host: host(opened.link.server) }) }}
        </template>
        <template v-else>{{ $t("desktop.link.drop", { host: host(opened.link.drop) }) }}</template>
      </p>
      <p class="text-sm text-muted">{{ $t("desktop.link.later") }}</p>
    </template>
    <Button variant="secondary" class="mt-2 self-start" data-testid="link-dismiss" @click="opened = null">
      {{ $t("desktop.link.dismiss") }}
    </Button>
  </Card>
</template>
