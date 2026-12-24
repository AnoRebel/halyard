package net.anorebel.halyard;

import android.Manifest;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.ActivityNotFoundException;
import android.content.ClipData;
import android.content.ContentResolver;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.net.Uri;
import android.os.Build;
import android.os.ParcelFileDescriptor;
import android.os.PowerManager;
import android.provider.OpenableColumns;
import android.provider.Settings;
import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;
import android.util.Log;

import androidx.core.app.NotificationCompat;

import com.wails.app.R;
import com.wails.app.WailsBridge;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.io.File;
import java.io.FileNotFoundException;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.util.ArrayList;
import java.util.List;

/**
 * Halyard's own calls from Go (internal/mobile). Wails has no way to add one,
 * so they come as reads of a secure storage key: "halyard:" and a request in
 * JSON, answered with {"value": ...} or {"error": "..."}. Everything sent to
 * Go is ASCII: Java's own encoding of an emoji is not valid UTF-8.
 */
class HalyardBridge extends WailsBridge {
    private static final String TAG = "Halyard";
    private static final String PREFIX = "halyard:";
    private static final String CHANNEL = "transfers";
    private static final int PERMISSION_REQUEST = 7102;

    private final HalyardActivity activity;
    private final List<JSONObject> intents = new ArrayList<>(); // opened with, not yet taken by Go
    private boolean asked; // for the notification permission, this run

    HalyardBridge(HalyardActivity activity) {
        super(activity);
        this.activity = activity;
        NotificationChannel ch = new NotificationChannel(CHANNEL,
                activity.getString(R.string.channel_transfers), NotificationManager.IMPORTANCE_DEFAULT);
        activity.getSystemService(NotificationManager.class).createNotificationChannel(ch);
    }

    /** Called by Go, on any thread. */
    @Override
    public String secureGet(final String key) {
        if (key == null || !key.startsWith(PREFIX)) return super.secureGet(key);
        JSONObject reply = new JSONObject();
        try {
            try {
                reply.put("value", handle(new JSONObject(key.substring(PREFIX.length()))));
            } catch (Exception e) {
                String why = e.getMessage();
                reply.put("error", why != null ? why : e.getClass().getSimpleName());
            }
            return ascii(new JSONObject().put("ok", true).put("found", true).put("value", reply.toString()));
        } catch (JSONException e) {
            return "{\"ok\":false,\"error\":\"malformed reply\"}";
        }
    }

    private JSONObject handle(JSONObject req) throws Exception {
        JSONObject out = new JSONObject();
        String op = req.getString("op");
        switch (op) {
            case "open":
                return out.put("fd", open(Uri.parse(req.getString("uri"))));
            case "pick":
                activity.runOnUiThread(activity::pick);
                return out;
            case "intents":
                synchronized (intents) {
                    out.put("intents", new JSONArray(intents));
                    intents.clear();
                }
                return out;
            case "notify":
                notify(req.getString("title"), req.optString("body"), req.optString("session"));
                return out;
            case "work":
                work(req.getBoolean("on"));
                return out;
            case "battery":
                return out.put("allowed", activity.getSystemService(PowerManager.class)
                        .isIgnoringBatteryOptimizations(activity.getPackageName()));
            case "settings":
                String screen = req.getString("screen");
                activity.runOnUiThread(() -> settings(screen));
                return out;
            default:
                throw new IllegalArgumentException("unknown request " + op);
        }
    }

    // --- Documents ----------------------------------------------------------

    /** Opens a document for reading; the descriptor is Go's to close. */
    private int open(Uri uri) throws IOException {
        if (!ContentResolver.SCHEME_CONTENT.equals(uri.getScheme())) throw new FileNotFoundException("not a document");
        ContentResolver resolver = activity.getContentResolver();
        ParcelFileDescriptor fd = resolver.openFileDescriptor(uri, "r");
        if (fd == null) throw new FileNotFoundException("the app that shared it is gone");
        try {
            Os.lseek(fd.getFileDescriptor(), 0, OsConstants.SEEK_CUR);
            return fd.detachFd();
        } catch (ErrnoException e) {
            fd.close();
        }
        // A stream (some cloud storage apps): chunks are read by position, so
        // it needs a copy. Deleted at once, it lasts until Go closes it.
        File copy = File.createTempFile("stream", null, activity.getCacheDir());
        try {
            try (InputStream in = resolver.openInputStream(uri); OutputStream to = new FileOutputStream(copy)) {
                if (in == null) throw new FileNotFoundException("the app that shared it is gone");
                byte[] buf = new byte[1 << 16];
                for (int n; (n = in.read(buf)) > 0; ) to.write(buf, 0, n);
            }
            return ParcelFileDescriptor.open(copy, ParcelFileDescriptor.MODE_READ_ONLY).detachFd();
        } finally {
            if (!copy.delete()) Log.w(TAG, "a temporary copy was not deleted");
        }
    }

    /** The documents an intent carries. */
    static List<Uri> uris(Intent in) {
        List<Uri> out = new ArrayList<>();
        if (in == null) return out;
        ClipData clip = in.getClipData();
        if (clip != null) {
            for (int i = 0; i < clip.getItemCount(); i++) {
                Uri uri = clip.getItemAt(i).getUri();
                if (uri != null) out.add(uri);
            }
        }
        if (out.isEmpty() && in.getData() != null) out.add(in.getData());
        return out;
    }

    private JSONArray documents(List<Uri> uris) throws JSONException {
        JSONArray out = new JSONArray();
        for (Uri uri : uris) out.put(new JSONObject().put("uri", uri.toString()).put("name", name(uri)));
        return out;
    }

    private String name(Uri uri) {
        String[] want = {OpenableColumns.DISPLAY_NAME};
        try (Cursor c = activity.getContentResolver().query(uri, want, null, null, null)) {
            if (c != null && c.moveToFirst() && !c.isNull(0)) return c.getString(0);
        } catch (Exception e) {
            Log.w(TAG, "a document's name: " + e.getClass().getSimpleName());
        }
        String last = uri.getLastPathSegment();
        return last != null ? last : "file";
    }

    /** What the picker returned; empty when cancelled. */
    void picked(List<Uri> uris) {
        new Thread(() -> { // asking for names can be slow
            try {
                emitEvent("halyard:picked", ascii(new JSONObject().put("files", documents(uris))));
            } catch (JSONException e) {
                emitEvent("halyard:picked", "{\"files\":[]}");
            }
        }).start();
    }

    // --- Opened with --------------------------------------------------------

    /** Keeps what Halyard was opened with until Go asks (intents). */
    void opened(Intent in) {
        String action = in != null ? in.getAction() : null;
        if (action == null) return;
        String session = in.getStringExtra(EXTRA_SESSION);
        new Thread(() -> {
            try {
                JSONObject o = new JSONObject();
                if (session != null) {
                    o.put("session", session);
                } else if (Intent.ACTION_VIEW.equals(action) && in.getDataString() != null) {
                    o.put("link", in.getDataString());
                } else if (Intent.ACTION_SEND.equals(action) || Intent.ACTION_SEND_MULTIPLE.equals(action)) {
                    List<Uri> files = shared(in);
                    CharSequence text = in.getCharSequenceExtra(Intent.EXTRA_TEXT);
                    if (!files.isEmpty()) {
                        o.put("files", documents(files));
                    } else if (text != null) {
                        o.put("text", text.toString());
                    }
                }
                if (o.length() == 0) return;
                synchronized (intents) {
                    intents.add(o);
                }
                emitEvent("halyard:intent", "{}"); // lost while Go starts: it asks then
            } catch (JSONException e) {
                Log.w(TAG, "opened with something unreadable");
            }
        }).start();
    }

    private static final String EXTRA_SESSION = HalyardActivity.EXTRA_SESSION;

    @SuppressWarnings("deprecation") // the typed getters need Android 13
    private static List<Uri> shared(Intent in) {
        List<Uri> out = new ArrayList<>();
        if (Intent.ACTION_SEND_MULTIPLE.equals(in.getAction())) {
            ArrayList<Uri> many = in.getParcelableArrayListExtra(Intent.EXTRA_STREAM);
            if (many != null) out.addAll(many);
        } else {
            Uri one = in.getParcelableExtra(Intent.EXTRA_STREAM);
            if (one != null) out.add(one);
        }
        return out;
    }

    // --- Notifications and background work ----------------------------------

    private void notify(String title, String body, String session) {
        if (!mayNotify()) return;
        Intent open = new Intent(activity, HalyardActivity.class)
                .setAction(Intent.ACTION_MAIN)
                .putExtra(EXTRA_SESSION, session)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        PendingIntent tap = PendingIntent.getActivity(activity, session.hashCode(), open,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        activity.getSystemService(NotificationManager.class).notify(session, 1,
                new NotificationCompat.Builder(activity, CHANNEL)
                        .setSmallIcon(R.drawable.ic_stat_halyard)
                        .setContentTitle(title)
                        .setContentText(body)
                        .setContentIntent(tap)
                        .setAutoCancel(true)
                        .build());
    }

    private void work(boolean on) {
        if (!on) {
            HalyardService.stop();
            return;
        }
        // Asked for here, when there is something to show, not at the start.
        if (!mayNotify() && !asked) {
            asked = true;
            activity.runOnUiThread(() -> activity.requestPermissions(
                    new String[]{Manifest.permission.POST_NOTIFICATIONS}, PERMISSION_REQUEST));
        }
        // Android refuses this while the app is in the background; the
        // transfer then runs for as long as Android leaves the app alone.
        HalyardService.start(activity);
    }

    /** Android's question about background use ("battery"), or its page about Halyard. */
    private void settings(String screen) {
        Uri self = Uri.fromParts("package", activity.getPackageName(), null);
        Intent page = new Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, self);
        try {
            activity.startActivity("battery".equals(screen)
                    ? new Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, self) : page);
        } catch (ActivityNotFoundException e) { // some phones leave the question out
            activity.startActivity(page);
        }
    }

    private boolean mayNotify() {
        return Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU
                || activity.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED;
    }

    /** o as JSON, with everything beyond ASCII escaped. */
    private static String ascii(JSONObject o) {
        StringBuilder sb = new StringBuilder();
        for (char c : o.toString().toCharArray()) {
            if (c < 0x80) sb.append(c);
            else sb.append(String.format(java.util.Locale.ROOT, "\\u%04x", (int) c));
        }
        return sb.toString();
    }
}
