<script setup lang="ts">
// Updates: how often to look and on which channel, and the one next step
// (check, download, install, or the release page for copies that can't
// replace themselves). Nothing installs without the user, and installing
// first shows the update's verified changes, required actions first.
import { computed, nextTick, onMounted, ref, watch } from "vue";
import { useI18n } from "#imports";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { formatDateTime } from "@halyard/ui/app/utils/dates";
import { Button, Checkbox, Select } from "@crystal-neuo/vue";
import { onAndroid, openURL } from "../utils/platform";
import { useForm } from "@tanstack/vue-form";
import { useIntervalFn } from "@vueuse/core";
import * as v from "valibot";
import { Service as Updates } from "#bindings/updater";
import type { Changes, Settings, State } from "#bindings/updater/models";
import { useShellRequests } from "../composables/useShellRequests";
import { useUpdateSeen } from "../composables/useUpdateSeen";
import ChangelogModal from "@halyard/ui/app/components/ChangelogModal.vue";
import type { Changelog } from "@halyard/ui/app/utils/changelog";

const { $t } = useI18n();
const phone = onAndroid(); // Android's own installer takes over there
const state = ref<State | null>(null);
const settings = ref<Settings | null>(null);
const busy = ref<"" | "check" | "download" | "review" | "install">("");
const changes = ref<Changes | null>(null); // the update's changelog, once fetched
const previewOpen = ref(false);
const error = ref("");

// ready: its settings are on screen at full size (Settings starts their tour
// then); builds without an update source have none, so it never comes.
const emit = defineEmits<{ ready: [] }>();
onMounted(async () => {
  [state.value, settings.value] = await Promise.all([Updates.UpdateState(), Updates.UpdateSettings()]);
  await nextTick();
  if (state.value?.enabled) emit("ready");
});
// Halyard also looks by itself while this is open.
useIntervalFn(async () => {
  if (busy.value || !state.value) return;
  const [s, p] = await Promise.all([Updates.UpdateState(), Updates.UpdateSettings()]).catch(() => []);
  if (busy.value || !s || !p) return;
  state.value = s;
  if (settings.value) settings.value.lastChecked = p.lastChecked; // not the choices: one may be changing right now
}, 5000);
// "Check for updates…" in the tray looks as soon as this is open; not when
// checking is turned off, or an update is already waiting to be installed.
const { checkUpdates, downloadUpdate } = useShellRequests();
// Shown here: the start page needn't open its notice for the same version.
const seen = useUpdateSeen();
watch(() => state.value?.available, (version) => version && (seen.value = version));
// "Download" in that notice.
watch(
  [downloadUpdate, state],
  ([want, s]) => {
    if (!want || !s) return;
    downloadUpdate.value = false;
    if (s.available && s.selfUpdate && !s.ready && !busy.value) void act("download", () => Updates.DownloadUpdate());
  },
  { immediate: true },
);
watch(
  [checkUpdates, state, settings],
  ([want, s, p]) => {
    if (!want || !s || !p) return;
    checkUpdates.value = false;
    if (s.enabled && !s.ready && p.every !== "off" && !busy.value) void act("check", () => Updates.CheckForUpdate());
  },
  { immediate: true },
);

async function act(kind: "check" | "download", f: () => Promise<State>) {
  busy.value = kind;
  error.value = "";
  try {
    state.value = await f();
    settings.value = await Updates.UpdateSettings(); // when it last looked
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    busy.value = "";
  }
}
// Before installing: the verified changes, in the shared modal (its
// "Update now" waits for required actions to be acknowledged). An
// unverified changelog is never shown; the update itself still verifies.
async function review() {
  busy.value = "review";
  error.value = "";
  try {
    changes.value = await Updates.UpdateChanges();
    previewOpen.value = changes.value.verified;
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    busy.value = "";
  }
}
async function install() {
  busy.value = "install";
  error.value = "";
  try {
    await Updates.InstallUpdate(); // quits; the new version starts
    if (!phone) return;
    previewOpen.value = false; // still here if the user says no to Android
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
  busy.value = "";
}
async function discard() {
  await Updates.DiscardUpdate();
  state.value = await Updates.UpdateState();
}
async function save(patch: Partial<Settings>) {
  if (!settings.value) return;
  const next = { ...settings.value, ...patch } as Settings;
  error.value = "";
  try {
    await Updates.SetUpdateSettings(next);
    settings.value = next;
    state.value = await Updates.UpdateState(); // a new channel drops the old offer
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
}

// The preferences save as they change (no Save button): the form holds them,
// a value is saved only if it's one the updater knows, and a failed save puts
// the saved value back.
const EVERY = ["daily", "weekly", "manual", "off"] as const;
const CHANNELS = ["stable", "beta"] as const;
const PREF_SCHEMAS = { every: v.picklist(EVERY), channel: v.picklist(CHANNELS), download: v.boolean() };
type Pref = keyof typeof PREF_SCHEMAS;
const prefs = useForm({ defaultValues: { every: "daily" as string, channel: "stable" as string, download: false } });
watch(settings, (s) => s && prefs.reset({ every: s.every, channel: s.channel, download: s.download }), { immediate: true });
async function change(name: Pref, value: unknown) {
  if (!v.is(PREF_SCHEMAS[name], value)) return;
  await save({ [name]: value } as Partial<Settings>);
  if (settings.value) prefs.reset({ every: settings.value.every, channel: settings.value.channel, download: settings.value.download });
}

const off = computed(() => settings.value?.every === "off");
// "Up to date" only after a check in this session found nothing; a check
// before a restart may have found something, so then just say when.
const checkedAt = computed(() => {
  const t = settings.value?.lastChecked;
  return t && !t.startsWith("0001-") ? formatDateTime(t) : ""; // 0001-: never (Go's zero time)
});
const problem = computed(() => error.value || state.value?.problem || "");
const step = computed(() => {
  const s = state.value;
  if (!s?.enabled) return "unavailable";
  if (s.ready) return "ready";
  if (s.available && !s.selfUpdate) return "manual";
  if (s.available) return "available";
  return "current";
});
const intervals = computed(() =>
  EVERY.map((v) => ({ value: v, label: String($t(`desktop.updates.every.${v}`)) })),
);
const channels = computed(() => CHANNELS.map((v) => ({ value: v, label: String($t(`desktop.updates.channel.${v}`)) })));
</script>

<template>
  <div v-if="state && settings" class="flex flex-col gap-4" data-testid="update-settings" :data-step="step">
    <p class="m-0 text-sm" data-testid="update-status" aria-live="polite">
      <template v-if="step === 'unavailable'">{{ $t("desktop.updates.unavailable", { version: state.current }) }}</template>
      <template v-else-if="step === 'ready'">{{ $t(phone ? "desktop.updates.readyPhone" : "desktop.updates.ready", { version: state.available ?? "" }) }}</template>
      <template v-else-if="step === 'available' || step === 'manual'">
        {{ $t("desktop.updates.available", { version: state.available ?? "", current: state.current }) }}
      </template>
      <template v-else-if="state.checked">{{ $t("desktop.updates.current", { version: state.current, when: checkedAt }) }}</template>
      <template v-else-if="checkedAt">{{ $t("desktop.updates.lastLooked", { version: state.current, when: checkedAt }) }}</template>
      <template v-else>{{ $t("desktop.updates.notChecked", { version: state.current }) }}</template>
    </p>

    <ErrorMessage v-if="step === 'manual'" plain class="text-sm" :error="state.notSelf ?? ''" :text="String($t(phone ? 'desktop.updates.manualPhone' : 'desktop.updates.manual'))" data-testid="not-self" />

    <p v-if="phone && step === 'ready'" class="m-0 text-sm text-muted" data-testid="install-note">{{ $t("desktop.updates.installNote") }}</p>

    <div v-if="step !== 'unavailable'" class="flex flex-wrap gap-2">
      <template v-if="step === 'ready'">
        <Button :loading="busy === 'install' || busy === 'review'" data-testid="install" @click="review">{{ $t(phone ? "desktop.updates.installPhone" : "desktop.updates.install") }}</Button>
        <Button variant="secondary" :disabled="!!busy" data-testid="discard" @click="discard">{{ $t("desktop.updates.discard") }}</Button>
      </template>
      <Button
        v-else-if="step === 'available'"
        :loading="busy === 'download'"
        data-testid="download"
        @click="act('download', () => Updates.DownloadUpdate())"
      >
        {{ $t("desktop.updates.download") }}
      </Button>
      <Button
        v-else-if="step === 'manual' && state.releaseUrl && !phone"
        data-testid="release-page"
        @click="openURL(state.releaseUrl!)"
      >
        {{ $t("desktop.updates.releasePage") }}
      </Button>
      <Button
        v-if="step !== 'ready'"
        :variant="step === 'current' ? 'primary' : 'secondary'"
        :disabled="off || !!busy"
        :loading="busy === 'check'"
        data-testid="check"
        @click="act('check', () => Updates.CheckForUpdate())"
      >
        {{ $t("desktop.updates.check") }}
      </Button>
    </div>

    <ErrorMessage v-if="problem" :error="problem" data-testid="update-problem" />

    <div v-if="step === 'ready' && changes && !changes.verified" class="flex flex-col items-start gap-2" data-testid="unverified">
      <ErrorMessage variant="warning" :error="changes.problem ?? ''" :text="String($t('desktop.updates.unverified'))" />
      <Button variant="secondary" :disabled="!!busy" data-testid="install-anyway" @click="install">{{ $t(phone ? "desktop.updates.installAnywayPhone" : "desktop.updates.installAnyway") }}</Button>
    </div>
    <ChangelogModal
      v-if="changes?.verified && changes.changelog"
      v-model:open="previewOpen"
      :changelog="changes.changelog as unknown as Changelog"
      mode="update"
      :current="state.current"
      :next="state.available"
      @apply="install"
    />

    <template v-if="state.enabled">
      <prefs.Field v-slot="{ field }" name="every" :listeners="{ onChange: ({ value }: { value: unknown }) => change('every', value) }">
        <Select :model-value="field.state.value" :label="String($t('desktop.updates.everyLabel'))" :options="intervals" data-testid="update-every" @update:model-value="field.handleChange" />
      </prefs.Field>
      <p v-if="off" class="m-0 text-sm text-muted" data-testid="off-note">{{ $t("desktop.updates.offNote") }}</p>
      <prefs.Field v-slot="{ field }" name="channel" :listeners="{ onChange: ({ value }: { value: unknown }) => change('channel', value) }">
        <Select :model-value="field.state.value" :label="String($t('desktop.updates.channelLabel'))" :options="channels" data-testid="update-channel" @update:model-value="field.handleChange" />
      </prefs.Field>
      <prefs.Field v-if="state.selfUpdate" v-slot="{ field }" name="download" :listeners="{ onChange: ({ value }: { value: unknown }) => change('download', value) }">
        <Checkbox :checked="field.state.value" :disabled="off" :label="String($t('desktop.updates.autoDownload'))" data-testid="auto-download" @update:checked="field.handleChange" />
      </prefs.Field>
    </template>
  </div>
</template>
