package net.anorebel.halyard;

import android.app.PendingIntent;
import android.appwidget.AppWidgetManager;
import android.appwidget.AppWidgetProvider;
import android.content.Context;
import android.content.Intent;
import android.widget.RemoteViews;

import androidx.core.content.pm.ShortcutInfoCompat;
import androidx.core.content.pm.ShortcutManagerCompat;
import androidx.core.graphics.drawable.IconCompat;

import com.wails.app.R;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;

/**
 * The ways to quick send besides sharing: the widget (this class), the quick
 * settings button (HalyardTile), and the app icon's shortcuts, whose devices
 * are in the share menu too. All of them only open its panel.
 */
public class HalyardQuick extends AppWidgetProvider {
    static final String OPEN = "net.anorebel.halyard.QUICK"; // also in res/xml/shortcuts.xml
    private static final String DEVICE = "net.anorebel.halyard.DEVICE"; // also in res/xml/shortcuts.xml
    private static final int DEVICES = 3; // the icon's menu shows four, one of them "Send"

    static Intent intent(Context c) {
        return new Intent(c, HalyardActivity.class).setAction(OPEN).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
    }

    static PendingIntent pending(Context c) {
        return PendingIntent.getActivity(c, 0, intent(c), PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    /** Adds the device whose shortcut was used, if one was. */
    static void to(Intent in, JSONObject o) throws JSONException {
        String id = in.getStringExtra(Intent.EXTRA_SHORTCUT_ID);
        if (id != null && !"send".equals(id)) o.put("to", id);
    }

    /** Puts devices ({id, name}) in the share menu and the icon's, in place of those before. */
    static void targets(Context c, JSONArray devices) throws JSONException {
        List<ShortcutInfoCompat> out = new ArrayList<>();
        for (int i = 0; i < devices.length() && out.size() < DEVICES; i++) {
            JSONObject d = devices.getJSONObject(i);
            String id = d.getString("id"), name = d.getString("name");
            if (id.isEmpty() || name.trim().isEmpty()) continue;
            out.add(new ShortcutInfoCompat.Builder(c, id)
                    .setShortLabel(name)
                    .setRank(i)
                    .setIcon(IconCompat.createWithResource(c, R.mipmap.ic_launcher))
                    .setIntent(intent(c).putExtra(Intent.EXTRA_SHORTCUT_ID, id))
                    .setCategories(Collections.singleton(DEVICE))
                    .build());
        }
        ShortcutManagerCompat.setDynamicShortcuts(c, out);
    }

    @Override
    public void onUpdate(Context c, AppWidgetManager manager, int[] ids) {
        RemoteViews view = new RemoteViews(c.getPackageName(), R.layout.widget);
        view.setOnClickPendingIntent(R.id.widget, pending(c));
        manager.updateAppWidget(ids, view);
    }
}
