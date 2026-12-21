// Nuxt's #components for components under test: NuxtLink as a plain link.
import { defineComponent, h } from "vue";

export const NuxtLink = defineComponent({
  props: { href: String, to: String },
  setup: (p, { slots }) => () => h("a", { href: p.href ?? p.to }, slots.default?.()),
});
