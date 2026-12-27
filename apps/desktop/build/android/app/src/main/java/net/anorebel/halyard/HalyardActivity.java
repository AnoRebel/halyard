package net.anorebel.halyard;

import android.Manifest;
import android.content.ActivityNotFoundException;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.PixelFormat;
import android.graphics.drawable.ColorDrawable;
import android.net.Uri;
import android.net.wifi.WifiManager;
import android.os.Bundle;
import android.view.View;
import android.webkit.PermissionRequest;
import android.webkit.WebView;

import androidx.annotation.Nullable;
import androidx.appcompat.app.AlertDialog;
import androidx.core.graphics.Insets;
import androidx.core.view.ViewCompat;
import androidx.core.view.WindowCompat;
import androidx.core.view.WindowInsetsCompat;
import androidx.core.view.WindowInsetsControllerCompat;

import com.wails.app.MainActivity;
import com.wails.app.R;
import com.wails.app.WailsBridge;

import java.util.ArrayList;
import java.util.Arrays;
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
    private static final int CAMERA_REQUEST = 7102;
    private static final int FOLDER_REQUEST = 7103;

    private static final String[] CAMERA_ONLY = {PermissionRequest.RESOURCE_VIDEO_CAPTURE};

    private HalyardBridge bridge;
    private HalyardLock lock;
    private WifiManager.MulticastLock multicast;
    private PermissionRequest camera; // the page's, waiting for the user
    private boolean panel; // the window is see-through, for quick send
    private int bar; // the navigation bar's height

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
        colours(); // also until the page paints: the web view's own default would flash black or white
        lock = new HalyardLock(this);
        if (!again) bridge.opened(in);
        askForNewerWebView();

        // Android 15 draws apps behind the system bars. The page stays clear
        // of them, of a camera cutout, and of the keyboard.
        View root = findViewById(R.id.main_container);
        ViewCompat.setOnApplyWindowInsetsListener(root, (v, insets) -> {
            Insets i = insets.getInsets(WindowInsetsCompat.Type.systemBars()
                    | WindowInsetsCompat.Type.displayCutout() | WindowInsetsCompat.Type.ime());
            // Under quick send's panel the page leaves room for the bar itself,
            // so the panel reaches the edge of the screen.
            bar = insets.getInsets(WindowInsetsCompat.Type.systemBars()).bottom;
            v.setPadding(i.left, i.top, i.right, panel ? insets.getInsets(WindowInsetsCompat.Type.ime()).bottom : i.bottom);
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

    /** The phone's light or dark mode around the page; the page itself takes it from the theme. */
    private void colours() {
        boolean light = (getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK) != Configuration.UI_MODE_NIGHT_YES;
        WindowInsetsControllerCompat bars = WindowCompat.getInsetsController(getWindow(), getWindow().getDecorView());
        bars.setAppearanceLightStatusBars(light);
        bars.setAppearanceLightNavigationBars(light);
        if (panel) return; // see-through
        getWindow().setBackgroundDrawable(new ColorDrawable(getColor(R.color.window_background)));
        ((WebView) findViewById(R.id.webview)).setBackgroundColor(getColor(R.color.window_background));
    }

    /** The mode can change while Halyard runs. */
    @Override
    public void onConfigurationChanged(Configuration now) {
        super.onConfigurationChanged(now);
        colours();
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
        lock.started();
        if (multicast != null) multicast.acquire();
    }

    @Override
    protected void onResume() {
        super.onResume();
        lock.resumed();
    }

    /** Every way of opening another screen comes by here. */
    @Override
    public void startActivityForResult(Intent intent, int requestCode, @Nullable Bundle options) {
        if (lock != null) lock.leaving();
        super.startActivityForResult(intent, requestCode, options);
    }

    @Override
    protected void onUserLeaveHint() {
        super.onUserLeaveHint();
        lock.left();
    }

    HalyardLock lock() {
        return lock;
    }

    @Override
    protected void onStop() {
        lock.stopped();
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

    /**
     * Back closes what is open on top of the page (a window, a menu, the
     * tour), then leaves the page, then the app, which goes on in the
     * background.
     */
    @Override
    public void onBackPressed() {
        WebView web = findViewById(R.id.webview);
        if (web == null || lock.covered()) {
            moveTaskToBack(true);
            return;
        }
        web.evaluateJavascript("window.halyardBack ? window.halyardBack() : false", closed -> {
            if ("true".equals(closed)) return;
            if (web.canGoBack()) {
                web.goBack();
            } else {
                moveTaskToBack(true);
            }
        });
    }

    /** The page may use the camera, to scan QR codes, once the user allows it; nothing else. */
    @Override
    protected void onWebPermission(PermissionRequest request) {
        Uri from = request.getOrigin();
        boolean ours = "https".equals(from.getScheme()) && "wails.localhost".equals(from.getHost());
        if (!ours || !Arrays.equals(request.getResources(), CAMERA_ONLY)) {
            request.deny();
        } else if (checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) {
            request.grant(CAMERA_ONLY);
        } else {
            if (camera != null) camera.deny();
            camera = request;
            requestPermissions(new String[]{Manifest.permission.CAMERA}, CAMERA_REQUEST);
        }
    }

    @Override
    protected void onWebPermissionCanceled(PermissionRequest request) {
        if (camera == request) camera = null;
    }

    @Override
    public void onRequestPermissionsResult(int requestCode, String[] permissions, int[] grantResults) {
        if (grantResults.length > 0) lock.answered(); // empty when they left instead
        if (requestCode != CAMERA_REQUEST) {
            super.onRequestPermissionsResult(requestCode, permissions, grantResults);
            return;
        }
        if (camera == null) return;
        // Asked again rather than read from the result, which is empty when
        // the question was interrupted.
        if (checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) {
            camera.grant(CAMERA_ONLY);
        } else {
            camera.deny();
        }
        camera = null;
    }

    /**
     * Lets the app underneath show, dimmed, around quick send's panel, or
     * makes the window solid again. Returns the height of the navigation bar
     * in the page's pixels, or -1 if Android refuses.
     */
    int panel(boolean on) {
        WebView web = findViewById(R.id.webview);
        if (web == null || !setTranslucent(on)) return -1;
        panel = on;
        ViewCompat.requestApplyInsets(findViewById(R.id.main_container));
        getWindow().setFormat(on ? PixelFormat.TRANSLUCENT : PixelFormat.OPAQUE);
        getWindow().setBackgroundDrawable(new ColorDrawable(on ? 0x99000000 : getColor(R.color.window_background)));
        web.setBackgroundColor(on ? Color.TRANSPARENT : getColor(R.color.window_background));
        return Math.round(bar / getResources().getDisplayMetrics().density);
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

    /** Opens the system's folder picker; the bridge gets the choice. */
    void pickFolder() {
        // Android's page with the switch for access to files may still be in
        // front: come back over it, or the picker would close onto it.
        if (!hasWindowFocus()) {
            startActivity(new Intent(this, HalyardActivity.class)
                    .addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_SINGLE_TOP));
        }
        try {
            startActivityForResult(new Intent(Intent.ACTION_OPEN_DOCUMENT_TREE), FOLDER_REQUEST);
        } catch (ActivityNotFoundException e) {
            bridge.pickedFolder(null);
        }
    }

    @Override
    protected void onActivityResult(int requestCode, int resultCode, @Nullable Intent data) {
        if (requestCode == FOLDER_REQUEST) {
            bridge.pickedFolder(resultCode == RESULT_OK && data != null ? data.getData() : null);
            return;
        }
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
