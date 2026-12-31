package app.tutti;

import android.app.NotificationManager;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import org.json.JSONArray;
import org.json.JSONException;

/**
 * The buttons of a notification that do not open the app. The manifest names this class, so
 * Android starts it also after it stopped the app. Then the press waits on the phone, and the
 * page does it at its next start. The target has the time of the notification, because the page
 * must not read the messages that came later. The time of the press is after it, because a chat
 * is silent for one hour from there.
 */
public final class Buttons extends BroadcastReceiver {
  static final String ACTION = "app.tutti.BUTTON";
  private static final String KEPT = "buttons";

  /** A press that waits for years is of no use, and the list must not grow without an end. */
  private static final int MAX = 50;

  @Override
  public void onReceive(Context c, Intent i) {
    String target = i.getStringExtra("target");
    if (target == null) return;
    c.getSystemService(NotificationManager.class).cancel(i.getIntExtra("id", 0));
    keep(c, target + (target.contains("@") ? "@" : "@@") + System.currentTimeMillis());
    Main main = Main.live;
    if (main != null) main.touched();
  }

  private static JSONArray read(SharedPreferences kept) {
    try {
      return new JSONArray(kept.getString("targets", "[]"));
    } catch (JSONException e) {
      return new JSONArray();
    }
  }

  private static synchronized void keep(Context c, String target) {
    SharedPreferences kept = c.getSharedPreferences(KEPT, 0);
    JSONArray list = read(kept);
    list.put(target);
    while (list.length() > MAX) list.remove(0);
    // Not apply: Android can stop the app directly after this press.
    kept.edit().putString("targets", list.toString()).commit();
  }

  /** The presses are for the chats of one server. */
  static synchronized void forget(Context c) {
    c.getSharedPreferences(KEPT, 0).edit().clear().commit();
  }

  /** The oldest press that waits, one time, or an empty text. */
  static synchronized String take(Context c) {
    SharedPreferences kept = c.getSharedPreferences(KEPT, 0);
    JSONArray list = read(kept);
    String first = list.optString(0, "");
    if (list.length() == 0) return first;
    list.remove(0);
    kept.edit().putString("targets", list.toString()).commit();
    return first;
  }
}
