<script setup lang="ts">
// Installed plugins: what each may do, whether it runs, why it stopped;
// install from a package folder, approve what a plugin asks for, turn it
// on or off, remove it. Hidden (with a note) when the core doesn't offer
// plugins, e.g. an older halyard daemon.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { onMounted, ref, shallowRef } from "vue";
import { useI18n } from "#imports";
import InfoTip from "@halyard/ui/app/components/InfoTip.vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { Badge, Button, Checkbox, Dialog } from "@crystal-neuo/vue";
import { FolderOpen } from "@lucide/vue";
import { Service as Core } from "#bindings/core";
import { chooseFolder } from "../composables/useFolder";
import type { Info } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/plugin/models";

const { $t } = useI18n();
const emit = defineEmits<{ ready: [] }>(); // shown and loaded: the page may start its tour
const offered = ref<boolean | null>(null);
const plugins = shallowRef<Info[]>([]);
const error = ref("");
const busy = ref(false);
const doing = ref(""); // the action running: its button spins
const approving = ref<Info | null>(null);
const removing = ref<Info | null>(null);

const fail = (e: unknown) => (error.value = e instanceof Error ? e.message : String(e));
async function load() {
  try {
    plugins.value = ((await Core.Plugins()) ?? []).filter((p): p is Info => !!p);
    error.value = "";
  } catch (e) {
    fail(e);
  }
}
onMounted(async () => {
  offered.value = ((await Core.Capabilities().catch(() => null)) ?? []).includes("plugins");
  if (!offered.value) return;
  await load();
  emit("ready");
});

// run does one change, then shows the list as it now is.
async function run(change: () => Promise<unknown>, key = "") {
  busy.value = true;
  doing.value = key;
  try {
    await change();
    await load();
  } catch (e) {
    fail(e);
  } finally {
    busy.value = false;
    doing.value = "";
  }
}
async function install() {
  const dir = await chooseFolder("");
  if (!dir) return;
  await run(async () => {
    const p = await Core.InstallPlugin(dir);
    if (p?.pending?.length) approving.value = p; // ask right away
  }, "install");
}
async function approve() {
  const p = approving.value;
  approving.value = null;
  if (p) await run(() => Core.ApprovePlugin(p.name), `approve:${p.name}`);
}
async function remove() {
  const p = removing.value;
  removing.value = null;
  if (p) await run(() => Core.RemovePlugin(p.name), `remove:${p.name}`);
}
const setOn = (p: Info, on: boolean) => run(() => Core.SetPlugin(p.name, on));

type State = "on" | "waiting" | "stopped" | "off";
const state = (p: Info): State => (p.enabled ? "on" : p.pending?.length ? "waiting" : p.error ? "stopped" : "off");
const variant = (s: State) => (s === "on" ? "success" : s === "stopped" ? "danger" : s === "waiting" ? "warning" : "neutral");

// What a capability lets the plugin do, in words (kind:arg, see core/pkg/plugin/caps.go).
function describe(cap: string) {
  const kinds = ["fs:read", "fs:write", "net:dial", "session:hook", "storage:namespace", "transport:scheme", "manifest:transform", "discovery:provide", "storage:backend", "auth:check"];
  const kind = kinds.find((k) => cap === k || cap.startsWith(k + ":"));
  if (!kind) return cap;
  const arg = cap.slice(kind.length + 1);
  if (kind === "session:hook" && ["*", "done", "failed"].includes(arg)) return String($t(`desktop.plugins.cap.session:hook-${arg === "*" ? "any" : arg}`));
  return String($t(`desktop.plugins.cap.${kind}`, { arg }));
}
// The update waiting for approval asks for these.
const asks = (p: Info) => p.pending ?? [];
</script>

<template>
  <p v-if="offered === false" class="m-0 text-sm text-muted" data-testid="plugins-unavailable">{{ $t("desktop.plugins.unavailable") }}</p>
  <div v-else-if="offered" class="flex flex-col gap-6" data-testid="plugin-manager">
    <ErrorMessage v-if="error" :error="error" />

    <section class="flex flex-col gap-3" data-tour="plugin-install" :aria-label="String($t('desktop.plugins.installTitle'))">
      <h3 class="m-0 text-lg font-semibold">{{ $t("desktop.plugins.installTitle") }}</h3>
      <div class="m-0 max-w-prose text-sm text-muted">
        {{ $t("desktop.plugins.installText") }}
        <InfoTip :about="String($t('desktop.plugins.installTitle'))" :text="String($t('desktop.plugins.installTip'))" />
      </div>
      <Button variant="secondary" size="sm" class="self-start" :loading="doing === 'install'" :disabled="busy" data-testid="plugin-install" @click="install">
        <FolderOpen :size="14" :stroke-width="1.75" aria-hidden="true" />{{ $t("desktop.plugins.install") }}
      </Button>
    </section>

    <section class="flex flex-col gap-3" data-tour="plugin-list" :aria-label="String($t('desktop.plugins.listTitle'))">
      <h3 class="m-0 text-lg font-semibold">{{ $t("desktop.plugins.listTitle") }}</h3>
      <p v-if="!plugins.length" class="m-0 text-sm text-muted" data-testid="plugins-empty">{{ $t("desktop.plugins.empty") }}</p>
      <ul v-else class="m-0 flex list-none flex-col gap-3 p-0">
        <li v-for="p in plugins" :key="p.name" class="flex flex-col gap-2 rounded-lg border border-line p-3" :data-testid="`plugin-${p.name}`">
          <div class="flex flex-wrap items-center gap-2">
            <span class="font-medium">{{ p.name }}</span>
            <span class="text-sm text-muted">{{ p.version }}</span>
            <Badge :variant="variant(state(p))" size="sm" class="ml-auto" :data-testid="`plugin-state-${p.name}`">{{ $t(`desktop.plugins.state.${state(p)}`) }}</Badge>
          </div>
          <p v-if="p.description" class="m-0 text-sm">{{ p.description }}</p>
          <span class="text-xs text-muted" :title="p.publisher">{{ $t("desktop.plugins.publisher", { fingerprint: p.fingerprint }) }}</span>
          <ErrorMessage v-if="p.error && !p.enabled" :error="p.error" :text="String($t('desktop.plugins.stopped'))" :data-testid="`plugin-error-${p.name}`" />
          <div v-if="p.approved?.length" class="flex flex-col gap-1">
            <span class="text-xs font-medium">{{ $t("desktop.plugins.allowed") }}</span>
            <ul class="m-0 flex list-disc flex-col gap-0.5 pl-5 text-sm">
              <li v-for="c in p.approved" :key="c" :title="c">{{ describe(c) }}</li>
            </ul>
          </div>
          <p v-if="p.staged" class="m-0 text-sm" :data-testid="`plugin-staged-${p.name}`">{{ $t("desktop.plugins.staged", { version: p.staged.version }) }}</p>
          <div class="flex flex-wrap items-center gap-3">
            <Button v-if="asks(p).length" size="sm" :loading="doing === `approve:${p.name}`" :disabled="busy" :data-testid="`plugin-approve-${p.name}`" @click="approving = p">{{ $t("desktop.plugins.review") }}</Button>
            <Checkbox
              v-else
              :checked="p.enabled"
              :disabled="busy"
              :label="String($t('desktop.plugins.on'))"
              :data-testid="`plugin-on-${p.name}`"
              @update:checked="(v: boolean) => setOn(p, v)"
            />
            <Button variant="ghost" size="sm" class="ml-auto" :loading="doing === `remove:${p.name}`" :disabled="busy" :data-testid="`plugin-remove-${p.name}`" @click="removing = p">{{ $t("desktop.plugins.remove") }}</Button>
          </div>
        </li>
      </ul>
    </section>

    <Dialog
      :open="!!approving"
      :title="String($t('desktop.plugins.approveTitle', { name: approving?.name ?? '' }))"
      :description="String($t('desktop.plugins.approveText'))"
      :confirm-label="String($t('desktop.plugins.approve'))"
      :cancel-label="String($t('desktop.send.cancel'))"
      @update:open="(v: boolean) => !v && (approving = null)"
      @confirm="approve"
    >
      <div v-if="approving" class="flex flex-col gap-2" data-testid="plugin-asks">
        <ul class="m-0 flex list-disc flex-col gap-1 pl-5 text-sm">
          <li v-for="c in asks(approving)" :key="c" :title="c">{{ describe(c) }}</li>
        </ul>
        <span class="flex items-center gap-1 text-xs text-muted">{{ $t("desktop.plugins.publisher", { fingerprint: approving.fingerprint }) }}<InfoTip :about="String($t('desktop.plugins.publisher', { fingerprint: approving.fingerprint }))" :text="String($t('desktop.plugins.publisherTip'))" /></span>
      </div>
    </Dialog>
    <Dialog
      :open="!!removing"
      variant="destructive"
      :title="String($t('desktop.plugins.removeTitle', { name: removing?.name ?? '' }))"
      :description="String($t('desktop.plugins.removeText'))"
      :confirm-label="String($t('desktop.plugins.remove'))"
      :cancel-label="String($t('desktop.send.cancel'))"
      @update:open="(v: boolean) => !v && (removing = null)"
      @confirm="remove"
    />
  </div>
</template>
