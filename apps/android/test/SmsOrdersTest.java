package app.tutti;

/** The orders of a phone with a slow network, for the test of internal/hub. */
final class SmsOrdersTest {
  private static final String SAM = "+33600000001";

  public static void main(String[] args) {
    SmsOrders orders = new SmsOrders();
    orders.begin("first", SAM, "yes", 1_000);
    want("", orders.of(1, "0700000002", "yes", 1_500));
    want("", orders.of(2, null, "yes", 1_500));
    want("", orders.of(3, SAM, "no", 1_500));
    want("", orders.of(4, SAM, "yes", 999));
    want("", orders.of(5, SAM, "yes", 61_000));

    // Android tells no result, and puts the message in the list after a second try.
    orders.begin("second", SAM, "yes", 50_000);
    want("second", orders.of(6, "06 00 00 00 01", "yes", 50_001));
    want("first", orders.of(7, "06 00 00 00 01", "yes", 1_001));
    want("first", orders.of(7, "06 00 00 00 01", "yes", 1_001));
    want("", orders.of(8, SAM, "yes", 50_002)); // The user wrote it in a different app.

    orders.begin("third", SAM, "yes", 100_000);
    orders.withdraw();
    want("", orders.of(9, SAM, "yes", 100_001));

    orders.begin("fourth", "Shop", "yes", 200_000);
    want("", orders.of(10, "Shop 2", "yes", 200_001));
    want("fourth", orders.of(11, "Shop", "yes", 200_001));
  }

  private static void want(String want, String got) {
    if (!want.equals(got)) throw new AssertionError("the order is \"" + got + "\", not \"" + want + "\"");
  }
}
