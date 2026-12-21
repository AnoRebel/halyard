<script setup lang="ts">
// Folder sync pairs: add one (or join one the other device added), see how
// each last ran, sync now or preview, pause, remove. Hidden (with a note)
// when the core doesn't offer sync.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onMounted, ref, shallowRef } from "vue";
import { useI18n } from "#imports";
import { Alert, Badge, Button, Checkbox, Dialog, Input, Select } from "@crystal-neuo/vue";
import { FolderOpen } from "@lucide/vue";
import { formatBytes } from "@halyard/ui/app/utils/bytes";
import { Service as Core } from "#bindings/core";
import type { SyncInfo } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/daemon/models";
import type { PeerConnections } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";
import type { Result } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/foldersync/models";

const { $t } = useI18n();
const emit = defineEmits<{ ready: [] }>(); // shown and loaded: the page may start its tour
const POLICIES = ["keep-both", "newest", "prefer-local", "prefer-remote"];
const offered = ref<boolean | null>(null);
const pairs = shallowRef<SyncInfo[]>([]);
const peers = shallowRef<PeerConnections[]>([]);
const error = ref("");
const looking = ref(true); // finding paired devices takes a few seconds (discovery)
const busy = ref<string>(""); // the pair running, or "add"
const results = ref<Record<string, Result>>({}); // this session's runs and previews, by pair
const added = ref<SyncInfo | null>(null); // just added: tell the user to join it on the other device
const removing = ref<SyncInfo | null>(null);
// The add form.
const peer = ref("");
const folder = ref("");
const policy = ref("keep-both");
const join = ref("");

const peerOptions = computed(() => peers.value.map((p) => ({ value: p.id, label: p.name || p.id.slice(0, 9) })));
const policyOptions = computed(() => POLICIES.map((value) => ({ value, label: String($t(`desktop.sync.policy.${value}`)) })));
const fail = (e: unknown) => (error.value = e instanceof Error ? e.message : String(e));
const nameOf = (p: SyncInfo) => p.peer_name || p.peer.slice(0, 9);

async function load() {
  try {
    pairs.value = ((await Core.Syncs()) ?? []).filter((p): p is SyncInfo => !!p);
    error.value = "";
  } catch (e) {
    fail(e);
  }
}
onMounted(async () => {
  offered.value = ((await Core.Capabilities().catch(() => null)) ?? []).includes("sync");
  if (!offered.value) return;
  await load();
  peers.value = ((await Core.Peers(false, false).catch(() => null)) ?? []).filter((p): p is PeerConnections => !!p && p.paired);
  peer.value = peers.value[0]?.id ?? "";
  looking.value = false;
  emit("ready");
});

async function choose() {
  folder.value = (await Core.ChooseFolder(folder.value).catch(() => "")) || folder.value;
}
async function add() {
  if (!peer.value || !folder.value) return;
  busy.value = "add";
  try {
    const p = await Core.AddSync({ id: join.value.trim(), peer: peer.value, root: folder.value, policy: policy.value });
    added.value = join.value.trim() ? null : p;
    folder.value = join.value = "";
    await load();
  } catch (e) {
    fail(e);
  } finally {
    busy.value = "";
  }
}
async function run(p: SyncInfo, dryRun: boolean) {
  busy.value = p.id;
  try {
    const r = await Core.RunSync(p.id, dryRun);
    if (r) results.value = { ...results.value, [p.id]: r };
    error.value = "";
  } catch (e) {
    fail(e);
  } finally {
    busy.value = "";
    await load();
  }
}
async function setOn(p: SyncInfo, on: boolean) {
  try {
    await Core.EditSync(p.id, { enabled: on });
    await load();
  } catch (e) {
    fail(e);
  }
}
async function remove() {
  const p = removing.value;
  removing.value = null;
  if (!p) return;
  try {
    await Core.RemoveSync(p.id);
    await load();
  } catch (e) {
    fail(e);
  }
}

/** One line for a run: when, and how it went. */
function lastLine(r?: Result | null) {
  if (!r) return String($t("desktop.sync.never"));
  const at = new Date(r.at).toLocaleString([], { dateStyle: "medium", timeStyle: "short" });
  if (r.paused) return String($t("desktop.sync.waiting", { at }));
  if (r.error) return String($t("desktop.sync.failed", { at, error: r.error }));
  if (r.file_errors?.length) return String($t("desktop.sync.left", { at, n: r.file_errors.length }));
  return String($t("desktop.sync.ok", { at }));
}
const lists = (r: Result) =>
  (
    [
      ["pulled", r.pulled],
      ["pushed", r.pushed],
      ["deleted", r.deleted],
      ["removed", r.removed],
      ["resolved", r.resolved],
      ["fileErrors", r.file_errors],
    ] as const
  ).filter(([, l]) => (l?.length ?? 0) > 0) as [string, string[]][];
async function copy(text: string) {
  await navigator.clipboard?.writeText(text).catch(() => {});
}
</script>

<template>
  <p v-if="offered === false" class="m-0 text-sm text-muted" data-testid="sync-unavailable">{{ $t("desktop.sync.unavailable") }}</p>
  <div v-else-if="offered" class="flex flex-col gap-6" data-testid="sync-manager">
    <Alert v-if="error" variant="danger" role="alert">{{ error }}</Alert>

    <section class="flex flex-col gap-3" data-tour="sync-add" :aria-label="String($t('desktop.sync.addTitle'))">
      <h2 class="m-0 text-lg font-semibold">{{ $t("desktop.sync.addTitle") }}</h2>
      <p v-if="looking" class="m-0 text-sm text-muted" aria-busy="true" data-testid="sync-looking">{{ $t("desktop.sync.looking") }}</p>
      <p v-else-if="!peers.length" class="m-0 text-sm text-muted" data-testid="sync-no-peers">{{ $t("desktop.sync.noPeers") }}</p>
      <template v-else>
        <Select v-model="peer" :label="String($t('desktop.sync.device'))" :options="peerOptions" size="sm" data-testid="sync-peer" />
        <div class="flex items-center gap-2">
          <Button variant="secondary" size="sm" data-testid="sync-folder" @click="choose">
            <FolderOpen :size="14" :stroke-width="1.75" aria-hidden="true" />{{ $t("desktop.sync.chooseFolder") }}
          </Button>
          <span class="min-w-0 truncate text-sm" :title="folder">{{ folder || $t("desktop.sync.noFolder") }}</span>
        </div>
        <Select v-model="policy" :label="String($t('desktop.sync.policyLabel'))" :options="policyOptions" size="sm" data-testid="sync-policy" />
        <p class="m-0 text-xs text-muted">{{ $t(`desktop.sync.policyHint.${policy}`) }}</p>
        <Input v-model="join" size="sm" :label="String($t('desktop.sync.join'))" data-testid="sync-join" />
        <Button class="self-start" :disabled="!folder || !peer || busy === 'add'" data-testid="sync-add" @click="add">{{ $t("desktop.sync.add") }}</Button>
      </template>
      <Alert v-if="added" variant="info" data-testid="sync-added">
        {{ $t("desktop.sync.joinThere", { name: nameOf(added), id: added.id }) }}
        <Button variant="ghost" size="sm" data-testid="sync-copy-id" @click="copy(added.id)">{{ $t("desktop.sync.copyId") }}</Button>
      </Alert>
    </section>

    <section class="flex flex-col gap-3" data-tour="sync-list" :aria-label="String($t('desktop.sync.listTitle'))">
      <h2 class="m-0 text-lg font-semibold">{{ $t("desktop.sync.listTitle") }}</h2>
      <p v-if="!pairs.length" class="m-0 text-sm text-muted" data-testid="sync-empty">{{ $t("desktop.sync.empty") }}</p>
      <ul v-else class="m-0 flex list-none flex-col gap-3 p-0">
        <li v-for="p in pairs" :key="p.id" class="flex flex-col gap-2 rounded-lg border border-line p-3" :data-testid="`sync-${p.id}`">
          <div class="flex flex-wrap items-center gap-2">
            <span class="min-w-0 truncate font-medium" :title="p.root">{{ p.root }}</span>
            <span class="text-sm text-muted">{{ $t("desktop.sync.with", { name: nameOf(p) }) }}</span>
            <Badge v-if="p.last?.conflicts?.length" variant="warning" size="sm" class="ml-auto">{{ $t("desktop.sync.conflicts", { n: p.last.conflicts.length }) }}</Badge>
          </div>
          <span class="text-xs text-muted" :data-testid="`sync-last-${p.id}`">{{ lastLine(p.last) }}</span>
          <span class="text-xs text-muted">{{ $t(`desktop.sync.policy.${p.policy}`) }} · {{ p.id }}</span>
          <div class="flex flex-wrap items-center gap-2">
            <Checkbox :checked="p.enabled" :label="String($t('desktop.sync.on'))" :data-testid="`sync-on-${p.id}`" @update:checked="(v: boolean) => setOn(p, v)" />
            <Button size="sm" class="ml-auto" :disabled="!!busy" :data-testid="`sync-run-${p.id}`" @click="run(p, false)">{{ $t("desktop.sync.run") }}</Button>
            <Button variant="secondary" size="sm" :disabled="!!busy" :data-testid="`sync-preview-${p.id}`" @click="run(p, true)">{{ $t("desktop.sync.preview") }}</Button>
            <Button variant="ghost" size="sm" :data-testid="`sync-remove-${p.id}`" @click="removing = p">{{ $t("desktop.sync.remove") }}</Button>
          </div>
          <div v-if="results[p.id]" class="flex flex-col gap-1 text-sm" aria-live="polite" :data-testid="`sync-result-${p.id}`">
            <p v-if="!lists(results[p.id]!).length" class="m-0">{{ $t("desktop.sync.inSync") }}</p>
            <template v-for="[kind, paths] in lists(results[p.id]!)" :key="kind">
              <p class="m-0 font-medium">{{ $t(`desktop.sync.result.${results[p.id]!.dry_run ? "would" : "did"}.${kind}`, { n: paths.length }) }}</p>
              <ul class="m-0 list-none p-0 pl-3 text-xs text-muted">
                <li v-for="path in paths" :key="path">{{ path }}</li>
              </ul>
            </template>
            <p v-if="!results[p.id]!.dry_run && results[p.id]!.bytes" class="m-0 text-xs text-muted">{{ $t("desktop.sync.moved", { size: formatBytes(results[p.id]!.bytes) }) }}</p>
          </div>
        </li>
      </ul>
    </section>

    <Dialog
      :open="!!removing"
      variant="destructive"
      :title="String($t('desktop.sync.removeTitle'))"
      :description="String($t('desktop.sync.removeText'))"
      :confirm-label="String($t('desktop.sync.remove'))"
      :cancel-label="String($t('desktop.send.cancel'))"
      @update:open="(v: boolean) => !v && (removing = null)"
      @confirm="remove"
    />
  </div>
</template>
