# Desktop smoke test (by hand)

What unit tests can't cover: the OS keychain, notifications, the tray, the
single-instance lock and `halyard://` links. Run it on each OS before a
release. Keep your own Halyard data out of it:

```sh
S=$(mktemp -d)
# XDG_DATA_HOME: the webview's own storage (settings, layout), else it is ~/.local/share/net.anorebel.halyard
export HALYARD_STATE=$S/state XDG_DATA_HOME=$S/xdg XDG_DOWNLOAD_DIR=$S/dl HALYARD_PEER_PORT=41399
bin/halyard-server -listen 127.0.0.1:18090 -data_dir $S/srv -profile self-host &
bin/halyard-desktop &
```

(Leave out `HALYARD_FILE_KEY_STORE=1` here so the device key goes to the
keychain.)

1. **Keychain.** First start: no warning about the key. The key is in the
   OS keychain under "halyard", not in `$S/state`.
2. **Single instance.** Run `bin/halyard-desktop` again: no second window;
   the first one comes forward.
3. **Tray.** Show/Hide works. Send a file from another device: the transfer
   and its progress show in the menu and tooltip; Pause all and Resume all
   act on it. Do not disturb for 1 hour silences the next notification.
   Under Visibility, "Hide from devices that aren't paired" makes
   `halyard peers --wait 3s` on another device stop listing this one.
   "Let them find it for 10 minutes" lists it again, and Settings → Receiving shows
   the same state.
   Choosing the transfer opens Transfers with it highlighted. **About Halyard**
   opens the About dialog, and **Check for updates…** opens Settings → Updates
   and looks. Try each of them from Settings too, and with the window hidden.
4. **Notifications.** Received, sent, failed, and an incoming request
   (Settings → ask before receiving from paired devices) each show one; the
   request's notification opens Halyard, where Receive offers Accept and
   Decline.
5. **Links.** Each kind asks first and does nothing until you confirm:
   - `halyard://pair?t=…` from `halyard pair --ticket` on another device:
     **Pair…** ends with "Paired with …" on both.
   - `halyard://receive?c=CODE&s=http://127.0.0.1:18090` with the code from
     `halyard recv --code --server ws://127.0.0.1:18090/v1/ws`: what that
     device sends waits in Receive; Accept saves it.
   - `halyard://drop?u=…`, where `…` is a link from
     `halyard drop send FILE --server ws://127.0.0.1:18090/v1/ws`, URL-encoded:
     **Receive…** shows progress, then lists the file in `$S/dl/Halyard`. A
     text drop (`--text`) shows the text, and Copy puts it on the clipboard.
   - A link opened while the app runs goes to the running app.
6. **Closing.** The first close asks whether to keep running in the tray;
   the answer sticks (Settings → General changes it).
