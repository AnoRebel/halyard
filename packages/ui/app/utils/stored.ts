// Values kept in localStorage, checked on the way in: a damaged, old or
// hand-edited value reads as the fallback instead of breaking the app.
// Reactive state uses useCheckedStorage (VueUse useStorage, which writes
// changes back and follows other tabs); helpers that read once per call use
// readStored, so a write elsewhere is never hidden behind a cached ref.
import { useStorage, type UseStorageOptions } from "@vueuse/core";
import * as v from "valibot";
import type { MaybeRefOrGetter } from "vue";

type Out<S extends v.GenericSchema> = v.InferOutput<S>;

export function parseStored<S extends v.GenericSchema>(schema: S, raw: string | null, fallback: Out<S>): Out<S> {
  if (raw != null) {
    try {
      const r = v.safeParse(schema, JSON.parse(raw));
      if (r.success) return r.output;
    } catch {
      /* not JSON */
    }
  }
  return structuredClone(fallback);
}

export const readStored = <S extends v.GenericSchema>(key: string, schema: S, fallback: Out<S>): Out<S> =>
  parseStored(schema, globalThis.localStorage?.getItem(key) ?? null, fallback);

export const writeStored = (key: string, value: unknown) => localStorage.setItem(key, JSON.stringify(value));

export function useCheckedStorage<S extends v.GenericSchema>(key: MaybeRefOrGetter<string>, schema: S, fallback: Out<S>, opts: UseStorageOptions<Out<S>> = {}) {
  // One object for the default and the first read of a missing value: a
  // fresh one there would look like a change and be saved.
  return useStorage<Out<S>>(key, structuredClone(fallback), undefined, {
    writeDefaults: false,
    ...opts,
    serializer: { read: (raw) => parseStored(schema, raw, fallback), write: (x) => JSON.stringify(x) },
  });
}
