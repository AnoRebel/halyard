<script setup lang="ts">
// A halyard:// link the app was opened with. A link only shows what it asks
// for; nothing happens until the user confirms here. A pair link opens Pair
// a device with its ticket filled in; a receive link uses the code (through
// the link's server for this run when Halyard has none), and what the other
// device then sends waits in Receive to be accepted.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import { Alert, Button, Card } from "@crystal-neuo/vue";
import { Events } from "@wailsio/runtime";
import { Service as Links } from "#bindings/links";
import type { Opened } from "#bindings/links";
import { Service as Core } from "#bindings/core";
import { usePairing } from "../composables/usePairing";

const opened = ref<Opened | null>(null);
const pairing = usePairing();
function pair(ticket: string) {
  pairing.show("use", ticket);
  opened.value = null;
}
const busy = ref(false);
const failed = ref(""); // why the receive link didn't work
const otherServer = ref(false); // Halyard uses another server than the link's
const joined = ref(""); // the device whose code was used
const saved = ref(false); // the link's server is saved for next time
watch(opened, () => {
  failed.value = joined.value = "";
  otherServer.value = saved.value = false;
});
const message = (e: unknown) => (e instanceof Error ? e.message : String(e));
async function receive(code: string, server: string) {
  busy.value = true;
  failed.value = "";
  try {
    try {
      await Core.UseLinkServer(server);
    } catch (e) {
      otherServer.value = message(e).startsWith("this link is for");
      throw e;
    }
    const p = await Core.JoinCode(code);
    joined.value = p.name || p.id.slice(0, 9);
  } catch (e) {
    failed.value = message(e);
  } finally {
    busy.value = false;
  }
}
async function useFromNow(server: string) {
  busy.value = true;
  try {
    await Core.UseLinkServerFromNow(server);
    saved.value = true;
  } catch (e) {
    failed.value = message(e);
  } finally {
    busy.value = false;
  }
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
      <p v-if="opened.link.kind === 'drop'" class="text-sm text-muted">{{ $t("desktop.link.later") }}</p>
      <p v-if="joined" class="m-0 text-sm" aria-live="polite" data-testid="link-joined">{{ $t("desktop.link.joined", { name: joined }) }}</p>
      <Alert v-if="failed" variant="danger" live data-testid="link-failed">{{ failed }}</Alert>
      <p v-if="saved" class="m-0 text-sm" aria-live="polite" data-testid="link-saved">
        {{ $t("desktop.link.serverSaved", { host: host(opened.link.server) }) }}
      </p>
    </template>
    <div class="mt-2 flex flex-wrap gap-2">
      <Button v-if="opened.link?.kind === 'pair'" data-testid="link-pair" @click="pair(opened.link.ticket ?? '')">
        {{ $t("desktop.link.pairAction") }}
      </Button>
      <Button
        v-if="opened.link?.kind === 'receive' && !joined"
        :disabled="busy"
        data-testid="link-receive"
        @click="receive(opened.link.code ?? '', opened.link.server ?? '')"
      >
        {{ $t(busy ? "desktop.link.receiving" : "desktop.link.receiveAction") }}
      </Button>
      <Button
        v-if="otherServer && !saved"
        variant="secondary"
        :disabled="busy"
        data-testid="link-use-server"
        @click="useFromNow(opened.link?.server ?? '')"
      >
        {{ $t("desktop.link.useServer", { host: host(opened.link?.server) }) }}
      </Button>
      <Button variant="secondary" data-testid="link-dismiss" @click="opened = null">
        {{ $t("desktop.link.dismiss") }}
      </Button>
    </div>
  </Card>
</template>
