<script setup lang="ts">
// Settings → Server: the rendezvous server for transfers over the internet
// and one-shot codes. Saving connects now when Halyard has no server yet;
// otherwise the saved one applies after a restart.
import { computed, onMounted, ref } from "vue";
import { useI18n } from "#imports";
import { Alert, Button, Input } from "@crystal-neuo/vue";
import { Service as Core } from "#bindings/core";
import type { ServerView } from "#bindings/core";

const { $t } = useI18n();
const url = ref("");
const token = ref("");
const view = ref<ServerView | null>(null);
const busy = ref(false);
const error = ref("");
const message = (e: unknown) => (e instanceof Error ? e.message : String(e));
const host = (u: string) => {
  try {
    return new URL(u).host;
  } catch {
    return u;
  }
};
function show(v: ServerView) {
  view.value = v;
  url.value = v.url;
  token.value = v.token;
}
onMounted(async () => {
  try {
    show(await Core.Server());
  } catch (e) {
    error.value = message(e);
  }
});
async function save() {
  busy.value = true;
  error.value = "";
  try {
    show(await Core.SetServer(url.value, token.value));
  } catch (e) {
    error.value = message(e);
  } finally {
    busy.value = false;
  }
}
const status = computed(() => {
  const v = view.value;
  if (!v) return "";
  if (v.restart) return String($t(v.url ? "desktop.server.restart" : "desktop.server.linkOnly", { active: host(v.active) }));
  if (v.active) return String($t("desktop.server.connected", { host: host(v.active) }));
  if (!v.url) return String($t("desktop.server.none"));
  return "";
});
</script>

<template>
  <form class="flex flex-col gap-3" data-testid="server-settings" @submit.prevent="save">
    <Input v-model="url" :label="String($t('desktop.server.url'))" placeholder="wss://halyard.example.com/v1/ws" data-testid="server-url" />
    <Input v-model="token" type="password" :label="String($t('desktop.server.token'))" data-testid="server-token" />
    <Button class="self-start" type="submit" :disabled="busy" data-testid="server-save">{{ $t("desktop.server.save") }}</Button>
    <p v-if="status" class="m-0 text-sm text-muted" aria-live="polite" data-testid="server-status">{{ status }}</p>
    <Alert v-if="error || view?.error" variant="danger" live data-testid="server-error">
      {{ $t("desktop.server.failed", { error: error || view?.error || "" }) }}
    </Alert>
  </form>
</template>
