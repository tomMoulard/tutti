package app.tutti;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

/**
 * Starts the connections again: after a restart of the phone, after an update, when it is silent, and when
 * the user turned the notifications of Tutti on or off in Android.
 */
public final class Wake extends BroadcastReceiver {
  @Override
  public void onReceive(Context c, Intent i) {
    Direct.resume(c);
    Texts.resume(c);
  }
}
