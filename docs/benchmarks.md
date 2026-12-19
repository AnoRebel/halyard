# Benchmarks

Recorded results, to notice regressions and decide when to optimize.

| Date | Benchmark | Machine | Result | Notes |
|---|---|---|---|---|
| 2026-12-19 | `core/pkg/chunk` `BenchmarkChunker` (64 MiB random, default 64K/256K/1M bounds) | Intel i7-1265U, Linux, Go 1.27.5 | 195 MB/s | restic/chunker v0.5.0 Rabin CDC; includes copying each chunk. Below 10 GbE line rate; FastCDC is the swap if it becomes the bottleneck. |

Run: `cd core && go test ./pkg/chunk -run - -bench . -benchtime 5x`
