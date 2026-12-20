// Optional zstd: loaded on first use (its own WASM file). When it is not
// loaded, the browser advertises no compression and gets raw chunks.
type Decompress = (buf: Uint8Array, opts?: { defaultHeapSize?: number }) => Uint8Array;

let loading: Promise<Decompress | null> | null = null;

/** Loads the decoder; null when disabled (?zstd=0) or unavailable. */
export function loadZstd(): Promise<Decompress | null> {
  if (typeof location !== "undefined" && new URLSearchParams(location.search).get("zstd") === "0") return Promise.resolve(null);
  return (loading ??= import("@bokuweb/zstd-wasm")
    .then(async (z) => (await z.init(), z.decompress))
    .catch(() => null));
}
