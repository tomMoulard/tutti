package app.tutti;

import android.app.AlarmManager;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.net.ConnectivityManager;
import android.net.Network;
import android.os.Handler;
import android.os.IBinder;
import android.os.PowerManager;
import android.os.SystemClock;
import android.util.Log;
import java.io.IOException;
import java.math.BigInteger;
import java.security.SecureRandom;
import org.json.JSONObject;

/**
 * The own connection to the server, for the notifications of a phone without Firebase while Tutti is
 * closed. Android lets it live as long as its small notification shows. Line does the network.
 */
public final class Direct extends Service implements Line.Phone {
  private static final String CHANNEL = "connection";
  private static final int NOTICE = 1;

  /**
   * Without a sign of life for this time, the connection is dead. A phone that sleeps does not count the
   * limit of Line, so an alarm wakes it.
   */
  private static final long SILENCE = 6 * 60_000;

  /** A connection that ended after less than this time is a problem too. */
  private static final long STEADY = 30_000;

  private final ConnectivityManager.NetworkCallback network =
      new ConnectivityManager.NetworkCallback() {
        @Override
        public void onAvailable(Network n) {
          again(); // The old connection belongs to the old network.
        }
      };
  private PowerManager.WakeLock awake;
  private int startId; // Only the main thread uses it.
  /** The time of the last sign of life. Only an open connection has one. */
  private volatile long lived = -SILENCE;

  // The lock of this object protects these three.
  private Line line = new Line();
  private boolean hurry;
  private boolean ended;

  /** What the hub needs for this phone. The address is a secret, and the same one until stop. */
  static synchronized JSONObject describe(Context c) {
    String address = address(c);
    if (address.isEmpty()) {
      address = String.format("%064x", new BigInteger(256, new SecureRandom()));
      kept(c).edit().putString("address", address).apply();
    }
    return Inbox.describe(c, address);
  }

  /** Call it when the hub knows the address. */
  static void start(Context c) {
    if (address(c).isEmpty()) return;
    try {
      c.startForegroundService(new Intent(c, Direct.class));
    } catch (IllegalStateException e) {
      Log.w("Tutti", "Android permits no connection now", e); // It does at the next start of the app.
    }
  }

  /** Starts it again after a restart of the phone or of the app. */
  static void resume(Context c) {
    if (kept(c).getBoolean("on", false)) start(c);
  }

  static void stop(Context c) {
    kept(c).edit().clear().apply();
    c.stopService(new Intent(c, Direct.class));
  }

  private static SharedPreferences kept(Context c) {
    return c.getSharedPreferences("direct", MODE_PRIVATE);
  }

  private static String address(Context c) {
    return kept(c).getString("address", "");
  }

  @Override
  public IBinder onBind(Intent i) {
    return null;
  }

  @Override
  public void onCreate() {
    awake = getSystemService(PowerManager.class).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "tutti:connection");
    awake.setReferenceCounted(false);
    // Android shows its own, larger notification for a channel of a lower importance.
    NotificationChannel quiet = new NotificationChannel(CHANNEL, "Connection", NotificationManager.IMPORTANCE_LOW);
    quiet.setShowBadge(false);
    getSystemService(NotificationManager.class).createNotificationChannel(quiet);
    try {
      startForeground(NOTICE, notice());
    } catch (IllegalStateException e) {
      Log.w("Tutti", "Android permits no connection now", e);
      stopSelf();
      return;
    }
    getSystemService(ConnectivityManager.class).registerDefaultNetworkCallback(network);
    new Thread(this::keep, "connection").start();
  }

  private Notification notice() {
    PendingIntent open = PendingIntent.getActivity(this, 0, new Intent(this, Main.class), PendingIntent.FLAG_IMMUTABLE);
    return new Notification.Builder(this, CHANNEL)
        .setSmallIcon(R.drawable.notify)
        .setContentTitle("Tutti waits for your messages")
        .setContentIntent(open)
        .setShowWhen(false)
        .setOngoing(true)
        .build();
  }

  /** The page, the start of the phone, or the alarm wants a connection. */
  @Override
  public int onStartCommand(Intent i, int flags, int id) {
    startId = id;
    kept(this).edit().putBoolean("on", true).apply();
    if (SystemClock.elapsedRealtime() - lived >= SILENCE) again();
    return START_STICKY;
  }

  @Override
  public void onDestroy() {
    synchronized (this) {
      ended = true;
    }
    again();
    getSystemService(AlarmManager.class).cancel(alarm());
    try {
      getSystemService(ConnectivityManager.class).unregisterNetworkCallback(network);
    } catch (IllegalArgumentException e) {
      // Android did not permit the start, so there is none.
    }
  }

  /** Ends the connection or the pause of now, and connects at once. */
  private synchronized void again() {
    hurry = true;
    notifyAll();
    new Thread(line::close).start(); // It uses the network, which the main thread must not do.
  }

  private void keep() {
    int problems = 0;
    for (Line now = next(); now != null; now = next()) {
      long start = SystemClock.elapsedRealtime();
      awake.acquire(60_000);
      watch();
      try {
        boolean known =
            now.listen(getString(R.string.server), address(this), kept(this).getString("last", ""), this);
        if (!known) new Handler(getMainLooper()).post(this::refused);
      } catch (IOException | RuntimeException e) {
        Log.i("Tutti", "the connection ended: " + e);
      }
      lived = -SILENCE;
      problems = SystemClock.elapsedRealtime() - start < STEADY ? problems + 1 : 1;
      awake.release();
      if (rest(Line.pause(problems))) problems = 0;
    }
  }

  /** The next connection, or null after the end. */
  private synchronized Line next() {
    if (ended) return null;
    hurry = false;
    line = new Line();
    return line;
  }

  /** Returns true when something wants a connection before the end of the pause. */
  private synchronized boolean rest(long time) {
    long end = SystemClock.elapsedRealtime() + time;
    try {
      for (long left = time; left > 0 && !hurry; left = end - SystemClock.elapsedRealtime()) wait(left);
    } catch (InterruptedException e) {
      ended = true; // Nobody interrupts this thread.
    }
    return hurry;
  }

  /** The user logged out, or removed this phone. A start that came later has a new right. */
  private void refused() {
    if (stopSelfResult(startId)) kept(this).edit().remove("on").apply();
  }

  @Override
  public void lives() {
    lived = SystemClock.elapsedRealtime();
    awake.acquire(10_000);
    watch();
    awake.release();
  }

  @Override
  public void got(String id, byte[] secret) {
    awake.acquire(10_000);
    Inbox.show(this, secret);
    kept(this).edit().putString("last", id).apply();
    awake.release();
  }

  /** The alarm rings only when the next sign of life does not move it. */
  private synchronized void watch() {
    if (ended) return;
    getSystemService(AlarmManager.class)
        .setAndAllowWhileIdle(
            AlarmManager.ELAPSED_REALTIME_WAKEUP, SystemClock.elapsedRealtime() + SILENCE, alarm());
  }

  private PendingIntent alarm() {
    return PendingIntent.getBroadcast(this, 0, new Intent(this, Wake.class), PendingIntent.FLAG_IMMUTABLE);
  }
}
