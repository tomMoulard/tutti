package app.tutti;

import android.app.NotificationManager;
import android.content.Context;
import android.content.Intent;
import java.math.BigInteger;
import java.security.SecureRandom;
import org.json.JSONObject;

/** The own connection to the server, for the notifications of a phone without Firebase while Tutti is closed. */
public final class Direct extends Link {
  /** What the hub needs for this phone. The address is a secret, and the same one until stop. */
  static synchronized JSONObject describe(Context c) {
    String address = address(c, Direct.class);
    if (address.isEmpty()) {
      address = String.format("%064x", new BigInteger(256, new SecureRandom()));
      kept(c, Direct.class).edit().putString("address", address).apply();
    }
    return Inbox.describe(c, address);
  }

  /**
   * Call it when the hub knows the address. Without the permission for notifications the connection is of no
   * use, so it ends, and resume brings it back with the permission.
   */
  static void start(Context c) {
    if (address(c, Direct.class).isEmpty()) return;
    if (c.getSystemService(NotificationManager.class).areNotificationsEnabled()) launch(c, Direct.class);
    else c.stopService(new Intent(c, Direct.class));
  }

  /** Starts it again: after a restart of the phone or of the app, and with the permission. */
  static void resume(Context c) {
    if (kept(c, Direct.class).getBoolean("on", false)) start(c);
  }

  static void stop(Context c) {
    stop(c, Direct.class);
  }

  @Override
  String path() {
    return Line.NOTICES;
  }

  @Override
  public void got(String id, byte[] secret) {
    stayAwake(10_000);
    Inbox.show(this, secret);
    kept().edit().putString("last", id).apply();
    sleep();
  }
}
