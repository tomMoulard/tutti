package app.tutti;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.net.HttpURLConnection;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.util.Base64;

/**
 * One connection to the server, for the notifications of a phone without Firebase. internal/hub/direct.go
 * is the other end. This class uses nothing of Android, so internal/hub tests it.
 */
final class Line {
  /** What arrives. The thread of listen calls it. */
  interface Phone {
    /** The server is there: at the start, and then every 4 minutes. */
    void lives();

    void got(String id, byte[] secret);
  }

  /** Longer than the time between two signs of life. */
  private static final int SILENCE = 5 * 60_000;

  private static final int CONNECT = 30_000;
  private static final long LONGEST_PAUSE = 5 * 60_000;

  private HttpURLConnection open;
  private boolean closed;

  /**
   * Gives the notifications after the last one to the phone, until the connection ends. Returns false when the
   * server does not know this address, so a new try is of no use.
   */
  boolean listen(String server, String address, String last, Phone phone) throws IOException {
    HttpURLConnection c = (HttpURLConnection) URI.create(server + "/phone").toURL().openConnection();
    synchronized (this) {
      if (closed) return true;
      open = c;
    }
    try {
      c.setConnectTimeout(CONNECT);
      c.setReadTimeout(SILENCE);
      c.setUseCaches(false);
      c.setInstanceFollowRedirects(false); // The address is for this server only.
      c.setRequestProperty("Authorization", "Bearer " + address);
      c.setRequestProperty("Accept", "text/event-stream");
      c.setRequestProperty("Accept-Encoding", "identity");
      if (!last.isEmpty()) c.setRequestProperty("Last-Event-ID", last);
      int status = c.getResponseCode();
      if (status == HttpURLConnection.HTTP_GONE) return false;
      if (status != HttpURLConnection.HTTP_OK) throw new IOException("the server answered " + status);
      read(new BufferedReader(new InputStreamReader(c.getInputStream(), StandardCharsets.US_ASCII)), phone);
      return true;
    } finally {
      c.disconnect();
    }
  }

  private static void read(BufferedReader in, Phone phone) throws IOException {
    String id = "";
    for (String s = in.readLine(); s != null; s = in.readLine()) {
      if (s.startsWith(":")) phone.lives();
      if (s.startsWith("id: ")) id = s.substring(4);
      if (s.startsWith("data: ")) phone.got(id, Base64.getDecoder().decode(s.substring(6)));
    }
  }

  /** Ends listen, from a different thread. It can wait for the network. */
  void close() {
    HttpURLConnection c;
    synchronized (this) {
      closed = true;
      c = open;
    }
    if (c != null) c.disconnect();
  }

  /** The time before the next try, in milliseconds: 1 second after the first problem, and 5 minutes at most. */
  static long pause(int problems) {
    return Math.min(1000L << Math.min(problems - 1, 20), LONGEST_PAUSE);
  }
}
