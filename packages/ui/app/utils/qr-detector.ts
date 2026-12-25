// Reading QR codes from the camera: the browser's own BarcodeDetector where
// it reads QR codes, otherwise a WebAssembly fallback loaded on first use
// and served by this app (never from another site).
import wasmUrl from "zxing-wasm/reader/zxing_reader.wasm?url";

export interface Detector {
  detect(source: CanvasImageSource): Promise<{ rawValue: string }[]>;
}

let detector: Promise<Detector> | null = null;

export function qrDetector(): Promise<Detector> {
  detector ??= (async () => {
    const native = (globalThis as { BarcodeDetector?: { new (o: { formats: string[] }): Detector; getSupportedFormats(): Promise<string[]> } }).BarcodeDetector;
    if (native && (await native.getSupportedFormats()).includes("qr_code")) return new native({ formats: ["qr_code"] });
    const { BarcodeDetector, prepareZXingModule } = await import("barcode-detector/ponyfill");
    prepareZXingModule({ overrides: { locateFile: (path, prefix) => (path.endsWith(".wasm") ? wasmUrl : prefix + path) } });
    return new BarcodeDetector({ formats: ["qr_code"] });
  })();
  detector.catch(() => (detector = null)); // a failed load is tried again next time
  return detector;
}

/**
 * Where the browser has no QR reader of its own, store the fallback reader
 * now, while online, in the cache the service worker reads it from, so
 * scanning also works offline later (even if the service worker didn't
 * control this first visit). Nothing happens where the browser reads QR
 * codes itself.
 */
export async function keepReaderOffline(): Promise<void> {
  const native = (globalThis as { BarcodeDetector?: { getSupportedFormats(): Promise<string[]> } }).BarcodeDetector;
  if (native && (await native.getSupportedFormats().catch(() => [] as string[])).includes("qr_code")) return;
  if (!navigator.onLine) return;
  if (!("caches" in globalThis)) return;
  const cache = await caches.open("halyard-wasm").catch(() => null);
  if (cache && !(await cache.match(wasmUrl))) await cache.add(wasmUrl).catch(() => {});
}
