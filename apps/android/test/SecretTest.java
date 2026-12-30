package app.tutti;

import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.security.GeneralSecurityException;
import java.util.Base64;

/** A phone for the test of internal/webpush: it prints its key and its secret, then reads one text for each line. */
final class SecretTest {
  public static void main(String[] args) throws Exception {
    Base64.Encoder out = Base64.getEncoder();
    Secret s = Secret.create();
    System.out.println(out.encodeToString(s.open()));
    System.out.println(out.encodeToString(s.auth()));
    BufferedReader in = new BufferedReader(new InputStreamReader(System.in));
    for (String line = in.readLine(); line != null; line = in.readLine()) {
      try {
        System.out.println(out.encodeToString(s.read(Base64.getDecoder().decode(line)).getBytes("UTF-8")));
      } catch (GeneralSecurityException e) {
        System.out.println("error");
      }
    }
  }
}
