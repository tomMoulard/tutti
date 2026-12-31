package app.tutti;

/**
 * Why the page of a login does not continue. Android tells the error of a page before it tells that
 * the page started, so the text stays until a different page starts.
 */
final class Problem {
  private String page = "";
  private String text = "";

  void set(String address, String what) {
    page = Logins.place(address);
    text = what;
  }

  void pageStarted(String address) {
    if (!page.equals(Logins.place(address))) text = "";
  }

  String or(String progress) {
    return text.isEmpty() ? progress : text;
  }
}
