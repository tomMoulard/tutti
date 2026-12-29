package app.tutti;

import android.Manifest;
import android.app.Activity;
import android.content.ActivityNotFoundException;
import android.content.ClipData;
import android.content.Intent;
import android.content.pm.ApplicationInfo;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.Insets;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.SystemClock;
import android.text.InputType;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.view.inputmethod.EditorInfo;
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
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.Toast;
import android.window.OnBackInvokedDispatcher;
import java.io.IOException;
import java.util.Arrays;
import org.json.JSONObject;

/** A window for the web app of the server. It holds no screen of Tutti. */
public final class Main extends Activity {
  static final int NOTIFY = 1;
  private static final int MICROPHONE = 2;
  private static final int FILES = 3;
  private static final String LOCAL = "http://localhost:" + Tunnel.PORT;
  private static final int LIGHT_BARS =
      WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS
          | WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;

  // One for the process, because the activity can start again.
  private static Tunnel tunnel;

  volatile boolean visible;

  private FrameLayout root;
  private WebView page;
  private View form;
  private Shell shell;
  private boolean failed;
  private long left;
  private String target = "";
  /** The address of the page. Only a server without HTTPS needs the tunnel. */
  private String origin = LOCAL;
  private ValueCallback<Uri[]> wantsFiles;
  private PermissionRequest wantsMicrophone;

  @Override
  @SuppressWarnings("deprecation") // Android 15 and newer always draw behind the bars.
  protected void onCreate(Bundle state) {
    super.onCreate(state);
    root = new FrameLayout(this);
    setContentView(root);
    boolean dark =
        (getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK)
            == Configuration.UI_MODE_NIGHT_YES;
    setColors(dark ? Color.rgb(23, 23, 26) : Color.WHITE, dark);
    if (Build.VERSION.SDK_INT >= 30) {
      getWindow().setDecorFitsSystemWindows(false);
      root.setOnApplyWindowInsetsListener(
          (v, all) -> {
            Insets i =
                all.getInsets(
                    WindowInsets.Type.systemBars()
                        | WindowInsets.Type.displayCutout()
                        | WindowInsets.Type.ime());
            v.setPadding(i.left, i.top, i.right, i.bottom);
            return WindowInsets.CONSUMED;
          });
    }
    if (Build.VERSION.SDK_INT >= 33) {
      getOnBackInvokedDispatcher()
          .registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT, this::back);
    }
    shell = new Shell(this);
    if (state == null) readTarget(getIntent());
    try {
      if (tunnel == null) tunnel = new Tunnel();
    } catch (IOException e) {
      showForm("A different app uses the port " + Tunnel.PORT + " of this phone. Close it, then try again.");
      return;
    }
    if (address().isEmpty()) showForm("");
    else open();
  }

  private String address() {
    return getPreferences(0).getString("address", "");
  }

  /** Reads "192.168.1.8", "192.168.1.8:7801", or a complete address. */
  private static Uri parse(String text) {
    String s = text.trim();
    return Uri.parse(s.contains("://") ? s : "http://" + s);
  }

  private void open() {
    Uri u = parse(address());
    if ("https".equals(u.getScheme())) {
      origin = "https://" + u.getHost() + (u.getPort() < 0 ? "" : ":" + u.getPort());
    } else {
      origin = LOCAL;
      tunnel.to(u.getHost(), u.getPort() < 0 ? 7801 : u.getPort());
    }
    if (page == null) page = newPage();
    failed = false;
    page.loadUrl(origin + "/");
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
      showForm("Tutti does not answer at this address. Make sure that the server runs, and that the phone is on the same Wi-Fi.");
    }

    @Override
    public void onPageFinished(WebView v, String url) {
      if (failed) return;
      if (form != null) root.removeView(form);
      form = null;
      v.setVisibility(View.VISIBLE);
      v.requestFocus();
    }

    /** Android can stop the process of the page to get memory. */
    @Override
    public boolean onRenderProcessGone(WebView v, RenderProcessGoneDetail d) {
      root.removeView(v);
      v.destroy();
      page = null;
      open();
      return true;
    }
  }

  private final class Questions extends WebChromeClient {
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

    @Override
    public boolean onShowFileChooser(WebView v, ValueCallback<Uri[]> answer, FileChooserParams p) {
      if (wantsFiles != null) wantsFiles.onReceiveValue(null);
      wantsFiles = answer;
      Intent i = p.createIntent();
      i.putExtra(Intent.EXTRA_ALLOW_MULTIPLE, p.getMode() == FileChooserParams.MODE_OPEN_MULTIPLE);
      try {
        startActivityForResult(i, FILES);
      } catch (ActivityNotFoundException e) {
        wantsFiles = null;
        return false;
      }
      return true;
    }
  }

  @Override
  protected void onActivityResult(int request, int result, Intent data) {
    super.onActivityResult(request, result, data);
    if (request != FILES || wantsFiles == null) return;
    Uri[] files = null;
    ClipData many = data == null ? null : data.getClipData();
    if (result == RESULT_OK && many != null) {
      files = new Uri[many.getItemCount()];
      for (int i = 0; i < files.length; i++) files[i] = many.getItemAt(i).getUri();
    } else if (result == RESULT_OK && data != null && data.getData() != null) {
      files = new Uri[] {data.getData()};
    }
    wantsFiles.onReceiveValue(files);
    wantsFiles = null;
  }

  @Override
  public void onRequestPermissionsResult(int request, String[] names, int[] answers) {
    if (request == NOTIFY) permissionAnswered();
    if (request != MICROPHONE || wantsMicrophone == null) return;
    if (shell.may(Manifest.permission.RECORD_AUDIO)) wantsMicrophone.grant(wantsMicrophone.getResources());
    else wantsMicrophone.deny();
    wantsMicrophone = null;
  }

  void permissionAnswered() {
    call("tuttiPermission");
  }

  void signed(JSONObject answer) {
    run("tuttiSigned?.(" + answer + ")");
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

  private void back() {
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
    String t = i.getStringExtra("target");
    if (t != null) target = t;
  }

  synchronized String takeTarget() {
    String t = target;
    target = "";
    return t;
  }

  /** The user pressed a button of a notification. */
  void touched(String to) {
    synchronized (this) {
      target = to;
    }
    call("tuttiOpen");
  }

  @Override
  protected void onNewIntent(Intent i) {
    super.onNewIntent(i);
    readTarget(i);
    if (!target.isEmpty()) call("tuttiOpen");
  }

  @Override
  protected void onStart() {
    super.onStart();
    visible = true;
    if (page != null) page.onResume();
    shell.clearNotifications();
    if (left == 0 || tunnel == null) return;
    if (SystemClock.elapsedRealtime() - left > 30_000) tunnel.closeQuiet(10);
    if (failed) open();
  }

  @Override
  protected void onStop() {
    super.onStop();
    visible = false;
    // The page then knows that it is hidden. Its scripts still run, so it can
    // show notifications until Android stops the app.
    if (page != null) page.onPause();
    left = SystemClock.elapsedRealtime();
  }

  @Override
  protected void onDestroy() {
    shell.close();
    if (page != null) page.destroy();
    super.onDestroy();
  }

  void setColors(int background, boolean dark) {
    root.setBackgroundColor(background);
    getWindow().getDecorView().setBackgroundColor(background);
    if (Build.VERSION.SDK_INT >= 30) {
      getWindow().getInsetsController().setSystemBarsAppearance(dark ? 0 : LIGHT_BARS, LIGHT_BARS);
    }
  }

  /** The only screen of the app: the address of the server. */
  void showForm(String problem) {
    if (form != null) root.removeView(form);
    int gap = (int) (16 * getResources().getDisplayMetrics().density);
    LinearLayout box = new LinearLayout(this);
    box.setOrientation(LinearLayout.VERTICAL);
    box.setGravity(Gravity.CENTER);
    box.setPadding(2 * gap, gap, 2 * gap, gap);
    TextView title = new TextView(this);
    title.setText("Tutti");
    title.setTextSize(30);
    TextView text = new TextView(this);
    text.setText(problem.isEmpty() ? "Enter the address of your server, for example 192.168.1.8:7801 or https://app.example.com." : problem);
    text.setTextSize(16);
    text.setPadding(0, gap / 2, 0, gap);
    EditText field = new EditText(this);
    field.setHint("Address of the server");
    field.setSingleLine();
    field.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
    field.setImeOptions(EditorInfo.IME_ACTION_GO);
    field.setText(address().isEmpty() ? getString(R.string.server) : address());
    Button go = new Button(this);
    go.setText("Connect");
    Runnable connect =
        () -> {
          String host = parse(field.getText().toString()).getHost();
          if (host == null || host.isEmpty()) {
            field.setError("This is not an address");
            return;
          }
          if (tunnel == null) {
            recreate();
            return;
          }
          getPreferences(0).edit().putString("address", field.getText().toString().trim()).apply();
          text.setText("Connecting...");
          open();
        };
    go.setOnClickListener(v -> connect.run());
    field.setOnEditorActionListener(
        (v, action, key) -> {
          connect.run();
          return true;
        });
    for (View v : new View[] {title, text, field, go}) {
      box.addView(v, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, -2));
    }
    form = box;
    root.addView(box, new FrameLayout.LayoutParams(-1, -1));
  }
}
