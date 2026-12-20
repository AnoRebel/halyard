// Saving the documentation site (served at /docs/) for offline use: the docs
// build lists its files in offline-files.json; they go into the cache the
// service worker reads /docs/ from. Pages read online are cached anyway.
const CACHE = "halyard-docs";
const LIST = "/docs/offline-files.json";

export async function docsSaved(): Promise<boolean> {
  return "caches" in globalThis && !!(await (await caches.open(CACHE)).match(LIST));
}

export async function saveDocs(onProgress: (done: number, total: number) => void): Promise<void> {
  const res = await fetch(LIST, { cache: "no-cache" });
  if (!res.ok) throw new Error(`the documentation is not available (${res.status})`);
  const urls = ((await res.clone().json()) as string[]).map((u) => "/docs/" + u);
  const cache = await caches.open(CACHE);
  for (let i = 0; i < urls.length; i += 16) {
    await cache.addAll(urls.slice(i, i + 16));
    onProgress(Math.min(i + 16, urls.length), urls.length);
  }
  await cache.put(LIST, res); // last: marks the save complete
}
