# Changelog

All notable changes to Halyard are documented here. The format follows
[Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/) and versions
follow [Semantic Versioning](https://semver.org/). Entries may start with a
component tag: (cli), (desktop), (web), (server), (core). Steps users must take
go under "Action required", which comes first in a version.

## [Unreleased]

## [0.5.0] - 2026-12-29

### Added

- (web) The start screen can be turned off: **Settings → Appearance → Show the start screen when Halyard opens**. The same in the desktop and phone apps.

### Fixed

- (core) Sending with a one-time code works when the two devices are already paired. It failed with "matches 2 peers".
- (core) Updated the libraries that carry transfers (QUIC, WebRTC), with their latest fixes, such as for recovering lost packets. Devices and servers on 0.4.0 and this version work together.
- (web) When something fails, less of the app stops with it: one transfer that can't be shown no longer takes the whole list away, and a failure in the top bar, a dialog or the update notice no longer replaces the page. The same in the desktop and phone apps, where each device and each part of a Settings section also runs on its own.

## [0.4.0] - 2026-12-27

### Added

- (desktop) The Android app can be locked: **Settings → App lock**. You unlock it with your fingerprint, your face or the phone's PIN. Transfers go on while it is locked, and notifications don't show names. It is off until you turn it on.

### Fixed

- (desktop) The Android app follows your phone's light mode. It was always dark, and on a phone in light mode the clock and battery at the top couldn't be read.

### Security

- (core) Updates are also signed for their version, app, channel and system, and `halyard update` and the desktop and Android apps check that. Before, someone who took over the place where updates are published could have offered an older Halyard file as a new version. They could not have offered a file that Halyard didn't sign.

## [0.3.1] - 2026-12-27

### Added

- (desktop) Halyard's iPhone app can be added to AltStore and SideStore as a source, so they install it and tell you about new versions. Nobody has tried it on a real iPhone yet.
- (web) A short start screen: Halyard's sails and name are hoisted while the page loads. It stays still if your system asks for less motion. The same in the desktop and phone apps.

### Fixed

- (desktop) The Android app starts in your phone's light or dark mode, without a dark or black flash first.
- (web) A tour's highlight stays on its button when something new on the page, such as an opened link, pushes it down. The same in the desktop and phone apps.

## [0.3.0] - 2026-12-26

### Action required

- (core) If you leave files out of a synced folder, update Halyard on both devices before they sync again. Up to 0.2.0, files left out on one device (with `--include` or `--exclude`) could be deleted on the other. Until both are updated, the updated device refuses to sync such a folder.

### Added

- (desktop) In the Android app, received files can go to a folder you choose: **Change** in **Receive**, or **Settings → Receiving**. Android asks once for access to your files.
- (desktop) The Android app has **Shared folders**, **Synced folders** and **Plugins** in **Settings**. Folders are shared and synced while Halyard is open.
- (desktop) **Choose what to sync** on each synced folder: leave out folders this device doesn't need, for example to save space on a phone. When you join a synced folder, you can choose before anything is copied.
- (desktop) **Settings → Devices** lists every paired device with its connections and the folders you share and sync with it.
- (cli) `halyard sync folders`, `halyard sync skip` and `halyard sync unskip` list the folders inside a synced one, leave some out on this device, and sync them again.
- (desktop) An iPhone and iPad app to try, `halyard-ios-VERSION-unsigned.ipa`. It starts in a simulator, but nobody has tried it on a real device yet: help is welcome.
- (desktop) When a new version is out, Halyard tells you: a notification, and a window with what's new and any steps you need to take. An **Update available** button stays until you update. Nothing installs by itself, and it stays quiet if you look for updates only when you ask, or never.
- (cli) Commands mention a new version and what's new in it when they finish, at most once a day and only in a terminal. `HALYARD_NO_UPDATE_CHECK=1` turns it off.

### Changed

- (core) A synced folder you add, change or remove takes effect at once, instead of within 30 seconds.

### Fixed

- (core) Syncing a folder with `--include` or `--exclude` on only one device no longer deletes the left-out files on the other, or copies them to the device that leaves them out.
- (core) Closing Halyard waits a moment for running transfers to stop, so an anonymous transfer leaves no files behind.
- (core) A synced folder shows when it was last in sync on both devices, not only on the one that started the sync.

## [0.2.0] - 2026-12-25

### Added

- (desktop) Settings → Appearance → **See-through window** lets a little of what is behind Halyard show through its background, from the next start. **Blur what is behind** asks the system to blur it (on Linux, where the compositor supports it) and **Background opacity** sets how much shows. Off by default; high contrast and the system's reduced transparency setting keep the background solid.
- (desktop) **About Halyard**, in the tray and the Help menu, shows the version and license, with links to the changelog and the source code. The tray's item used to open the start page only.
- (desktop) An experimental **Android app**, for Android 11 and later: `halyard-android-VERSION-arm64.apk` on the releases page, which keeps itself up to date (**Settings → Updates**) unless a store or an app such as Obtainium installed it. **Settings → Running in the background** asks the phone to let long transfers finish with the screen off, and notifications show progress and have buttons to pause, resume, cancel, try again, open the folder, accept or decline, and choose files.
- (desktop) The Android app scans Halyard's QR codes with the camera: to pair, to receive with a one-time code, or to open a drop link. It always asks before it does anything.
- (core) Three transfers run at once in each direction, and the rest wait their turn. A transfer can have a high, normal or low priority: higher ones start first, and a high one pauses a lower one being sent, which goes on afterwards by itself. Devices that are away don't hold up others.
- (cli) `halyard limits` shows and sets how many transfers run at once, `halyard send --priority` and `halyard priority` say which go first, and `halyard priority --top` moves a waiting one up.
- (core) A receiver can take only some files of a transfer, and get others later: a paired sender keeps them for 7 days. It can also take single files out of a ZIP file, password protected ones included, and only the needed parts are transferred.
- (desktop) **Choose files…** on an incoming transfer takes only some of its files, also from inside a ZIP file. **Get more files…** gets others later.
- (desktop) In **Transfers**, a waiting or running transfer can get a high or low priority or move to the top. **Settings → Receiving** says how many run at once.
- (desktop) With more than five transfers, **Transfers** gets search, filters, sorting, and actions for several at once. Finished ones can be taken off the list.
- (web) When several files or a ZIP file arrive, the browser asks before it takes them: accept, decline, or **Choose files…** to take only some, also from inside a ZIP file. **Get more files…** gets others later from another browser, while both tabs are open.
- (desktop) Files and folders can get another name before they are saved, with the pencil in the list of an incoming transfer (**Choose files…**, or **Rename…** for a single file). Files you send can get one, too.
- (web) A pencil gives files another name: before you send them, before you accept them, and before you download them.
- (cli) `halyard recv --rename OLD=NEW`, `halyard files --get --rename` and `halyard send --rename` save or send files and folders under another name.
- (web) **Transfers** says how long each transfer took. Point at it or tap it to see when it started and ended.
- (desktop) **Transfers** says how long each transfer took, pauses included. Point at it or tap it to see when it started and ended.
- (cli) A finished transfer's summary says how long it took, and `--json` has `started_at` and `ended_at`.
- (web) The logo is animated: its sails go up when Halyard opens, and it rocks while something is being transferred. It stays still if your system asks for less motion.
- (desktop) The logo is animated: its sails go up when Halyard opens, and it rocks while something is being transferred. It stays still if your system asks for less motion.
- (web) With more than five transfers, **Transfers** gets search, filters, sorting and **Clear finished**.
- (cli) `halyard recv --only` takes just the files matching a pattern, and `halyard files` lists a transfer's files and gets more of them.
- (core) Programs that embed the engine can send from sources that aren't files on disk, such as Android documents, with `engine.Config.OpenSource`.
- (desktop) A small **quick send** window sends files or text without opening the rest of Halyard: **Send…** in the tray, or `halyard-desktop --send FILE`. It can also send to a device that is off right now: it goes out when the device is back.
- (core) A send can wait for a device that can't be reached (`wait` in the daemon API's send request), without turning on automatic resuming for everything.
- (desktop) **Send with Halyard** can be in your file manager's right-click menu on Linux and Windows, and a keyboard shortcut can open quick send from any program. Both are off until you turn them on in **Settings → General**. On macOS, Halyard is under **Open With** in Finder.
- (desktop) In the Android app, sharing opens quick send as a small panel over the app you are in, and brings you back there. It also opens from a quick settings button, a widget, and the menu of Halyard's icon, and your devices can be in the share menu.

### Changed

- (desktop) The tray's **Send files…** and **Send text…** are now one item, **Send…**, which opens the quick send window.
- (desktop) The list of devices to send to shows your saved devices at once, instead of waiting for the whole search.
- (core) Looking for devices searches the local network and Tailscale or NetBird at the same time, so it takes less time.
- (desktop) When a transfer waits for your answer and Halyard is open, the question pops up on whatever screen you are on. **Not now** leaves it in the Receive panel.
- (desktop) When Halyard opens at sign-in, it starts in the tray without a window, unless you turn that off in **Settings → General**.
- (desktop) (web) Drop-down lists follow your look on Android, on Windows and in Chrome-based browsers, instead of using the system's own list.
- (core) Transfers on a local network, Tailscale or NetBird use up to four connections at once, which is much faster on Wi-Fi that loses packets. Both devices need this version; with an older one, one connection is used.
- (desktop) Opening a pairing link shows a popup that asks before it pairs, instead of a banner at the top of the start page. A tour that is running makes way for it.
- (desktop) Settings shows one section at a time, with a list to pick from. **Shared folders**, **Synced folders**, **Plugins** and **Statistics** moved there from the top of the start page.
- (web) Settings shows one section at a time, and the menu item that opens it is now called **Settings**.
- (desktop) The documentation (**Help → Documentation**) opens on a page that links to each guide, has a tab per guide, and lists pages in reading order.
- (desktop) Plainer wording throughout. Errors say what happened and what you can do, with the technical message under **Details**, and an **i** icon beside a setting explains it. Some names changed: **Changelog** is **What's new**, *Relay* is *Through the server*, *In transit* is *Connection only*, a synced folder's *pair ID* is its *folder ID*, and the server's *instance token* is its password.
- (web) Plainer wording throughout. Errors say what happened and what you can do, with the technical message under **Details**. **Changelog** in the menu is now **What's new**.
- (server) The documentation at `/docs` has the same new first page, tabs and page order.

### Fixed

- (core) Sending to a device that paired by opening this one's link works without naming a connection. Halyard now looks for the device on the network when it has no saved address; before, it tried only this device.
- (core) A resumed transfer's progress goes on from what is already there, with the right time left. It used to start again from zero, although nothing was sent twice.
- (desktop) Opening at sign-in works for the Linux AppImage. It used to register a temporary path that was gone after a restart. Turned on before, it is repaired the next time you open Halyard.
- (desktop) On macOS 13 and later, a start at sign-in can stay in the tray. It used to always open the window.
- (desktop) On Linux desktops without a tray, closing the window quits Halyard instead of leaving it running unseen.
- (desktop) A transfer that can't reach the other device says so, also when a Halyard server was tried. It used to blame the server.
- (desktop) Scanning a code from a server without https says so, instead of calling the QR code incomplete.
- (core) When a sender pauses or the connection is lost, the receiver shows the transfer as paused instead of failed. What arrived is kept, and it goes on when the sender resumes.
- (cli) `halyard recv` goes on waiting after an interrupted transfer, until the sender resumes it. It used to stop, so resuming failed.
- (core) A transfer that couldn't be delivered says why, for example that the other device can't be reached, instead of only that it did not finish.
- (core) Pausing or cancelling a transfer could leave it stuck when the other device was reading slowly.
- (core) Sending finds a paired device again when its saved address no longer works, for example after the router gave it a new one.
- (core) Cancelling a transfer on the device that receives it stops the sender too. The sender used to reconnect and start again from the beginning.
- (desktop) A transfer that waits for your answer can be accepted or declined in **Transfers**, too. Some start pages, such as Station, didn't show the question.
- (desktop) Transfers are listed by the names of their files, in the tray's menu too. Sent ones showed only their size.
- (desktop) Transfers are listed with the newest first and stay in place. They changed places every second.
- (desktop) Transfers you are receiving have no **Pause** button any more, as only the sender can pause one and go on with it. The message of a failed one says what to do.
- (web) Transfers are listed by the names of their files, and earlier ones keep how they ended. They changed along with the newest one.
- (web) Resizing the window, turning the phone or choosing another start page no longer ends a running transfer or loses received files. What you chose to send stays, too.
- (desktop) Files and text you chose to send stay when you resize the window or choose another start page.
- (web) In **Signal log** the Send button is no longer cut off, and code fields keep their width in narrow panels.
- (desktop) In **Signal log** the Send button is no longer cut off. A transfer waiting for your answer shows at the top in Station and in narrow windows.
- (web) The window for scanning a code has a **Close** button.
- (web) A transfer notices at once when the other side closes its tab.
- (desktop) Notifications and the tray show sizes in the same units as the window.
- (desktop) Menus, popups, cards and other raised parts have their shadows back in most looks.
- (web) Menus, popups, cards and other raised parts have their shadows back in most looks.
- (desktop) On small screens the filters in **What's new** fold away, so the list of changes gets the room.
- (web) On small screens the filters in **What's new** fold away, so the list of changes gets the room.
- (web) On touch screens the menu button on each panel is no longer cut off at the top.
- (desktop) Opening or resizing a narrow window no longer shows a false "Something went wrong in the background" notice.
- (web) Resizing a narrow window no longer shows a false "Something went wrong in the background" notice.
- (desktop) On Linux, Halyard starts when the session bus isn't available, without notifications, instead of closing at once.
- (desktop) Quitting while Halyard is still starting works.
- (desktop) Choosing a transfer in the tray, or clicking its notification, opens Transfers with that transfer highlighted. It only showed the window before.
- (desktop) **Check for updates…** in the tray looks for an update right away, instead of only opening Settings.
- (desktop) A `halyard://` link opened while Settings is showing goes to the start page, where the link is shown.

## [0.1.0] - 2026-12-23

### Action required

- (server) A `metrics_listen` reachable from other machines now needs `metrics_token`: until one is set, or the address is moved to `127.0.0.1`, the server refuses to start.

### Added

- (web) A part of the app that fails (a panel, a start page, a section of Settings or a page) is replaced by a notice with **Try again**, while the rest keeps working. **Report the problem** shows the report first, with what it recognises as private replaced (addresses, host names, links, emails, codes, pairing tickets, device IDs, keys, tokens and secrets, paths and quoted text), and opens it as a GitHub issue only when you choose to, for you to check and submit.
- (desktop) A part of the app that fails (a panel, a start page, a section of Settings or a page) is replaced by a notice with **Try again**, while the rest keeps working. **Report the problem** shows the report first, with what it recognises as private replaced (addresses, host names, links, emails, codes, pairing tickets, device IDs, keys, tokens and secrets, paths and quoted text), and opens it as a GitHub issue only when you choose to, for you to check and submit.
- (web) Two more start pages, chosen from **Arrange → Start page** or Settings → Workspace: **Hoist** (a large Send panel, with Receive, a status strip and Transfers) and **Signal log** (every transfer, newest first, under a compact Send and Receive). **Panels** stays the default.
- (desktop) Three more start pages, chosen from **Arrange → Start page** or Settings → Workspace: **Hoist**, **Signal log**, and **Station**, which lists your paired devices first, aims the send pad at the one you choose, and shows its connections and speed history beside it.
- (web) Transfers show a line per recipient with its route (WebRTC) and encryption (end to end).
- (desktop) Transfers show a line per recipient with its route (such as Local network or Relay) and encryption (End to end, In transit or Not encrypted), and its own speed and time left.
- (web) A QR code next to each one-time code and drop link, and a **Scan** button by the code field that reads a code with the camera (the browser's own reader, or one served by the app; nothing is sent to another site).
- (desktop) The pairing link is also shown as a QR code.
- (cli) One-time codes, pairing links and drop links are also printed as a QR code, and codes come with a link to the server's web app; `--no-qr` prints text only, and nothing is drawn with `--json` or when the output isn't a terminal.
- (desktop) `halyard://` links work with the downloaded Windows `.exe` and the Linux AppImage: the app registers itself for your user when it starts, and again after you move it.
- (core) `halyard-release prepare` works out the next version from the changelog's Unreleased entries and turns Unreleased into it; the Prepare release workflow runs it, then commits, tags and starts the release.
- (cli) Release builds for Linux, macOS and Windows on x64 and arm64, published on GitHub; `halyard update` finds new versions there.
- (desktop) Release builds: an AppImage, `.deb` and `.rpm` for Linux, an `.app` for macOS and an `.exe` for Windows, each on x64 and arm64 (no AppImage on Linux arm64). The AppImage, `.app` and `.exe` update themselves from GitHub releases.
- (server) Release binaries for six platforms and the image `ghcr.io/anorebel/halyard/halyard-server` (linux/amd64 and linux/arm64); `advisory_check` follows GitHub releases. The image takes an `UPDATE_MANIFEST` build argument.
- (desktop) Settings → Appearance → **Time format**: 12-hour, 24-hour or System. Every time the app shows follows it, the tray's too.
- (web) Settings → Appearance → **Time format**: 12-hour, 24-hour or System.
- (desktop) Statistics charts: bytes sent and received per day (the last 30 days with transfers) and transfers by result, with the same numbers as a table for screen readers.
- (desktop) **History** next to each device in the Devices panel charts its latency and speed over time, one line per connection.
- (desktop) A running transfer in Transfers shows a small line of its speed over the last minute.
- (web) A running transfer in Transfers shows a small line of its speed over the last minute.
- (cli) `halyard peers remove NAME` unpairs a device (it asks first; `--yes` skips the question). Its folder grants are revoked, its sync pairs removed (their files stay) and its speed-test history deleted.
- (desktop) **Unpair** next to each device in the Devices panel, after confirming.
- (core) Daemon API: `DELETE /v1/peers/{id}` unpairs a device; `GET /v1/peers/{id}/history` returns its last 50 latency and speed results per connection.
- (cli) `halyard peers --history=NAME` lists a paired device's kept test results: every latency and speed result, the last 50 per connection, kept across restarts.
- (desktop) The Statistics screen exports every recorded transfer as CSV or JSON, to a file you choose.
- (desktop) The Statistics screen lists every recorded transfer in a table, ten to a page, with a search box and filters for direction, result and path.
- (desktop) Transfers say how much is done of the total, such as "120.0 MB of 200.0 MB (60%)".
- (web) Transfers say how much is done of the total, such as "120.0 MB of 200.0 MB (60%)".
- (desktop) Buttons show a spinner while their action runs, and the controls it would clash with wait; device history shows a placeholder while it loads.
- (web) Buttons show a spinner while their action runs.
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
- (desktop) A drop being received has **Stop**; what arrived is kept, so receiving the link again picks up where it stopped. Once saved, **Open folder** shows the files.
- (core) Daemon API: `DELETE /v1/drops/receive/{id}` stops a drop receive (it then reports `canceled`); events of kind `visibility` say the device was hidden or shown.
- (desktop) The device list shows a placeholder while it loads (measuring latency to an offline device takes a few seconds).

### Changed

- (server) Drop downloads count toward `day_bytes` (for the downloader's address) and are held to the `bandwidth` limit.
- (server) One client address can keep at most 64 HTTP-only connections open, and one that tries more than 10 unknown codes or tickets a minute is held off.
- (desktop) Only copies you downloaded yourself update themselves: one installed with Homebrew, Flatpak, Snap, Nix, Scoop, winget or Chocolatey, or with `HALYARD_NO_SELF_UPDATE=1`, points at the release page instead.
- (cli) `halyard update` also leaves copies installed with Flatpak, Scoop, winget or Chocolatey to their package manager.
- (desktop) The pointer shows what a control does: a hand on anything you can press, a grab hand on panel handles, a not-allowed sign on disabled controls and a busy pointer while something loads.
- (web) The pointer shows what a control does: a hand on anything you can press, a grab hand on panel handles, a not-allowed sign on disabled controls and a busy pointer while something loads.
- (web) Every message from the other device and the server is checked before it is used; a malformed one ends the transfer with a clear error.
- (desktop) Forms say what is wrong under the field as you type: the server address, a pairing link, a sync pair ID and a look's name.
- (web) The code field says what is wrong with each code under it, and takes several codes separated by spaces or commas.
- (desktop) Importing a look that isn't valid names the field that's wrong; imported looks and saved layouts are checked field by field, and a damaged entry is dropped instead of breaking the rest.
- (web) Importing a look that isn't valid names the field that's wrong; imported looks and saved layouts are checked field by field, and a damaged entry is dropped instead of breaking the rest.
- (core) `PUT /v1/receive` keeps the settings the body leaves out, instead of resetting them.
- (core) The identity probe is mutual: the prober sends its own hello first (signed under `halyard/probe-hello/v1`), so a hidden device can answer paired devices only. Devices must run the same version to find each other on Tailscale and NetBird.
- (web) The Arrange menu groups **Add panel** and **Presets** in submenus.
- (desktop) The Arrange menu groups **Add panel** and **Presets** in submenus.
- (desktop) The tray tooltip reads "Halyard: …" (no dashes in the interface's text).
- (cli) With `halyard daemon` (or the desktop app) running, `halyard send` starts its session there, so it shows in every client.
- (server) The log names devices by their full ID, and the admin ban routes also accept the ID as `halyard pair` shows it (grouped with dashes, any case). Before, the log showed only 8 characters, too few to ban a device.
- (web) The interface is built on the Crystal Neuo design system: its buttons, fields, menus, dialogs, and notices, in light or dark mode following the system setting. Its looks, modes, density, and platform styles become choices in Appearance.
- (web) The code field is labelled "Code from the other side" and its placeholder is just the example, so it fits in a narrow panel and on a phone.
- (core) The plugin compile cache is emptied when a plugin is updated, approved or removed, so replaced plugins no longer take space; the plugins still installed compile once again at their next start.

### Fixed
- (desktop) The tray's Receive and Devices open their panel full size on a start page that doesn't show it, such as Station; before, they did nothing there.
- (desktop) Station keeps its devices on screen when measuring latency fails, and says why.
- (desktop) In a send to several devices, a recipient that failed or declined says so on its own line; Settings → Workspace can open the Devices panel first.
- (web) In a send to several codes, a recipient that failed says why on its own line, and a failed transfer still shows how it travelled.
- (web) The tour for switching start pages no longer mentions Station, which the web app doesn't have.
- (web) The scanner keeps working after it is closed and reopened while a scan is still running.
- (web) Reopening the look editor for the same look starts it fresh.
- (desktop) Reopening the look editor for the same look starts it fresh.
- (desktop) A tour asked for while another runs waits for it, and a start page's tour starts once the page is shown.
- (web) A tour asked for while another runs waits for it, and a start page's tour starts once the page is shown.
- (desktop) Routes are named for hole-punched, drop and plugin transfers too.
- (cli) A code's web link is right for a server address ending in `/v1/ws/`.
- (server) Shutting down waits at most 30 seconds for statistics to be written, and logs once when later ones are dropped.
- (server) Drop download bytes the database failed to record are charged again when the download ends.
- (server) Statistics: a session's counters are kept or dropped together when the database falls behind, nothing is queued once the server is stopping, and a stuck database can't hold up shutting down.
- (server) Drop downloads are charged only for bytes actually sent, and parallel requests keep sharing one rate for the whole of a long download.
- (web) A QR scan still running when the scanner is closed or reopened no longer fills in a code or turns off the new camera.
- (web) Saving the documentation for offline use no longer announces every file to screen readers.

- (web) The **Menu** button lines up with the header row on every page and sits inside the content column on wide screens (it sat higher than **Arrange**, at the window edge).
- (server) Guessing HTTP stream IDs runs into the same per-address limit as guessing codes, and opening an HTTP relay counts against the request rate.
- (server) Parallel range requests for one drop share its download rate instead of each getting the full `bandwidth`.
- (server) Statistics waiting to be written are saved when the server stops, and a slow database can't make the queue grow without bound.
- (core) A transfer can't write into the partial-transfer folder under another letter case (`.HALYARD-PART`), which case-insensitive file systems treat as the same folder.
- (core) A sync pair whose ID is added again for another device refuses the old device's connection.
- (core) A plugin connection's read deadline also ends a read the plugin is stuck in.
- (cli) The QR code sets black on white itself, so it reads right on light terminals too (with `NO_COLOR`, light blocks for dark terminals as before); it is drawn only where its link is printed, and links for a server under a sub-path keep it.
- (web) Scanning: closing the scanner while the camera starts, a video that can't play, or a browser that can't read QR codes no longer leaves the camera on; only real codes are taken from a QR code; and the reader, once used, works offline.
- (web) A new drop doesn't briefly show the previous code or stage; a failed changelog download no longer hides the new version number; drop progress and recipients announce only state changes to screen readers.
- (core) The plugin SDK is usable from the repository: it exports its AssemblyScript entry and is type-checked in CI.
- (server) A client that read HTTP-only responses slowly could stall the whole server; now it only slows its own connection.
- (server) Pairing code slots are unpredictable, and the instance and metrics tokens are checked in constant time.
- (server) `halyard-server -check-config` no longer prints the metrics token.
- (server) A drop upload that couldn't be saved to disk now fails instead of reporting success.
- (server) `concurrent_relays` can no longer be bypassed by reconnecting, and a device can't open a relay to itself.
- (core) Turning a sync pair off, or excluding files from it, now really stops the other device from reading or changing them, even over a connection it already had open.
- (core) Received files can no longer be placed in the folder that holds other transfers' partial data, and a transfer listing a path inside a file is refused before anything is written.
- (core) A plugin's storage namespace can no longer be `.` or `..`, so plugin storage stays inside the plugin's own data folder.
- (core) Plugin transports respect connection deadlines: a stalled plugin connection times out instead of hanging.
- (core) Resuming a transfer checks that the files, their layout and the destination folder are unchanged; if anything differs, the receive starts over instead of finishing the old layout.
- (core) Grants, sync pairs and other saved settings are flushed to disk before they replace the old file, so a crash or power loss can't leave them empty or half-written.
- (core) A device flooding the server with WebRTC offers can no longer make this device start an unlimited number of connections.
- (desktop) A `halyard:` link that starts the app now always opens its pairing, receive or drop screen on Linux and Windows.
- (desktop) Pairing no longer reports "Paired with" and a blank name when the engine stops while waiting; it shows the error.
- (desktop) Switching the update channel no longer shows "Up to date" before the new channel has been checked, and declining a transfer no longer notifies you that the sender declined it.
- (desktop) Settings and tours keep working when storage is blocked or full; cancelling the look editor no longer leaves unsaved colours applied; the first-run tour can't start twice.
- (desktop) Tab moves through panels in the order they appear on screen, keyboard focus stays in place when opening a panel full size and coming back, and pressing Space on another panel's handle no longer drops the panel being moved.
- (desktop) The panel resize corner is easier to hit and shows with keyboard focus; the Import look button shows keyboard focus; reduced motion turns off panel animations; changelog dates read as dates.
- (web) A closed server connection ends a waiting transfer at once; leaving a page mid-transfer marks it ended; opening a waiting code's share link opens a new tab instead of cancelling the code.
- (web) Settings, tours and link drops keep working when the browser blocks or fills site storage, and a malformed server configuration no longer breaks the page.
- (web) Link drops: an upload the server keeps refusing stops with an error, browsers without site storage say so, a damaged drop no longer fails every retry, and a new drop no longer shows the previous transfer's status.
- (web) Transfer progress no longer goes past 100%, a failed transfer no longer leaves its panel disabled, and the code field can't be edited while a transfer starts.
- (web) Saving the documentation for offline use can't run twice, and the update prompt no longer shows an empty "from" version.
- (web) The same workspace, look editor, keyboard, focus and reduced-motion fixes as the desktop app; screen readers announce transfer stage changes instead of every progress update.
- (cli) After a fast transfer, `halyard recv` could print the summary without the average speed.
- (core) A session's state, its speed included, is up to date the moment a transfer reports progress; the daemon API could briefly show a finished transfer without its average speed.
- (desktop) The tray and Settings showed the same time in different formats (15:17 and 03:17 PM); both follow Time format now.
- (core) A transfer being received reports its size and encryption mode while it runs, not only once done, so the desktop app shows its size, progress and time left (it showed 0 B).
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
- (desktop) The start page's links no longer wrap onto two lines; in a narrow window they show only their icons.
- (desktop) The Power preset leaves no gap when a panel is missing or too wide to fit beside the others.
- (web) The Power preset leaves no gap when a panel is missing or too wide to fit beside the others.
- (desktop) The tray shows visibility changed with the CLI or the daemon API, not only changes made in the app.
- (desktop) A failed speed test or unpair says why above the device list instead of replacing the list.
- (desktop) High contrast light keeps AAA contrast in dark mode too (its buttons and status colours were below it).
- (web) High contrast light keeps AAA contrast in dark mode too (its buttons and status colours were below it).
- (web) The Help page has the same header as the other pages, with the way back home.
