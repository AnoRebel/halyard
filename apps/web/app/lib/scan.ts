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
  return detector;
}

/** The code in scanned text: a link with #c=CODE, or the code itself; "" if neither. */
export function codeFromScan(text: string): string {
  const t = text.trim();
  try {
    const c = new URLSearchParams(new URL(t).hash.slice(1)).get("c");
    if (c) return c;
  } catch {
    /* not a link */
  }
  return /^[\d-]{9,14}$/.test(t) ? t : "";
}
