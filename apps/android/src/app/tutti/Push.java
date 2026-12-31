package app.tutti;

import android.content.Context;
import android.util.Base64;
import android.util.Log;
import com.google.firebase.FirebaseApp;
import com.google.firebase.installations.FirebaseInstallations;
import com.google.firebase.messaging.FirebaseMessaging;
import com.google.firebase.messaging.FirebaseMessagingService;
import com.google.firebase.messaging.RemoteMessage;
import java.util.Map;
import java.util.function.Consumer;
import org.json.JSONObject;

/** Firebase, for the notifications while Tutti is closed. Android starts this service for each message of it. */
public final class Push extends FirebaseMessagingService {
  /** Empty when scripts/build-android.sh had no values of a Firebase project. */
  static String project(Context c) {
    return FirebaseApp.getApps(c).isEmpty() ? "" : FirebaseApp.getInstance().getOptions().getProjectId();
  }

  /** Asks Firebase for the address of this phone. The answer is the one of Inbox.describe, or an "error". */
  static void start(Context c, Consumer<JSONObject> then) {
    if (project(c).isEmpty()) {
      then.accept(new JSONObject(Map.of("error", "This version of the app has no Firebase.")));
      return;
    }
    FirebaseMessaging.getInstance()
        .register()
        .onSuccessTask(done -> FirebaseInstallations.getInstance().getId())
        .addOnSuccessListener(id -> then.accept(Inbox.describe(c, id)))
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
    Inbox.forget(c);
    if (!project(c).isEmpty()) FirebaseMessaging.getInstance().unregister();
  }

  @Override
  public void onMessageReceived(RemoteMessage m) {
    String text = m.getData().get("text");
    if (text == null) return;
    try {
      Inbox.show(this, Base64.decode(text, Base64.URL_SAFE));
    } catch (IllegalArgumentException e) {
      Log.w("Tutti", "a message that is not from the server", e);
    }
  }
}
