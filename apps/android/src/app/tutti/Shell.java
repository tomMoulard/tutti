package app.tutti;

import android.Manifest;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.ContentValues;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.net.Uri;
import android.os.Build;
import android.provider.MediaStore;
import android.util.Base64;
import android.webkit.JavascriptInterface;
import android.widget.Toast;
import java.io.IOException;
import java.io.OutputStream;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicInteger;

/**
 * The methods that the page can call. apps/client/src/shell.ts holds the same
 * list. The page is always newer than this app, so keep each method.
 */
final class Shell {
  private static final String CHANNEL = "messages";

  private record File(Uri uri, OutputStream out) {}

  private final Main main;
  private final NotificationManager notifications;
  private final SharedPreferences kept;
  private final Map<Integer, File> files = new ConcurrentHashMap<>();
  private final AtomicInteger lastFile = new AtomicInteger();

  Shell(Main main) {
    this.main = main;
    kept = main.getPreferences(0);
    notifications = main.getSystemService(NotificationManager.class);
    NotificationChannel c = new NotificationChannel(CHANNEL, "Messages", NotificationManager.IMPORTANCE_HIGH);
    notifications.createNotificationChannel(c);
  }

  @JavascriptInterface
  public boolean looks() {
    return main.visible;
  }

  @JavascriptInterface
  public String notifyState() {
    if (notifications.areNotificationsEnabled()) return "granted";
    boolean canAsk = Build.VERSION.SDK_INT >= 33 && !kept.getBoolean("asked", false);
    return canAsk ? "default" : "denied";
  }

  @JavascriptInterface
  public void askToNotify() {
    if (Build.VERSION.SDK_INT < 33) {
      main.permissionAnswered();
      return;
    }
    kept.edit().putBoolean("asked", true).apply();
    main.runOnUiThread(
        () -> main.requestPermissions(new String[] {Manifest.permission.POST_NOTIFICATIONS}, Main.NOTIFY));
  }

  @JavascriptInterface
  public void notify(String title, String body, String target) {
    Intent open = new Intent(main, Main.class).putExtra("target", target);
    int id = target.hashCode(); // One notification for each chat.
    PendingIntent touch =
        PendingIntent.getActivity(
            main, id, open, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
    notifications.notify(
        id,
        new Notification.Builder(main, CHANNEL)
            .setSmallIcon(R.drawable.notify)
            .setContentTitle(title)
            .setContentText(body)
            .setStyle(new Notification.BigTextStyle().bigText(body))
            .setCategory(Notification.CATEGORY_MESSAGE)
            .setVisibility(Notification.VISIBILITY_PRIVATE)
            .setContentIntent(touch)
            .setAutoCancel(true)
            .build());
  }

  void clearNotifications() {
    notifications.cancelAll();
  }

  @JavascriptInterface
  public String takeTarget() {
    return main.takeTarget();
  }

  @JavascriptInterface
  public int saveStart(String name, String type) {
    ContentValues v = new ContentValues();
    v.put(MediaStore.MediaColumns.DISPLAY_NAME, name);
    v.put(MediaStore.MediaColumns.MIME_TYPE, type.isEmpty() ? "application/octet-stream" : type);
    v.put(MediaStore.MediaColumns.IS_PENDING, 1);
    try {
      Uri uri = main.getContentResolver().insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, v);
      int id = lastFile.incrementAndGet();
      files.put(id, new File(uri, main.getContentResolver().openOutputStream(uri)));
      return id;
    } catch (IOException | RuntimeException e) {
      return -1;
    }
  }

  @JavascriptInterface
  public void savePart(int id, String base64) {
    File f = files.get(id);
    if (f == null) return;
    try {
      f.out.write(Base64.decode(base64, Base64.DEFAULT));
    } catch (IOException | RuntimeException e) {
      files.remove(id); // Then saveEnd tells the user.
      main.getContentResolver().delete(f.uri, null, null);
    }
  }

  @JavascriptInterface
  public void saveEnd(int id) {
    File f = files.remove(id);
    boolean done = f != null;
    if (done) {
      try {
        f.out.close();
        ContentValues v = new ContentValues();
        v.put(MediaStore.MediaColumns.IS_PENDING, 0);
        main.getContentResolver().update(f.uri, v, null, null);
      } catch (IOException e) {
        main.getContentResolver().delete(f.uri, null, null);
        done = false;
      }
    }
    String text = done ? "The file is in Downloads" : "The phone cannot save this file";
    main.runOnUiThread(() -> Toast.makeText(main, text, Toast.LENGTH_LONG).show());
  }

  @JavascriptInterface
  public void colors(String background, boolean dark) {
    try {
      int color = Color.parseColor(background);
      main.runOnUiThread(() -> main.setColors(color, dark));
    } catch (IllegalArgumentException e) {
      // The page has a color that Android does not know. Keep the old one.
    }
  }

  boolean may(String permission) {
    return main.checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED;
  }
}
