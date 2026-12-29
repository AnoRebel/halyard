# Halyard — agent and contributor notes

Encrypted, resumable data transfer across LAN, overlays (Tailscale/NetBird) and the internet.

- Branches: `dev` holds unfinished but working changes; `main` only gets complete work.

## Layout

- `core/` — Go module: transfer engine and the `halyard` CLI/daemon (`core/cmd/halyard`).
- `server/` — Go module: `halyard-server` (rendezvous, signaling, relay, web hosting); uses `core` via `go.work` and a `replace`.
- `apps/docs` — documentation site; `apps/web` — browser app; `apps/desktop` — Wails desktop, Android and iOS app (Go module, frontend in `apps/desktop/frontend`); `packages/ui` — shared Nuxt layer; `packages/types` — shared TypeScript types; `packages/plugin-sdk` — plugin SDK (AssemblyScript).
- `brand/` — the Halyard mark; `sh brand/generate.sh` renders every icon (web, docs, desktop) from it. `python3 brand/banner.py` renders the README banner (Pillow, ffmpeg, fontconfig, GeistMono Nerd Font).

## Design

UI work follows `.impeccable.md` (users, personality: calm, precise, trustworthy; Crystal Neuo looks; subtle motion; rearrangeable panels). Principles: show the truth plainly, one obvious action, quiet until needed, motion explains, yours to arrange.

## Commands

- `mise install` — toolchain (Go, Bun) at the pinned versions.
- `bun install` — JS workspace + git hooks (lefthook).
- `bun run test:go` / `bun run vet:go` (core and server) / `bun run build:cli` / `bun run build:server`.
- `bun run build:desktop` / `bun run test:desktop` (build the desktop frontend, then the binary or its Go tests); `cd apps/desktop && wails3 task dev` for live development. `bun run embed:docs` (after `build:docs`) copies the docs into the server and the desktop app; builds without it serve a "no documentation" page.
- `cd apps/web && bun run test:e2e` (after `build:server build:web build:docs`; `HALYARD_CHROMIUM=` an installed browser): transfers, the app shell, and every look and mode at phone/tablet/desktop widths; `bun run screenshots` refreshes the docs' web screenshots.

## Rules

- Check the latest stable version online before adding or updating a dependency.
  JS: caret ranges in Bun catalogs. TypeScript stays on 6.x where vue-tsc is used (web, desktop: catalog `tooling`) until it and typescript-eslint support TS 7; elsewhere it is 7.x (default catalog).
- Frontend code (web, desktop, `packages/ui`) uses these instead of hand-written versions:
  VueUse for storage, media queries, clipboard, timers, listeners and resize observers
  (`lib/net.ts` protocol timeouts and the pre-paint script excepted); the date helper in
  `packages/ui` (date-fns, `@date-fns/tz`) for every displayed date or time, never `toLocale*`;
  Valibot for untrusted or stored JSON (wire messages, imports, storage); TanStack Form
  (Valibot directly, no adapter) for forms; the `packages/ui` chart wrapper (TanStack Charts)
  for charts.
- `e2e` encryption is AES-256-GCM only. Only `e2e` sessions may use a relay.
- Keep the core embeddable (no global state) and the wire protocol language-neutral
  (mobile apps are planned).
- Every change that alters behavior, CLI, APIs or protocol updates the docs (and tours for UI)
  and adds an entry under `## [Unreleased]` in `CHANGELOG.md` (format at the top of
  `CHANGELOG.md`; user steps go in `### Action required`; component tags only `(cli)`, `(desktop)`, `(web)`,
  `(server)`, `(core)`), then regenerates `core/pkg/changelog/changelog.json`:
  `cd core && go test ./pkg/changelog -run TestRepositoryChangelog -update`.
- Private key material is never logged.
- License: Apache-2.0 (`LICENSE`). Add only dependencies whose license is compatible (MIT, BSD, ISC, Apache-2.0, or similar permissive). Exception: axe-core / @axe-core/playwright (MPL-2.0) as test-only devDependencies, never shipped.
