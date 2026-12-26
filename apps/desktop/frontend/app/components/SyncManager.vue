<script setup lang="ts">
// Folder sync pairs: add one (or join one the other device added), see how
// each last ran, sync now or preview, pause, remove. Hidden (with a note)
// when the core doesn't offer sync.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onMounted, ref, shallowRef } from "vue";
import { useClipboard, useIntervalFn } from "@vueuse/core";
import { useI18n } from "#imports";
import InfoTip from "@halyard/ui/app/components/InfoTip.vue";
import { useProblem } from "@halyard/ui/app/composables/useProblem";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { formatDateTime } from "@halyard/ui/app/utils/dates";
import { Alert, Badge, Button, Checkbox, Dialog, Input, Select } from "@crystal-neuo/vue";
import { FolderOpen } from "@lucide/vue";
import { useForm } from "@tanstack/vue-form";
import * as v from "valibot";
import { fieldError, submitWith } from "@halyard/ui/app/utils/forms";
import { useBusy } from "@halyard/ui/app/composables/useBusy";
import { formatBytes } from "@halyard/ui/app/utils/bytes";
import { Service as Core } from "#bindings/core";
import SyncChooser from "./SyncChooser.vue";
import { chooseFolder } from "../composables/useFolder";
import { onAndroid } from "../utils/platform";
import type { SyncInfo } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/daemon/models";
import type { PeerConnections } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";
import type { Result } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/foldersync/models";

const { $t } = useI18n();
const problem = useProblem();
const emit = defineEmits<{ ready: [] }>(); // shown and loaded: the page may start its tour
const POLICIES = ["keep-both", "newest", "prefer-local", "prefer-remote"] as const;
const offered = ref<boolean | null>(null);
const choosable = ref(false); // an older halyard daemon can't leave folders out
const choosing = shallowRef<SyncInfo | null>(null); // its "Choose what to sync"
const first = ref(false); // chosen before its first sync, which starts once saved
const pairs = shallowRef<SyncInfo[]>([]);
const peers = shallowRef<PeerConnections[]>([]);
const error = ref("");
const looking = ref(true); // finding paired devices takes a few seconds (discovery)
const results = ref<Record<string, Result>>({}); // this session's runs and previews, by pair
const added = ref<SyncInfo | null>(null); // just added: tell the user to join it on the other device
const removing = ref<SyncInfo | null>(null);
// The add form.

const peerOptions = computed(() => peers.value.map((p) => ({ value: p.id, label: p.name || p.id.slice(0, 9) })));
// The engine's rule for a pair ID (foldersync.validID); empty adds a new pair.
const JoinId = v.pipe(v.string(), v.trim(), v.check((id) => id === "" || /^[0-9a-z-]{1,64}$/.test(id), () => String($t("desktop.sync.badJoin"))));
const blank = { peer: "", folder: "", policy: "keep-both" as (typeof POLICIES)[number], join: "", pick: false };
const form = useForm({
  defaultValues: blank,
  onSubmit: async ({ value }) => {
    try {
      const id = value.join.trim();
      const pick = !!id && value.pick;
      const p = await Core.AddSync({ id, peer: value.peer, root: value.folder, policy: value.policy, ...(pick ? { paused: true } : {}) });
      added.value = id ? null : p;
      form.reset({ ...blank, peer: value.peer, policy: value.policy });
      await load();
      if (pick && p) await pickFirst(p);
    } catch (e) {
      fail(e);
    }
  },
});
const add = submitWith(form);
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
// Folders sync by themselves: keep "last synced" true while the page is open.
// An error on the page stays until the user's next step.
useIntervalFn(async () => {
  if (!offered.value || !pairs.value.length) return;
  const now = await Core.Syncs().catch(() => null);
  if (now) pairs.value = now.filter((p): p is SyncInfo => !!p);
}, 3000);
// A preview learns which folders the other device has; nothing is copied yet.
async function pickFirst(p: SyncInfo) {
  const r = await Core.RunSync(p.id, true);
  if (r?.error) throw new Error(r.error);
  first.value = true;
  choosing.value = p;
}
function chooseIn(p: SyncInfo) {
  first.value = false;
  choosing.value = p;
}
onMounted(async () => {
  const caps = (await Core.Capabilities().catch(() => null)) ?? [];
  offered.value = caps.includes("sync");
  choosable.value = caps.includes("sync-folders");
  if (!offered.value) return;
  await load();
  peers.value = ((await Core.Peers(false, false).catch(() => null)) ?? []).filter((p): p is PeerConnections => !!p && p.paired);
  form.reset({ ...blank, peer: peers.value[0]?.id ?? "" });
  looking.value = false;
  emit("ready");
});

// The action running now ("run:ID", "preview:ID", …): its control shows a spinner, the others wait.
const { busy, run: act } = useBusy();
async function choose() {
  await act("choose", async () => {
    const cur = form.getFieldValue("folder");
    form.setFieldValue("folder", (await chooseFolder(cur)) || cur);
  });
}
async function run(p: SyncInfo, dryRun: boolean) {
  await act(`${dryRun ? "preview" : "run"}:${p.id}`, async () => {
    try {
      const r = await Core.RunSync(p.id, dryRun);
      if (r) results.value = { ...results.value, [p.id]: r };
      error.value = "";
    } catch (e) {
      fail(e);
    } finally {
      await load();
    }
  });
}
async function setOn(p: SyncInfo, on: boolean) {
  await act(`on:${p.id}`, async () => {
    try {
      await Core.EditSync(p.id, { enabled: on });
      await load();
    } catch (e) {
      fail(e);
    }
  });
}
async function remove() {
  const p = removing.value;
  removing.value = null;
  if (!p) return;
  await act(`remove:${p.id}`, async () => {
    try {
      await Core.RemoveSync(p.id);
      await load();
    } catch (e) {
      fail(e);
    }
  });
}

/** One line for a run: when, and how it went. */
function lastLine(r?: Result | null) {
  if (!r) return String($t("desktop.sync.never"));
  const at = formatDateTime(r.at);
  if (r.paused) return String($t("desktop.sync.waiting", { at }));
  if (r.error) return String($t("desktop.sync.failed", { at, error: problem(r.error) }));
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
const { copy } = useClipboard({ legacy: true });
</script>

<template>
  <p v-if="offered === false" class="m-0 text-sm text-muted" data-testid="sync-unavailable">{{ $t("desktop.sync.unavailable") }}</p>
  <div v-else-if="offered" class="flex flex-col gap-6" data-testid="sync-manager">
    <p v-if="onAndroid()" class="m-0 text-sm text-muted" data-testid="sync-phone">{{ $t("desktop.sync.phone") }}</p>
    <ErrorMessage v-if="error" :error="error" />

    <section class="flex flex-col gap-3" data-tour="sync-add" :aria-label="String($t('desktop.sync.addTitle'))">
      <h3 class="m-0 text-lg font-semibold">{{ $t("desktop.sync.addTitle") }}</h3>
      <p v-if="looking" class="m-0 text-sm text-muted" aria-busy="true" data-testid="sync-looking">{{ $t("desktop.sync.looking") }}</p>
      <p v-else-if="!peers.length" class="m-0 text-sm text-muted" data-testid="sync-no-peers">{{ $t("desktop.sync.noPeers") }}</p>
      <form v-else class="flex flex-col gap-3" novalidate data-testid="sync-form" @submit="add">
        <form.Field v-slot="{ field }" name="peer">
          <Select :model-value="field.state.value" :label="String($t('desktop.sync.device'))" :options="peerOptions" size="sm" data-testid="sync-peer" @update:model-value="field.handleChange" />
        </form.Field>
        <form.Field v-slot="{ field }" name="folder">
          <div class="flex items-center gap-2">
            <Button type="button" variant="secondary" size="sm" :loading="busy === 'choose'" :disabled="!!busy" data-testid="sync-folder" @click="choose">
              <FolderOpen :size="14" :stroke-width="1.75" aria-hidden="true" />{{ $t("desktop.sync.chooseFolder") }}
            </Button>
            <span class="min-w-0 truncate text-sm" :title="field.state.value">{{ field.state.value || $t("desktop.sync.noFolder") }}</span>
          </div>
        </form.Field>
        <form.Field v-slot="{ field }" name="policy">
          <Select :model-value="field.state.value" :label="String($t('desktop.sync.policyLabel'))" :options="policyOptions" size="sm" data-testid="sync-policy" @update:model-value="(x: string) => v.is(v.picklist(POLICIES), x) && field.handleChange(x)" />
          <p class="m-0 text-xs text-muted">{{ $t(`desktop.sync.policyHint.${field.state.value}`) }}</p>
        </form.Field>
        <form.Field v-slot="{ field }" name="join" :validators="{ onChange: JoinId }">
          <div class="flex items-end gap-1">
            <Input
            class="flex-1"
            :model-value="field.state.value"
            size="sm"
            :label="String($t('desktop.sync.join'))"
            :error="fieldError(field.state.meta)"
            data-testid="sync-join"
            @update:model-value="field.handleChange"
            @blur="field.handleBlur"
          />
            <InfoTip :about="String($t('desktop.sync.join'))" :text="String($t('desktop.sync.joinTip'))" />
          </div>
        </form.Field>
        <form.Subscribe v-if="choosable" v-slot="{ values }">
          <form.Field v-if="values.join.trim()" v-slot="{ field }" name="pick">
            <Checkbox :checked="field.state.value" :label="String($t('desktop.sync.choose.first'))" data-testid="sync-pick" @update:checked="field.handleChange" />
          </form.Field>
        </form.Subscribe>
        <form.Subscribe v-slot="{ canSubmit, isSubmitting, values }">
          <Button class="self-start" type="submit" :loading="isSubmitting" :disabled="!canSubmit || !!busy || !values.folder || !values.peer" data-testid="sync-add">{{ $t("desktop.sync.add") }}</Button>
        </form.Subscribe>
      </form>
      <Alert v-if="added" variant="info" data-testid="sync-added">
        {{ $t("desktop.sync.joinThere", { name: nameOf(added), id: added.id }) }}
        <Button variant="ghost" size="sm" data-testid="sync-copy-id" @click="copy(added.id)">{{ $t("desktop.sync.copyId") }}</Button>
      </Alert>
    </section>

    <section class="flex flex-col gap-3" data-tour="sync-list" :aria-label="String($t('desktop.sync.listTitle'))">
      <h3 class="m-0 text-lg font-semibold">{{ $t("desktop.sync.listTitle") }}</h3>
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
          <span v-if="p.skip?.length" class="text-xs text-muted" :data-testid="`sync-skip-${p.id}`" :title="p.skip.join(', ')">{{ $t("desktop.sync.choose.some", { n: p.skip.length }) }}</span>
          <div class="flex flex-wrap items-center gap-2">
            <Checkbox :checked="p.enabled" :disabled="!!busy" :label="String($t('desktop.sync.on'))" :data-testid="`sync-on-${p.id}`" @update:checked="(v: boolean) => setOn(p, v)" />
            <Button size="sm" class="sm:ml-auto" :loading="busy === `run:${p.id}`" :disabled="!!busy" :data-testid="`sync-run-${p.id}`" @click="run(p, false)">{{ $t("desktop.sync.run") }}</Button>
            <Button v-if="choosable" variant="secondary" size="sm" :disabled="!!busy" :data-testid="`sync-choose-${p.id}`" data-tour="sync-choose" @click="chooseIn(p)">{{ $t("desktop.sync.choose.title") }}</Button>
            <Button variant="secondary" size="sm" :loading="busy === `preview:${p.id}`" :disabled="!!busy" :data-testid="`sync-preview-${p.id}`" @click="run(p, true)">{{ $t("desktop.sync.preview") }}</Button>
            <Button variant="ghost" size="sm" :loading="busy === `remove:${p.id}`" :disabled="!!busy" :data-testid="`sync-remove-${p.id}`" @click="removing = p">{{ $t("desktop.sync.remove") }}</Button>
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

    <SyncChooser :pair="choosing" :start="first" @close="choosing = null" @saved="load" />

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
