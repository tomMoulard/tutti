package app.tutti;

import android.Manifest;
import android.app.ComponentCaller;
import android.app.NotificationManager;
import android.content.ActivityNotFoundException;
import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.Context;
import android.content.Intent;
import android.content.OperationApplicationException;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.graphics.Color;
import android.hardware.biometrics.BiometricManager.Authenticators;
import android.hardware.biometrics.BiometricPrompt;
import android.net.Uri;
import android.os.Build;
import android.os.CancellationSignal;
import android.os.Environment;
import android.os.FileUtils;
import android.os.PowerManager;
import android.os.RemoteException;
import android.os.SystemClock;
import android.provider.ContactsContract;
import android.provider.ContactsContract.CommonDataKinds.Email;
import android.provider.ContactsContract.CommonDataKinds.Phone;
import android.provider.ContactsContract.Data;
import android.provider.MediaStore;
import android.provider.OpenableColumns;
import android.provider.Settings;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyPermanentlyInvalidatedException;
import android.security.keystore.KeyProperties;
import android.telephony.TelephonyManager;
import android.util.Base64;
import android.view.WindowManager.LayoutParams;
import android.webkit.JavascriptInterface;
import android.webkit.MimeTypeMap;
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
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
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
  /** The page gets all the contacts in one text, so it has a limit. */
  private static final int MAX_PHOTOS = 2000;

  /** The largest file that the hub takes: maxFileSize in internal/hub/files.go. */
  private static final long MAX_FILE = 25L << 20;

  /** The page gets a file in parts, because a call has a limit. A multiple of 3 is complete base64. */
  private static final int PART = 768 * 1024;

  /** Another app can share hundreds of files, and the page holds each of them in memory. */
  private static final int MAX_SHARED = 30;

  /** The page holds all the shared files in memory at one time, so their sum has a limit too. */
  private static final long MAX_TOTAL = 100L << 20;

  /**
   * A share waits for the login and the lock this long, in milliseconds. After that, the person
   * who comes in is maybe not the person who shared.
   */
  private static final long SHARE_WAIT = 10 * 60_000;

  /** Tutti reads these with its own permission, so a different app must not select them. */
  private static final List<String> OWN_CONTACTS = List.of(ContactsContract.AUTHORITY, "contacts");

  private static final List<String> OWN_SMS = List.of("sms", "mms", "mms-sms");

  /** AddressBook looks for the contact before it adds one. */
  private static final String[] ADD_CONTACTS = {
    Manifest.permission.READ_CONTACTS, Manifest.permission.WRITE_CONTACTS
  };

  /** A silent file says nothing to the user. */
  private record File(Uri uri, OutputStream out, boolean silent) {}

  /** One file that another app shared. The stream is open only while the page reads it. */
  private static final class Item {
    final Uri uri;
    String name = "";
    String type = "";
    long size = -1;
    String error;
    InputStream in;

    /** The bytes that the page has from this file. */
    long read;

    Item(Uri uri) {
      this.uri = uri;
    }
  }

  /** The start is the time of the phone at the share, in milliseconds. */
  private record Shared(int id, String text, List<Item> files, long start) {}

  private final Main main;
  private final NotificationManager notifications;
  private final SharedPreferences kept;
  private final Map<Integer, File> files = new ConcurrentHashMap<>();
  private final AtomicInteger lastFile = new AtomicInteger();
  /** What another app shared. It stays until the page ends it, so it waits for the login and the lock. */
  private volatile Shared shared;
  private final AtomicInteger lastShared = new AtomicInteger();
  /** The last share that a page asked for, so a user was in. */
  private volatile int shownShare;
  /** The last share that a page started to read. Only the reader thread uses it. */
  private int readShare;
  /** Reads the shared files, one part at a time. Only this thread changes what is shared. */
  private final ExecutorService reader = Executors.newSingleThreadExecutor();

  /** The contact that waits for the permission. */
  private volatile String newContact;

  Shell(Main main) {
    this.main = main;
    kept = main.getPreferences(0);
    notifications = main.getSystemService(NotificationManager.class);
    Notices.channels(main);
  }

  void close() {
    reader.execute(() -> forget(shared));
    reader.shutdown();
  }

  /** True while Do Not Disturb is on. */
  @JavascriptInterface
  public boolean isQuiet() {
    return notifications.getCurrentInterruptionFilter() > NotificationManager.INTERRUPTION_FILTER_ALL;
  }

  @JavascriptInterface
  public boolean looks() {
    return Main.visible;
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
    Notices.show(main, title, body, target, new JSONObject());
  }

  /** Notices.show has the list of the options. */
  @JavascriptInterface
  public void notifyWith(String title, String body, String target, String options) throws JSONException {
    Notices.show(main, title, body, target, new JSONObject(options));
  }

  /** Gives the address of this phone at Firebase to the page, and starts it when there is none. */
  @JavascriptInterface
  public void pushStart() {
    Push.start(main, main::push);
  }

  /** The Firebase project of this app, or an empty text. Only a server with the same project can send. */
  @JavascriptInterface
  public String pushProject() {
    return Push.project(main);
  }

  /** Nothing arrives again while Tutti is closed. */
  @JavascriptInterface
  public void pushStop() {
    Push.stop(main);
  }

  /** Gives the address of this phone for its own connection to the server, with its keys, as JSON. */
  @JavascriptInterface
  public String directAddress() {
    return Direct.describe(main).toString();
  }

  /** The server knows the address now, so the connection can start. */
  @JavascriptInterface
  public void directStart() {
    Direct.start(main);
  }

  /** Ends the connection and forgets its address. */
  @JavascriptInterface
  public void directStop() {
    Direct.stop(main);
  }

  /** Asks for the permission to read and to send SMS. The answer arrives in tuttiSms. */
  @JavascriptInterface
  public void askForSms() {
    main.runOnUiThread(
        () -> {
          if (Texts.permitted(main)) main.smsAnswered();
          else main.requestPermissions(Texts.PERMISSIONS, Main.SMS);
        });
  }

  /** Tells if the user permits it. It asks nothing. */
  @JavascriptInterface
  public boolean mayUseSms() {
    return Texts.permitted(main);
  }

  /** The model of this phone, for the list of the accounts. */
  @JavascriptInterface
  public String phoneName() {
    return Build.MODEL;
  }

  /** The server knows this secret now, so it gets the SMS of this phone. */
  @JavascriptInterface
  public void startSms(String secret) {
    Texts.start(main, secret);
  }

  /** The server gets no SMS after this. */
  @JavascriptInterface
  public void stopSms() {
    Texts.stop(main);
  }

  /** True when Android can hold the connection back while the phone sleeps, to save the battery. */
  @JavascriptInterface
  public boolean directSleeps() {
    return !main.getSystemService(PowerManager.class).isIgnoringBatteryOptimizations(main.getPackageName());
  }

  /** Asks the user to permit the connection at all times. */
  @JavascriptInterface
  public void askToStayAwake() {
    Uri app = Uri.fromParts("package", main.getPackageName(), null);
    Intent ask = new Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, app);
    main.runOnUiThread(
        () -> {
          try {
            main.startActivityForResult(ask, Main.BATTERY);
          } catch (ActivityNotFoundException e) {
            say("This phone has no such question. Look for Tutti in its battery settings.");
            main.batteryAnswered();
          }
        });
  }

  /** The servers that the app can open, as JSON. The own one is empty before the user enters it. */
  @JavascriptInterface
  public String servers() throws JSONException {
    return new JSONObject().put("hosted", Servers.hosted(main)).put("own", Servers.own(main)).toString();
  }

  /** Opens a server in place of this page, when Tutti is there. */
  @JavascriptInterface
  public void openServer(String server) {
    if (!Servers.mayOpen(main, server)) {
      main.refused("The address needs HTTPS, for example https://tutti.home.example.");
      return;
    }
    new Thread(
            () -> {
              if (Line.finds(server)) main.runOnUiThread(() -> main.change(server));
              else main.refused("There is no Tutti at this address, or it does not answer.");
            },
            "server")
        .start();
  }

  /** Opens the login page of a network in a window of its own. */
  @JavascriptInterface
  public void openLogin(String wish) {
    main.runOnUiThread(() -> main.openLogin(wish));
  }

  /** Closes this window without an answer. */
  @JavascriptInterface
  public void closeLogin() {
    main.runOnUiThread(main::closeLogin);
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
    return start(MediaStore.Downloads.EXTERNAL_CONTENT_URI, new ContentValues(), name, type, false);
  }

  /** Starts a file in the photos of the phone, for a photo that Tutti saves by itself. */
  @JavascriptInterface
  public int photoStart(String name, String type) {
    ContentValues v = new ContentValues();
    v.put(MediaStore.MediaColumns.RELATIVE_PATH, Environment.DIRECTORY_PICTURES + "/Tutti");
    return start(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, v, name, type, true);
  }

  private int start(Uri place, ContentValues v, String name, String type, boolean silent) {
    v.put(MediaStore.MediaColumns.DISPLAY_NAME, name);
    v.put(MediaStore.MediaColumns.MIME_TYPE, type.isEmpty() ? "application/octet-stream" : type);
    v.put(MediaStore.MediaColumns.IS_PENDING, 1);
    try {
      Uri uri = main.getContentResolver().insert(place, v);
      int id = lastFile.incrementAndGet();
      files.put(id, new File(uri, main.getContentResolver().openOutputStream(uri), silent));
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
      files.remove(id); // Then saveEnd tells the page.
      main.getContentResolver().delete(f.uri, null, null);
      if (!f.silent) say("The phone cannot save this file");
    }
  }

  @JavascriptInterface
  public boolean saveEnd(int id) {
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
    if (f != null && !f.silent) say(done ? "The file is in Downloads" : "The phone cannot save this file");
    return done;
  }

  private void say(String text) {
    main.runOnUiThread(() -> Toast.makeText(main, text, Toast.LENGTH_LONG).show());
  }

  /**
   * Keeps what another app shared with Tutti, and tells the page. Nothing leaves here: the page
   * shows it, and the user selects the chat and sends it.
   */
  void share(Intent i, boolean start) {
    boolean many = Intent.ACTION_SEND_MULTIPLE.equals(i.getAction());
    if (!many && !Intent.ACTION_SEND.equals(i.getAction())) return;
    // The list of the open apps starts the app with the old intent again.
    if ((i.getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) != 0) return;
    List<Uri> uris = new ArrayList<>();
    String text = "";
    try {
      CharSequence words = i.getCharSequenceExtra(Intent.EXTRA_TEXT);
      if (words != null) text = words.toString();
      uris = streams(i, many);
    } catch (RuntimeException e) {
      // The other app gave something that Android cannot read.
    }
    if (text.isEmpty() && uris.isEmpty()) return;
    int id = lastShared.incrementAndGet();
    String body = text;
    List<Uri> all = uris;
    // Android answers this only now, while the intent arrives.
    List<Uri> refused = new ArrayList<>();
    for (Uri u : all) {
      if (isOwnData(u) && !senderReads(u, start)) refused.add(u);
    }
    long now = SystemClock.elapsedRealtime();
    reader.execute(
        () -> {
          forget(shared);
          List<Item> files = new ArrayList<>();
          long sum = 0;
          for (Uri u : all) {
            if (files.size() >= MAX_SHARED) break;
            Item f = describe(u, refused.contains(u));
            if (f.error == null && f.size > 0) {
              if (sum + f.size > MAX_TOTAL) f.error = tooMuch(f);
              else sum += f.size;
            }
            files.add(f);
          }
          if (all.size() > MAX_SHARED) {
            Item rest = new Item(Uri.EMPTY);
            rest.name = (all.size() - MAX_SHARED) + " more files";
            rest.error = "Tutti takes " + MAX_SHARED + " files at one time. Share the other files again.";
            files.add(rest);
          }
          shared = new Shared(id, body, files, now);
          main.shared();
        });
  }

  @SuppressWarnings("deprecation") // The calls with a type need Android 13.
  private static List<Uri> streams(Intent i, boolean many) {
    List<Uri> uris = new ArrayList<>();
    if (many) {
      List<android.os.Parcelable> list = i.getParcelableArrayListExtra(Intent.EXTRA_STREAM);
      for (int n = 0; list != null && n < list.size(); n++) {
        if (list.get(n) instanceof Uri u) uris.add(u);
      }
    } else if (i.getParcelableExtra(Intent.EXTRA_STREAM) instanceof Uri u) {
      uris.add(u);
    }
    return uris;
  }

  /** The name, the type, and the size of a shared file. A file that Tutti cannot take has an error. */
  private Item describe(Uri u, boolean refused) {
    Item f = new Item(u);
    // Only an address of another app. A path could name a private file of Tutti.
    if (refused || !ContentResolver.SCHEME_CONTENT.equals(u.getScheme())) {
      f.name = "File";
      f.error = "Tutti cannot read this file.";
      return f;
    }
    ContentResolver r = main.getContentResolver();
    String[] columns = {OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE};
    try (Cursor c = r.query(u, columns, null, null, null)) {
      String type = r.getType(u);
      if (type != null) f.type = type;
      if (c != null && c.moveToFirst()) {
        int name = c.getColumnIndex(OpenableColumns.DISPLAY_NAME);
        if (name >= 0 && !c.isNull(name)) f.name = c.getString(name);
        int size = c.getColumnIndex(OpenableColumns.SIZE);
        if (size >= 0 && !c.isNull(size)) f.size = c.getLong(size);
      }
    } catch (RuntimeException e) {
      // The other app does not answer the question. The read tells if the file is there.
    }
    if (f.name.isEmpty()) f.name = u.getLastPathSegment() == null ? "File" : u.getLastPathSegment();
    String end = MimeTypeMap.getSingleton().getExtensionFromMimeType(f.type);
    if (end != null && !f.name.contains(".")) f.name += "." + end;
    if (f.size > MAX_FILE) f.error = tooLarge(f);
    return f;
  }

  private static String tooLarge(Item f) {
    return f.name + " is larger than " + (MAX_FILE >> 20) + " MB. Tutti cannot send it.";
  }

  private static String tooMuch(Item f) {
    return f.name
        + " does not fit. Tutti takes "
        + (MAX_TOTAL >> 20)
        + " MB at one time. Share it again after the other files.";
  }

  /**
   * True for an address that Tutti can read without the permission of the app that shared. That
   * app could then make Tutti show data that it cannot read itself.
   */
  private boolean isOwnData(Uri u) {
    String owner = u.getAuthority();
    if (owner == null) return false;
    owner = owner.substring(owner.lastIndexOf('@') + 1); // The user of the phone can be in front.
    return OWN_CONTACTS.contains(owner) && may(Manifest.permission.READ_CONTACTS)
        || OWN_SMS.contains(owner) && may(Manifest.permission.READ_SMS);
  }

  /**
   * True when the app that shared can read the address itself, as the Contacts app can for a
   * contact. Android tells this from version 15, and only while the intent arrives. Before that
   * version, Tutti does not know it.
   */
  private boolean senderReads(Uri u, boolean start) {
    if (Build.VERSION.SDK_INT < 35) return false;
    try {
      ComponentCaller from = start ? main.getInitialCaller() : main.getCurrentCaller();
      return from.checkContentUriPermission(u, Intent.FLAG_GRANT_READ_URI_PERMISSION)
          == PackageManager.PERMISSION_GRANTED;
    } catch (RuntimeException e) {
      return false; // Android does not know the address, or the app that shared.
    }
  }

  /** Closes the files. Android takes the permission to read them back when the app ends. */
  private static void forget(Shared s) {
    if (s == null) return;
    for (Item f : s.files) close(f);
  }

  private static void close(Item f) {
    try {
      if (f.in != null) f.in.close();
    } catch (IOException e) {
      // Nothing reads it again.
    }
    f.in = null;
  }

  /** What another app shared, as JSON, or an empty text. It stays until sharedEnd. */
  @JavascriptInterface
  public String shared() throws JSONException {
    Shared s = shared;
    if (s == null) return "";
    // The page asks only when a user is in. Nobody came in time, so nobody gets it.
    if (shownShare != s.id && SystemClock.elapsedRealtime() - s.start > SHARE_WAIT) {
      sharedEnd(s.id);
      say("Tutti forgot what you shared, because it waited too long. Share it again.");
      return "";
    }
    shownShare = s.id;
    JSONArray files = new JSONArray();
    for (Item f : s.files) {
      JSONObject o = new JSONObject().put("name", f.name).put("type", f.type).put("size", f.size);
      if (f.error != null) o.put("error", f.error);
      files.put(o);
    }
    return new JSONObject().put("id", s.id).put("text", s.text).put("files", files).toString();
  }

  /**
   * Reads the part of a shared file that starts at this byte. The page asks for the parts in their
   * order, and 0 starts the file again. The answer arrives in tuttiSharedPart, with "last" on the
   * last part. Another thread reads, so the page does not wait.
   */
  @JavascriptInterface
  public void sharedPart(int id, int file, int at) {
    reader.execute(
        () -> {
          try {
            main.sharedPart(part(id, file, at));
          } catch (JSONException e) {
            throw new IllegalStateException(e);
          }
        });
  }

  private JSONObject part(int id, int file, int at) throws JSONException {
    JSONObject o = new JSONObject().put("id", id).put("file", file).put("at", at);
    Shared s = shared;
    if (s == null || s.id != id || file < 0 || file >= s.files.size()) {
      return o.put("error", "Tutti does not have this file now. Share it again.");
    }
    Item f = s.files.get(file);
    if (f.error != null) return o.put("error", f.error);
    readShare = id;
    try {
      if (at == 0) {
        // A page that loaded again reads from the start.
        close(f);
        f.read = 0;
        f.in = main.getContentResolver().openInputStream(f.uri);
      }
      if (f.in == null || at != f.read) throw new IOException();
      byte[] data = new byte[PART];
      int n = 0;
      for (int got = 0; n < PART && got >= 0; n += Math.max(got, 0)) got = f.in.read(data, n, PART - n);
      f.read += n;
      // The other app can give no size, or a wrong one.
      if (f.read > MAX_FILE) return o.put("error", refuse(f, tooLarge(f)));
      long sum = 0;
      for (Item other : s.files) sum += other.read;
      if (sum > MAX_TOTAL) return o.put("error", refuse(f, tooMuch(f)));
      boolean last = n < PART;
      if (last) close(f);
      return o.put("data", Base64.encodeToString(data, 0, n, Base64.NO_WRAP)).put("last", last);
    } catch (IOException | RuntimeException e) {
      return o.put("error", refuse(f, "The phone cannot read " + f.name + "."));
    }
  }

  /** The page does not get this file, so the file does not count for the sum. */
  private static String refuse(Item f, String why) {
    close(f);
    f.read = 0;
    return why;
  }

  /**
   * The process of the page ended. When the page was reading the shared files, they are maybe too
   * much for the memory of the phone, and the new page would read them again. So the app forgets
   * them. A share that still waits for the user stays.
   */
  void pageGone() {
    reader.execute(
        () -> {
          Shared s = shared;
          if (s == null || s.id != readShare) return;
          forget(s);
          shared = null;
          say("Tutti had to start again, and forgot what you shared. Share fewer files at one time.");
        });
  }

  /** The page has the shared things, or the user does not want them. */
  @JavascriptInterface
  public void sharedEnd(int id) {
    reader.execute(
        () -> {
          Shared s = shared;
          if (s == null || s.id != id) return;
          forget(s);
          shared = null;
        });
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

  /** Opens the page of Tutti in the settings of the phone, for a permission that the user refused. */
  @JavascriptInterface
  public void openSettings() {
    main.startActivity(
        new Intent(
            Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", main.getPackageName(), null)));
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

  /** Tells if the user permits it. It asks nothing. */
  @JavascriptInterface
  public boolean mayReadContacts() {
    return may(Manifest.permission.READ_CONTACTS);
  }

  /**
   * Asks for the permission when the user needs it, then adds a contact to the phone. AddressBook
   * has the form of the JSON.
   */
  @JavascriptInterface
  public void addContact(String contact) {
    newContact = contact;
    if (mayAddContacts()) newContactAnswered();
    else main.runOnUiThread(() -> main.requestPermissions(ADD_CONTACTS, Main.NEW_CONTACT));
  }

  private boolean mayAddContacts() {
    return may(Manifest.permission.READ_CONTACTS) && may(Manifest.permission.WRITE_CONTACTS);
  }

  void newContactAnswered() {
    String contact = newContact;
    new Thread(
            () -> {
              try {
                main.contactAdded(addNow(contact));
              } catch (JSONException e) {
                throw new IllegalStateException(e);
              }
            })
        .start();
  }

  private JSONObject addNow(String contact) throws JSONException {
    if (!mayAddContacts()) {
      return new JSONObject()
          .put(
              "error",
              "Tutti has no permission to add a contact. Permit it in the settings of the phone: Apps,"
                  + " Tutti, Permissions.");
    }
    try {
      return new JSONObject()
          .put("added", AddressBook.add(main.getContentResolver(), new JSONObject(contact)));
    } catch (OperationApplicationException | RemoteException | RuntimeException e) {
      return new JSONObject().put("error", "The phone cannot add the contact: " + e);
    }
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
      return new JSONObject().put("error", "The phone cannot read the contacts: " + e);
    }
    return new JSONObject()
        .put("region", country(main))
        .put("contacts", new JSONArray(people.values()));
  }

  /** The country completes the numbers that have no country code. */
  static String country(Context c) {
    if (c.getPackageManager().hasSystemFeature(PackageManager.FEATURE_TELEPHONY)) {
      String country = c.getSystemService(TelephonyManager.class).getSimCountryIso();
      if (country != null && !country.isEmpty()) return country.toUpperCase(Locale.ROOT);
    }
    return Locale.getDefault().getCountry();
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
