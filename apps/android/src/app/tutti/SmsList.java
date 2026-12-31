package app.tutti;

import android.content.ContentResolver;
import android.database.Cursor;
import android.provider.Telephony.Sms;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/** The SMS in the list of the phone, which all its apps for SMS share. Only the thread of Texts uses it. */
final class SmsList {
  /** The messages of one report. */
  private static final int REPORT = 200;

  /** An SMS that did not leave after this time does not hold back the ones after it. */
  private static final long LEAVING = 2 * 60_000;

  private static final String[] COLUMNS = {Sms._ID, Sms.ADDRESS, Sms.BODY, Sms.DATE, Sms.TYPE, Sms.READ};

  /** The messages after a place in the list, the place of the last one, and if there are more. */
  record News(JSONArray messages, long last, boolean more) {}

  private final ContentResolver phone;

  private final SmsOrders orders;

  SmsList(ContentResolver phone, SmsOrders orders) {
    this.phone = phone;
    this.orders = orders;
  }

  News after(long last, long since) throws JSONException {
    JSONArray messages = new JSONArray();
    try (Cursor c = query("_id > ? AND date >= ?", "_id", last, since)) {
      while (c != null && c.moveToNext()) {
        if (messages.length() == REPORT) return new News(messages, last, true);
        if (isLeaving(c)) break; // It changes soon, and then this list is read again.
        if (isDone(c)) messages.put(message(c));
        last = c.getLong(0);
      }
    }
    return new News(messages, last, false);
  }

  /** The messages with a number until a time, the newest first. */
  JSONArray before(String number, long time, int limit) throws JSONException {
    JSONArray messages = new JSONArray();
    try (Cursor c = query("date <= ?", "date DESC", time)) {
      while (c != null && messages.length() < limit && c.moveToNext()) {
        if (isDone(c) && SmsOrders.isSame(c.getString(1), number)) messages.put(message(c));
      }
    }
    return messages;
  }

  /** The message that an order sent, or null. Android puts it in the list. */
  JSONObject sent(String order, long start) throws JSONException {
    try (Cursor c = query("type = 2 AND date >= ?", "_id DESC", start)) {
      while (c != null && c.moveToNext()) {
        if (isDone(c) && order.equals(order(c))) return message(c);
      }
    }
    return null;
  }

  private Cursor query(String which, String order, long... values) {
    String[] texts = new String[values.length];
    for (int i = 0; i < values.length; i++) texts[i] = Long.toString(values[i]);
    return phone.query(Sms.CONTENT_URI, COLUMNS, which, texts, order);
  }

  private static boolean isDone(Cursor c) {
    int type = c.getInt(4);
    return (type == Sms.MESSAGE_TYPE_INBOX || type == Sms.MESSAGE_TYPE_SENT) && c.getString(1) != null;
  }

  private static boolean isLeaving(Cursor c) {
    int type = c.getInt(4);
    return (type == Sms.MESSAGE_TYPE_OUTBOX || type == Sms.MESSAGE_TYPE_QUEUED)
        && c.getLong(3) > System.currentTimeMillis() - LEAVING;
  }

  private static boolean isMine(Cursor c) {
    return c.getInt(4) == Sms.MESSAGE_TYPE_SENT;
  }

  private static String body(Cursor c) {
    String body = c.getString(2);
    return body == null ? "" : body;
  }

  /** The order of a message, or an empty text. */
  private String order(Cursor c) {
    return isMine(c) ? orders.of(c.getLong(0), c.getString(1), body(c), c.getLong(3)) : "";
  }

  private JSONObject message(Cursor c) throws JSONException {
    return new JSONObject()
        .put("address", c.getString(1))
        .put("body", body(c))
        .put("at", c.getLong(3))
        .put("mine", isMine(c))
        .put("read", c.getInt(5) != 0)
        .put("ref", order(c));
  }
}
