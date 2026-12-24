package net.anorebel.halyard;

import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.os.Environment;
import android.provider.DocumentsContract;

import androidx.annotation.Nullable;
import androidx.core.app.NotificationCompat;

import org.json.JSONArray;
import org.json.JSONObject;

/**
 * The buttons on Halyard's notifications (notify.Action in Go). Those that
 * need a screen open Halyard; the rest come here and go on to Go.
 */
public class HalyardActions extends BroadcastReceiver {
    static final String DISMISSED = "dismissed";
    static final String EXTRA_DO = "net.anorebel.halyard.DO";
    static final String EXTRA_FOLDER = "net.anorebel.halyard.FOLDER";

    @Override
    public void onReceive(Context context, Intent in) {
        String what = in.getStringExtra(EXTRA_DO);
        String session = in.getStringExtra(HalyardActivity.EXTRA_SESSION);
        if (what == null || session == null) return;
        if (DISMISSED.equals(what)) {
            HalyardService.dismissed();
            return;
        }
        // An answered request is over. The others' notification follows the transfer.
        context.getSystemService(NotificationManager.class).cancel(session, HalyardBridge.NOTICE);
        HalyardBridge.act(what, session);
    }

    static void add(Context c, NotificationCompat.Builder b, @Nullable JSONArray actions, String session, String folder) {
        for (int i = 0; actions != null && i < actions.length(); i++) {
            JSONObject a = actions.optJSONObject(i);
            if (a == null) continue;
            String what = a.optString("do");
            PendingIntent press;
            switch (what) {
                case "folder":
                    if (folder(folder) == null) continue;
                    press = open(c, session, what, folder);
                    break;
                case "cancel":
                case "choose":
                case "retry":
                    press = open(c, session, what, "");
                    break;
                default:
                    press = press(c, session, what);
            }
            b.addAction(new NotificationCompat.Action.Builder(0, a.optString("label"), press)
                    // Nobody else accepts files on a locked phone (Android 12 and later).
                    .setAuthenticationRequired("accept".equals(what))
                    .build());
        }
    }

    // Two pending intents are the same one when their actions are, whatever
    // the extras: so the action names both the button and the transfer.
    private static String key(String session, String what) {
        return "net.anorebel.halyard." + what + ":" + session;
    }

    static PendingIntent press(Context c, String session, String what) {
        return PendingIntent.getBroadcast(c, 0, new Intent(c, HalyardActions.class)
                        .setAction(key(session, what))
                        .putExtra(EXTRA_DO, what)
                        .putExtra(HalyardActivity.EXTRA_SESSION, session),
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    /** Opens Halyard at a transfer, and does what the button says there. */
    static PendingIntent open(Context c, String session, String what, String folder) {
        return PendingIntent.getActivity(c, 0, new Intent(c, HalyardActivity.class)
                        .setAction(key(session, "open-" + what))
                        .putExtra(EXTRA_DO, what)
                        .putExtra(EXTRA_FOLDER, folder)
                        .putExtra(HalyardActivity.EXTRA_SESSION, session)
                        .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    /** A folder of the shared storage as the files app knows it, or null. */
    @Nullable
    static Uri folder(@Nullable String path) {
        String root = Environment.getExternalStorageDirectory().getPath() + "/";
        if (path == null || !path.startsWith(root) || path.contains("/../")) return null;
        return DocumentsContract.buildDocumentUri("com.android.externalstorage.documents",
                "primary:" + path.substring(root.length()));
    }
}
