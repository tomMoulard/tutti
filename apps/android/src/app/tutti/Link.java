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
import java.util.Locale;

/**
 * A connection to the server that stays while Tutti is closed. Android lets it live as long as its small
 * notification shows. Keeper connects again and again, and Line does the network.
 */
abstract class Link extends Service implements Keeper.Phone, Line.Phone {
  private static final String CHANNEL = "connection";

  /** All the connections share one notification. */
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
  /** The address of the last connection. */
  private volatile String used = "";

  /** The part of the address of the server after its name. */
  abstract String path();

  /** Android starts a service again by itself, also after the user took its permission back. */
  boolean mayRun() {
    return true;
  }

  /** What this phone keeps of the connection: "address", "on", and "last". */
  static SharedPreferences kept(Context c, Class<? extends Link> link) {
    return c.getSharedPreferences(link.getSimpleName().toLowerCase(Locale.ROOT), MODE_PRIVATE);
  }

  final SharedPreferences kept() {
    return kept(this, getClass());
  }

  /** The proof of this phone. It is a secret. */
  static String address(Context c, Class<? extends Link> link) {
    return kept(c, link).getString("address", "");
  }

  final String address() {
    return address(this, getClass());
  }

  static void launch(Context c, Class<? extends Link> link) {
    try {
      c.startForegroundService(new Intent(c, link));
    } catch (IllegalStateException e) {
      notNow(c, link, e);
    }
  }

  static void stop(Context c, Class<? extends Link> link) {
    kept(c, link).edit().clear().apply();
    c.stopService(new Intent(c, link));
  }

  /**
   * From version 12, Android can refuse the start while the app is closed. The next start of the app always
   * works. The alarm tries it before that, for a user who lets Tutti run in the background.
   */
  private static void notNow(Context c, Class<? extends Link> link, IllegalStateException e) {
    Log.w("Tutti", "Android permits no connection now", e);
    watch(c, link);
  }

  @Override
  public IBinder onBind(Intent i) {
    return null;
  }

  @Override
  public void onCreate() {
    awake = wakeLock("tutti:connection");
    // Android shows its own, larger notification for a channel of a lower importance.
    NotificationChannel quiet = new NotificationChannel(CHANNEL, "Connection", NotificationManager.IMPORTANCE_LOW);
    quiet.setShowBadge(false);
    getSystemService(NotificationManager.class).createNotificationChannel(quiet);
    if (!shows() || !mayRun()) {
      ended = true; // The end of this service does not stop the alarm.
      stopSelf();
      return;
    }
    ConnectivityManager networks = getSystemService(ConnectivityManager.class);
    network = networks.getActiveNetwork();
    networks.registerDefaultNetworkCallback(changes);
    new Thread(keeper, "connection").start();
  }

  /** Shows the notification. Returns false when Android does not permit it now. */
  private boolean shows() {
    try {
      startForeground(NOTICE, notice());
      return true;
    } catch (IllegalStateException e) {
      notNow(this, getClass(), e);
      return false;
    }
  }

  /** Keeps the phone awake for one thread. Each thread needs its own, because its release ends it for all. */
  final PowerManager.WakeLock wakeLock(String name) {
    PowerManager.WakeLock lock =
        getSystemService(PowerManager.class).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, name);
    lock.setReferenceCounted(false);
    return lock;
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
    kept().edit().putBoolean("on", true).apply();
    if (!first && (now() - lived >= SILENCE || !address().equals(used))) keeper.again();
    return START_STICKY;
  }

  /** False when Android or the user did not permit the start. */
  final boolean runs() {
    return !ended;
  }

  @Override
  public void onDestroy() {
    if (ended) return;
    synchronized (this) {
      ended = true;
      getSystemService(AlarmManager.class).cancel(alarm(this, getClass()));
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
    stayAwake(60_000);
    stillHere();
    used = address();
    return new Line(Servers.now(this) + path(), used, kept().getString("last", ""), this);
  }

  @Override
  public void rests(String why) {
    Log.i("Tutti", "the connection ended: " + why);
    lived = -SILENCE;
    sleep();
  }

  @Override
  public void refused() {
    new Handler(getMainLooper()).post(this::giveUp);
  }

  /** The user logged out, or removed this phone. A start that came later has a new right. */
  private void giveUp() {
    if (address().equals(used) && stopSelfResult(startId)) kept().edit().remove("on").apply();
  }

  @Override
  public void lives() {
    lived = now();
    stayAwake(10_000);
    stillHere();
    sleep();
  }

  final void stayAwake(long time) {
    awake.acquire(time);
  }

  final void sleep() {
    awake.release();
  }

  private synchronized void stillHere() {
    if (!ended) watch(this, getClass());
  }

  /** The alarm rings only when the next sign of life does not move it. */
  private static void watch(Context c, Class<? extends Link> link) {
    c.getSystemService(AlarmManager.class)
        .setAndAllowWhileIdle(
            AlarmManager.ELAPSED_REALTIME_WAKEUP, SystemClock.elapsedRealtime() + SILENCE, alarm(c, link));
  }

  /** Each connection has its own alarm. */
  private static PendingIntent alarm(Context c, Class<? extends Link> link) {
    Intent wake = new Intent(c, Wake.class).setAction(link.getName());
    return PendingIntent.getBroadcast(c, 0, wake, PendingIntent.FLAG_IMMUTABLE);
  }
}
