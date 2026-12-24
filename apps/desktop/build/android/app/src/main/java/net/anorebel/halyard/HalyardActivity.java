package net.anorebel.halyard;

import android.content.ActivityNotFoundException;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageInfo;
import android.net.Uri;
import android.net.wifi.WifiManager;
import android.os.Bundle;
import android.view.View;
import android.webkit.WebView;

import androidx.annotation.Nullable;
import androidx.appcompat.app.AlertDialog;
import androidx.core.graphics.Insets;
import androidx.core.view.ViewCompat;
import androidx.core.view.WindowInsetsCompat;

import com.wails.app.MainActivity;
import com.wails.app.R;
import com.wails.app.WailsBridge;

import java.util.ArrayList;
import java.util.List;

/**
 * Halyard's window. Wails' own activity runs the page and the Go side; this
 * adds what Halyard is opened with (links, files and text other apps share),
 * a file picker that doesn't copy what it picks, room for the system bars,
 * and hearing other devices on the network.
 */
public class HalyardActivity extends MainActivity {
    static final String EXTRA_SESSION = "net.anorebel.halyard.SESSION";
    private static final int PICK_REQUEST = 7101;

    private HalyardBridge bridge;
    private WifiManager.MulticastLock multicast;

    @Override
    protected WailsBridge createBridge() {
        bridge = new HalyardBridge(this);
        return bridge;
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        // Before Go starts: it asks for these as soon as it is up. Recreated
        // or reopened from the recent apps, the intent was already handled.
        Intent in = getIntent();
        boolean again = savedInstanceState != null
                || (in.getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) != 0;
        super.onCreate(savedInstanceState);
        if (!again) bridge.opened(in);
        askForNewerWebView();

        // Android 15 draws apps behind the system bars. The page stays clear
        // of them, of a camera cutout, and of the keyboard.
        View root = findViewById(R.id.main_container);
        ViewCompat.setOnApplyWindowInsetsListener(root, (v, insets) -> {
            Insets i = insets.getInsets(WindowInsetsCompat.Type.systemBars()
                    | WindowInsetsCompat.Type.displayCutout() | WindowInsetsCompat.Type.ime());
            v.setPadding(i.left, i.top, i.right, i.bottom);
            return WindowInsetsCompat.CONSUMED;
        });

        // Wi-Fi drops multicast packets, which is how devices announce
        // themselves, unless an app holds this.
        WifiManager wifi = (WifiManager) getApplicationContext().getSystemService(Context.WIFI_SERVICE);
        if (wifi != null) {
            multicast = wifi.createMulticastLock("halyard");
            multicast.setReferenceCounted(false);
        }
    }

    // The first version with everything the interface is built on (popovers).
    private static final int WEBVIEW_NEEDED = 114;

    /**
     * Pages are shown by Android System WebView, which phones update through
     * their app store. One that never did may be too old to show Halyard.
     */
    private void askForNewerWebView() {
        PackageInfo web = WebView.getCurrentWebViewPackage();
        if (web == null || web.versionName == null) return;
        int version;
        try {
            version = Integer.parseInt(web.versionName.split("\\.")[0]);
        } catch (NumberFormatException e) {
            return; // not numbered like Chrome: assume it works
        }
        if (version >= WEBVIEW_NEEDED) return;
        new AlertDialog.Builder(this)
                .setTitle(R.string.webview_title)
                .setMessage(R.string.webview_text)
                .setPositiveButton(R.string.webview_update, (d, w) -> {
                    try {
                        startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse("market://details?id=" + web.packageName)));
                    } catch (ActivityNotFoundException e) {
                        bridge.openURL("https://play.google.com/store/apps/details?id=" + web.packageName);
                    }
                })
                .setNegativeButton(R.string.webview_later, null)
                .show();
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        bridge.opened(intent);
    }

    @Override
    protected void onStart() {
        super.onStart();
        if (multicast != null) multicast.acquire();
    }

    @Override
    protected void onStop() {
        if (multicast != null) multicast.release(); // it costs battery
        super.onStop();
    }

    @Override
    protected void onDestroy() {
        boolean closing = isFinishing();
        super.onDestroy();
        if (closing) {
            stopService(new Intent(this, HalyardService.class));
            // Go can't be started twice in one process: the next start gets a
            // new one. Transfers are saved and can be resumed.
            android.os.Process.killProcess(android.os.Process.myPid());
        }
    }

    /** Back leaves a page, then the app, which goes on in the background. */
    @Override
    public void onBackPressed() {
        WebView web = findViewById(R.id.webview);
        if (web != null && web.canGoBack()) {
            web.goBack();
        } else {
            moveTaskToBack(true);
        }
    }

    /** Opens the system's file picker; the bridge gets the choice. */
    void pick() {
        Intent in = new Intent(Intent.ACTION_OPEN_DOCUMENT);
        in.addCategory(Intent.CATEGORY_OPENABLE);
        in.setType("*/*");
        in.putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
        in.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION);
        try {
            startActivityForResult(in, PICK_REQUEST);
        } catch (ActivityNotFoundException e) {
            bridge.picked(new ArrayList<>());
        }
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, @Nullable Intent data) {
        if (requestCode != PICK_REQUEST) {
            super.onActivityResult(requestCode, resultCode, data);
            return;
        }
        List<Uri> uris = resultCode == RESULT_OK ? HalyardBridge.uris(data) : new ArrayList<>();
        for (Uri uri : uris) {
            try {
                // Kept across restarts, so an unfinished transfer can resume.
                getContentResolver().takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION);
            } catch (SecurityException e) {
                // Not offered by this provider: readable until the app ends.
            }
        }
        bridge.picked(uris);
    }
}
