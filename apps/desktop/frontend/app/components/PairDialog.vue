<script setup lang="ts">
// Pair a device: show this device's one-time link and wait for the other
// device to use it, or use a link (or ticket) from the other device.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { useI18n } from "#imports";
import InfoTip from "@halyard/ui/app/components/InfoTip.vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { formatTime } from "@halyard/ui/app/utils/dates";
import QrCode from "@halyard/ui/app/components/QrCode.vue";
import { Button, Input, Modal, SegmentedControl, Textarea } from "@crystal-neuo/vue";
import { CancelError, Clipboard } from "@wailsio/runtime";
import { useForm } from "@tanstack/vue-form";
import * as v from "valibot";
import { holdTours } from "@halyard/ui/app/utils/tour";
import { fieldError, submitWith } from "@halyard/ui/app/utils/forms";
import { Service as Core } from "#bindings/core";
import { usePairing } from "../composables/usePairing";
import ScanButton from "./ScanButton.vue";

const { $t } = useI18n();
const { open, mode, ticket, paired } = usePairing();
const name = ref("");
const link = ref("");
const until = ref("");
const busy = ref(false);
const error = ref("");
const done = ref(""); // the paired device's name
const copied = ref(false);
let waiting: { cancel(): void } | null = null;
const modes = computed(() => [
  { value: "show", label: String($t("desktop.pair.show")) },
  { value: "use", label: String($t("desktop.pair.use")) },
]);
const short = (id: string) => id.slice(0, 9);
const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

// What the engine takes (pairing.ParseTicket): a halyard1: ticket, or a halyard://pair link carrying one.
function isTicket(raw: string): boolean {
  let s = raw.trim();
  try {
    const u = new URL(s);
    if (u.protocol === "halyard:" && u.host === "pair") s = u.searchParams.get("t") ?? "";
  } catch {
    /* not a link */
  }
  return /^halyard1:[A-Za-z0-9_-]+$/.test(s);
}
const Ticket = v.pipe(v.string(), v.check(isTicket, () => String($t("desktop.pair.badTicket"))));
const join = useForm({
  defaultValues: { ticket: ticket.value, name: "" },
  onSubmit: async ({ value }) => {
    error.value = "";
    try {
      const p = await Core.PairTicket(value.ticket.trim(), value.name.trim());
      done.value = p.name || short(p.id);
      paired.value++;
    } catch (e) {
      error.value = message(e);
    }
  },
});
const submitJoin = submitWith(join);
watch(open, (o) => holdTours(o)); // a link can open this while a tour runs

function reset() {
  waiting?.cancel();
  waiting = null;
  link.value = error.value = done.value = name.value = "";
  copied.value = busy.value = false;
  join.reset({ ticket: ticket.value, name: "" });
}
watch(open, (o) => !o && reset());
watch([mode, ticket], reset);
onBeforeUnmount(() => {
  waiting?.cancel();
  if (open.value) holdTours(false);
});

async function create() {
  busy.value = true;
  error.value = "";
  const who = name.value.trim();
  // Listen first: the other device may be quick.
  const w = Core.WaitPaired();
  waiting = w;
  w.then((id) => {
    done.value = who || short(id);
    paired.value++;
  }).catch((e) => {
    if (!(e instanceof CancelError)) error.value = message(e); // the engine stopped
  });
  try {
    const it = await Core.IssueTicket(who);
    link.value = it.link;
    until.value = formatTime(it.expires);
  } catch (e) {
    w.cancel();
    error.value = message(e);
  } finally {
    busy.value = false;
  }
}

async function copy() {
  await Clipboard.SetText(link.value);
  copied.value = true;
}

</script>

<template>
  <Modal :open="open" :title="String($t('desktop.pair.title'))" data-testid="pair-dialog" @update:open="(o) => (open = o)">
    <div v-if="done" class="flex flex-col gap-3" aria-live="polite" data-testid="pair-done">
      <p class="m-0 font-semibold">{{ $t("desktop.pair.done", { name: done }) }}</p>
      <Button class="self-start" @click="open = false">{{ $t("desktop.pair.close") }}</Button>
    </div>
    <div v-else class="flex flex-col gap-4">
      <p v-if="ticket" class="m-0 text-sm" data-testid="pair-ask">{{ $t("desktop.pair.ask") }}</p>
      <SegmentedControl v-else v-model="mode" :label="String($t('desktop.pair.modeLabel'))" :options="modes" size="sm" data-testid="pair-mode" />
      <template v-if="mode === 'show'">
        <div class="m-0 text-sm text-muted">
          {{ $t("desktop.pair.showHint") }}
          <InfoTip :about="String($t('desktop.pair.show'))" :text="String($t('desktop.pair.showTip'))" />
        </div>
        <template v-if="!link">
          <Input v-model="name" :label="String($t('desktop.pair.name'))" data-testid="pair-name" />
          <Button class="self-start" :loading="busy" :disabled="busy" data-testid="pair-create" @click="create">{{ $t("desktop.pair.create") }}</Button>
        </template>
        <template v-else>
          <p class="m-0 break-all font-mono text-xs select-all" data-testid="pair-link">{{ link }}</p>
          <QrCode :value="link" :label="String($t('code.qr'))" class="self-center" />
          <div class="flex flex-wrap items-center gap-3">
            <Button variant="secondary" size="sm" data-testid="pair-copy" @click="copy">{{ $t(copied ? "desktop.pair.copied" : "desktop.pair.copy") }}</Button>
            <span class="text-sm text-muted" aria-live="polite" data-testid="pair-waiting">{{ $t("desktop.pair.waiting", { time: until }) }}</span>
          </div>
        </template>
      </template>
      <template v-else>
        <div v-if="!ticket" class="m-0 text-sm text-muted">
          {{ $t("desktop.pair.useHint") }}
          <InfoTip :about="String($t('desktop.pair.use'))" :text="String($t('desktop.pair.useTip'))" />
        </div>
        <ScanButton v-if="!ticket" />
        <form class="flex flex-col gap-4" novalidate data-testid="pair-join-form" @submit="submitJoin">
          <join.Field v-if="!ticket" v-slot="{ field }" name="ticket" :validators="{ onChange: Ticket }">
            <Textarea
              :model-value="field.state.value"
              :label="String($t('desktop.pair.ticket'))"
              :error="fieldError(field.state.meta)"
              :rows="3"
              data-testid="pair-ticket"
              @update:model-value="field.handleChange"
              @blur="field.handleBlur"
            />
          </join.Field>
          <join.Field v-slot="{ field }" name="name">
            <Input
              :model-value="field.state.value"
              :label="String($t('desktop.pair.name'))"
              data-testid="pair-name"
              @update:model-value="field.handleChange"
              @blur="field.handleBlur"
            />
          </join.Field>
          <join.Subscribe v-slot="{ canSubmit, isSubmitting, values }">
            <div class="flex flex-wrap gap-2">
              <Button type="submit" :loading="isSubmitting" :disabled="!canSubmit || !values.ticket.trim()" data-testid="pair-join">
                {{ $t(isSubmitting ? "desktop.pair.joining" : "desktop.pair.join") }}
              </Button>
              <Button v-if="ticket" type="button" variant="secondary" data-testid="pair-dismiss" @click="open = false">{{ $t("desktop.link.dismiss") }}</Button>
            </div>
          </join.Subscribe>
        </form>
      </template>
      <ErrorMessage v-if="error" :error="error" data-testid="pair-error" />
    </div>
  </Modal>
</template>
