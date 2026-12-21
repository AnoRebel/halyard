# Changelog

All notable changes to Halyard are documented here. The format follows
[Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/) and versions
follow [Semantic Versioning](https://semver.org/). Entries may start with a
component tag: (cli), (desktop), (web), (server), (core). Steps users must take
go under "Action required", which comes first in a version.

## [Unreleased]

### Added

- (desktop) The Statistics screen exports every recorded transfer as CSV or JSON, to a file you choose.
- (desktop) Transfers done anonymously are marked *anonymous* in the Transfers panel.
- (core) Drop uploads and downloads count in statistics, with the path `drop`.
- (server) While `/metrics` is served, its counters are kept in the database and carry on after a restart.
- (desktop) **Statistics** on the start page: keep a record of your transfers on this device (off by default), see the totals and latest transfers, include anonymous transfers or not, and clear them.
- (server) Optional statistics: with `[stats] enabled`, aggregate counters per day by path, mode and result (no devices, addresses or names) at `GET/PUT/DELETE /v1/admin/stats`. Anonymous sessions only add to the daily total unless `include_anonymous` is on.
- (server) Prometheus `/metrics`, off by default: on its own address (`metrics_listen`, optional `metrics_token`) or on the main listener behind the admin token (`metrics_on_main`).
- (cli) `halyard stats` shows this device's transfer statistics; `stats on [--include-anonymous]` and `stats off` turn recording on and off, `stats export --format json|csv` prints every run, and `stats clear` deletes them.
- (core) Daemon API: `GET /v1/stats`, `PUT /v1/stats/settings` and `DELETE /v1/stats`.
- (core) Local statistics, off by default: when turned on (`stats.json` in the state folder), each finished transfer adds a row (times, direction, recipients, bytes, chunks, duration, path, mode, anonymous, result; never names, peers or content) to `stats.jsonl`. Anonymous transfers are recorded only with `include_anonymous`. Embedders can use `stats/sqlitestats` instead, and the CLI does when built with `-tags sqlitestats`.
- (desktop) Receive and drop links can be received anonymously: a throwaway identity is used instead of this device's, and nothing but the files is kept.
- (core) Daemon API: `POST /v1/codes/join` and `POST /v1/drops/receive` take `anonymous` to use a code or fetch a link drop on a throwaway identity; its requests, sessions (`anonymous: true`) and events are listed with the device's own until it is idle.
- (cli) `--anonymous` on `send`, `recv`, `drop send` and `drop get` runs a one-shot code transfer or a link drop on a throwaway identity in a temporary folder: the device's own key and state are not used, and nothing about the transfer is kept once the command ends.
- (server) Devices that sign in as anonymous are never named in logs, are charged to their IP address only, and leave drops without a sender, so the server keeps nothing that names them once they disconnect.
- (core) Anonymous engines (`engine.Config.Anonymous`): a throwaway identity kept in memory and a temporary state folder removed on close; they tell the server they are anonymous (`auth` field `anonymous`).
- (desktop) A Plugins screen: install a plugin from its folder, see in plain words what each may do and its publisher, allow what a new one asks for, turn plugins on or off, see why one stopped, and remove it, with a short first-visit tour.
- (cli) `halyard plugin install|update|approve|enable|disable|remove|list` manages plugins: each runs sandboxed, stays off until you approve what it asks for, and keeps its publisher pinned so an update signed by another key is refused.
- (core) Plugins: discovery sources (`--source plugin:NAME`), transports, receive storage, accept checks, manifest transforms (manifest `meta`) and post-transfer hooks, as signed WebAssembly modules with explicit capabilities (ABI `halyard.plugin/v1`). Every Halyard process loads the enabled ones; their log lines and faults go to `<state>/plugins/audit.log`.
- (core) Daemon API: `/v1/plugins` routes list, install, update, approve, turn on or off, and remove plugins; the receive setting `store` hands received files to a storage plugin.
- (server) Server plugins: `[plugins]` in the config, `halyard-server plugin ...` to manage them, auth plugins that can refuse a device's sign-in, and `drop_storage` to keep drops in a storage plugin.
- (core) Plugin SDKs: Go (`core/pkg/plugin/guest`) and AssemblyScript (`packages/plugin-sdk`), with example plugins in `core/examples/plugins`.

- (desktop) Shared folders and Synced folders screens: share a folder with a paired device and stop sharing it, and add, preview, run, pause and remove folder sync pairs, each with a short first-visit tour.
- (desktop) Settings, Appearance: sync your custom looks with your paired devices, and optionally the look in use; deletions reach every device.
- (core) Theme sync between paired devices (`themes/1`), the `/v1/themes` daemon routes and a `themes` event; the newest edit of a theme wins.
- (cli) `halyard sync add|list|run|on|off|remove`: keep a folder the same on two paired devices, with only changed chunks sent, a dry run, and conflict policies `keep-both`, `newest`, `prefer-local` and `prefer-remote`.
- (core) Folder sync: the `sync/1` connection, per-pair indexes with tombstones, file watching with a periodic rescan, and automatic retries when the other device is away.
- (core) Daemon API: `/v1/sync` routes for sync pairs and runs, and a `synced` event after each run; the daemon keeps pairs in sync by itself.
- (cli) Remote folders: `halyard grant add/list/edit/revoke` lets a paired device reach one folder on this device, read-only unless `--write`, with an optional expiry. `halyard remote` lists, reads and writes the folders another device shares with you, and `halyard share` shares a folder for one session with a device that isn't paired, through a one-shot code.
- (core) The `fs/1` protocol for remote folders: list, stat, read and write inside a granted folder only, as verified, end-to-end encrypted chunks that resume after an interruption. Each request is an `audit` event on the local event stream.
- (core) Daemon API: `/v1/grants` lists, adds, edits and revokes grants, and `POST /v1/remote` runs an operation on another device's shared folder.
- (desktop) Drop links open in the app: **Receive…** downloads the drop into the receive folder with progress, then lists the files or shows the text with Copy.
- (core) `POST /v1/drops/receive` and `GET /v1/drops/receive/{id}` in the daemon API receive a link drop in the background with progress.
- (desktop) Settings → Visibility and the tray hide the device from devices that aren't paired, or show a hidden device for 10 minutes.
- (cli) `halyard recv --hidden` and `halyard daemon --hidden` hide the device for that run: no local-network announcement, and identity probes answered only for paired devices.
- (core) The receive setting `hidden` and `GET`/`POST /v1/visibility` in the daemon API.
- (desktop) Settings → Server sets the rendezvous server for transfers over the internet and one-time codes. A `halyard://receive` link now uses its code after you confirm, through the link's server for that run if Halyard has none, and what the other device sends waits in Receive.
- (core) The daemon API connects a running daemon to a rendezvous server (`GET`/`PUT /v1/server`) and uses one-shot codes (`POST /v1/codes/join`); receiving starts through a server connected while running.
- (desktop) Pair a device: on the Devices panel, Show my link creates a one-time pairing link to open on the other device, and Use a link pairs with a link or ticket from it. A `halyard://pair` link opens this with the link filled in.
- (cli) Pairing with a ticket: `halyard pair --ticket` shows a one-time ticket and `halyard://pair` link naming this device's addresses (local network, Tailscale, NetBird); `halyard pair <ticket or link>` on the other device pairs without typing a code or an address.
- (core) Ticket pairing in the daemon API: `POST /v1/pair/tickets` issues a ticket the daemon answers while it receives, `POST /v1/pair` uses one, and a `paired` event reports a device that used this device's ticket.
- (core) When a session ends, the event stream sends a last event for it without a peer, giving its final state.
- (desktop) Receiving in the app: while Halyard runs, in the window or the tray, paired devices can send to this device. Files go to Halyard in the Downloads folder, changeable on the Receive panel and under Settings → Receiving. Transfers through a one-shot code, or all of them with "Ask before receiving from paired devices", wait for Accept or Decline with a notification, and nothing is saved before you accept.
- (cli) `halyard daemon` receives from paired devices while it runs, into Halyard in the Downloads folder; `--no-receive` turns that off.
- (core) The daemon API sets where received transfers go and whether to ask first (`/v1/receive`), and lists and answers transfers that wait for an answer (`/v1/requests`, `requested` events). Nothing is written before one is accepted.
- (desktop) Sending to a device can pick the connection (automatic by default) and shows about how long it will take, from that connection's latest speed test.
- (desktop) The tray's hover text shows each running transfer's speed and time left.
- (desktop) A Devices panel lists paired devices and each way to reach them, with latency, and tests the speed of one connection or all of them. Settings → Devices chooses whether listing measures latency (on) and tests speed (off).
- (desktop) Transfers show their speed and time left while they run, and their average speed once done.
- (web) Transfers in the browser show their speed and time left while they run, and their average speed once done.
- (cli) `send`, `recv` and `status` show the transfer speed and the time left while a transfer runs, and the average speed once it is done.
- (cli) `halyard peers` lists each paired device's connections with their latency, measured while listing (`--no-latency` or `HALYARD_AUTO_LATENCY=0` to skip). `--test`, `--test=NAME` or `--test=NAME@CONNECTION` also runs a short speed test (`HALYARD_AUTO_SPEEDTEST=1` on every listing). `halyard send --via CONNECTION` sends over that connection only.
- (core) Transfers report their speed: the rolling speed over the last 5 seconds, the average since the transfer (re)started, and the time left, on each recipient, the session, and progress events (daemon API: `bytes_per_second`, `average_bytes_per_second`, `eta_seconds`). They appear after 2 seconds of data and are cleared while paused or waiting; a completed recipient keeps its average.
- (core) Daemon API: `GET /v1/peers` lists each paired device's connections, measured as the client asks (`latency`, default on; `speed`, default off), and `POST /v1/peers/{id}/test` measures one connection or all of them. The daemon lists `measure` in its capabilities.
- (core) A send target can name one of the device's connections (`via`: lan, tailscale, netbird, manual, punched or relay); the transfer then uses only that connection, with no fallback, and the relay still needs `e2e`. The daemon API accepts `via` on send targets.
- (core) An engine lists a paired device's connections (each discovery source it was found on, its saved addresses, punched and relay) and measures one or all of them: latency for all at once, then speed bursts one at a time. Results are kept for 5 minutes.
- (core) The `measure/1` protocol: a paired device answers latency pings and short speed bursts over any connection (direct, punched or relayed), at most one burst per peer and connection every 30 s, capped at 32 MiB and 3 s; others are refused as not paired.
- (desktop) The first-run tour now covers sending by drag and drop, the encryption choice, the tray and Help; Settings walks through Updates the first time it opens.
- (desktop) Help → Documentation opens this documentation in its own window; it's built into the app, so it works offline.
- (desktop) The full changelog, with search and filters, from Help → Changelog and from Settings (on macOS also the menu bar's Help menu); it's built in, so it works offline. The Help menu can also replay the tour.
- (cli) `halyard update` and `--check` list the changes since your version, required actions first (also in `--json`); with required actions, or a list that couldn't be verified, it asks first or needs `--yes`.
- (desktop) Before installing an update, the app shows what it changes from your version, required actions first; the list comes from a changelog signed with the release key and is never shown unverified.
- (desktop) Settings → Updates: check, download, restart to install, or discard a downloaded update; choose how often to look and the channel. Copies that can't replace themselves link to the release page.
- (server) `advisory_check`: the server looks for newer Halyard releases daily, logs them (as a warning when critical) and reports them at `GET /v1/admin/advisory`. Off by default; it never updates the server.
- (cli) `halyard update` installs the newest release in place, verified with Halyard's release key first; `--check` only reports, `--channel beta` follows pre-releases. Package-managed copies are left to their package manager.
- (desktop) Update checks: daily by default on the stable channel, or weekly, only when you ask, or never; a beta channel. Updates are verified with Halyard's release key and never install without you.
- (core) Signed releases: one update manifest per channel (the Wails updater's endpoint format) with a SHA-256 digest and an Ed25519 signature per file; `core/pkg/update` verifies it without Wails, and maintainers sign with `halyard-release` and `deploy/releases/publish.sh`.
- (core) `GET /v1/version` also lists the daemon's `capabilities` (`Client.About` in Go), so clients show a feature only where the running daemon offers it.
- (cli) `halyard cancel ID` stops a transfer and deletes what it saved (a send's outbox, a receive's partial data); it can't be resumed afterwards.
- (core) The daemon API cancels sessions at `POST /v1/sessions/{id}/cancel` (`Client.Cancel` in Go) and reports a `canceled` event.
- (desktop) Cancel a transfer from its row in Transfers, after a confirmation.
- (desktop) Send from the app: drop files or folders on the window, choose them, or type text; pick one or more paired devices (each with where it was found) and the encryption, with a confirmation before sending unencrypted. Each transfer shows the path it took.
- (core) A send's session info carries its text, as a receive's already did, so the daemon API (`GET /v1/sessions`) and clients can tell text sends apart.
- (web) A new default look, Halyard: signal-flag blue on quiet neutrals, with the Geist typefaces bundled. One-shot codes show a signal-flag pennant above each digit.
- (desktop) A new default look, Halyard: signal-flag blue on quiet neutrals, with the Geist typefaces bundled; each device has a two-flag mark derived from its ID.
- (desktop) The desktop app opens on the workspace: Transfers lists this device's transfers (also those started with the `halyard` command) with pause and resume; Receive shows the command to use until its screen arrives. Startup, Workspace and Appearance moved to **Settings**.
- (web) The start page is a workspace: Send, Receive and this tab's Transfers as panels you can drag, resize, hide and add back, on a snapping grid or placed freely (Arrange → Tidy snaps them back), with Simple, Standard and Power presets and Reset; by keyboard, focus a panel's handle and press Space, then the arrow keys (Shift resizes). The layout is kept on this device; narrow screens show one column with Move up and Move down. Settings → Workspace sets the layout mode and what opens first (the workspace, or one panel full size). `/send` and `/receive` still open those pages.
- (core) The daemon API streams session events at `GET /v1/events` (`Client.Events` in Go), so other programs can follow transfers as they happen.
- (desktop) The desktop app's first build: Halyard in its own window, with a tray icon, one running copy at a time, and the Appearance area.
- (desktop) A tray menu with running transfers (pause or resume all), quick actions, Do not disturb, updates, About and Quit; closing the window asks once whether to keep running in the tray, and Halyard can open at login, optionally in the tray only.
- (desktop) Desktop notifications when a transfer is received, delivered, or fails, and `halyard://` links (pairing tickets, one-shot codes, drops) that open the app at that flow.
- (desktop) The desktop app runs transfers itself, or uses `halyard daemon` when one is running; sessions started with the CLI show in it and can be paused and resumed there.
- (server) Deployment files in `deploy/`: a Docker image (distroless, non-root, web app and docs built in), `compose.yaml`, a systemd unit, and an example configuration.
- (server) Self-hosting guide (Docker, Compose, systemd, configuration, limits, reverse proxy, administration) and an OpenAPI description of the server's HTTP API, checked against its routes and types.
- (web) Appearance (Menu → Appearance): looks (Halyard's Harbor, Kelp, Ember, Dimmed, and High contrast light, and Crystal Neuo's six materials), mode (System, Light, Dark, High contrast), density, platform style, and text size, applied before the first paint.
- (web) Your own looks: duplicate any look or start on a material, change its colours for light and dark, corners, and type face, with a live preview and contrast checks (below WCAG AA can't be saved); export and import them as files.
- (web) Guided tours: a first-run tour and short tours for Send and Receive, keyboard-operable, shown once and replayable from Help.
- (web) A Help page (Menu → Help) that works offline, with **Save the documentation for offline use**; documentation pages you read are kept offline too.
- (web) A menu on every page with **Changelog** (the whole changelog, searchable and filterable, offline), the documentation, and the running version.
- (web) Updates are shown before they apply: when a new version is deployed, the web app lists its changes, required actions first, and reloads into it only when you choose **Update now** (after acknowledging any required actions).
- (server) Serves the documentation at `/docs/` (built in with `bun run embed:docs`, or from `docs_dir`); `/docs/a/b` serves the page `a/b`.
- (cli) `send --join` is repeatable and combines with `--peer`, to send one session to several recipients that are not paired.
- (web) Send to several recipients at once by entering their codes; each recipient has its own connection and progress, and a browser can be one recipient of a multi-recipient session.
- (web) The web app shows a demo server's limits, says what the browser can and cannot do (always end-to-end encrypted, no unencrypted mode, no local-network-only transfers, files held in memory), and explains when the server cannot be reached.
- (web) Link drops in the browser: open a drop link (`/d/ID#KEY`) to download and verify it, or create one from Send with **Create a link instead**. Uploads (tus) and downloads (Range) continue after a page reload.
- (web) Send and receive in the browser with one-shot codes: create a code or link, or enter one, to transfer files or text with a CLI device or another browser over WebRTC. Every chunk is checked against its BLAKE3 hash and the manifest's Merkle root; zstd chunks are decoded when the optional zstd WASM module loads.
- (cli) One-shot codes: `halyard send --code` / `recv --code` show a code (`17-4821-7703`) through the server, and `--join CODE` uses one, to transfer with a device or browser you have not paired with; the code works once and the trust lasts for that run only.
- (server) One-shot code slots: `ticket_issue` with `code: true` returns a short number that locates the device until it disconnects; `register` and `peer` carry the transports a device accepts.
- (web) Browser cryptography matching the core (WebCrypto Ed25519, X25519, HKDF, AES-256-GCM; SPAKE2 on `@noble/curves`), checked against published test vectors.
- (core) Test vectors for the handshake, content-key wrapping, chunks, drops, and manifest signatures (`core/pkg/secure/testdata/vectors.json`).
- (web) Web app shell: an installable PWA (manifest, icons, service worker with update prompt) built from a shared UI layer (`packages/ui`: translations, Tailwind, icons) that the desktop app will reuse; halyard-server embeds it.
- (cli) `halyard drop send|list|get|delete`: leave end-to-end encrypted files or text on a server for a device that is offline, sealed to a paired device or shared by a link that holds the key; uploads and downloads resume.
- (server) Store-and-forward drops: reserved over the control channel, uploaded with the tus 1.0.0 core protocol, downloaded with Range support, deleted when fetched (sealed drops) or expired; new limits `drop_ttl` and `drop_storage`.
- (core) Drop format (`HLYDROP1`): a whole `e2e` session in one file, with the content key sealed to a device's identity key or carried in a link.
- (cli) `halyard changelog` shows the changelog built into this version, filtered by `--since`, `--until`, `--type`, `--component`, `--search`, and `--actions`, or as `--json`.
- Changelog data: `CHANGELOG.md` is checked (version headings, sections, component tags; errors name the line) and turned into `changelog.json`, which the apps and the CLI build in.
- (server) Serves the web app: the build embedded at build time (`bun run embed:web`), a directory set by `web_dir`, or a placeholder page when built without it.
- (server) Admin API behind `admin_token` (absent without it): list, add, and lift bans (a ban disconnects the device and ends its relays at once), and change limits and `usage_retention_days` (default 30) at run time.
- (server) Quotas for the demo profile (none by default when self-hosting): bytes per relay, bytes per day per device and per IP, bandwidth, relays at once, relay lifetime, requests per minute; limits reached are reported as `quota_exceeded` with the limit named. `trust_forwarded_for` takes client addresses from `X-Forwarded-For` behind a reverse proxy.
- HTTP-only mode: where WebSockets are blocked, devices reach halyard-server and its relay over plain HTTPS (POST to send, long-poll GET to receive, numbered so lost requests are retried without loss); `--server https://HOST` uses it directly.
- (server) Ciphertext relay: refuses sessions not declared `e2e`, forwards frames one at a time (no queues), drops relays not joined within 30 s, never logs or stores relayed bytes.
- (server) Rendezvous and signaling (protocol v1): device authentication with optional instance token and bans, registration, lookup, tickets (1 min–1 h, expired ones removed), signal forwarding that never logs signal data, and STUN on `stun_listen`.
- (server) `GET /healthz`, `GET /version`, and `GET /v1/config` (profile, whether a token is required, and the quota limits clients should show).
- (server) `halyard-server` with `self-host` (no limits) and `demo` (quotas) profiles, configured by a TOML file, `HALYARD_SERVER_*` environment variables, and flags; `--check-config` validates and prints the effective configuration.
- User guide: Networks (LAN, Tailscale/Headscale, NetBird cloud and self-hosted, internet through a server, changing networks, troubleshooting).
- (core) WebRTC data-channel transport (`webrtc:DEVICE-ID`, pion/webrtc v4) signaled through the rendezvous server, for browser peers; `recv --server` accepts it. The session handshake binds to the DTLS fingerprints in the SDP.
- (core) A link that breaks mid-transfer is re-dialed over any path for up to a minute; the recipient asks only for missing chunks.
- (cli) `--auto-resume` / `HALYARD_AUTO_RESUME=1`: keep retrying unreachable recipients (peer state `waiting`) until a path returns. Daemon API: peer state `waiting`.
- (core) Connection migration: a sending device that changes networks moves its direct QUIC connection to the new addresses without restarting the transfer.
- (core) Device identity stored in the OS keychain, with an owner-only key file fallback; each state directory keeps its own key.
- (core) Pairing with a one-time 8-digit code (SPAKE2) or a ticket.
- (core) End-to-end encryption by default (AES-256-GCM, forward-secret pairwise keys, one content key per session); `transport` and `none` modes on request.
- (core) Content-defined chunking, BLAKE3 chunk hashes with a Merkle root, and per-chunk zstd compression that skips incompressible data.
- (core) Transfers resume after pause, disconnects, and restarts of either side, fetching only missing chunks; files appear only after every byte is verified.
- (core) One session to several recipients, with independent progress and optional seeding between recipients.
- (core) Optional split into parts that can be received separately.
- (core) Text and clipboard snippets.
- (cli) `halyard send`, `recv`, `resume`, `status`, `pause`, `pair`, `version`, and `daemon`, with `--json` output and shell completions.
- (cli) Local daemon API on an owner-only socket with token authentication.
- Documentation site with a user guide, a developer guide (embedding, wire protocol, crypto scheme with test vectors), a CLI reference, and an interactive daemon API reference; it works offline.
- (core) LAN transport: direct QUIC between machines (`lan:HOST:PORT` addresses for `recv --listen`, `send --peer NAME@ADDRESS`, and `pair --addr`); the session handshake is bound to the QUIC TLS session.
- (core) LAN discovery over mDNS (`_halyard._udp`), not yet used by the CLI.
- (cli) `--server URL` / `HALYARD_SERVER` (and `--server-token` / `HALYARD_SERVER_TOKEN`) connect to a rendezvous server: sends can hole-punch or use the relay, and `recv` accepts through it.
- (core) Path selection: without an explicit address, a send tries saved direct addresses, then hole-punched QUIC, then the relay; each recipient reports `path` and `fallback` (CLI summary, `--json`, daemon API).
- (core) Relay transport through halyard-server (e2e sessions only; other modes are refused before any byte is sent); not yet used by the CLI.
- (core) NAT hole punching for QUIC (STUN on the same socket, punch packets, parallel dials); not yet used by the CLI.
- (core) Rendezvous client (`core/pkg/rendezvous`): authenticate, register, look up devices, tickets, signaling, relay allocation; not yet used by the CLI.
- Rendezvous, signaling, and relay protocol v1 (developer guide), with its Go types in `core/pkg/proto`.
- (cli) `halyard peers` lists paired and discovered devices with their sources (`lan`, `tailscale`, `netbird`, `manual`); `send --source SOURCE` and `--peer @SOURCE` pick devices by source. Daemon API: `GET /v1/peers`, `source` on send targets.
- (cli) `recv --listen lan:...` announces the device on the local network (mDNS).
- (core) Overlay probe: Tailscale/NetBird peers are listed only when they answer a signed Halyard hello; any Halyard listener on QUIC now answers probes with its device ID.
- (core) NetBird peer list from `netbird status --json` (NetBird cloud and self-hosted) and a `netbird` QUIC transport; not yet used by the CLI.
- (core) Tailscale peer list from `tailscale status --json` (Tailscale cloud and Headscale) and a `tailscale` QUIC transport for tailnet addresses; not yet used by the CLI.
- (cli) `halyard help pairing|encryption|paths`, a man page, and bash/zsh/fish/PowerShell completions (`halyard completion <shell>`).

### Changed

- (core) `PUT /v1/receive` keeps the settings the body leaves out, instead of resetting them.
- (core) The identity probe is mutual: the prober sends its own hello first (signed under `halyard/probe-hello/v1`), so a hidden device can answer paired devices only. Devices must run the same version to find each other on Tailscale and NetBird.
- (web) The Arrange menu groups **Add panel** and **Presets** in submenus.
- (desktop) The Arrange menu groups **Add panel** and **Presets** in submenus.
- (desktop) The tray tooltip reads "Halyard: …" (no dashes in the interface's text).
- (cli) With `halyard daemon` (or the desktop app) running, `halyard send` starts its session there, so it shows in every client.
- (server) The log names devices by their full ID, and the admin ban routes also accept the ID as `halyard pair` shows it (grouped with dashes, any case). Before, the log showed only 8 characters, too few to ban a device.
- (web) The interface is built on the Crystal Neuo design system: its buttons, fields, menus, dialogs, and notices, in light or dark mode following the system setting. Its looks, modes, density, and platform styles become choices in Appearance.

### Fixed

- (core) A received folder's session lists only its files: folders no longer count as files, so "6 files" for a folder of 5 now says 5, and `halyard recv` no longer prints a "saved" line for each folder.
- (desktop) A finished transfer could stay listed as running in the tray, and its notification could be missed, when its last event arrived before the transfer was marked done.
- (desktop) The tray's Send files…, Send text… and Receive… bring that panel into view, instead of saying the screen doesn't exist yet.
- (web) Escape closes the changelog from its search field, and focus returns to the menu button that opened it.
- (desktop) Escape closes the changelog from its search field, and focus returns to the menu button that opened it.
- (core) Listing devices with latency only no longer drops a connection's speed from an earlier test.
- (desktop) The app honours `HALYARD_PEER_PORT` like the CLI, so it finds Tailscale and NetBird devices that listen on another port.
- (web) Escape closes the changelog while its search field has focus (Safari kept it to clear the field).
- (desktop) The window no longer flashes a dark or blank frame as it opens: it appears once the page has painted, in the colours of your look.
- (desktop) Guided tours on Linux showed wide gaps between words and no step numbers; tours now use the app's typeface and colours.
- (core) A recipient that could not be reached at all ended its part of the session without a `failed` event, so event consumers never learned of it.
- (core) Two Halyard processes could use the same state directory at once and share session journals; the second now stops and names the process that holds it (`engine.StateInUseError` for programs embedding the engine).
- (web) Installed-app icons: Android launchers no longer crop the sails, and the iPhone home-screen icon no longer has black corners. Browsers that ask for `favicon.ico` now get one.
- (server) The documentation at `/docs/` now shows Halyard's icon in the browser tab.
- (server) When a relay hit a limit, the sending device saw only the connection end, not why. Both devices now get the reason.
- (core) A relayed transfer that went over a server limit kept reconnecting, through a new relay each time, and never showed the error. It now stops with the limit named.
- (web) The changelog showed Markdown marks (`**`, backticks) in entries, and searching across them found nothing.
- (cli) `--json` printed a second object (the error) after the session result when a session did not complete; it now prints only the result, which carries the error.
