package app.tutti;

import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.net.ServerSocket;
import java.security.GeneralSecurityException;
import java.util.Base64;

/**
 * A phone for the test of internal/hub: it prints its key and its secret. Then it connects one time for each
 * line, "address last", and prints what arrives.
 */
final class LineTest {
  public static void main(String[] args) throws Exception {
    if (!Line.finds(args[0]) || Line.finds(args[0] + "/other")) throw new AssertionError("Line.finds is wrong");
    findsNoSilentServer();
    Base64.Encoder out = Base64.getEncoder();
    Secret s = Secret.create();
    say(out.encodeToString(s.open()));
    say(out.encodeToString(s.auth()));
    BufferedReader in = new BufferedReader(new InputStreamReader(System.in));
    for (String to = in.readLine(); to != null; to = in.readLine()) {
      String[] parts = to.split(" ", 2);
      new Thread(() -> listen(args[0], parts[0], parts[1], s)).start();
    }
  }

  /** It takes the connection and never answers. The user does not wait as long as the notifications. */
  private static void findsNoSilentServer() throws Exception {
    try (ServerSocket silent = new ServerSocket(0)) {
      long start = System.nanoTime();
      boolean found = Line.finds("http://127.0.0.1:" + silent.getLocalPort());
      long seconds = (System.nanoTime() - start) / 1_000_000_000;
      if (found || seconds > 20) throw new AssertionError("Line.finds needs " + seconds + " seconds");
    }
  }

  private static void listen(String server, String address, String last, Secret s) {
    try {
      boolean known =
          new Line(
              server + Line.NOTICES,
              address,
              last,
              new Line.Phone() {
                @Override
                public void lives() {
                  say("lives");
                }

                @Override
                public void got(String id, byte[] secret) {
                  try {
                    say(id + " " + s.read(secret));
                  } catch (GeneralSecurityException e) {
                    say("error");
                  }
                }
              }).listen();
      say(known ? "ended" : "gone");
    } catch (Exception e) {
      say("lost");
    }
  }

  private static synchronized void say(String text) {
    System.out.println(text);
  }
}
