<script setup lang="ts">
import { Button, Input } from "@crystal-neuo/vue";

const props = defineProps<{ disabled?: boolean; initial?: string }>();
const emit = defineEmits<{ show: []; join: [code: string] }>();
const { $t } = useI18n();
const joinCode = ref(props.initial ?? "");
const inputId = useId(); // two of these can share a page (the workspace)
watch(() => props.initial, (v) => v && (joinCode.value = v));
</script>

<template>
  <div class="flex flex-col gap-3">
    <Button variant="primary" :disabled="disabled" data-testid="show-code" @click="emit('show')">{{ $t("code.show") }}</Button>
    <form class="flex items-end gap-2" @submit.prevent="emit('join', joinCode)">
      <Input :id="inputId" v-model="joinCode" class="flex-1 font-mono" :label="String($t('code.input'))" inputmode="numeric" autocomplete="off" :placeholder="String($t('code.placeholder'))" data-testid="code-input" />
      <Button variant="secondary" type="submit" :disabled="disabled || !joinCode" data-testid="join">{{ $t("code.join") }}</Button>
    </form>
  </div>
</template>
