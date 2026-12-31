package app.tutti;

import android.content.Context;
import android.content.SharedPreferences;

/**
 * The server that the app opens: the hosted one, which scripts/build-android.sh writes in the app, or the
 * one of the user. The app keeps one address of the user, also while the hosted one is open.
 */
final class Servers {
  private Servers() {}

  static String hosted(Context c) {
    return c.getString(R.string.server);
  }

  /** The address of the user, or an empty text. */
  static String own(Context c) {
    return kept(c).getString("own", "");
  }

  static String now(Context c) {
    return kept(c).getBoolean("opens own", false) ? own(c) : hosted(c);
  }

  /** Only HTTPS, because the password goes there. */
  static boolean mayOpen(Context c, String server) {
    return server.equals(hosted(c)) || server.matches("https://[a-z0-9.-]+(:[0-9]+)?");
  }

  static void open(Context c, String server) {
    boolean isOwn = !server.equals(hosted(c));
    SharedPreferences.Editor e = kept(c).edit().putBoolean("opens own", isOwn);
    if (isOwn) e.putString("own", server);
    e.apply();
  }

  private static SharedPreferences kept(Context c) {
    return c.getSharedPreferences("servers", Context.MODE_PRIVATE);
  }
}
