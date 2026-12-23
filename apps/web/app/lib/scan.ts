// Reading QR codes from the camera: the browser's own BarcodeDetector where
// it reads QR codes, otherwise a WebAssembly fallback loaded on first use
// and served by this app (never from another site).
import wasmUrl from "zxing-wasm/reader/zxing_reader.wasm?url";

export interface Detector {
  detect(source: CanvasImageSource): Promise<{ rawValue: string }[]>;
}

let detector: Promise<Detector> | null = null;

/** A one-time code as parseCode reads it: digits and hyphens, 9 to 12 digits. */
export const isCode = (c: string) => /^[\d-]+$/.test(c) && c.replace(/\D/g, "").length >= 9 && c.replace(/\D/g, "").length <= 12;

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
 * Where the browser has no QR reader of its own, fetch the fallback reader
 * now, while online, so the service worker keeps it and scanning also works
 * offline later. Nothing happens where the browser reads QR codes itself.
 */
export async function keepReaderOffline(): Promise<void> {
  const native = (globalThis as { BarcodeDetector?: { getSupportedFormats(): Promise<string[]> } }).BarcodeDetector;
  if (native && (await native.getSupportedFormats().catch(() => [] as string[])).includes("qr_code")) return;
  if (!navigator.onLine) return;
  await fetch(wasmUrl).catch(() => {});
}

/** The code in scanned text: a link with #c=CODE, or the code itself; "" if neither is a code. */
export function codeFromScan(text: string): string {
  const t = text.trim();
  let c = t;
  try {
    c = new URLSearchParams(new URL(t).hash.slice(1)).get("c") ?? "";
  } catch {
    /* not a link: maybe the code itself */
  }
  return isCode(c) ? c : "";
}
