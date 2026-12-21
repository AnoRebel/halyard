<script setup lang="ts">
// A halyard:// link the app was opened with. A link only shows what it asks
// for; nothing happens until the user confirms on the screen it opens. A
// pair link opens Pair a device with its ticket filled in.
import { Alert, Button, Card } from "@crystal-neuo/vue";
import { Events } from "@wailsio/runtime";
import { Service as Links } from "#bindings/links";
import type { Opened } from "#bindings/links";
import { usePairing } from "../composables/usePairing";

const opened = ref<Opened | null>(null);
const pairing = usePairing();
function pair(ticket: string) {
  pairing.show("use", ticket);
  opened.value = null;
}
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
      <p v-if="opened.link.kind !== 'pair'" class="text-sm text-muted">{{ $t("desktop.link.later") }}</p>
    </template>
    <div class="mt-2 flex flex-wrap gap-2">
      <Button v-if="opened.link?.kind === 'pair'" data-testid="link-pair" @click="pair(opened.link.ticket ?? '')">
        {{ $t("desktop.link.pairAction") }}
      </Button>
      <Button variant="secondary" data-testid="link-dismiss" @click="opened = null">
        {{ $t("desktop.link.dismiss") }}
      </Button>
    </div>
  </Card>
</template>
