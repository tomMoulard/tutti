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
import java.math.BigInteger;
import java.security.SecureRandom;
import org.json.JSONObject;

/**
 * The own connection to the server, for the notifications of a phone without Firebase while Tutti is
 * closed. Android lets it live as long as its small notification shows. Keeper connects again and again, and
 * Line does the network.
 */
public final class Direct extends Service implements Keeper.Phone, Line.Phone {
  private static final String CHANNEL = "connection";
  private static final int NOTICE = 1;

  /**
   * Without a sign of life for this time, the connection is dead. A phone that sleeps does not count the
   * limit of Line, so an alarm wakes it.
   */
  private static final long SILENCE = 6 * 60_000;

  private final ConnectivityManager.NetworkCallback changes =
      new ConnectivityManager.NetworkCallback() {
        @Override
        public void onAvailable(Network n) {
          if (!n.equals(network)) keeper.again(); // The old connection belongs to the old network.
          network = n;
        }
      };
  private final Keeper keeper = new Keeper(this);
  private Network network; // Android tells the one of now first, which is no change.
  private PowerManager.WakeLock awake;
  private int startId; // Only the main thread uses it. It is 0 before the first start.
  private boolean ended; // Only the main thread writes it, with the lock of this object.
  /** The time of the last sign of life. Only an open connection has one. */
  private volatile long lived = -SILENCE;

  /** What the hub needs for this phone. The address is a secret, and the same one until stop. */
  static synchronized JSONObject describe(Context c) {
    String address = address(c);
    if (address.isEmpty()) {
      address = String.format("%064x", new BigInteger(256, new SecureRandom()));
      kept(c).edit().putString("address", address).apply();
    }
    return Inbox.describe(c, address);
  }

  /**
   * Call it when the hub knows the address. Without the permission for notifications the connection is of no
   * use, so it ends, and resume brings it back with the permission.
   */
  static void start(Context c) {
    if (address(c).isEmpty()) return;
    Intent service = new Intent(c, Direct.class);
    if (!c.getSystemService(NotificationManager.class).areNotificationsEnabled()) {
      c.stopService(service);
      return;
    }
    try {
      c.startForegroundService(service);
    } catch (IllegalStateException e) {
      notNow(c, e);
    }
  }

  /**
   * From version 12, Android can refuse the start while the app is closed. The next start of the app always
   * works. The alarm tries it before that, for a user who lets Tutti run in the background.
   */
  private static void notNow(Context c, IllegalStateException e) {
    Log.w("Tutti", "Android permits no connection now", e);
    watch(c);
  }

  /** Starts it again: after a restart of the phone or of the app, and with the permission. */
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
      ended = true; // The end of this service does not stop the alarm.
      notNow(this, e);
      stopSelf();
      return;
    }
    ConnectivityManager networks = getSystemService(ConnectivityManager.class);
    network = networks.getActiveNetwork();
    networks.registerDefaultNetworkCallback(changes);
    new Thread(keeper, "connection").start();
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
    boolean first = startId == 0;
    startId = id;
    kept(this).edit().putBoolean("on", true).apply();
    if (!first && now() - lived >= SILENCE) keeper.again();
    return START_STICKY;
  }

  @Override
  public void onDestroy() {
    if (ended) return; // Android did not permit the start.
    synchronized (this) {
      ended = true;
      getSystemService(AlarmManager.class).cancel(alarm(this));
    }
    keeper.end(); // It has its own lock, and calls stillHere with it.
    getSystemService(ConnectivityManager.class).unregisterNetworkCallback(changes);
  }

  @Override
  public long now() {
    return SystemClock.elapsedRealtime();
  }

  @Override
  public Keeper.Connection connect() {
    awake.acquire(60_000);
    stillHere();
    return new Line(getString(R.string.server), address(this), kept(this).getString("last", ""), this);
  }

  @Override
  public void rests(String why) {
    Log.i("Tutti", "the connection ended: " + why);
    lived = -SILENCE;
    awake.release();
  }

  @Override
  public void refused() {
    new Handler(getMainLooper()).post(this::giveUp);
  }

  /** The user logged out, or removed this phone. A start that came later has a new right. */
  private void giveUp() {
    if (stopSelfResult(startId)) kept(this).edit().remove("on").apply();
  }

  @Override
  public void lives() {
    lived = now();
    awake.acquire(10_000);
    stillHere();
    awake.release();
  }

  @Override
  public void got(String id, byte[] secret) {
    awake.acquire(10_000);
    Inbox.show(this, secret);
    kept(this).edit().putString("last", id).apply();
    awake.release();
  }

  private synchronized void stillHere() {
    if (!ended) watch(this);
  }

  /** The alarm rings only when the next sign of life does not move it. */
  private static void watch(Context c) {
    c.getSystemService(AlarmManager.class)
        .setAndAllowWhileIdle(
            AlarmManager.ELAPSED_REALTIME_WAKEUP, SystemClock.elapsedRealtime() + SILENCE, alarm(c));
  }

  private static PendingIntent alarm(Context c) {
    return PendingIntent.getBroadcast(c, 0, new Intent(c, Wake.class), PendingIntent.FLAG_IMMUTABLE);
  }
}
