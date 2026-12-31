package app.tutti;

import android.app.Activity;
import android.content.res.Configuration;
import android.graphics.Color;
import android.graphics.Insets;
import android.os.Build;
import android.view.View;
import android.view.WindowInsets;
import android.view.WindowInsetsController;
import android.window.OnBackInvokedDispatcher;

/** What each window of the app does at its edges: the colors, the bars, and the way back. */
final class Edges {
  private static final int LIGHT_BARS =
      WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS
          | WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS;

  private Edges() {}

  /** Keeps the window out of the bars, the camera, and the keyboard. */
  @SuppressWarnings("deprecation") // Android 15 and newer always draw behind the bars.
  static void fit(Activity window, View root) {
    boolean dark =
        (window.getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK)
            == Configuration.UI_MODE_NIGHT_YES;
    paint(window, root, dark ? Color.rgb(23, 23, 26) : Color.WHITE, dark);
    if (Build.VERSION.SDK_INT < 30) return;
    window.getWindow().setDecorFitsSystemWindows(false);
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

  static void paint(Activity window, View root, int background, boolean dark) {
    root.setBackgroundColor(background);
    window.getWindow().getDecorView().setBackgroundColor(background);
    if (Build.VERSION.SDK_INT >= 30) {
      window.getWindow().getInsetsController().setSystemBarsAppearance(dark ? 0 : LIGHT_BARS, LIGHT_BARS);
    }
  }

  /** For Android 13 and newer. An older one calls onBackPressed. */
  static void onBack(Activity window, Runnable back) {
    if (Build.VERSION.SDK_INT < 33) return;
    window
        .getOnBackInvokedDispatcher()
        .registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT, back::run);
  }
}
