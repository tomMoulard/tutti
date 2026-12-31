package app.tutti;

import android.Manifest;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.database.ContentObserver;
import android.provider.Telephony;
import android.util.Log;
import java.io.IOException;
import java.util.Arrays;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.ScheduledThreadPoolExecutor;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * Carries the SMS of this phone: it reports them to the server, and sends the ones that the user writes in
 * Tutti. internal/connector/phonesms/wire.go has the form of what they tell each other.
 */
public final class Texts extends Link {
  static final String[] PERMISSIONS = {Manifest.permission.READ_SMS, Manifest.permission.SEND_SMS};

  /** The phone stays awake this long for one report with its orders. */
  private static final long WORK = 2 * 60_000;

  private final ContentObserver changes =
      new ContentObserver(null) {
        @Override
        public void onChange(boolean self) {
          reportSoon(0);
        }
      };

  /** Does one report at a time. Only this thread uses the fields below. After the end it does nothing. */
  private final ScheduledExecutorService worker =
      new ScheduledThreadPoolExecutor(1, new ThreadPoolExecutor.DiscardPolicy());

  private SmsList list;
  private SmsSender sender;
  /** The ends of the orders that the server does not know yet. */
  private JSONArray results = new JSONArray();
  private int problems;

  static boolean permitted(Context c) {
    return Arrays.stream(PERMISSIONS)
        .allMatch(p -> c.checkSelfPermission(p) == PackageManager.PERMISSION_GRANTED);
  }

  /** Call it when the server knows the secret. */
  static void start(Context c, String secret) {
    kept(c, Texts.class).edit().clear().putString("address", secret).putBoolean("on", true).apply();
    resume(c);
  }

  /** Starts it again: after a restart of the phone or of the app, and with the permission. */
  static void resume(Context c) {
    if (kept(c, Texts.class).getBoolean("on", false) && permitted(c)) launch(c, Texts.class);
  }

  static void stop(Context c) {
    stop(c, Texts.class);
  }

  @Override
  String path() {
    return "/phone/sms";
  }

  @Override
  public void onCreate() {
    super.onCreate();
    if (!runs()) return;
    list = new SmsList(getContentResolver());
    sender = new SmsSender(this, list);
    getContentResolver().registerContentObserver(Telephony.Sms.CONTENT_URI, true, changes);
  }

  @Override
  public void onDestroy() {
    getContentResolver().unregisterContentObserver(changes);
    worker.shutdownNow();
    super.onDestroy();
  }

  /** The server has an order, or it listens now. */
  @Override
  public void got(String id, byte[] nothing) {
    reportSoon(0);
  }

  private void reportSoon(long pause) {
    worker.schedule(this::reportAll, pause, TimeUnit.MILLISECONDS);
  }

  private void reportAll() {
    stayAwake(WORK);
    try {
      while (report()) problems = 0;
      problems = 0;
    } catch (IOException | JSONException | RuntimeException e) {
      Log.w("Tutti", "the server did not take the SMS", e);
      reportSoon(Keeper.pause(++problems));
    } finally {
      sleep();
    }
  }

  /** Tells the news to the server, and obeys its orders. Returns true when there is more to tell. */
  private boolean report() throws IOException, JSONException {
    SharedPreferences kept = kept();
    String secret = address();
    long since = kept.getLong("since", Long.MAX_VALUE); // The server tells it in its first answer.
    SmsList.News news = list.after(kept.getLong("told", 0), since);
    JSONObject report =
        new JSONObject()
            .put("region", Shell.country(this))
            .put("messages", news.messages())
            .put("results", results);
    String text = Line.post(Servers.now(this) + path(), secret, report.toString());
    if (text == null) {
      refused();
      return false;
    }
    if (!secret.equals(address())) return false; // The user connected this phone again.
    results = new JSONArray();
    JSONObject answer = new JSONObject(text);
    long wanted = answer.getLong("since");
    boolean older = wanted < since;
    SharedPreferences.Editor now = kept.edit().putLong("told", older ? 0 : news.last());
    if (older) now.putLong("since", wanted);
    now.apply();
    JSONArray orders = answer.getJSONArray("orders");
    for (int i = 0; i < orders.length(); i++) results.put(obey(orders.getJSONObject(i)));
    return older || news.more() || results.length() > 0;
  }

  private JSONObject obey(JSONObject order) throws JSONException {
    String id = order.getString("id");
    String to = order.getString("to");
    if (order.has("body")) return sender.send(id, to, order.getString("body")).put("id", id);
    return new JSONObject()
        .put("id", id)
        .put("messages", list.before(to, order.getLong("before"), order.getInt("limit")));
  }
}
