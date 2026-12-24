<script setup lang="ts">
// Settings → Connections: the rendezvous server for transfers over the internet
// and one-shot codes. Saving connects now when Halyard has no server yet;
// otherwise the saved one applies after a restart.
import { computed, onMounted, ref } from "vue";
import { useI18n } from "#imports";
import InfoTip from "@halyard/ui/app/components/InfoTip.vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { Button, Input } from "@crystal-neuo/vue";
import { useForm } from "@tanstack/vue-form";
import * as v from "valibot";
import { fieldError, submitWith } from "@halyard/ui/app/utils/forms";
import { Service as Core } from "#bindings/core";
import type { ServerView } from "#bindings/core";

const { $t } = useI18n();
const view = ref<ServerView | null>(null);
const error = ref("");
const message = (e: unknown) => (e instanceof Error ? e.message : String(e));
const host = (u: string) => {
  try {
    return new URL(u).host;
  } catch {
    return u;
  }
};
// What the engine accepts (checkServerURL): wss:// or https://; ws:// and
// http:// only for this computer. Empty means no server.
function serverUrl(raw: string): boolean {
  if (!raw) return true;
  try {
    const u = new URL(raw);
    if (!u.host) return false;
    if (u.protocol === "wss:" || u.protocol === "https:") return true;
    return (u.protocol === "ws:" || u.protocol === "http:") && ["localhost", "127.0.0.1", "[::1]"].includes(u.hostname);
  } catch {
    return false;
  }
}
const Url = v.pipe(v.string(), v.trim(), v.check(serverUrl, () => String($t("desktop.server.badUrl"))));

const form = useForm({
  defaultValues: { url: "", token: "" },
  onSubmit: async ({ value }) => {
    error.value = "";
    try {
      show(await Core.SetServer(value.url.trim(), value.token.trim()));
    } catch (e) {
      error.value = message(e);
    }
  },
});
const submit = submitWith(form);
function show(s: ServerView) {
  view.value = s;
  form.reset({ url: s.url, token: s.token });
}
onMounted(async () => {
  try {
    show(await Core.Server());
  } catch (e) {
    error.value = message(e);
  }
});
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
  <form class="flex flex-col gap-3" data-testid="server-settings" novalidate @submit="submit">
    <form.Field v-slot="{ field }" name="url" :validators="{ onChange: Url }">
      <Input
        :model-value="field.state.value"
        :label="String($t('desktop.server.url'))"
        :error="fieldError(field.state.meta)"
        placeholder="wss://halyard.example.com/v1/ws"
        data-testid="server-url"
        @update:model-value="field.handleChange"
        @blur="field.handleBlur"
      />
    </form.Field>
    <form.Field v-slot="{ field }" name="token">
      <Input
        :model-value="field.state.value"
        type="password"
        :label="String($t('desktop.server.token'))"
        data-testid="server-token"
        @update:model-value="field.handleChange"
        @blur="field.handleBlur"
      />
    </form.Field>
    <form.Subscribe v-slot="{ canSubmit, isSubmitting }">
      <Button class="self-start" type="submit" :loading="isSubmitting" :disabled="!canSubmit" data-testid="server-save">{{ $t("desktop.server.save") }}</Button>
    </form.Subscribe>
    <div class="flex items-start gap-1">
      <p v-if="status" class="m-0 text-sm text-muted" aria-live="polite" data-testid="server-status">{{ status }}</p>
      <InfoTip :about="String($t('desktop.server.title'))" :text="String($t('desktop.server.tip'))" />
    </div>
    <ErrorMessage v-if="error || view?.error" :title="String($t('desktop.server.failed'))" :error="error || view?.error || ''" data-testid="server-error" />
  </form>
</template>
