package app.tutti;

import android.Manifest;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.ContentValues;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.graphics.Color;
import android.hardware.biometrics.BiometricManager.Authenticators;
import android.hardware.biometrics.BiometricPrompt;
import android.net.Uri;
import android.os.Build;
import android.os.CancellationSignal;
import android.os.FileUtils;
import android.provider.ContactsContract.CommonDataKinds.Email;
import android.provider.ContactsContract.CommonDataKinds.Phone;
import android.provider.ContactsContract.Data;
import android.provider.MediaStore;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyPermanentlyInvalidatedException;
import android.security.keystore.KeyProperties;
import android.telephony.TelephonyManager;
import android.util.Base64;
import android.view.WindowManager.LayoutParams;
import android.webkit.JavascriptInterface;
import android.widget.Toast;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import java.security.KeyPairGenerator;
import java.security.KeyStore;
import java.security.PrivateKey;
import java.security.Signature;
import java.security.spec.ECGenParameterSpec;
import java.util.LinkedHashMap;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Consumer;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * The methods that the page can call. apps/client/src/shell.ts holds the same
 * list. The page is always newer than this app, so keep each method.
 */
final class Shell {
  private static final String CHANNEL = "messages";
  private static final String SILENT = "silent";
  private static final String BUTTON = "app.tutti.BUTTON";

  /** The page gets all the contacts in one text, so it has a limit. */
  private static final int MAX_PHOTOS = 2000;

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
    // For a message without a sound, or with a sound of the page.
    NotificationChannel s = new NotificationChannel(SILENT, "Without a sound", NotificationManager.IMPORTANCE_HIGH);
    s.setSound(null, null);
    s.enableVibration(false);
    notifications.createNotificationChannel(s);
    if (Build.VERSION.SDK_INT >= 33) {
      main.registerReceiver(buttons, new IntentFilter(BUTTON), Context.RECEIVER_NOT_EXPORTED);
    }
  }

  private final BroadcastReceiver buttons =
      new BroadcastReceiver() {
        @Override
        public void onReceive(Context c, Intent i) {
          notifications.cancel(i.getIntExtra("id", 0));
          main.touched(i.getStringExtra("target"));
        }
      };

  void close() {
    if (Build.VERSION.SDK_INT >= 33) main.unregisterReceiver(buttons);
  }

  /** True while Do Not Disturb is on. */
  @JavascriptInterface
  public boolean isQuiet() {
    return notifications.getCurrentInterruptionFilter() > NotificationManager.INTERRUPTION_FILTER_ALL;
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
    show(title, body, target, new JSONObject());
  }

  /** The options are "silent", "local", "public", and "buttons" with an "id" and a "label" each. */
  @JavascriptInterface
  public void notifyWith(String title, String body, String target, String options) throws JSONException {
    show(title, body, target, new JSONObject(options));
  }

  private PendingIntent opens(String target) {
    Intent open = new Intent(main, Main.class).putExtra("target", target);
    return PendingIntent.getActivity(
        main, target.hashCode(), open, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
  }

  /** Works without the app on the screen. An older Android opens the app. */
  private PendingIntent acts(int id, String target) {
    if (Build.VERSION.SDK_INT < 33) return opens(target);
    Intent press =
        new Intent(BUTTON).setPackage(main.getPackageName()).putExtra("target", target).putExtra("id", id);
    return PendingIntent.getBroadcast(
        main, target.hashCode(), press, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
  }

  private void show(String title, String body, String target, JSONObject options) {
    int id = target.hashCode(); // One notification for each chat.
    Notification.Builder b =
        new Notification.Builder(main, options.optBoolean("silent") ? SILENT : CHANNEL)
            .setSmallIcon(R.drawable.notify)
            .setContentTitle(title)
            .setContentText(body)
            .setStyle(new Notification.BigTextStyle().bigText(body))
            .setCategory(Notification.CATEGORY_MESSAGE)
            .setVisibility(
                options.optBoolean("public") ? Notification.VISIBILITY_PUBLIC : Notification.VISIBILITY_PRIVATE)
            .setLocalOnly(options.optBoolean("local")) // Not on the watch.
            .setContentIntent(opens(target))
            .setAutoCancel(true);
    JSONArray list = options.optJSONArray("buttons");
    for (int i = 0; list != null && i < list.length(); i++) {
      JSONObject x = list.optJSONObject(i);
      String to = target + "#" + x.optString("id");
      PendingIntent press = x.optBoolean("opens") ? opens(to) : acts(id, to);
      b.addAction(new Notification.Action.Builder(null, x.optString("label"), press).build());
    }
    notifications.notify(id, b.build());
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

  /** Stops the pictures of the screen, and hides the app in the list of the open apps. */
  @JavascriptInterface
  public void cover(boolean blockScreenshots, boolean hideInSwitcher) {
    main.runOnUiThread(
        () -> {
          // Android 12 and older have one switch for the two.
          boolean secure = blockScreenshots || (hideInSwitcher && Build.VERSION.SDK_INT < 33);
          main.getWindow().setFlags(secure ? LayoutParams.FLAG_SECURE : 0, LayoutParams.FLAG_SECURE);
          if (Build.VERSION.SDK_INT >= 33) main.setRecentsScreenshotEnabled(!hideInSwitcher);
        });
  }

  /** Asks for the face, the finger, or the PIN of the phone. */
  @JavascriptInterface
  public void confirm() {
    if (Build.VERSION.SDK_INT < 30) {
      main.confirmed(false);
      return;
    }
    prompt("Open Tutti", Authenticators.BIOMETRIC_WEAK, null, r -> main.confirmed(r != null));
  }

  /** Shows the question of the phone. The answer is null when the person did not confirm. */
  private void prompt(
      String title, int face, BiometricPrompt.CryptoObject key, Consumer<BiometricPrompt.AuthenticationResult> then) {
    main.runOnUiThread(
        () -> {
          BiometricPrompt p =
              new BiometricPrompt.Builder(main)
                  .setTitle(title)
                  .setAllowedAuthenticators(face | Authenticators.DEVICE_CREDENTIAL)
                  .build();
          BiometricPrompt.AuthenticationCallback c =
              new BiometricPrompt.AuthenticationCallback() {
                @Override
                public void onAuthenticationSucceeded(BiometricPrompt.AuthenticationResult r) {
                  then.accept(r);
                }

                @Override
                public void onAuthenticationError(int code, CharSequence text) {
                  then.accept(null);
                }
              };
          if (key == null) p.authenticate(new CancellationSignal(), main.getMainExecutor(), c);
          else p.authenticate(key, new CancellationSignal(), main.getMainExecutor(), c);
        });
  }

  /**
   * Signs a text with a key that never leaves the phone. The phone asks for the face, the finger, or
   * the PIN each time. The names have commas between them, and the first key that exists signs. With
   * create, the name is the one of a new key, and the old keys stay.
   */
  @JavascriptInterface
  public void sign(String names, String text, boolean create) {
    if (Build.VERSION.SDK_INT < 30) {
      answer(null, null, "This needs Android 11 or later.");
      return;
    }
    try {
      KeyStore store = KeyStore.getInstance("AndroidKeyStore");
      store.load(null);
      String name = names;
      if (create) newKey(name);
      else for (String n : names.split(",")) if (store.containsAlias(name = n)) break;
      if (!(store.getKey(name, null) instanceof PrivateKey key)) {
        answer(null, null, "This phone has no key for Tutti. Add it in the settings.");
        return;
      }
      Signature s = Signature.getInstance("SHA256withECDSA");
      s.initSign(key);
      byte[] open = create ? store.getCertificate(name).getPublicKey().getEncoded() : null;
      prompt(
          create ? "Add this phone" : "Show hidden chats",
          Authenticators.BIOMETRIC_STRONG,
          new BiometricPrompt.CryptoObject(s),
          r -> {
            try {
              if (r == null) throw new GeneralSecurityException("The phone did not confirm that it is you.");
              Signature ready = r.getCryptoObject().getSignature();
              ready.update(text.getBytes(StandardCharsets.UTF_8));
              answer(open, ready.sign(), null);
            } catch (GeneralSecurityException e) {
              answer(null, null, e.getMessage());
            }
          });
    } catch (KeyPermanentlyInvalidatedException e) {
      answer(null, null, "The fingers or the PIN of this phone changed. Add this phone again in the settings.");
    } catch (GeneralSecurityException | IOException | RuntimeException e) {
      answer(null, null, "The phone cannot make a key. Set a PIN or a fingerprint in its settings first.");
    }
  }

  private static void newKey(String name) throws GeneralSecurityException {
    KeyPairGenerator g = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, "AndroidKeyStore");
    g.initialize(
        new KeyGenParameterSpec.Builder(name, KeyProperties.PURPOSE_SIGN)
            .setAlgorithmParameterSpec(new ECGenParameterSpec("secp256r1"))
            .setDigests(KeyProperties.DIGEST_SHA256)
            .setUserAuthenticationRequired(true)
            .setUserAuthenticationParameters(
                0, KeyProperties.AUTH_BIOMETRIC_STRONG | KeyProperties.AUTH_DEVICE_CREDENTIAL)
            .build());
    g.generateKeyPair();
  }

  private void answer(byte[] publicKey, byte[] signature, String error) {
    try {
      JSONObject o = new JSONObject();
      if (publicKey != null) o.put("publicKey", Base64.encodeToString(publicKey, Base64.NO_WRAP));
      if (signature != null) o.put("signature", Base64.encodeToString(signature, Base64.NO_WRAP));
      if (error != null) o.put("error", error);
      main.signed(o);
    } catch (JSONException e) {
      throw new IllegalStateException(e);
    }
  }

  /** Asks for the permission when the user needs it, then gives the contacts to the page. */
  @JavascriptInterface
  public void readContacts() {
    if (may(Manifest.permission.READ_CONTACTS)) contactsAnswered();
    else
      main.runOnUiThread(
          () -> main.requestPermissions(new String[] {Manifest.permission.READ_CONTACTS}, Main.CONTACTS));
  }

  /** A large address book takes time, so another thread reads it. */
  void contactsAnswered() {
    new Thread(
            () -> {
              try {
                main.contacts(
                    may(Manifest.permission.READ_CONTACTS)
                        ? contacts()
                        : new JSONObject()
                            .put(
                                "error",
                                "Tutti has no permission to read your contacts. Permit it in the settings of"
                                    + " the phone: Apps, Tutti, Permissions."));
              } catch (JSONException e) {
                throw new IllegalStateException(e);
              }
            })
        .start();
  }

  private JSONObject contacts() throws JSONException {
    Map<Long, JSONObject> people = new LinkedHashMap<>();
    int photos = 0;
    String[] columns = {Data.CONTACT_ID, Data.DISPLAY_NAME_PRIMARY, Data.MIMETYPE, Data.DATA1, Data.PHOTO_THUMBNAIL_URI};
    String[] kinds = {Phone.CONTENT_ITEM_TYPE, Email.CONTENT_ITEM_TYPE};
    try (Cursor c =
        main.getContentResolver()
            .query(Data.CONTENT_URI, columns, Data.MIMETYPE + " IN (?, ?)", kinds, Data.CONTACT_ID)) {
      while (c != null && c.moveToNext()) {
        String address = c.getString(3);
        if (address == null) continue;
        JSONObject person = people.get(c.getLong(0));
        if (person == null) {
          String name = c.getString(1);
          person = new JSONObject().put("name", name == null ? "" : name);
          person.put("phones", new JSONArray()).put("emails", new JSONArray());
          String photo = photos < MAX_PHOTOS ? photo(c.getString(4)) : null;
          if (photo != null) {
            person.put("photo", photo);
            photos++;
          }
          people.put(c.getLong(0), person);
        }
        person.getJSONArray(Phone.CONTENT_ITEM_TYPE.equals(c.getString(2)) ? "phones" : "emails").put(address);
      }
    } catch (RuntimeException e) {
      return new JSONObject().put("error", "The phone cannot read the contacts.");
    }
    // The country completes the numbers that have no country code.
    String country = main.getSystemService(TelephonyManager.class).getSimCountryIso();
    if (country == null || country.isEmpty()) country = Locale.getDefault().getCountry();
    return new JSONObject()
        .put("region", country.toUpperCase(Locale.ROOT))
        .put("contacts", new JSONArray(people.values()));
  }

  /** The small photo of a contact as base64, or null. */
  private String photo(String address) {
    if (address == null) return null;
    try (InputStream in = main.getContentResolver().openInputStream(Uri.parse(address))) {
      if (in == null) return null;
      ByteArrayOutputStream out = new ByteArrayOutputStream();
      FileUtils.copy(in, out);
      return Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP);
    } catch (IOException | RuntimeException e) {
      return null;
    }
  }

  boolean may(String permission) {
    return main.checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED;
  }
}
