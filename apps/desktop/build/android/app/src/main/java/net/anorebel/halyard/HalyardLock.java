package net.anorebel.halyard;

import android.app.KeyguardManager;
import android.app.NotificationManager;
import android.content.Context;
import android.content.SharedPreferences;
import android.os.Build;
import android.os.SystemClock;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowManager;

import androidx.annotation.NonNull;
import androidx.biometric.BiometricManager.Authenticators;
import androidx.biometric.BiometricPrompt;
import androidx.core.content.ContextCompat;

import com.wails.app.R;

import org.json.JSONArray;
import org.json.JSONException;

import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.function.Consumer;

/**
 * The app lock (Settings, App lock): covers the window until the phone's
 * owner unlocks it with a fingerprint, their face, or the phone's PIN,
 * pattern or password. It is above the page, so whatever Halyard is opened
 * with stays behind it. Only the window is locked: transfers go on.
 */
class HalyardLock {
    private static final String ON = "on";
    // How long Halyard stays open behind a screen it opened itself, such as
    // the file picker. Left any other way, it locks at once.
    private static final long ERRAND = 60_000;

    // Per process, not per window: Android rebuilds that as it likes. A new
    // process starts locked.
    private static boolean locked = true;

    private final HalyardActivity activity;
    private View cover;
    private boolean errand; // Halyard has just opened another screen
    private long since; // when that hid Halyard, or 0
    private boolean left; // the person has gone elsewhere
    private boolean ask; // once each time Halyard comes to the front
    private boolean asking;

    HalyardLock(HalyardActivity activity) {
        this.activity = activity;
        secret(on(activity));
    }

    private static SharedPreferences store(Context c) {
        return c.getSharedPreferences("lock", Context.MODE_PRIVATE);
    }

    static boolean on(Context c) {
        return store(c).getBoolean(ON, false);
    }

    /** Whether the phone has a PIN, pattern or password: without one there is nothing to unlock with. */
    static boolean possible(Context c) {
        return c.getSystemService(KeyguardManager.class).isDeviceSecure();
    }

    // --- The window's life ---------------------------------------------------

    void started() {
        if (since != 0 && SystemClock.elapsedRealtime() - since > ERRAND) locked = true;
        since = 0;
        left = false; // stopped() has seen to it
        // Removing the phone's own lock takes its PIN, and nothing could open this one then.
        if (!on(activity) || !possible(activity)) locked = false;
        if (locked) cover();
        else uncover();
        ask = locked;
    }

    void resumed() {
        errand = false;
        if (left && on(activity) && possible(activity)) {
            // Back before Android had stopped the window.
            locked = true;
            cover();
            ask = true;
        }
        left = false;
        if (!ask) return;
        ask = false;
        unlock();
    }

    void stopped() {
        if (activity.isChangingConfigurations() || !on(activity)) return;
        if (errand) since = SystemClock.elapsedRealtime();
        else locked = true;
    }

    /** Halyard opens another screen: a picker, a settings page, a link. */
    void leaving() {
        errand = true;
    }

    /** The person goes to another app or the home screen. Android says so before it stops the window. */
    void left() {
        left = !errand;
    }

    /** It was only Android's question about a permission, which counts as leaving too. */
    void answered() {
        left = false;
    }

    boolean covered() {
        return cover != null;
    }

    private void cover() {
        // Gone from the screen reader and the keyboard too, not only from sight.
        activity.findViewById(R.id.webview).setVisibility(View.INVISIBLE);
        if (cover != null) return;
        ViewGroup window = activity.findViewById(android.R.id.content);
        cover = activity.getLayoutInflater().inflate(R.layout.lock, window, false);
        cover.findViewById(R.id.unlock).setOnClickListener(v -> unlock());
        window.addView(cover);
    }

    private void uncover() {
        View page = activity.findViewById(R.id.webview);
        page.setVisibility(View.VISIBLE);
        if (cover == null) return;
        ((ViewGroup) cover.getParent()).removeView(cover);
        cover = null;
        page.requestFocus();
    }

    // --- Asking --------------------------------------------------------------

    private void unlock() {
        prompt(R.string.lock_unlock_title, ok -> {
            if (!ok) return; // the button asks again
            locked = false;
            uncover();
        });
    }

    /** Asks for a finger, a face or the phone's PIN. A cancel button isn't allowed beside the PIN; Back cancels. */
    private void prompt(int title, Consumer<Boolean> done) {
        if (asking) {
            done.accept(false);
            return;
        }
        asking = true;
        new BiometricPrompt(activity, ContextCompat.getMainExecutor(activity), new BiometricPrompt.AuthenticationCallback() {
            @Override
            public void onAuthenticationSucceeded(@NonNull BiometricPrompt.AuthenticationResult result) {
                asking = false;
                done.accept(true);
            }

            @Override
            public void onAuthenticationError(int code, @NonNull CharSequence why) {
                asking = false;
                done.accept(false);
            }
        }).authenticate(new BiometricPrompt.PromptInfo.Builder()
                .setTitle(activity.getString(title))
                .setAllowedAuthenticators(Authenticators.BIOMETRIC_WEAK | Authenticators.DEVICE_CREDENTIAL)
                .build());
    }

    /** Turns the lock on or off once the owner has confirmed. Returns whether it is on. Not for the main thread. */
    boolean set(boolean on) throws InterruptedException {
        if (on == on(activity)) return on;
        if (!possible(activity)) {
            if (on) return false;
            save(false);
            return false;
        }
        CountDownLatch answered = new CountDownLatch(1);
        activity.runOnUiThread(() -> prompt(on ? R.string.lock_on_title : R.string.lock_off_title, ok -> {
            if (ok) save(on);
            answered.countDown();
        }));
        answered.await(5, TimeUnit.MINUTES); // longer than Android keeps asking
        return on(activity);
    }

    private void save(boolean on) {
        store(activity).edit().putBoolean(ON, on).apply();
        locked = false; // they were just here
        activity.runOnUiThread(() -> secret(on));
        if (!on) return;
        // What is already out there with names of files and devices.
        activity.getSystemService(NotificationManager.class).cancelAll();
        try {
            HalyardQuick.targets(activity, new JSONArray());
        } catch (JSONException e) {
            throw new IllegalStateException(e);
        }
    }

    /** Keeps Halyard's picture out of the list of recent apps. Before Android 13 that takes screenshots with it. */
    private void secret(boolean on) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            activity.setRecentsScreenshotEnabled(!on);
        } else if (on) {
            activity.getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        } else {
            activity.getWindow().clearFlags(WindowManager.LayoutParams.FLAG_SECURE);
        }
    }
}
