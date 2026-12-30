package app.tutti;

import android.content.Context;
import android.content.SharedPreferences;
import android.util.Base64;
import android.util.Log;
import com.google.firebase.FirebaseApp;
import com.google.firebase.installations.FirebaseInstallations;
import com.google.firebase.messaging.FirebaseMessaging;
import com.google.firebase.messaging.FirebaseMessagingService;
import com.google.firebase.messaging.RemoteMessage;
import java.security.GeneralSecurityException;
import java.util.Map;
import java.util.function.Consumer;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * The notifications while Tutti is closed. Android starts this service for each message of Firebase.
 * internal/hub/push.go writes the text, and apps/client/public/notify.js does the same in a browser.
 */
public final class Push extends FirebaseMessagingService {
  /** Asks Firebase for the address of this phone. The answer has an "id", a "key", and an "auth", or an "error". */
  static void start(Context c, JSONObject options, Consumer<JSONObject> then) {
    // scripts/build-android.sh had no values of a Firebase project.
    if (FirebaseApp.getApps(c).isEmpty()) {
      then.accept(new JSONObject(Map.of("error", "This version of the app has no Firebase.")));
      return;
    }
    SharedPreferences kept = kept(c);
    kept.edit()
        .putBoolean("local", options.optBoolean("local"))
        .putBoolean("public", options.optBoolean("public"))
        .apply();
    FirebaseMessaging.getInstance()
        .register()
        .onSuccessTask(done -> FirebaseInstallations.getInstance().getId())
        .addOnSuccessListener(
            id -> {
              try {
                Secret s = secret(kept);
                if (s == null) {
                  s = Secret.create();
                  kept.edit()
                      .putString("own", encode(s.own()))
                      .putString("open", encode(s.open()))
                      .putString("auth", encode(s.auth()))
                      .apply();
                }
                then.accept(new JSONObject(Map.of("id", id, "key", encode(s.open()), "auth", encode(s.auth()))));
              } catch (GeneralSecurityException e) {
                then.accept(new JSONObject(Map.of("error", "The phone cannot make a key.")));
              }
            })
        .addOnFailureListener(
            e -> {
              Log.w("Tutti", "no address at Firebase", e);
              then.accept(
                  new JSONObject(
                      Map.of(
                          "error",
                          "Firebase gave no address to this phone. Make sure that it has a connection and the"
                              + " Google Play services.")));
            });
  }

  static void stop(Context c) {
    kept(c).edit().clear().apply();
    if (!FirebaseApp.getApps(c).isEmpty()) FirebaseMessaging.getInstance().unregister();
  }

  private static SharedPreferences kept(Context c) {
    return c.getSharedPreferences("push", MODE_PRIVATE);
  }

  private static Secret secret(SharedPreferences kept) {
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

  @Override
  public void onMessageReceived(RemoteMessage m) {
    String text = m.getData().get("text");
    SharedPreferences kept = kept(this);
    Secret s = secret(kept);
    // While the user looks at Tutti, the numbers in the list are sufficient.
    if (text == null || s == null || Main.visible) return;
    try {
      JSONObject n = new JSONObject(s.read(Base64.decode(text, Base64.URL_SAFE)));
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
              .put("local", kept.getBoolean("local", false))
              .put("public", kept.getBoolean("public", false))
              .put("buttons", buttons);
      Notices.channels(this);
      Notices.show(this, n.getString("title"), n.getString("body"), n.optString("target"), options);
    } catch (GeneralSecurityException | JSONException | IllegalArgumentException e) {
      Log.w("Tutti", "a notification that this phone cannot read", e);
    }
  }
}
