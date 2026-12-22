# Halyard

Encrypted, resumable transfers between your devices: across a room, across
your Tailscale or NetBird network, or across the internet.

Send files, folders or text to the devices you've paired, or to anyone with a
one-time code. Transfers pick up where they stopped after a dropped
connection, a closed laptop or a network change. Free and open source, and
the server is yours to run.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="apps/docs/public/images/web-home-dark.png">
  <img alt="The Halyard web app: Send and Receive panels, each with a one-time code" src="apps/docs/public/images/web-home-light.png">
</picture>

<p>
  <img alt="The desktop app's Send panel, sending to a paired device end to end" src="apps/docs/public/images/desktop-send.png" width="49%">
  <img alt="The desktop app's Statistics screen with charts of bytes per day and transfers by result" src="apps/docs/public/images/desktop-statistics.png" width="49%">
</p>

## What it does

- **Finds the best way through.** The local network first, then your
  Tailscale or NetBird network, then the internet (direct when it can punch
  through, relayed when it can't), and it tells you which one it used.
- **Encrypts end to end.** With AES-256-GCM, keyed by a handshake between the
  two devices; a relay only ever carries ciphertext. Devices are paired once,
  by a short code or a link.
- **Resumes.** Content is split into chunks that are checked and kept as
  they arrive, so an interrupted transfer continues instead of starting over.
- **Works in a browser too.** The web app sends and receives with one-time
  codes and drop links, with nothing to install.
- **More than one-off sends.** Shared and synced folders between paired
  devices, latency and speed tests per connection, WebAssembly plugins, and
  anonymous transfers.
- **Quiet.** No accounts, and no telemetry. Statistics are off unless you
  turn them on, and stay on your device.

It comes as the `halyard` command (and a background daemon with a local API),
a desktop app for Linux, macOS and Windows, a web app, and `halyard-server`
for the rendezvous, relay and web app.

## Getting it

Download the command, the desktop app or the server from
[Releases](https://github.com/AnoRebel/halyard/releases), for Linux, macOS
and Windows on x64 and arm64; the server image is
`ghcr.io/anorebel/halyard/halyard-server`. Copies you downloaded update
themselves, after checking the update is signed with Halyard's release key.

To build from source you need Go and Bun (`mise install` gets the pinned
versions):

```sh
bun install
bun run build:cli       # bin/halyard
bun run build:server    # bin/halyard-server
bun run build:desktop   # bin/halyard-desktop (needs GTK 4 and WebKitGTK 6.0 on Linux)
```

## Documentation

The documentation is in [`apps/docs/content`](apps/docs/content): the user
guide, the CLI reference, self-hosting, and a developer guide for building
on Halyard (the protocol, the daemon API, plugins, signed releases). It is
also served by `halyard-server` at `/docs/`, and built into the desktop app
as its offline Help.

## Repository

| | |
| --- | --- |
| `core/` | The transfer engine and the `halyard` command (Go) |
| `server/` | `halyard-server` (Go) |
| `apps/web`, `apps/desktop`, `apps/docs` | The web app, the desktop app (Wails), the documentation site |
| `packages/ui` | The interface both apps share |

`AGENTS.md` has the commands and the rules the code follows.

## Contributing

Changes arrive as pull requests against `dev`; finished work moves from `dev`
to `main`. Changes that alter behaviour update the documentation and add an
entry to [`CHANGELOG.md`](CHANGELOG.md).

AI-assisted contributions are welcome, and must say so. State in the pull
request that AI was used and give the reasoning behind the change — what
problem it solves and why this is the right way to solve it. A patch nobody can
explain is not reviewable, whoever or whatever wrote it.

To report a security problem privately, use the repository's **Security** tab
(Report a vulnerability) rather than an issue.

## Licence

Apache-2.0. See [LICENSE](LICENSE).
