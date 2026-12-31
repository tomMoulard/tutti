package app.tutti;

import java.io.IOException;

/**
 * Keeps one connection open: after each end it makes the next one, with a pause that grows with the
 * problems. This class uses nothing of Android, so internal/hub tests it.
 */
final class Keeper implements Runnable {
  /** One connection. Line is the one to the server. */
  interface Connection {
    /** Waits until the connection ends. Returns false when a new try is of no use. */
    boolean listen() throws IOException;

    /** Ends listen, from a different thread. It can wait for the network. */
    void close();
  }

  /** The app around it. Only the thread of run calls it. */
  interface Phone {
    /** The next connection, which starts now. */
    Connection connect();

    /** The connection ended, and the pause starts. */
    void rests(String why);

    /** The server does not want this phone. */
    void refused();

    /** The time in milliseconds, which also counts while the phone sleeps. */
    long now();
  }

  /** A connection that ended after less than this time is a problem too. */
  private static final long STEADY = 30_000;

  private static final long LONGEST_PAUSE = 5 * 60_000;

  private final Phone phone;

  // The lock of this object protects these three.
  private Connection open;
  private boolean hurry;
  private boolean ended;

  Keeper(Phone phone) {
    this.phone = phone;
  }

  @Override
  public void run() {
    int problems = 0;
    for (Connection c = next(); c != null; c = next()) {
      long start = phone.now();
      phone.rests(listen(c));
      problems = phone.now() - start < STEADY ? problems + 1 : 1;
      if (rest(pause(problems))) problems = 0;
    }
  }

  /** Ends the connection or the pause of now, and connects at once. */
  synchronized void again() {
    hurry = true;
    notifyAll();
    if (open != null) new Thread(open::close).start(); // The main thread must not use the network.
  }

  /** Ends the connection for good. */
  synchronized void end() {
    ended = true;
    again();
  }

  private String listen(Connection c) {
    try {
      if (c.listen()) return "the server ended it";
      phone.refused();
      return "the server does not know the phone";
    } catch (IOException | RuntimeException e) {
      return e.toString();
    }
  }

  /** The next connection, or null after the end. */
  private synchronized Connection next() {
    if (ended) return null;
    hurry = false;
    open = phone.connect();
    return open;
  }

  /** Returns true when something wants a connection before the end of the pause. */
  private synchronized boolean rest(long time) {
    long end = phone.now() + time;
    try {
      for (long left = time; left > 0 && !hurry; left = end - phone.now()) wait(left);
    } catch (InterruptedException e) {
      ended = true; // Nobody interrupts this thread.
    }
    return hurry;
  }

  /** The time before the next try, in milliseconds: 1 second after the first problem, and 5 minutes at most. */
  static long pause(int problems) {
    return Math.min(1000L << Math.min(problems - 1, 20), LONGEST_PAUSE);
  }
}
