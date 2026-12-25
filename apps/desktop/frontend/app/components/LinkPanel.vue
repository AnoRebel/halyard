<script setup lang="ts">
// A halyard:// link the app was opened with. A link only shows what it asks
// for; nothing happens until the user confirms. A pair link asks in the Pair
// a device dialog, the others here; a receive link uses the code (through
// the link's server for this run when Halyard has none), and what the other
// device then sends waits in Receive to be accepted. A drop link downloads
// the drop into the receive folder, showing progress, then what arrived.
// Receive and drop links can run anonymously: on a throwaway identity, not
// this device's, with nothing kept about them afterwards.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from "vue";
import { useClipboard, useTimeoutFn } from "@vueuse/core";
import { useI18n } from "#imports";
import InfoTip from "@halyard/ui/app/components/InfoTip.vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { startTour } from "@halyard/ui/app/utils/tour";
import { Button, Card, Checkbox, Progress as ProgressBar } from "@crystal-neuo/vue";
import { formatBytes } from "@halyard/ui/app/utils/bytes";
import type { DropReceive } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/daemon/models";
import { Events } from "@wailsio/runtime";
import { Service as Links } from "#bindings/links";
import type { Opened } from "#bindings/links";
import { Service as Core } from "#bindings/core";
import { usePairing } from "../composables/usePairing";
import { useShellRequests } from "../composables/useShellRequests";
import { onAndroid } from "../utils/platform";

const opened = ref<Opened | null>(null);
const pairing = usePairing();
function take(o: Opened | null) {
  if (o?.link?.kind === "pair") pairing.show("use", o.link.ticket ?? "");
  else opened.value = o;
}
const { link: scanned } = useShellRequests();
const panel = useTemplateRef<{ $el: HTMLElement }>("panel");
watch(
  scanned,
  async (l) => {
    if (!l) return;
    scanned.value = undefined;
    opened.value = { link: l };
    await nextTick();
    panel.value?.$el.scrollIntoView?.({ block: "start" }); // the Scan button is further down the page
  },
  { immediate: true },
);
const busy = ref(false);
const failed = ref(""); // why the receive link didn't work
const otherServer = ref(false); // Halyard uses another server than the link's
const joined = ref(""); // the device whose code was used
const saved = ref(false); // the link's server is saved for next time
const drop = ref<DropReceive | null>(null); // a drop link being received
const anonymous = ref(false); // use a throwaway identity for this link
const { $t } = useI18n();
// Follows a drop being received until it is done.
const follow = useTimeoutFn(
  async () => {
    const d = drop.value;
    if (!d || d.done) return;
    drop.value = await Core.DropReceive(d.id);
    if (drop.value.error) failed.value = drop.value.error;
    if (!drop.value.done) follow.start();
  },
  300,
  { immediate: false },
);
// Stop a drop being received; the poll then sees it canceled.
const stopping = ref(false);
async function stopDrop() {
  const d = drop.value;
  if (!d || d.done) return;
  stopping.value = true;
  try {
    await Core.CancelDrop(d.id);
  } catch (e) {
    failed.value = message(e);
  } finally {
    stopping.value = false;
  }
}
const openFolder = (dir: string) => Core.OpenFolder(dir).catch((e) => (failed.value = message(e)));
watch(opened, async (o) => {
  failed.value = joined.value = "";
  otherServer.value = saved.value = anonymous.value = false;
  drop.value = null;
  follow.stop();
  // The first code or drop link explains the anonymous option, once.
  if (o?.link) {
    await nextTick();
    startTour("desktop-anonymous", (k, p) => String($t(k, p as Record<string, string>)));
  }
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
    const p = await Core.JoinCode(code, anonymous.value);
    joined.value = p.name || p.id.slice(0, 9);
  } catch (e) {
    failed.value = message(e);
  } finally {
    busy.value = false;
  }
}
async function receiveDrop(link: string) {
  failed.value = "";
  busy.value = true;
  try {
    drop.value = await Core.ReceiveDrop(link, anonymous.value);
    follow.start();
  } catch (e) {
    failed.value = message(e);
  } finally {
    busy.value = false;
  }
}
const { copy, copied } = useClipboard({ legacy: true });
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
  off = Events.On("halyard:link", (ev) => {
    take(ev.data as Opened);
    void Links.Pending(); // taken: don't show it again when this page is reopened
  });
  const o = await Links.Pending();
  if (o && !opened.value) take(o);
});
onBeforeUnmount(() => off?.());
</script>

<template>
  <Card v-if="opened" ref="panel" size="sm" data-testid="link-panel">
    <ErrorMessage v-if="opened.error" :title="String($t('desktop.link.error'))" :error="opened.error" data-testid="link-error" />
    <template v-else-if="opened.link">
      <p class="font-semibold" data-testid="link-ask">
        <template v-if="opened.link.kind === 'receive'">
          {{ $t("desktop.link.receive", { code: opened.link.code ?? "", host: host(opened.link.server) }) }}
        </template>
        <template v-else>{{ $t("desktop.link.drop", { host: host(opened.link.drop) }) }}</template>
      </p>
      <p v-if="opened.link.kind === 'drop' && !drop" class="m-0 text-sm text-muted">{{ $t("desktop.link.dropHint") }}</p>
      <div v-if="!joined && !drop" class="flex flex-col gap-2" data-tour="link-anonymous">
        <Checkbox
          :checked="anonymous"
          :disabled="busy"
          :label="String($t('desktop.link.anonymous'))"
          data-testid="link-anonymous"
          @update:checked="(on: boolean) => (anonymous = on)"
        />
        <div v-if="anonymous" class="m-0 text-sm text-muted" data-testid="link-anonymous-hint">
          {{ $t("desktop.link.anonymousHint") }}
          <InfoTip :about="String($t('desktop.link.anonymous'))" :text="String($t('desktop.link.anonymousTip'))" />
        </div>
      </div>
      <template v-if="drop && !drop.done">
        <ProgressBar
          :value="drop.total > 0 ? Math.round((drop.got / drop.total) * 100) : 0"
          :max="100"
          :label="String($t('desktop.link.downloading'))"
          data-testid="drop-progress"
        />
        <div class="flex items-center gap-3">
          <p class="m-0 text-sm text-muted tabular-nums">
            {{ drop.total > 0 ? `${formatBytes(drop.got)} / ${formatBytes(drop.total)}` : formatBytes(drop.got) }}
          </p>
          <Button variant="ghost" size="sm" class="ml-auto" :loading="stopping" :disabled="stopping" data-testid="drop-stop" @click="stopDrop">{{ $t("desktop.link.stop") }}</Button>
        </div>
      </template>
      <p v-if="drop?.canceled" class="m-0 text-sm" aria-live="polite" data-testid="drop-stopped">{{ $t("desktop.link.stopped") }}</p>
      <template v-if="drop?.done && !drop.error && !drop.canceled">
        <template v-if="drop.text">
          <p class="m-0 text-sm" data-testid="drop-text-label">{{ $t("desktop.link.dropText") }}</p>
          <pre class="m-0 max-h-40 overflow-auto whitespace-pre-wrap rounded p-2 text-sm" data-testid="drop-text">{{ drop.text.data }}</pre>
        </template>
        <div v-else aria-live="polite" data-testid="drop-done">
          <p class="m-0 text-sm">{{ $t("desktop.link.dropSaved", { dest: drop.dest }) }}</p>
          <ul class="m-0 pl-5 text-sm">
            <li v-for="p in drop.paths" :key="p">{{ p }}</li>
          </ul>
          <Button v-if="!onAndroid()" variant="secondary" size="sm" class="mt-2" data-testid="drop-open-folder" @click="openFolder(drop.dest)">{{ $t("desktop.link.openFolder") }}</Button>
        </div>
      </template>
      <p v-if="joined" class="m-0 text-sm" aria-live="polite" data-testid="link-joined">{{ $t("desktop.link.joined", { name: joined }) }}</p>
      <ErrorMessage v-if="failed" :error="failed" data-testid="link-failed" />
      <p v-if="saved" class="m-0 text-sm" aria-live="polite" data-testid="link-saved">
        {{ $t("desktop.link.serverSaved", { host: host(opened.link.server) }) }}
      </p>
    </template>
    <div class="mt-2 flex flex-wrap gap-2">
      <Button
        v-if="opened.link?.kind === 'receive' && !joined"
        :loading="busy"
        :disabled="busy"
        data-testid="link-receive"
        @click="receive(opened.link.code ?? '', opened.link.server ?? '')"
      >
        {{ $t(busy ? "desktop.link.receiving" : "desktop.link.receiveAction") }}
      </Button>
      <Button v-if="opened.link?.kind === 'drop' && (!drop || drop.canceled)" :loading="busy" :disabled="busy" data-testid="link-drop" @click="receiveDrop(opened.link.drop ?? '')">
        {{ $t("desktop.link.receiveAction") }}
      </Button>
      <Button v-if="drop?.done && drop.text" variant="secondary" data-testid="drop-copy" @click="copy(drop.text.data)">
        {{ $t(copied ? "desktop.link.copied" : "desktop.link.copy") }}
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
