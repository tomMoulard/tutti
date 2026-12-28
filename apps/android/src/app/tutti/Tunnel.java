package app.tutti;

import java.io.IOException;
import java.io.InputStream;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;

/**
 * Gives the server a local address in this phone. A web page gets the
 * microphone and the clipboard only with HTTPS or with "localhost". The page
 * also keeps its data when the real address of the server changes.
 */
final class Tunnel {
  /** The data of the page belongs to this number, so never change it. */
  static final int PORT = 47801;

  private static final class Link {
    final Socket page;
    final Socket server;
    volatile long last = System.nanoTime();

    Link(Socket page, Socket server) {
      this.page = page;
      this.server = server;
    }

    void close() {
      Tunnel.close(page);
      Tunnel.close(server);
    }
  }

  private final Set<Link> links = ConcurrentHashMap.newKeySet();
  private final ServerSocket door;
  private volatile String host = "";
  private volatile int port;

  Tunnel() throws IOException {
    door = new ServerSocket();
    door.setReuseAddress(true);
    door.bind(new InetSocketAddress(InetAddress.getByName("127.0.0.1"), PORT));
    start(
        () -> {
          while (!door.isClosed()) {
            try {
              Socket page = door.accept();
              start(() -> connect(page));
            } catch (IOException e) {
              // One bad connection does not stop the others.
            }
          }
        });
  }

  void to(String host, int port) {
    this.host = host;
    this.port = port;
    closeQuiet(0);
  }

  /**
   * Closes the connections that had no data for this time. After a sleep of the
   * phone, they look open but are dead. The page then connects again.
   */
  void closeQuiet(long seconds) {
    long now = System.nanoTime();
    for (Link l : links) if (now - l.last >= seconds * 1_000_000_000L) l.close();
  }

  private void connect(Socket page) {
    Socket server = new Socket();
    try {
      server.connect(new InetSocketAddress(host, port), 5000);
      server.setTcpNoDelay(true);
      page.setTcpNoDelay(true);
    } catch (IOException | RuntimeException e) {
      close(page);
      close(server);
      return;
    }
    Link link = new Link(page, server);
    links.add(link);
    start(() -> copy(link, page, server));
    copy(link, server, page);
    links.remove(link);
  }

  private static void copy(Link link, Socket from, Socket to) {
    byte[] data = new byte[32 * 1024];
    try {
      InputStream in = from.getInputStream();
      for (int n; (n = in.read(data)) >= 0; ) {
        link.last = System.nanoTime();
        to.getOutputStream().write(data, 0, n);
      }
    } catch (IOException e) {
      // The other side is gone.
    }
    link.close();
  }

  private static void close(Socket s) {
    try {
      s.close();
    } catch (IOException e) {
      // It is closed already.
    }
  }

  private static void start(Runnable r) {
    Thread t = new Thread(r, "tunnel");
    t.setDaemon(true);
    t.start();
  }
}
