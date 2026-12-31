package app.tutti;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.util.Base64;

/**
 * One connection to the server, which wakes this phone. The other ends are internal/hub/direct.go for the
 * notifications, and internal/connector/phonesms for the SMS. This class uses nothing of Android, so
 * internal/hub tests it.
 */
final class Line implements Keeper.Connection {
  /** Where the server has the notifications of a phone without Firebase. */
  static final String NOTICES = "/phone";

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

  private final String url;
  private final String address;
  private final String last;
  private final Phone phone;

  // The lock of this object protects these two.
  private HttpURLConnection open;
  private boolean closed;

  /** It gives what came after the last one to the phone. */
  Line(String url, String address, String last, Phone phone) {
    this.url = url;
    this.address = address;
    this.last = last;
    this.phone = phone;
  }

  /** True when Tutti answers there. Only Tutti knows /phone, and it refuses a phone without an address. */
  static boolean finds(String server) {
    try {
      HttpURLConnection c = call(server + NOTICES, "", QUESTION, QUESTION);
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
  private static HttpURLConnection call(String url, String address, int connect, int silence)
      throws IOException {
    HttpURLConnection c = (HttpURLConnection) URI.create(url).toURL().openConnection();
    c.setConnectTimeout(connect);
    c.setReadTimeout(silence);
    c.setUseCaches(false);
    c.setInstanceFollowRedirects(false); // The address is for this server only.
    c.setRequestProperty("Authorization", "Bearer " + address);
    c.setRequestProperty("Accept-Encoding", "identity");
    return c;
  }

  /** Gives a JSON text to the server. Returns the answer, or null when the server does not know this address. */
  static String post(String url, String address, String json) throws IOException {
    HttpURLConnection c = call(url, address, CONNECT, CONNECT);
    try {
      byte[] body = json.getBytes(StandardCharsets.UTF_8);
      c.setDoOutput(true);
      c.setFixedLengthStreamingMode(body.length); // Java must not send it two times.
      c.setRequestProperty("Content-Type", "application/json");
      try (OutputStream out = c.getOutputStream()) {
        out.write(body);
      }
      if (!knows(c)) return null;
      try (InputStream in = c.getInputStream()) {
        return new String(in.readAllBytes(), StandardCharsets.UTF_8);
      }
    } finally {
      c.disconnect();
    }
  }

  private static boolean knows(HttpURLConnection c) throws IOException {
    int status = c.getResponseCode();
    if (status == HttpURLConnection.HTTP_GONE) return false;
    if (status != HttpURLConnection.HTTP_OK) throw new IOException("the server answered " + status);
    return true;
  }

  /** Returns false when the server does not know this address. */
  @Override
  public boolean listen() throws IOException {
    HttpURLConnection c = call(url, address, CONNECT, SILENCE);
    synchronized (this) {
      if (closed) return true;
      open = c;
    }
    try {
      if (!last.isEmpty()) c.setRequestProperty("Last-Event-ID", last);
      c.setRequestProperty("Accept", "text/event-stream");
      if (!knows(c)) return false;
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
