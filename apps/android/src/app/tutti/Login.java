package app.tutti;

import android.app.Activity;
import android.app.ActivityManager;
import android.app.ActivityManager.AppTask;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.graphics.Bitmap;
import android.os.Bundle;
import android.os.FileUtils;
import android.os.Handler;
import android.os.Looper;
import android.os.Process;
import android.os.ResultReceiver;
import android.text.TextUtils;
import android.view.Gravity;
import android.webkit.CookieManager;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;
import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * The login page of a network, in a window of its own. The user logs in there, and Tutti gets only
 * the cookies that Logins permits. It never sees the password: no script of Tutti runs in the page,
 * and the page cannot reach Shell.
 *
 * <p>This window has its own process, because only then Android gives it its own cookies. They are
 * empty at the start, and nothing of them stays at the end. So Tutti stays logged in, and the user
 * can add two accounts of one network. It also has its own task, so it stays open while the user gets
 * a code from a different app. Main brings it back to the front.
 */
public final class Login extends Activity {
  /** What the page asks for, as JSON: LoginWindow of the API with the name of the network. */
  static final String WISH = "wish";

  /** The ResultReceiver of Main for the answer. */
  static final String WAITS = "waits";

  /** What the page gets, as JSON: the cookies, an error, or nothing after a cancel. */
  static final String ANSWER = "answer";

  private static final String STORE = "login";
  private static final int LIMIT_MINUTES = 15;
  private static final int PAUSE = 500;

  /** The process can have only one store, so it ends with the window. */
  private static boolean started;

  private final Handler clock = new Handler(Looper.getMainLooper());
  private String site;
  private List<String> domains;
  private List<String> needed;
  private List<String> wanted;
  private List<String> unfinished;
  private List<String> missing;
  private WebView page;
  private TextView address;
  private TextView state;

  private final Problem problem = new Problem();

  @Override
  protected void onCreate(Bundle saved) {
    super.onCreate(saved);
    if (!started) {
      forget(this);
      WebView.setDataDirectorySuffix(STORE);
      started = true;
    }
    try {
      open(new JSONObject(getIntent().getStringExtra(WISH)));
    } catch (JSONException | IOException e) {
      fail("The app does not understand this login. Update the app.");
    }
  }

  /** The task of the open login page, or null. */
  static AppTask task(Context app) {
    ComponentName login = new ComponentName(app, Login.class);
    for (AppTask task : app.getSystemService(ActivityManager.class).getAppTasks()) {
      if (login.equals(task.getTaskInfo().baseIntent.getComponent())) return task;
    }
    return null;
  }

  /** Removes what a login leaves in the files of the app. */
  static void forget(Context app) {
    for (File folder : new File[] {app.getDataDir(), app.getCacheDir()}) {
      File[] stores = folder.listFiles((dir, name) -> name.toLowerCase().endsWith("webview_" + STORE));
      if (stores == null) continue;
      for (File store : stores) delete(store);
    }
  }

  private static void delete(File file) {
    File[] inside = file.listFiles();
    if (inside != null) for (File f : inside) delete(f);
    file.delete();
  }

  private void open(JSONObject wish) throws JSONException, IOException {
    String start = wish.getString("start");
    site = wish.getString("site");
    domains = list(wish, "domains");
    needed = list(wish, "needed");
    missing = needed;
    unfinished = list(wish, "unfinished");
    wanted = new ArrayList<>(needed);
    wanted.addAll(list(wish, "optional"));
    if (!new Logins(rules()).permits(start, site, domains, wanted)) {
      fail("This app does not permit the login that the server asks for. Update the app.");
      return;
    }
    draw(wish.getString("name"));
    page.loadUrl(start);
    clock.postDelayed(this::endLate, LIMIT_MINUTES * 60_000L);
    look();
  }

  private static List<String> list(JSONObject wish, String name) throws JSONException {
    JSONArray all = wish.getJSONArray(name);
    List<String> words = new ArrayList<>();
    for (int i = 0; i < all.length(); i++) words.add(all.getString(i));
    return words;
  }

  private String rules() throws IOException {
    try (InputStream in = getResources().openRawResource(R.raw.logins)) {
      ByteArrayOutputStream out = new ByteArrayOutputStream();
      FileUtils.copy(in, out);
      return out.toString("UTF-8");
    }
  }

  private void draw(String name) {
    setTitle("Log in to " + name);
    int gap = (int) (12 * getResources().getDisplayMetrics().density);
    LinearLayout root = new LinearLayout(this);
    root.setOrientation(LinearLayout.VERTICAL);
    LinearLayout bar = new LinearLayout(this);
    bar.setPadding(gap, 0, 0, 0);
    address = line(15);
    address.setSingleLine();
    address.setEllipsize(TextUtils.TruncateAt.END);
    bar.addView(address, new LinearLayout.LayoutParams(0, -1, 1));
    Button close = new Button(this, null, android.R.attr.borderlessButtonStyle);
    close.setText("Close");
    close.setOnClickListener(v -> end(new JSONObject()));
    bar.addView(close);
    state = line(13);
    state.setPadding(gap, 0, gap, gap);
    page = newPage();
    root.addView(bar);
    root.addView(state);
    root.addView(page, new LinearLayout.LayoutParams(-1, 0, 1));
    setContentView(root);
    Edges.fit(this, root);
    Edges.onBack(this, this::back);
  }

  private TextView line(int size) {
    TextView text = new TextView(this);
    text.setTextSize(size);
    text.setGravity(Gravity.CENTER_VERTICAL);
    return text;
  }

  private WebView newPage() {
    WebView w = new WebView(this);
    WebSettings s = w.getSettings();
    s.setJavaScriptEnabled(true);
    s.setDomStorageEnabled(true);
    s.setAllowFileAccess(false);
    s.setAllowContentAccess(false);
    WebView.setWebContentsDebuggingEnabled(false);
    // The frame of a captcha is on a different website.
    CookieManager.getInstance().setAcceptThirdPartyCookies(w, true);
    w.setWebViewClient(new Pages());
    w.setWebChromeClient(new WebChromeClient());
    return w;
  }

  private final class Pages extends WebViewClient {
    @Override
    public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
      String to = r.getUrl().toString();
      if (!r.isForMainFrame()) return !to.matches("(https|about|data|blob):.*");
      if (Logins.isIn(to, domains)) return false;
      refuse(to);
      return true;
    }

    /** A form can also lead to a different website. Android does not ask before that. */
    @Override
    public void onPageStarted(WebView v, String url, Bitmap icon) {
      problem.pageStarted(url);
      if (Logins.isIn(url, domains)) return;
      v.stopLoading();
      refuse(url);
    }

    @Override
    public void onReceivedError(WebView v, WebResourceRequest r, WebResourceError e) {
      if (r.isForMainFrame()) tell(r, "did not open: " + e.getDescription());
    }

    @Override
    public void onReceivedHttpError(WebView v, WebResourceRequest r, WebResourceResponse answer) {
      if (!r.isForMainFrame()) return;
      tell(r, "answered with the error " + answer.getStatusCode() + ". It can refuse a window in an app.");
    }

    private void tell(WebResourceRequest r, String what) {
      problem.set(r.getUrl().toString(), r.getUrl().getHost() + " " + what);
    }

    @Override
    public boolean onRenderProcessGone(WebView v, RenderProcessGoneDetail d) {
      fail("Android stopped the login page. Try again.");
      return true;
    }
  }

  private void refuse(String to) {
    String host = Logins.host(to);
    String what = host.isEmpty() ? "This link" : host;
    problem.set(to, what + " is not a part of this login, so Tutti did not open it. Log in with the password of the network.");
  }

  /** Looks at the address and at the names of the cookies until the login is complete. */
  private void look() {
    String at = page.getUrl() == null ? "" : page.getUrl();
    String all = CookieManager.getInstance().getCookie(site);
    Map<String, String> found = Logins.cookies(all == null ? "" : all, wanted);
    missing = new ArrayList<>(needed);
    missing.removeAll(found.keySet());
    boolean ready = page.getProgress() == 100 && Logins.isIn(at, domains) && !Logins.isUnfinished(at, unfinished);
    if (missing.isEmpty() && ready) {
      end(answer("cookies", new JSONObject(found)));
      return;
    }
    if (Logins.isRefused(at)) problem.set(at, "Google refused this window. Tutti cannot change that.");
    address.setText(Logins.place(at));
    state.setText(problem.or(progress()));
    clock.postDelayed(this::look, PAUSE);
  }

  private String progress() {
    if (missing.isEmpty()) return "You are logged in. Finish what this page asks.";
    return "Log in on this page. Tutti waits for " + String.join(", ", missing) + ".";
  }

  private void endLate() {
    String names = missing.isEmpty() ? "" : " The page did not give " + String.join(", ", missing) + ".";
    fail("The login took longer than " + LIMIT_MINUTES + " minutes." + names);
  }

  private void back() {
    if (page != null && page.canGoBack()) page.goBack();
    else end(new JSONObject());
  }

  @Override
  @SuppressWarnings("deprecation") // For Android 12 and older.
  public void onBackPressed() {
    back();
  }

  private void fail(String reason) {
    end(answer("error", reason));
  }

  static JSONObject answer(String name, Object value) {
    try {
      return new JSONObject().put(name, value);
    } catch (JSONException e) {
      throw new IllegalArgumentException(e); // Only a number can be wrong.
    }
  }

  /** Gives the answer to Main, and goes back to it from any app that the user opened before. */
  @SuppressWarnings("deprecation") // For Android 12 and older.
  private void end(JSONObject answer) {
    clock.removeCallbacksAndMessages(null);
    Bundle data = new Bundle();
    data.putString(ANSWER, answer.toString());
    ResultReceiver waits = getIntent().getParcelableExtra(WAITS);
    waits.send(RESULT_OK, data);
    startActivity(new Intent(this, Main.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
    finishAndRemoveTask();
  }

  @Override
  protected void onDestroy() {
    clock.removeCallbacksAndMessages(null);
    if (page != null) page.destroy();
    forget(this);
    super.onDestroy();
    Process.killProcess(Process.myPid());
  }
}
