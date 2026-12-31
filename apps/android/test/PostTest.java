package app.tutti;

import java.io.IOException;

/** A phone that carries its SMS, for the test of internal/hub. The hub knows its secret. */
final class PostTest {
  public static void main(String[] args) throws Exception {
    String url = args[0];
    String secret = args[1];
    if (Line.post(url, "unknown", "{}") != null) throw new AssertionError("the hub knows an unknown phone");
    if (new Line(url, "unknown", "", null).listen()) throw new AssertionError("an unknown phone can listen");
    String message = "{\"address\": \"+33600000001\", \"body\": \"Zoé 🎉\", \"at\": " + System.currentTimeMillis() + "}";
    String answer = Line.post(url, secret, "{\"region\": \"FR\", \"messages\": [" + message + "]}");
    if (!answer.contains("\"since\"")) throw new AssertionError("the answer is " + answer);
    try {
      Line.post(url, secret, "no JSON");
      throw new AssertionError("a wrong report has no error");
    } catch (IOException e) {
      if (!e.getMessage().endsWith("400")) throw e;
    }
  }
}
