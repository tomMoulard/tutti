package app.tutti;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.os.Build;
import java.util.ArrayDeque;
import java.util.Deque;
import org.json.JSONArray;
import org.json.JSONObject;

/** The notifications of Tutti: from the page (Shell), and from the server while it is closed (Inbox). */
final class Notices {
  private static final String CHANNEL = "messages";
  private static final String SILENT = "silent";

  /** The last notifications. The page and Inbox can both bring the same one. */
  private static final Deque<String> shown = new ArrayDeque<>();

  private Notices() {}

  static void channels(Context c) {
    NotificationManager m = c.getSystemService(NotificationManager.class);
    m.createNotificationChannel(new NotificationChannel(CHANNEL, "Messages", NotificationManager.IMPORTANCE_HIGH));
    // For a message without a sound, or with a sound of the page.
    NotificationChannel s = new NotificationChannel(SILENT, "Without a sound", NotificationManager.IMPORTANCE_HIGH);
    s.setSound(null, null);
    s.enableVibration(false);
    m.createNotificationChannel(s);
  }

  private static synchronized boolean isNew(String id) {
    if (id.isEmpty()) return true;
    if (shown.contains(id)) return false;
    shown.add(id);
    if (shown.size() > 100) shown.remove();
    return true;
  }

  private static PendingIntent opens(Context c, String target) {
    Intent open = new Intent(c, Main.class).putExtra("target", target);
    return PendingIntent.getActivity(
        c, target.hashCode(), open, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
  }

  /**
   * Works without the app on the screen, and after Android stopped the app: see Buttons. An
   * older Android opens the app.
   */
  private static PendingIntent acts(Context c, int id, String target) {
    if (Build.VERSION.SDK_INT < 33) return opens(c, target);
    Intent press =
        new Intent(Buttons.ACTION).setClass(c, Buttons.class).putExtra("target", target).putExtra("id", id);
    return PendingIntent.getBroadcast(
        c, target.hashCode(), press, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
  }

  /**
   * Shows a notification one time. The options are "id", "silent", "local", "public", and "buttons"
   * with an "id", a "label", and "opens" each.
   */
  static void show(Context c, String title, String body, String target, JSONObject options) {
    if (!isNew(options.optString("id"))) return;
    int id = target.hashCode(); // One notification for each chat.
    Notification.Builder b =
        new Notification.Builder(c, options.optBoolean("silent") ? SILENT : CHANNEL)
            .setSmallIcon(R.drawable.notify)
            .setContentTitle(title)
            .setContentText(body)
            .setStyle(new Notification.BigTextStyle().bigText(body))
            .setCategory(Notification.CATEGORY_MESSAGE)
            .setVisibility(
                options.optBoolean("public") ? Notification.VISIBILITY_PUBLIC : Notification.VISIBILITY_PRIVATE)
            .setLocalOnly(options.optBoolean("local")) // Not on the watch.
            .setContentIntent(opens(c, target))
            .setAutoCancel(true);
    JSONArray list = options.optJSONArray("buttons");
    for (int i = 0; list != null && i < list.length(); i++) {
      JSONObject x = list.optJSONObject(i);
      String to = target + "#" + x.optString("id");
      PendingIntent press = x.optBoolean("opens") ? opens(c, to) : acts(c, id, to);
      b.addAction(new Notification.Action.Builder(null, x.optString("label"), press).build());
    }
    c.getSystemService(NotificationManager.class).notify(id, b.build());
  }
}
