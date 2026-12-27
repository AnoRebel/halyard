package net.anorebel.halyard;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.net.wifi.WifiManager;
import android.os.IBinder;
import android.os.PowerManager;

import androidx.annotation.Nullable;
import androidx.core.app.NotificationCompat;
import androidx.core.app.ServiceCompat;
import androidx.core.content.ContextCompat;

import com.wails.app.R;

import org.json.JSONObject;

/**
 * Runs while a transfer does, so Android keeps the app, the processor and
 * Wi-Fi going when the screen is off or another app is in front. The transfer
 * itself runs in Go, which says what the notification shows (work).
 */
public class HalyardService extends Service {
    private static final String CHANNEL = "running";
    private static final int NOTIFICATION = 1;

    // A service told to stop before it has shown its notification crashes the
    // app, and a small transfer can end that fast. So it stops itself, once
    // it has: stop() clears wanted, then looks for running; starting does the
    // reverse, so one of them sees the other.
    private static volatile boolean wanted;
    private static volatile HalyardService running;

    private static volatile JSONObject live = new JSONObject(); // mobile.Live
    private static volatile boolean dismissed; // swiped away: don't bring it back

    /** Starts the service, or shows the new numbers if it runs. */
    static void start(Context context, JSONObject show) {
        live = show;
        wanted = true;
        HalyardService s = running;
        if (s != null) {
            if (!dismissed) s.getSystemService(NotificationManager.class).notify(NOTIFICATION, s.notification());
            return;
        }
        dismissed = false;
        ContextCompat.startForegroundService(context, new Intent(context, HalyardService.class));
    }

    static void stop() {
        wanted = false;
        HalyardService s = running;
        if (s != null) s.stopSelf();
    }

    static void dismissed() {
        dismissed = true;
    }

    private Notification notification() {
        JSONObject l = live;
        String session = l.optString("session");
        int percent = l.optInt("percent", -1);
        String title = getString(R.string.running_title); // names nobody while the app lock is on
        if (!HalyardLock.on(this)) title = l.optString("title", title);
        NotificationCompat.Builder b = new NotificationCompat.Builder(this, CHANNEL)
                .setSmallIcon(R.drawable.ic_stat_halyard)
                .setContentTitle(title)
                .setContentText(l.optString("text"))
                .setProgress(100, Math.max(percent, 0), percent < 0)
                .setOngoing(true)
                .setOnlyAlertOnce(true)
                .setShowWhen(false)
                .setContentIntent(HalyardActions.open(this, session.split(",")[0], "", ""))
                .setDeleteIntent(HalyardActions.press(this, session, HalyardActions.DISMISSED));
        HalyardActions.add(this, b, l.optJSONArray("actions"), session, "");
        return b.build();
    }

    private PowerManager.WakeLock wake;
    private WifiManager.WifiLock wifi;

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        NotificationChannel ch = new NotificationChannel(CHANNEL,
                getString(R.string.channel_running), NotificationManager.IMPORTANCE_LOW);
        getSystemService(NotificationManager.class).createNotificationChannel(ch);
        ServiceCompat.startForeground(this, NOTIFICATION, notification(), ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
        if (wake == null) {
            wake = getSystemService(PowerManager.class).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "halyard:transfer");
            wake.acquire();
            WifiManager wm = (WifiManager) getApplicationContext().getSystemService(Context.WIFI_SERVICE);
            if (wm != null) {
                wifi = wm.createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF, "halyard:transfer");
                wifi.acquire();
            }
        }
        running = this;
        if (!wanted) stopSelf();
        return START_NOT_STICKY; // without the app there is no transfer to keep going
    }

    /** Android 15 allows this kind of work for six hours a day. */
    @Override
    public void onTimeout(int startId, int type) {
        stopSelf();
    }

    @Override
    public void onDestroy() {
        running = null;
        if (wake != null) wake.release();
        if (wifi != null) wifi.release();
        super.onDestroy();
    }

    @Nullable
    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }
}
