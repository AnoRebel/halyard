<script setup lang="ts">
// Accept, choose files, or decline a transfer that waits for an answer: in
// the Receive panel and on its row in Transfers, as a start page may show
// only one of them.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { ref, shallowRef, watch } from "vue";
import { useI18n } from "#imports";
import { Button } from "@crystal-neuo/vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import FileChooser from "@halyard/ui/app/components/FileChooser.vue";
import { useBusy } from "@halyard/ui/app/composables/useBusy";
import type { ChoosableFile, FileChoice } from "@halyard/ui/app/utils/choose-files";
import { Service as Sessions } from "#bindings/core";
import { useShellRequests } from "../composables/useShellRequests";
import { sessionFiles, zipFiles } from "../utils/files";

const props = defineProps<{
  session: string;
  name: string; // the sender
  choose?: "choose" | "rename" | false; // offer to take only some files, or to rename the only one
}>();
const emit = defineEmits<{ answered: [] }>();
const { $t } = useI18n();
const { busy, run } = useBusy();
const error = ref(""); // e.g. it timed out meanwhile
const choosing = ref(false);
const files = shallowRef<ChoosableFile[]>([]);
const said = (e: unknown) => (e instanceof Error ? e.message : String(e));

const answer = (accept: boolean) =>
  run(accept ? "accept" : "decline", async () => {
    error.value = "";
    try {
      await Sessions.Answer(props.session, accept);
    } catch (e) {
      error.value = said(e);
    }
    emit("answered");
  });
// Listed first, then shown: the window opens with the focus on its first field.
const pick = () =>
  run("choose", async () => {
    error.value = "";
    try {
      files.value = await sessionFiles(props.session);
      choosing.value = true;
    } catch (e) {
      error.value = said(e);
    }
  });
// "Choose files" on its notification.
const { choose: asked } = useShellRequests();
watch(
  asked,
  (id) => {
    if (id !== props.session) return;
    asked.value = ""; // the first of the places that show these buttons
    void pick();
  },
  { immediate: true },
);
async function take(choice: FileChoice, everything: boolean) {
  await (everything ? Sessions.Answer(props.session, true) : Sessions.AnswerChoice(props.session, choice));
  emit("answered");
}
</script>

<template>
  <div class="flex flex-col gap-2">
    <div class="flex flex-wrap gap-2">
      <Button size="sm" :loading="busy === 'accept'" :disabled="!!busy" data-testid="accept" @click="answer(true)">{{ $t("desktop.receive.accept") }}</Button>
      <Button v-if="choose" variant="secondary" size="sm" :loading="busy === 'choose'" :disabled="!!busy" data-testid="choose" @click="pick">{{ $t(`desktop.receive.${choose}`) }}</Button>
      <Button variant="ghost" size="sm" :loading="busy === 'decline'" :disabled="!!busy" data-testid="decline" @click="answer(false)">{{ $t("desktop.receive.decline") }}</Button>
    </div>
    <ErrorMessage v-if="error" :error="error" />
    <FileChooser
      v-model:open="choosing"
      :title="String($t('desktop.receive.chooseTitle', { name }))"
      :action="String($t('desktop.receive.accept'))"
      :files="files"
      all
      :inside="(file) => zipFiles(session, file)"
      :take="take"
    />
  </div>
</template>
