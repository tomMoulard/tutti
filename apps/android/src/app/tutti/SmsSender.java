package app.tutti;

import android.app.Activity;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.os.Build;
import android.telephony.SmsManager;
import java.util.ArrayList;
import java.util.List;
import java.util.Queue;
import java.util.Set;
import java.util.UUID;
import java.util.concurrent.ConcurrentLinkedQueue;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import org.json.JSONException;
import org.json.JSONObject;

/** Sends one SMS, one time, and tells what occurred. Only the thread of Texts uses it. */
final class SmsSender {
  private static final String SENT = "app.tutti.SMS_SENT";

  /** Less than the time that the server waits for the answer: Usual in internal/connector/phonesms. */
  private static final long WAIT = 45;

  /** After these, no part of the message left. */
  private static final Set<Integer> NO_NETWORK =
      Set.of(SmsManager.RESULT_ERROR_NO_SERVICE, SmsManager.RESULT_ERROR_RADIO_OFF);

  private final Context context;
  private final SmsOrders orders;
  private final SmsList list;

  SmsSender(Context context, SmsOrders orders, SmsList list) {
    this.context = context;
    this.orders = orders;
    this.list = list;
  }

  /** Returns the message, or the error. An error is "unsure" when a part of the message possibly left. */
  JSONObject send(String order, String to, String body) throws JSONException {
    long start = System.currentTimeMillis();
    Queue<Integer> codes = new ConcurrentLinkedQueue<>();
    SmsManager phone = manager();
    ArrayList<String> parts = phone.divideMessage(body);
    CountDownLatch rest = new CountDownLatch(parts.size());
    BroadcastReceiver answers =
        new BroadcastReceiver() {
          @Override
          public void onReceive(Context c, Intent i) {
            codes.add(getResultCode());
            rest.countDown();
          }
        };
    String action = SENT + UUID.randomUUID(); // A new try has the same order, and a late answer is not for it.
    listen(answers, action);
    orders.begin(order, to, body, start);
    try {
      ArrayList<PendingIntent> ends = new ArrayList<>();
      for (int i = 0; i < parts.size(); i++) ends.add(end(action, i));
      phone.sendMultipartTextMessage(to, null, parts, ends, null);
      if (!rest.await(WAIT, TimeUnit.SECONDS)) {
        return failed("The phone did not tell in time if the SMS left, so it is possibly sent.", true);
      }
    } catch (IllegalArgumentException | SecurityException e) {
      return failed("Android refused the SMS: " + e.getMessage(), false);
    } catch (InterruptedException | RuntimeException e) {
      return failed("The phone stopped the SMS, so it is possibly sent.", true);
    } finally {
      context.unregisterReceiver(answers);
    }
    String problem = problem(codes);
    if (problem != null) return failed(problem, !NO_NETWORK.containsAll(codes));
    JSONObject message = list.sent(order, start);
    return message == null ? new JSONObject() : new JSONObject().put("message", message);
  }

  @SuppressWarnings("deprecation") // The new way needs Android 12.
  private SmsManager manager() {
    if (Build.VERSION.SDK_INT < 31) return SmsManager.getDefault();
    return context.getSystemService(SmsManager.class);
  }

  @SuppressWarnings("UnspecifiedRegisterReceiverFlag") // Before Android 13 there is no flag.
  private void listen(BroadcastReceiver answers, String action) {
    IntentFilter filter = new IntentFilter(action);
    if (Build.VERSION.SDK_INT < 33) context.registerReceiver(answers, filter);
    else context.registerReceiver(answers, filter, Context.RECEIVER_NOT_EXPORTED);
  }

  private PendingIntent end(String action, int part) {
    Intent i = new Intent(action).setPackage(context.getPackageName());
    return PendingIntent.getBroadcast(context, part, i, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_ONE_SHOT);
  }

  private static String problem(Queue<Integer> codes) {
    List<Integer> bad = codes.stream().filter(c -> c != Activity.RESULT_OK).toList();
    if (bad.isEmpty()) return null;
    if (NO_NETWORK.containsAll(bad)) return "The phone has no mobile network.";
    return "Android did not send the SMS. Its error is " + bad.get(0) + ".";
  }

  private JSONObject failed(String text, boolean unsure) throws JSONException {
    if (!unsure) orders.withdraw();
    return new JSONObject().put("error", text).put("unsure", unsure);
  }
}
