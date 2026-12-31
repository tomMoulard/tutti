package app.tutti;

import java.util.ArrayDeque;
import java.util.Deque;
import java.util.HashMap;
import java.util.Iterator;
import java.util.Map;

/**
 * Knows which messages in the list of the phone are orders of Tutti. Android can put one there after the
 * phone told that its result is unknown. This class uses nothing of Android, so internal/hub tests it.
 */
final class SmsOrders {
  /** Android gives a message the time of its send. A later one with the same text is a different message. */
  private static final long SEND = 60_000;

  private record Order(String id, String number, String body, long start) {
    boolean fits(String address, String text, long at) {
      return at >= start && at < start + SEND && body.equals(text) && isSame(address, number);
    }
  }

  /** The orders without a message in the list, the newest first. */
  private final Deque<Order> open = new ArrayDeque<>();

  /** The orders of the other ones, by the number of the message in the list. */
  private final Map<Long, String> found = new HashMap<>();

  /** Call it before the send. */
  void begin(String id, String number, String body, long start) {
    open.addFirst(new Order(id, number, body, start));
  }

  /** The last order did not leave, so a message with its text is one of a different app. */
  void withdraw() {
    open.removeFirst();
  }

  /** The order of a message that left this phone, or an empty text for one of a different app. */
  String of(long row, String address, String body, long at) {
    return found.computeIfAbsent(row, r -> find(address, body, at));
  }

  /** One order is one message. */
  private String find(String address, String body, long at) {
    for (Iterator<Order> all = open.iterator(); all.hasNext(); ) {
      Order order = all.next();
      if (!order.fits(address, body, at)) continue;
      all.remove();
      return order.id();
    }
    return "";
  }

  /** A number in the list often has no country, so only its end is the same. The server compares the complete ones. */
  static boolean isSame(String address, String number) {
    if (address == null) return false;
    return address.equals(number) || number.startsWith("+") && end(address).equals(end(number));
  }

  private static String end(String number) {
    String digits = number.replaceAll("[^0-9]", "");
    return digits.substring(Math.max(0, digits.length() - 7));
  }
}
