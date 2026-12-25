<script setup lang="ts">
// Receiving by one-shot code (shown or entered). Used by the Receive page and
// the workspace's Receive panel.
import { formatBytes } from "~/composables/useCodeTransfer";
import { useReceiving } from "~/composables/useReceiving";
import { Button, Card } from "@crystal-neuo/vue";
import RenameField from "@halyard/ui/app/components/RenameField.vue";
import { badName } from "@halyard/ui/app/utils/names";

const { $t } = useI18n();
const { busy, t, files, got, problems, offer, offered, more, start, take, takeMore, joinFromLink, rename } = useReceiving();
const choosing = ref(false);
const initial = ref("");
onMounted(() => (initial.value = joinFromLink()));
</script>

<template>
  <div class="flex flex-col gap-5">
    <!-- First: some start pages give this panel a fixed height. -->
    <Card v-if="offer" variant="raised" data-testid="offer">
      <p class="m-0 font-semibold">{{ $t("receive.offer", { n: offered.length, size: formatBytes(offer.o.manifest.total_size) }) }}</p>
      <p class="mt-1 mb-3 text-sm break-words text-muted">{{ offered.slice(0, 3).map((f) => f.path).join(", ") }}{{ offered.length > 3 ? "…" : "" }}</p>
      <div class="flex flex-wrap gap-2">
        <Button size="sm" data-testid="accept" @click="offer.answer('all')">{{ $t("receive.accept") }}</Button>
        <Button variant="secondary" size="sm" data-testid="choose" @click="choosing = true">{{ $t("receive.choose") }}</Button>
        <Button variant="ghost" size="sm" data-testid="decline" @click="offer.answer(null)">{{ $t("receive.decline") }}</Button>
      </div>
      <FileChooser
        v-model:open="choosing"
        :title="String($t('receive.chooseTitle'))"
        :action="String($t('receive.accept'))"
        :files="offered"
        all
        :inside="(file) => offer!.o.inside(file)"
        :take="take"
      />
    </Card>
    <CodeChoice :disabled="busy" :initial="initial" @show="start('show')" @join="(c) => start('join', c)" />
    <CodeStatus v-bind="{ stage: t.stage.value, code: t.code.value, link: t.link.value, progress: t.progress.value, error: t.error.value }" other="halyard send --join CODE FILE" />
    <section v-if="files.length" class="flex flex-col gap-2" :data-compressed="got?.compressed">
      <h2 class="text-lg font-semibold">{{ $t("receive.files") }}</h2>
      <RenameField v-for="f in files" :key="f.url" :name="f.path.split('/').pop()!" :check="(n) => (badName(n) ? String($t('rename.bad')) : '')" @rename="(n) => rename(f.url, n)">
        <a :href="f.url" :download="f.path.split('/').pop()" class="min-w-0 break-words underline" data-testid="download">{{ f.path }} ({{ formatBytes(f.size) }})</a>
      </RenameField>
    </section>
    <ErrorMessage v-for="p in problems" :key="p" :text="String($t('receive.problem'))" :error="p" data-testid="unpack-problem" />
    <div v-if="got?.left" class="flex flex-wrap items-center gap-2 text-sm text-muted" data-testid="left">
      {{ $t("receive.left", { n: got.left }) }}
      <Button v-if="got.more" variant="secondary" size="sm" data-testid="get-more" @click="more = got.more.files()">{{ $t("receive.getMore") }}</Button>
      <InfoTip v-if="got.more" :about="String($t('receive.getMore'))" :text="String($t('receive.getMoreTip'))" />
    </div>
    <FileChooser
      :open="!!more"
      :title="String($t('receive.getMoreTitle'))"
      :action="String($t('receive.getThem'))"
      :files="more ?? []"
      :inside="(file) => got!.more!.inside(file)"
      :take="takeMore"
      @update:open="(o: boolean) => !o && (more = undefined)"
    />
    <section v-if="got?.text" class="flex flex-col gap-2">
      <h2 class="text-lg font-semibold">{{ $t("receive.text") }}</h2>
      <pre class="rounded-md border border-line bg-surface p-3 whitespace-pre-wrap" data-testid="received-text">{{ got.text.data }}</pre>
    </section>
    <div class="text-sm text-muted">
      {{ $t("common.encrypted") }}
      <InfoTip :about="String($t('help.encryption'))" :text="String($t('common.encryptedTip'))" />
    </div>
  </div>
</template>
