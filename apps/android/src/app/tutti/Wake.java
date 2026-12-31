package app.tutti;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

/** Starts the own connection again: after a restart of the phone, after an update, and when it is silent. */
public final class Wake extends BroadcastReceiver {
  @Override
  public void onReceive(Context c, Intent i) {
    Direct.resume(c);
  }
}
