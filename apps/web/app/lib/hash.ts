// BLAKE3 (WASM) and the session Merkle root, as in core/pkg/merkle:
// leaf = BLAKE3(0x00 || chunk hash), inner = BLAKE3(0x01 || left || right),
// an odd last node is promoted unchanged.
import { createBLAKE3, type IHasher } from "hash-wasm";

let hasher: Promise<IHasher> | null = null;

async function blake3(...parts: Uint8Array[]): Promise<Uint8Array> {
  const h = await (hasher ??= createBLAKE3());
  h.init();
  for (const p of parts) h.update(p);
  return h.digest("binary");
}

/** BLAKE3-256 of a chunk's raw content. */
export const hashChunk = (raw: Uint8Array) => blake3(raw);

export async function merkleRoot(hashes: Uint8Array[]): Promise<Uint8Array | null> {
  if (!hashes.length) return null;
  let level = await Promise.all(hashes.map((h) => blake3(Uint8Array.of(0), h)));
  while (level.length > 1) {
    const next: Uint8Array[] = [];
    for (let i = 0; i + 1 < level.length; i += 2) next.push(await blake3(Uint8Array.of(1), level[i]!, level[i + 1]!));
    if (level.length % 2) next.push(level[level.length - 1]!);
    level = next;
  }
  return level[0]!;
}
