<script setup lang="ts">
// A newer version is out: a quick look at what it brings (from the verified
// changelog), opened once per version on the start page, and a button that
// stays until the update is installed. Downloading and installing are on
// Settings → Updates.
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { useI18n, useRouter } from "#imports";
import { Button } from "@crystal-neuo/vue";
import { CircleArrowUp } from "@lucide/vue";
import { useIntervalFn, useMediaQuery } from "@vueuse/core";
import ChangelogModal from "@halyard/ui/app/components/ChangelogModal.vue";
import { filterChangelog, type Changelog } from "@halyard/ui/app/utils/changelog";
import { holdTours } from "@halyard/ui/app/utils/tour";
import { Service as Updates } from "#bindings/updater";
import type { State } from "#bindings/updater/models";
import { useShellRequests } from "../composables/useShellRequests";
import { useUpdateSeen } from "../composables/useUpdateSeen";
import { onAndroid } from "../utils/platform";

const { $t } = useI18n();
const router = useRouter();
const { updateNotice, downloadUpdate } = useShellRequests();
const seen = useUpdateSeen();
const wide = useMediaQuery("(min-width: 640px)");
const state = ref<State | null>(null);
const changelog = ref<Changelog>({ versions: [] });
const open = ref(false);
const loading = ref(false);
let tried = ""; // opened by itself, or its changes didn't load: not again until the app restarts

// An app store keeps its own copies up to date, and tells the user itself.
const offered = computed(() => (state.value?.available && (state.value.selfUpdate || !onAndroid()) ? state.value.available : ""));
const canDownload = computed(() => !!state.value?.selfUpdate && !state.value.ready);

// The changes for this app; true once they are there and verified.
async function load() {
  const c = await Updates.UpdateChanges().catch(() => null);
  if (!c?.verified || !c.changelog) return false;
  const all = c.changelog as unknown as Changelog;
  const mine = filterChangelog(all, { components: ["desktop", "core"] }).versions;
  // Every required step stays, whichever part it is about.
  changelog.value = { versions: all.versions.map((x) => ({ ...x, entries: mine.find((m) => m.version === x.version)?.entries ?? [] })) };
  return true;
}
async function show() {
  if (loading.value) return;
  loading.value = true;
  const ok = await load();
  loading.value = false;
  if (ok) {
    seen.value = offered.value;
    open.value = true;
  } else void router.push("/settings#updates"); // which says why
}
async function look() {
  if (open.value || loading.value) return;
  const [s, p] = await Promise.all([Updates.UpdateState(), Updates.UpdateSettings()]).catch(() => []);
  if (!s || !p) return;
  state.value = s;
  const auto = p.every === "daily" || p.every === "weekly";
  if (!offered.value) return;
  if (updateNotice.value) {
    updateNotice.value = false;
    return show();
  }
  if (!auto || seen.value === offered.value || tried === offered.value || document.querySelector("dialog[open]")) return;
  tried = offered.value;
  if ((await load()) && !document.querySelector("dialog[open]")) {
    seen.value = offered.value;
    open.value = true;
  }
}
useIntervalFn(look, 10_000, { immediateCallback: true });
watch(updateNotice, (want) => want && look(), { immediate: true });
watch(open, holdTours);
onBeforeUnmount(() => open.value && holdTours(false));

function next() {
  downloadUpdate.value = canDownload.value;
  void router.push("/settings#updates");
}
</script>

<template>
  <!-- On a phone the header is full: at the bottom of the screen, as in the web app.
       Outside the header there: it is a size container, and older web views
       place fixed elements in one of those instead of on the screen. -->
  <Teleport to="body" :disabled="wide">
    <div v-if="offered" class="flex max-sm:fixed max-sm:right-4 max-sm:bottom-4 max-sm:z-20">
      <Button variant="secondary" class="max-sm:shadow-lg" :loading="loading" data-testid="update-notice" @click="show">
        <CircleArrowUp :size="16" :stroke-width="1.75" aria-hidden="true" />{{ $t("desktop.updates.notice") }}
      </Button>
    </div>
  </Teleport>
  <ChangelogModal
    v-model:open="open"
    :changelog="changelog"
    mode="update"
    preview
    :current="state?.current"
    :next="offered"
    :apply-label="String($t(canDownload ? 'desktop.updates.download' : 'desktop.updates.openUpdates'))"
    @apply="next"
  />
</template>
