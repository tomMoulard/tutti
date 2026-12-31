package app.tutti;

import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.security.GeneralSecurityException;
import java.util.Base64;

/**
 * A phone for the test of internal/hub: it prints its key and its secret. Then it connects one time for each
 * line, "address last", and prints what arrives.
 */
final class LineTest {
  public static void main(String[] args) throws Exception {
    Base64.Encoder out = Base64.getEncoder();
    Secret s = Secret.create();
    say("pauses " + Line.pause(1) + " " + Line.pause(2) + " " + Line.pause(9) + " " + Line.pause(10) + " " + Line.pause(9999));
    say(out.encodeToString(s.open()));
    say(out.encodeToString(s.auth()));
    BufferedReader in = new BufferedReader(new InputStreamReader(System.in));
    for (String to = in.readLine(); to != null; to = in.readLine()) {
      String[] parts = to.split(" ", 2);
      new Thread(() -> listen(args[0], parts[0], parts[1], s)).start();
    }
  }

  private static void listen(String server, String address, String last, Secret s) {
    try {
      boolean known =
          new Line().listen(
              server,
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
              });
      say(known ? "ended" : "gone");
    } catch (Exception e) {
      say("lost");
    }
  }

  private static synchronized void say(String text) {
    System.out.println(text);
  }
}
