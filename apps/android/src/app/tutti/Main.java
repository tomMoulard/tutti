package app.tutti;

import android.Manifest;
import android.app.Activity;
import android.app.ActivityManager.AppTask;
import android.content.ActivityNotFoundException;
import android.content.ClipData;
import android.content.ContentValues;
import android.content.Intent;
import android.content.pm.ApplicationInfo;
import android.graphics.Color;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.os.ResultReceiver;
import android.provider.MediaStore;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.webkit.GeolocationPermissions;
import android.webkit.PermissionRequest;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.ValueCallback;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.Toast;
import java.util.Arrays;
import org.json.JSONObject;

/** A window for the web app of the server. It holds no screen of Tutti. */
public final class Main extends Activity {
  static final int NOTIFY = 1;
  private static final int MICROPHONE = 2;
  private static final int FILES = 3;
  static final int CONTACTS = 4;
  static final int BATTERY = 5;
  private static final int LOCATION = 6;
  static final int NEW_CONTACT = 7;
  static final int SMS = 8;
  private static final String[] WHERE = {
    Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION
  };

  /** An answer of the login page can arrive this long after the user is back, in milliseconds. */
  private static final int ANSWER_TIME = 500;

  /** True while Tutti is on the screen. */
  static volatile boolean visible;

  /** The window that lives, for a button of a notification. */
  static volatile Main live;

  private FrameLayout root;
  private WebView page;
  private View problem;
  private Shell shell;
  private boolean failed;
  private String target = "";
  /** The server of now. Only its pages open here. */
  private String origin;
  private ValueCallback<Uri[]> wantsFiles;
  /** The place for the photo of the camera. Android keeps it with the photos of the user. */
  private Uri photo;
  private PermissionRequest wantsMicrophone;
  private Runnable wantsLocation;
  /** Gets the answer of the login page that is open. */
  private ResultReceiver login;
  /** A video on the complete screen, and what tells the page about its end. */
  private View video;
  private WebChromeClient.CustomViewCallback videoEnds;

  @Override
  protected void onCreate(Bundle state) {
    super.onCreate(state);
    root = new FrameLayout(this);
    setContentView(root);
    Edges.fit(this, root);
    Edges.onBack(this, this::back);
    shell = new Shell(this);
    live = this;
    closeLogin(); // The page that waited for it is gone.
    Login.forget(this);
    if (state == null) {
      readTarget(getIntent());
      shell.share(getIntent(), true);
    }
    origin = Servers.now(this);
    open();
  }

  private void open() {
    if (page == null) page = newPage();
    failed = false;
    page.loadUrl(origin + "/");
  }

  /** Opens a different server. Nothing of the old one arrives after this. */
  void change(String server) {
    closeLogin();
    Direct.stop(this);
    Texts.stop(this);
    Push.stop(this);
    Buttons.forget(this);
    shell.clearNotifications();
    Servers.open(this, server);
    origin = server;
    open();
  }

  /** The app does not open the server that the user wants. */
  void refused(String why) {
    run("tuttiServer?.(" + JSONObject.quote(why) + ")");
  }

  private WebView newPage() {
    WebView w = new WebView(this);
    w.setBackgroundColor(Color.TRANSPARENT);
    WebSettings s = w.getSettings();
    s.setJavaScriptEnabled(true);
    s.setDomStorageEnabled(true);
    s.setMediaPlaybackRequiresUserGesture(false);
    s.setAllowFileAccess(false);
    s.setAllowContentAccess(false);
    WebView.setWebContentsDebuggingEnabled(
        (getApplicationInfo().flags & ApplicationInfo.FLAG_DEBUGGABLE) != 0);
    w.addJavascriptInterface(shell, "TuttiShell");
    w.setWebViewClient(new Pages());
    w.setWebChromeClient(new Questions());
    w.setVisibility(View.INVISIBLE);
    root.addView(w, new FrameLayout.LayoutParams(-1, -1));
    return w;
  }

  private final class Pages extends WebViewClient {
    /** Only the page of the server opens here, because it can call Shell. */
    @Override
    public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
      Uri u = r.getUrl();
      if (u.toString().startsWith(origin + "/")) return false;
      String scheme = u.getScheme() == null ? "" : u.getScheme().toLowerCase();
      if (r.isForMainFrame() && !scheme.matches("|intent|file|content|javascript|data|blob|about")) {
        try {
          startActivity(new Intent(Intent.ACTION_VIEW, u).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
        } catch (ActivityNotFoundException e) {
          Toast.makeText(Main.this, "No app opens this link", Toast.LENGTH_LONG).show();
        }
      }
      return true;
    }

    @Override
    public void onReceivedError(WebView v, WebResourceRequest r, WebResourceError e) {
      if (!r.isForMainFrame()) return;
      failed = true;
      v.setVisibility(View.INVISIBLE);
      showProblem();
    }

    @Override
    public void onPageFinished(WebView v, String url) {
      if (failed) return;
      if (problem != null) root.removeView(problem);
      problem = null;
      v.setVisibility(View.VISIBLE);
      v.requestFocus();
    }

    /** Android can stop the process of the page to get memory. */
    @Override
    public boolean onRenderProcessGone(WebView v, RenderProcessGoneDetail d) {
      closeVideo();
      shell.pageGone();
      root.removeView(v);
      v.destroy();
      page = null;
      open();
      return true;
    }
  }

  private final class Questions extends WebChromeClient {
    @Override
    public void onShowCustomView(View v, CustomViewCallback ends) {
      if (video != null) {
        ends.onCustomViewHidden();
        return;
      }
      video = v;
      videoEnds = ends;
      v.setBackgroundColor(Color.BLACK);
      ((ViewGroup) getWindow().getDecorView()).addView(v, new FrameLayout.LayoutParams(-1, -1));
      showBars(false);
    }

    @Override
    public void onHideCustomView() {
      closeVideo();
    }

    @Override
    public void onPermissionRequest(PermissionRequest r) {
      boolean ours = (origin + "/").equals(r.getOrigin().toString());
      if (!ours || !Arrays.equals(r.getResources(), new String[] {PermissionRequest.RESOURCE_AUDIO_CAPTURE})) {
        r.deny();
      } else if (shell.may(Manifest.permission.RECORD_AUDIO)) {
        r.grant(r.getResources());
      } else {
        wantsMicrophone = r;
        requestPermissions(new String[] {Manifest.permission.RECORD_AUDIO}, MICROPHONE);
      }
    }

    /** The page gets the position only while it is open. Nothing runs after it. */
    @Override
    public void onGeolocationPermissionsShowPrompt(String from, GeolocationPermissions.Callback answer) {
      boolean ours = from.equals(origin) || from.equals(origin + "/");
      if (!ours || mayLocate()) {
        answer.invoke(from, ours, false);
      } else {
        wantsLocation = () -> answer.invoke(from, mayLocate(), false);
        requestPermissions(WHERE, LOCATION);
      }
    }

    @Override
    public boolean onShowFileChooser(WebView v, ValueCallback<Uri[]> answer, FileChooserParams p) {
      if (wantsFiles != null) wantsFiles.onReceiveValue(null);
      wantsFiles = answer;
      Intent i;
      if (p.isCaptureEnabled()) {
        ContentValues image = new ContentValues();
        image.put(MediaStore.MediaColumns.DISPLAY_NAME, "Tutti " + System.currentTimeMillis() + ".jpg");
        image.put(MediaStore.MediaColumns.MIME_TYPE, "image/jpeg");
        photo = getContentResolver().insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, image);
        i = new Intent(MediaStore.ACTION_IMAGE_CAPTURE).putExtra(MediaStore.EXTRA_OUTPUT, photo);
        i.addFlags(Intent.FLAG_GRANT_WRITE_URI_PERMISSION);
      } else {
        i = p.createIntent();
        i.putExtra(Intent.EXTRA_ALLOW_MULTIPLE, p.getMode() == FileChooserParams.MODE_OPEN_MULTIPLE);
      }
      try {
        startActivityForResult(i, FILES);
      } catch (ActivityNotFoundException e) {
        dropPhoto();
        wantsFiles = null;
        return false;
      }
      return true;
    }
  }

  @Override
  protected void onActivityResult(int request, int result, Intent data) {
    super.onActivityResult(request, result, data);
    if (request == BATTERY) batteryAnswered();
    if (request != FILES || wantsFiles == null) return;
    Uri[] files = null;
    ClipData many = data == null ? null : data.getClipData();
    if (photo != null) {
      if (result == RESULT_OK) files = new Uri[] {photo};
      else dropPhoto();
      photo = null;
    } else if (result == RESULT_OK && many != null) {
      files = new Uri[many.getItemCount()];
      for (int i = 0; i < files.length; i++) files[i] = many.getItemAt(i).getUri();
    } else if (result == RESULT_OK && data != null && data.getData() != null) {
      files = new Uri[] {data.getData()};
    }
    wantsFiles.onReceiveValue(files);
    wantsFiles = null;
  }

  /** Removes the empty place of a photo that the user did not take. */
  private void dropPhoto() {
    if (photo != null) getContentResolver().delete(photo, null, null);
    photo = null;
  }

  @Override
  public void onRequestPermissionsResult(int request, String[] names, int[] answers) {
    if (request == NOTIFY) permissionAnswered();
    if (request == CONTACTS) shell.contactsAnswered();
    if (request == NEW_CONTACT) shell.newContactAnswered();
    if (request == SMS) smsAnswered();
    if (request == LOCATION && wantsLocation != null) {
      wantsLocation.run();
      wantsLocation = null;
    }
    if (request != MICROPHONE || wantsMicrophone == null) return;
    if (shell.may(Manifest.permission.RECORD_AUDIO)) wantsMicrophone.grant(wantsMicrophone.getResources());
    else wantsMicrophone.deny();
    wantsMicrophone = null;
  }

  /** The user can also permit only the part of the city. */
  private boolean mayLocate() {
    return Arrays.stream(WHERE).anyMatch(shell::may);
  }

  void permissionAnswered() {
    call("tuttiPermission");
  }

  void batteryAnswered() {
    call("tuttiBattery");
  }

  void smsAnswered() {
    run("tuttiSms?.(" + Texts.permitted(this) + ")");
  }

  void signed(JSONObject answer) {
    run("tuttiSigned?.(" + answer + ")");
  }

  void contacts(JSONObject answer) {
    run("tuttiContacts?.(" + answer + ")");
  }

  void contactAdded(JSONObject answer) {
    run("tuttiContactAdded?.(" + answer + ")");
  }

  /** Opens the login page of a network. The answer arrives in tuttiLoggedIn. */
  void openLogin(String wish) {
    closeLogin();
    login =
        new ResultReceiver(new Handler(Looper.getMainLooper())) {
          @Override
          protected void onReceiveResult(int code, Bundle data) {
            if (login == this) loggedIn(data.getString(Login.ANSWER));
          }
        };
    startActivity(
        new Intent(this, Login.class)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            .putExtra(Login.WISH, wish)
            .putExtra(Login.WAITS, login));
  }

  void closeLogin() {
    login = null;
    AppTask window = Login.task(this);
    if (window != null) window.finishAndRemoveTask();
  }

  /** The user can leave a login to get a code, and come back with the icon or a notification of Tutti. */
  private void returnToLogin() {
    if (login == null || !visible) return;
    AppTask window = Login.task(this);
    if (window != null) window.moveToFront();
    else loggedIn(Login.answer("error", "The login window closed before the end. Try again.").toString());
  }

  private void loggedIn(String answer) {
    login = null;
    Login.forget(this);
    run("tuttiLoggedIn?.(" + answer + ")");
  }

  /** Another app shared something. The page takes it when the user is in. */
  void shared() {
    call("tuttiShared");
  }

  void sharedPart(JSONObject part) {
    run("tuttiSharedPart?.(" + part + ")");
  }

  /** The address of this phone at Firebase, or an error. */
  void push(JSONObject answer) {
    run("tuttiPush?.(" + answer + ")");
  }

  void confirmed(boolean ok) {
    run("tuttiConfirmed?.(" + ok + ")");
  }

  private void call(String function) {
    run(function + "?.()");
  }

  private void run(String script) {
    runOnUiThread(
        () -> {
          if (page != null) page.evaluateJavascript("globalThis." + script, null);
        });
  }

  private void closeVideo() {
    if (video == null) return;
    ((ViewGroup) getWindow().getDecorView()).removeView(video);
    video = null;
    showBars(true);
    videoEnds.onCustomViewHidden();
  }

  private void showBars(boolean on) {
    if (Build.VERSION.SDK_INT < 30) return;
    WindowInsetsController bars = getWindow().getInsetsController();
    bars.setSystemBarsBehavior(WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
    if (on) bars.show(WindowInsets.Type.systemBars());
    else bars.hide(WindowInsets.Type.systemBars());
  }

  private void back() {
    if (video != null) {
      closeVideo();
      return;
    }
    if (page == null || page.getVisibility() != View.VISIBLE) {
      moveTaskToBack(true);
      return;
    }
    page.evaluateJavascript(
        "globalThis.tuttiBack?.() ?? false",
        used -> {
          if (!"true".equals(used)) moveTaskToBack(true);
        });
  }

  @Override
  @SuppressWarnings("deprecation") // For Android 12 and older.
  public void onBackPressed() {
    back();
  }

  private void readTarget(Intent i) {
    if (Intent.ACTION_VIEW.equals(i.getAction())) return; // A web page wrote this one.
    String t = i.getStringExtra("target");
    if (t != null) target = t;
  }

  synchronized String takeTarget() {
    String t = target;
    target = "";
    // The page asks again until nothing waits.
    return t.isEmpty() ? Buttons.take(this) : t;
  }

  /** The user pressed a button of a notification. Buttons keeps what it wants. */
  void touched() {
    call("tuttiOpen");
  }

  @Override
  protected void onNewIntent(Intent i) {
    super.onNewIntent(i);
    readTarget(i);
    if (!target.isEmpty()) call("tuttiOpen");
    shell.share(i, false);
  }

  @Override
  protected void onStart() {
    super.onStart();
    visible = true;
    if (page != null) page.onResume();
    shell.clearNotifications();
    Texts.resume(this);
    Direct.resume(this); // Android can refuse it while the app is closed.
    if (failed) open();
  }

  @Override
  protected void onResume() {
    super.onResume();
    root.postDelayed(this::returnToLogin, ANSWER_TIME);
  }

  @Override
  protected void onStop() {
    super.onStop();
    visible = false;
    // The page then knows that it is hidden. Its scripts still run, so it can
    // show notifications until Android stops the app.
    if (page != null) page.onPause();
  }

  @Override
  protected void onDestroy() {
    if (live == this) live = null;
    shell.close();
    if (page != null) page.destroy();
    super.onDestroy();
  }

  void setColors(int background, boolean dark) {
    Edges.paint(this, root, background, dark);
  }

  /** The only screen of the app. The page opens without a connection, but not the first time. */
  private void showProblem() {
    if (problem != null) root.removeView(problem);
    int gap = (int) (16 * getResources().getDisplayMetrics().density);
    LinearLayout box = new LinearLayout(this);
    box.setOrientation(LinearLayout.VERTICAL);
    box.setGravity(Gravity.CENTER);
    box.setPadding(2 * gap, gap, 2 * gap, gap);
    TextView text = new TextView(this);
    text.setText("Tutti does not answer. Make sure that this phone has a connection.");
    text.setTextSize(16);
    text.setPadding(0, 0, 0, gap);
    Button again = new Button(this);
    again.setText("Try again");
    again.setOnClickListener(v -> open());
    Button hosted = new Button(this);
    hosted.setText("Open the hosted Tutti");
    hosted.setOnClickListener(v -> change(Servers.hosted(this)));
    hosted.setVisibility(origin.equals(Servers.hosted(this)) ? View.GONE : View.VISIBLE);
    for (View v : new View[] {text, again, hosted}) {
      box.addView(v, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, -2));
    }
    problem = box;
    root.addView(box, new FrameLayout.LayoutParams(-1, -1));
  }
}
