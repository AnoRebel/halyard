<script setup lang="ts">
// Folders this device lets paired devices reach: who, which folder, read or
// read-write, until when; add, change and revoke. Hidden (with a note) when
// the core doesn't offer grants, e.g. an older halyard daemon.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onMounted, ref, shallowRef } from "vue";
import { useI18n } from "#imports";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { after, formatDateTime } from "@halyard/ui/app/utils/dates";
import { Badge, Button, Checkbox, Dialog, Select } from "@crystal-neuo/vue";
import { FolderOpen } from "@lucide/vue";
import { useForm } from "@tanstack/vue-form";
import * as v from "valibot";
import { submitWith } from "@halyard/ui/app/utils/forms";
import { useBusy } from "@halyard/ui/app/composables/useBusy";
import { Service as Core } from "#bindings/core";
import { chooseFolder } from "../composables/useFolder";
import { onAndroid } from "../utils/platform";
import type { GrantInfo } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/daemon/models";
import type { PeerConnections } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

const { $t } = useI18n();
const emit = defineEmits<{ ready: [] }>(); // shown and loaded: the page may start its tour
const offered = ref<boolean | null>(null);
const grants = shallowRef<GrantInfo[]>([]);
const peers = shallowRef<PeerConnections[]>([]);
const error = ref("");
const looking = ref(true); // finding paired devices takes a few seconds (discovery)
const revoking = ref<GrantInfo | null>(null);

const DURATIONS: Record<string, number> = { hour: 3600e3, day: 86400e3, week: 7 * 86400e3 };
const LASTS = ["never", "hour", "day", "week"] as const;
const AddGrant = v.object({ peer: v.pipe(v.string(), v.minLength(1)), folder: v.pipe(v.string(), v.minLength(1)), write: v.boolean(), lasts: v.picklist(LASTS) });
const blank = { peer: "", folder: "", write: false, lasts: "never" as (typeof LASTS)[number] };
const form = useForm({
  defaultValues: blank,
  validators: { onChange: AddGrant },
  onSubmit: async ({ value }) => {
    try {
      await Core.AddGrant({ peer: value.peer, root: value.folder, write: value.write, expires: until(value.lasts) });
      form.reset({ ...blank, peer: value.peer });
      await load();
    } catch (e) {
      fail(e);
    }
  },
});
const add = submitWith(form);
const expiryOptions = computed(() => LASTS.map((value) => ({ value, label: String($t(`desktop.grants.for.${value}`)) })));
const peerOptions = computed(() => peers.value.map((p) => ({ value: p.id, label: p.name || p.id.slice(0, 9) })));
const until = (d: string) => (DURATIONS[d] ? after(DURATIONS[d]!).toISOString() : null);

const fail = (e: unknown) => (error.value = e instanceof Error ? e.message : String(e));
async function load() {
  try {
    grants.value = ((await Core.Grants()) ?? []).filter((g): g is GrantInfo => !!g && !g.code);
    error.value = "";
  } catch (e) {
    fail(e);
  }
}
onMounted(async () => {
  offered.value = ((await Core.Capabilities().catch(() => null)) ?? []).includes("grants");
  if (!offered.value) return;
  await load();
  peers.value = ((await Core.Peers(false, false).catch(() => null)) ?? []).filter((p): p is PeerConnections => !!p && p.paired);
  form.reset({ ...blank, peer: peers.value[0]?.id ?? "" });
  looking.value = false;
  emit("ready");
});

// The action running now: its control shows a spinner, the others wait.
const { busy, run } = useBusy();
async function choose() {
  await run("choose", async () => {
    const cur = form.getFieldValue("folder");
    form.setFieldValue("folder", (await chooseFolder(cur)) || cur);
  });
}
async function setWrite(g: GrantInfo, w: boolean) {
  await run(`write:${g.id}`, async () => {
    try {
      await Core.EditGrant(g.id, w, g.expires ?? null);
      await load();
    } catch (e) {
      fail(e);
    }
  });
}
async function revoke() {
  const g = revoking.value;
  revoking.value = null;
  if (!g) return;
  await run(`revoke:${g.id}`, async () => {
    try {
      await Core.RevokeGrant(g.id);
      await load();
    } catch (e) {
      fail(e);
    }
  });
}
const variant = (state: string) => (state === "active" ? "success" : state === "revoked" ? "danger" : "neutral");
const when = (iso?: string | null) => formatDateTime(iso);
</script>

<template>
  <p v-if="offered === false" class="m-0 text-sm text-muted" data-testid="grants-unavailable">{{ $t("desktop.grants.unavailable") }}</p>
  <div v-else-if="offered" class="flex flex-col gap-6" data-testid="grant-manager">
    <p v-if="onAndroid()" class="m-0 text-sm text-muted" data-testid="grants-phone">{{ $t("desktop.grants.phone") }}</p>
    <ErrorMessage v-if="error" :error="error" />

    <section class="flex flex-col gap-3" data-tour="grant-add" :aria-label="String($t('desktop.grants.addTitle'))">
      <h3 class="m-0 text-lg font-semibold">{{ $t("desktop.grants.addTitle") }}</h3>
      <p v-if="looking" class="m-0 text-sm text-muted" aria-busy="true" data-testid="grants-looking">{{ $t("desktop.grants.looking") }}</p>
      <p v-else-if="!peers.length" class="m-0 text-sm text-muted" data-testid="grants-no-peers">{{ $t("desktop.grants.noPeers") }}</p>
      <form v-else class="flex flex-col gap-3" novalidate data-testid="grant-form" @submit="add">
        <form.Field v-slot="{ field }" name="peer">
          <Select :model-value="field.state.value" :label="String($t('desktop.grants.device'))" :options="peerOptions" size="sm" data-testid="grant-peer" @update:model-value="field.handleChange" />
        </form.Field>
        <form.Field v-slot="{ field }" name="folder">
          <div class="flex items-center gap-2">
            <Button type="button" variant="secondary" size="sm" :loading="busy === 'choose'" :disabled="!!busy" data-testid="grant-folder" @click="choose">
              <FolderOpen :size="14" :stroke-width="1.75" aria-hidden="true" />{{ $t("desktop.grants.chooseFolder") }}
            </Button>
            <span class="min-w-0 truncate text-sm" :title="field.state.value">{{ field.state.value || $t("desktop.grants.noFolder") }}</span>
          </div>
        </form.Field>
        <form.Field v-slot="{ field }" name="write">
          <Checkbox :checked="field.state.value" :label="String($t('desktop.grants.write'))" data-testid="grant-write" @update:checked="field.handleChange" />
        </form.Field>
        <form.Field v-slot="{ field }" name="lasts">
          <Select :model-value="field.state.value" :label="String($t('desktop.grants.lasts'))" :options="expiryOptions" size="sm" data-testid="grant-lasts" @update:model-value="(x: string) => v.is(v.picklist(LASTS), x) && field.handleChange(x)" />
        </form.Field>
        <form.Subscribe v-slot="{ canSubmit, isSubmitting, values }">
          <Button class="self-start" type="submit" :loading="isSubmitting" :disabled="!canSubmit || !!busy || !values.folder || !values.peer" data-testid="grant-add">{{ $t("desktop.grants.add") }}</Button>
        </form.Subscribe>
      </form>
    </section>

    <section class="flex flex-col gap-3" data-tour="grant-list" :aria-label="String($t('desktop.grants.listTitle'))">
      <h3 class="m-0 text-lg font-semibold">{{ $t("desktop.grants.listTitle") }}</h3>
      <p v-if="!grants.length" class="m-0 text-sm text-muted" data-testid="grants-empty">{{ $t("desktop.grants.empty") }}</p>
      <ul v-else class="m-0 flex list-none flex-col gap-3 p-0">
        <li v-for="g in grants" :key="g.id" class="flex flex-col gap-2 rounded-lg border border-line p-3" :data-testid="`grant-${g.id}`">
          <div class="flex flex-wrap items-center gap-2">
            <span class="font-medium" :title="g.root">{{ g.name }}</span>
            <span class="text-sm text-muted">{{ $t("desktop.grants.to", { name: g.peer_name || (g.peer ?? "").slice(0, 9) }) }}</span>
            <Badge :variant="variant(g.state)" size="sm" class="ml-auto" :data-testid="`grant-state-${g.id}`">{{ $t(`desktop.grants.state.${g.state}`) }}</Badge>
          </div>
          <span class="truncate text-xs text-muted" :title="g.root">{{ g.root }}</span>
          <span v-if="g.expires && g.state === 'active'" class="text-xs text-muted">{{ $t("desktop.grants.until", { time: when(g.expires) }) }}</span>
          <div v-if="g.state === 'active'" class="flex flex-wrap items-center gap-3">
            <Checkbox :checked="!!g.write" :disabled="!!busy" :label="String($t('desktop.grants.write'))" :data-testid="`grant-write-${g.id}`" @update:checked="(v: boolean) => setWrite(g, v)" />
            <Button variant="ghost" size="sm" class="ml-auto" :loading="busy === `revoke:${g.id}`" :disabled="!!busy" :data-testid="`grant-revoke-${g.id}`" @click="revoking = g">{{ $t("desktop.grants.revoke") }}</Button>
          </div>
        </li>
      </ul>
    </section>

    <Dialog
      :open="!!revoking"
      variant="destructive"
      :title="String($t('desktop.grants.revokeTitle', { name: revoking?.name ?? '' }))"
      :description="String($t('desktop.grants.revokeText'))"
      :confirm-label="String($t('desktop.grants.revoke'))"
      :cancel-label="String($t('desktop.send.cancel'))"
      @update:open="(v: boolean) => !v && (revoking = null)"
      @confirm="revoke"
    />
  </div>
</template>
