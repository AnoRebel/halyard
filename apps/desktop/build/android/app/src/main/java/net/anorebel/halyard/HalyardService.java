package net.anorebel.halyard;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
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

/**
 * Runs while a transfer does, so Android keeps the app, the processor and
 * Wi-Fi going when the screen is off or another app is in front. The transfer
 * itself runs in Go.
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

    static void start(Context context) {
        wanted = true;
        ContextCompat.startForegroundService(context, new Intent(context, HalyardService.class));
    }

    static void stop() {
        wanted = false;
        HalyardService s = running;
        if (s != null) s.stopSelf();
    }

    private PowerManager.WakeLock wake;
    private WifiManager.WifiLock wifi;

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        NotificationChannel ch = new NotificationChannel(CHANNEL,
                getString(R.string.channel_running), NotificationManager.IMPORTANCE_LOW);
        getSystemService(NotificationManager.class).createNotificationChannel(ch);
        Notification n = new NotificationCompat.Builder(this, CHANNEL)
                .setSmallIcon(R.drawable.ic_stat_halyard)
                .setContentTitle(getString(R.string.running_title))
                .setOngoing(true)
                .setContentIntent(PendingIntent.getActivity(this, 0,
                        new Intent(this, HalyardActivity.class).setAction(Intent.ACTION_MAIN)
                                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                        PendingIntent.FLAG_IMMUTABLE))
                .build();
        ServiceCompat.startForeground(this, NOTIFICATION, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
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
