package app.tutti;

import android.content.Context;
import android.content.SharedPreferences;
import android.util.Base64;
import android.util.Log;
import java.security.GeneralSecurityException;
import java.util.Map;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * The notifications while Tutti is closed, from Firebase (Push) and from the own connection (Direct).
 * internal/hub/push.go writes the text, and apps/client/public/notify.js does the same in a browser.
 */
final class Inbox {
  private Inbox() {}

  /** What the hub needs for this phone: the "id" is its address. The "key" and the "auth" stay until forget. */
  static JSONObject describe(Context c, String id) {
    try {
      Secret s = secret(c);
      if (s == null) {
        s = Secret.create();
        kept(c)
            .edit()
            .putString("own", encode(s.own()))
            .putString("open", encode(s.open()))
            .putString("auth", encode(s.auth()))
            .apply();
      }
      return new JSONObject(Map.of("id", id, "key", encode(s.open()), "auth", encode(s.auth())));
    } catch (GeneralSecurityException e) {
      return new JSONObject(Map.of("error", "The phone cannot make a key."));
    }
  }

  static void forget(Context c) {
    kept(c).edit().clear().apply();
  }

  private static SharedPreferences kept(Context c) {
    return c.getSharedPreferences("push", Context.MODE_PRIVATE);
  }

  private static Secret secret(Context c) {
    SharedPreferences kept = kept(c);
    String own = kept.getString("own", null);
    return own == null
        ? null
        : new Secret(decode(own), decode(kept.getString("open", "")), decode(kept.getString("auth", "")));
  }

  private static String encode(byte[] b) {
    return Base64.encodeToString(b, Base64.NO_WRAP);
  }

  private static byte[] decode(String s) {
    return Base64.decode(s, Base64.NO_WRAP);
  }

  /** Decrypts a notification and shows it. */
  static void show(Context c, byte[] secret) {
    Secret s = secret(c);
    if (s == null) return;
    try {
      JSONObject n = new JSONObject(s.read(secret));
      // While the user looks at Tutti, the numbers in the list are sufficient.
      if (Main.visible && !n.optBoolean("test")) return;
      JSONArray actions = n.optJSONArray("actions");
      JSONArray buttons = new JSONArray();
      for (int i = 0; actions != null && i < actions.length(); i++) {
        JSONObject a = actions.getJSONObject(i);
        // The page does the work of a button, so each button opens the app.
        buttons.put(
            new JSONObject().put("id", a.getString("action")).put("label", a.getString("title")).put("opens", true));
      }
      JSONObject options =
          new JSONObject()
              .put("id", n.optString("id"))
              .put("silent", n.optBoolean("silent"))
              .put("local", n.optBoolean("local"))
              .put("public", n.optBoolean("public"))
              .put("buttons", buttons);
      Notices.channels(c);
      Notices.show(c, n.getString("title"), n.getString("body"), n.optString("target"), options);
    } catch (GeneralSecurityException | JSONException | IllegalArgumentException e) {
      Log.w("Tutti", "a notification that this phone cannot read", e);
    }
  }
}
