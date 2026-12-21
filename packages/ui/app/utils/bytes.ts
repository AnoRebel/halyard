/** Sizes as people read them: 1000-based, one decimal (e.g. 3.0 MB). */
export function formatBytes(n: number): string {
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (n >= 1000 && i < u.length - 1) {
    n /= 1000;
    i++;
  }
  return `${i ? n.toFixed(1) : n} ${u[i]}`;
}
