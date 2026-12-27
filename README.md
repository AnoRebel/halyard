<p align="center">
  <img src="brand/banner.gif" width="800" alt="Halyard sends a file from a laptop to a desktop in chunks. The connection drops, the transfer resumes over Tailscale, and the sail rises to the top as the last chunk arrives.">
</p>

<p align="center">
  <a href="https://github.com/AnoRebel/halyard/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/AnoRebel/halyard/ci.yml?branch=main&label=CI"></a>
  <a href="https://github.com/AnoRebel/halyard/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/AnoRebel/halyard?sort=semver"></a>
  <a href="apps/docs/content/1.user-guide/20.android-app.md"><img alt="Android 11 or later" src="https://img.shields.io/badge/Android-11%2B-3ddc84?logo=android&logoColor=white"></a>
  <a href="https://github.com/AnoRebel/halyard/pkgs/container/halyard%2Fhalyard-server"><img alt="Server image on ghcr.io" src="https://img.shields.io/badge/image-ghcr.io-blue?logo=docker&logoColor=white"></a>
  <a href="core/go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/AnoRebel/halyard?filename=core%2Fgo.mod"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/github/license/AnoRebel/halyard"></a>
</p>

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

<p>
  <img alt="The Hoist start page: a large Send panel, Receive and a status strip beside it, Transfers below" src="apps/docs/public/images/web-layout-hoist.png" width="49%">
  <img alt="The desktop app's Station start page: paired devices, a send pad aimed at one, and its connections" src="apps/docs/public/images/desktop-station.png" width="49%">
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
  devices (each can leave out what it doesn't need), latency and speed tests per connection, WebAssembly plugins, and
  anonymous transfers.
- **Your start page.** Arrange the panels yourself, or switch to Hoist
  (sending first), Signal log (every transfer, newest first) or, in the
  desktop app, Station (your devices first). Every transfer shows each
  recipient's route and encryption.
- **Quiet.** No accounts, and no telemetry. Statistics are off unless you
  turn them on, and stay on your device.

It comes as the `halyard` command (and a background daemon with a local API),
a desktop app for Linux, macOS and Windows, an Android app, a web app, and `halyard-server`
for the rendezvous, relay and web app.

## Compared with other tools

From each project's public documentation, as of December 2026; "No" means not
offered, or not in its documentation. Halyard is new, and its
Android app is experimental. The [comparison page](apps/docs/content/1.user-guide/19.compared.md) cites a source for each tool's less obvious cells and says where the others fit better.

| | Halyard | LocalSend | croc | magic-wormhole | PairDrop | Syncthing | Taildrop |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Command line | Yes | No | Yes | Yes | No | Yes | Yes (`tailscale file`) |
| Desktop app | Yes | Yes | Third-party | Third-party | Browser or PWA | Web interface | Yes |
| Phone apps | Android (experimental), iOS (untested) | Yes | Third-party | Third-party | Browser or PWA | Android (community fork), iOS third-party | Yes |
| In a browser, nothing to install | Yes | Yes | Yes | No | Yes | No | No |
| Local network without internet | Yes | Yes | Yes | Yes, with a local server | Yes | Yes | Over your tailnet |
| Across the internet | Yes: direct when possible, else relay | No | Yes, through a relay | Yes, direct or relay | Yes, through a TURN relay | Yes, direct or relay | Over your tailnet |
| Finds Tailscale and NetBird peers | Yes | No | No | No | No | No | Tailscale only |
| Encryption | End to end (AES-256-GCM); a relay only sees ciphertext | TLS between the two devices | End to end (PAKE) | End to end (SPAKE2) | WebRTC (DTLS) | TLS between devices | WireGuard |
| Resumes an interrupted transfer | Yes | No | Yes | No | No | Yes | Yes, for an hour; not to macOS or iOS |
| One-time codes | Yes | No (a PIN can confirm) | Yes | Yes | Yes | No | No |
| Delivery to someone offline | Yes (drops) | No | Yes (stored mode, opt-in) | No | No | No (syncs when both are online) | No |
| Folder sync | Yes | No | No | No | No | Yes (its main job) | No |
| Account needed | No | No | No | No | No | No | Tailscale account; your own devices only |
| Run your own server | Yes | Not needed | Yes (relay) | Yes (mailbox and relay) | Yes | Yes (relay, discovery) | Headscale (third-party) |
| Licence | Apache-2.0 | Apache-2.0 | MIT | MIT | GPL-3.0 | MPL-2.0 | BSD-3-Clause (client) |

## Getting it

Download the command, the desktop app or the server from
[Releases](https://github.com/AnoRebel/halyard/releases), for Linux, macOS
and Windows on x64 and arm64; the server image is
`ghcr.io/anorebel/halyard/halyard-server`. The downloaded `halyard` command
and desktop app (the macOS `.app`, the Windows `.exe` and the Linux AppImage)
update themselves, after checking the update is signed with Halyard's release
key; the `.deb` and `.rpm` update with your package manager.
Set `V` to the latest version, and use `arm64` on ARM machines.

**iPhone and iPad:** there is an app, but nobody has tried it on a real device
yet. Testing one needs a Mac, and the maintainer doesn't have one. If you want
to try it or help, issues and pull requests are very welcome: see
[trying it](apps/docs/content/1.user-guide/21.iphone-app.md) and
[working on it](apps/docs/content/2.developer-guide/11.ios.md).

**Linux**

```sh
V=0.4.0; base=https://github.com/AnoRebel/halyard/releases/download/v$V
curl -fLO "$base/halyard-$V-linux-amd64" -fLO "$base/SHA256SUMS"
sha256sum --ignore-missing -c SHA256SUMS
install -Dm755 "halyard-$V-linux-amd64" ~/.local/bin/halyard
# desktop app: the AppImage (updates itself), or the .deb / .rpm
curl -fLO "$base/halyard-desktop-$V-linux-amd64.deb" && sudo apt install "./halyard-desktop-$V-linux-amd64.deb"
```

**macOS**

```sh
V=0.4.0; base=https://github.com/AnoRebel/halyard/releases/download/v$V
curl -fLO "$base/halyard-$V-darwin-arm64" -fLO "$base/SHA256SUMS"
shasum -a 256 --ignore-missing -c SHA256SUMS
chmod +x "halyard-$V-darwin-arm64" && sudo mv "halyard-$V-darwin-arm64" /usr/local/bin/halyard
# desktop app
curl -fLO "$base/halyard-desktop-$V-darwin-arm64.app.zip" && ditto -x -k "halyard-desktop-$V-darwin-arm64.app.zip" /Applications
```

**Windows** (PowerShell)

```powershell
$V = "0.4.0"; $dir = "$env:LOCALAPPDATA\Programs\Halyard"
New-Item -ItemType Directory -Force $dir | Out-Null
Invoke-WebRequest "https://github.com/AnoRebel/halyard/releases/download/v$V/halyard-$V-windows-amd64.exe" -OutFile "$dir\halyard.exe"
[Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";$dir", "User")
# desktop app: download and run halyard-desktop-$V-windows-amd64.exe
```

The apps aren't signed with Apple or Microsoft certificates yet: on macOS open
the app the first time with right-click → **Open**, on Windows choose **More
info → Run anyway**. The [install guide](apps/docs/content/1.user-guide/01.install.md)
has the details, checksums on Windows included.

### First transfer

```sh
halyard pair --name desktop                 # on the laptop: shows a code such as 4821-0937
halyard pair 4821-0937 --name laptop        # on the desktop
halyard recv --keep --dest ~/Downloads      # on the desktop: wait for transfers
halyard send --peer desktop ./report.pdf ./photos            # on the laptop
halyard send --peer desktop --text "meeting moved to 3pm"
```

Over the internet, or with someone you haven't paired with, use a one-time
code through a server: `halyard recv --server wss://YOUR-SERVER/v1/ws --code`
prints a code, and `halyard send --server wss://YOUR-SERVER/v1/ws --join CODE ./file`
sends to it. The web app does the same in a browser.

### Building from source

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
