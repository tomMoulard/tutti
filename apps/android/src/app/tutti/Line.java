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
final class Line implements Keeper.Connection {
  /** What arrives. The thread of listen calls it. */
  interface Phone {
    /** The server is there: at the start, and then every 4 minutes. */
    void lives();

    void got(String id, byte[] secret);
  }

  /** Longer than the time between two signs of life. */
  private static final int SILENCE = 5 * 60_000;

  private static final int CONNECT = 30_000;

  /** The user waits for this answer. */
  private static final int QUESTION = 10_000;

  private final String server;
  private final String address;
  private final String last;
  private final Phone phone;

  // The lock of this object protects these two.
  private HttpURLConnection open;
  private boolean closed;

  /** It gives the notifications after the last one to the phone. */
  Line(String server, String address, String last, Phone phone) {
    this.server = server;
    this.address = address;
    this.last = last;
    this.phone = phone;
  }

  /** True when Tutti answers there. Only Tutti knows /phone, and it refuses a phone without an address. */
  static boolean finds(String server) {
    try {
      HttpURLConnection c = call(server, "", QUESTION, QUESTION);
      try {
        return c.getResponseCode() == HttpURLConnection.HTTP_GONE;
      } finally {
        c.disconnect();
      }
    } catch (IOException e) {
      return false;
    }
  }

  /** Prepares the request. It leaves with the first question about the answer. */
  private static HttpURLConnection call(String server, String address, int connect, int silence)
      throws IOException {
    HttpURLConnection c = (HttpURLConnection) URI.create(server + "/phone").toURL().openConnection();
    c.setConnectTimeout(connect);
    c.setReadTimeout(silence);
    c.setUseCaches(false);
    c.setInstanceFollowRedirects(false); // The address is for this server only.
    c.setRequestProperty("Authorization", "Bearer " + address);
    c.setRequestProperty("Accept", "text/event-stream");
    c.setRequestProperty("Accept-Encoding", "identity");
    return c;
  }

  /** Returns false when the server does not know this address. */
  @Override
  public boolean listen() throws IOException {
    HttpURLConnection c = call(server, address, CONNECT, SILENCE);
    synchronized (this) {
      if (closed) return true;
      open = c;
    }
    try {
      if (!last.isEmpty()) c.setRequestProperty("Last-Event-ID", last);
      int status = c.getResponseCode();
      if (status == HttpURLConnection.HTTP_GONE) return false;
      if (status != HttpURLConnection.HTTP_OK) throw new IOException("the server answered " + status);
      read(new BufferedReader(new InputStreamReader(c.getInputStream(), StandardCharsets.US_ASCII)));
      return true;
    } finally {
      c.disconnect();
    }
  }

  private void read(BufferedReader in) throws IOException {
    String id = "";
    for (String s = in.readLine(); s != null; s = in.readLine()) {
      if (s.startsWith(":")) phone.lives();
      if (s.startsWith("id: ")) id = s.substring(4);
      if (s.startsWith("data: ")) phone.got(id, Base64.getDecoder().decode(s.substring(6)));
    }
  }

  @Override
  public void close() {
    HttpURLConnection c;
    synchronized (this) {
      closed = true;
      c = open;
    }
    if (c != null) c.disconnect();
  }
}
