<script setup lang="ts">
const props = defineProps<{ disabled?: boolean; initial?: string }>();
const emit = defineEmits<{ show: []; join: [code: string] }>();
const { $t } = useI18n();
const joinCode = ref(props.initial ?? "");
</script>

<template>
  <div class="flex flex-col gap-3">
    <button type="button" class="rounded-lg bg-sail px-4 py-2 text-sail-ink disabled:opacity-60" :disabled="disabled" data-testid="show-code" @click="emit('show')">
      {{ $t("code.show") }}
    </button>
    <form class="flex gap-2" @submit.prevent="emit('join', joinCode)">
      <label class="sr-only" for="join-code">{{ $t("code.input") }}</label>
      <input id="join-code" v-model="joinCode" class="flex-1 rounded border px-3 py-2 font-mono" inputmode="numeric" autocomplete="off" :placeholder="String($t('code.placeholder'))" data-testid="code-input" >
      <button type="submit" class="rounded-lg border border-sail px-4 py-2 disabled:opacity-60" :disabled="disabled || !joinCode" data-testid="join">{{ $t("code.join") }}</button>
    </form>
  </div>
</template>
