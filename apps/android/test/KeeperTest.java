package app.tutti;

import java.io.IOException;
import java.util.concurrent.BlockingQueue;
import java.util.concurrent.LinkedBlockingQueue;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicLong;

/** A phone for the test of internal/hub. Its connections do what the test tells them. */
final class KeeperTest implements Keeper.Phone {
  private final BlockingQueue<String> said = new LinkedBlockingQueue<>();
  private volatile BlockingQueue<String> ends; // Of the connection of now.
  private final AtomicLong slept = new AtomicLong();

  public static void main(String[] args) throws Exception {
    want("1000 2000 256000 300000 300000", pauses(1, 2, 9, 10, 9999));
    new KeeperTest().test();
  }

  private static String pauses(int... problems) {
    StringBuilder all = new StringBuilder();
    for (int p : problems) all.append(' ').append(Keeper.pause(p));
    return all.substring(1);
  }

  private void test() throws Exception {
    Keeper keeper = new Keeper(this);
    Thread thread = new Thread(keeper);
    thread.start();
    hears("connects");

    // The pause grows with the problems.
    ends.add("no network");
    hears("rests: java.io.IOException: no network");
    pausesFor(1000);
    ends.add("no network");
    hears("rests: java.io.IOException: no network");
    pausesFor(2000);

    // A long connection is no problem, so the pause is short again.
    ends.add("one minute later");
    hears("rests: the server ended it");
    pausesFor(1000);

    // A new network ends the connection. The next one does not wait.
    keeper.again();
    hears("rests: the server ended it");
    pausesFor(0);

    // The user opens the app in a pause of 2 seconds. The problems count from the start again.
    ends.add("no network");
    hears("rests: java.io.IOException: no network");
    keeper.again();
    pausesFor(0);
    ends.add("no network");
    hears("rests: java.io.IOException: no network");
    pausesFor(1000);

    ends.add("gone");
    hears("refused");
    hears("rests: the server does not know the phone");
    keeper.end(); // In the pause.
    thread.join(500);
    want("false", "" + thread.isAlive());

    Keeper other = new Keeper(this);
    Thread open = new Thread(other);
    open.start();
    hears("connects");
    other.end(); // With an open connection.
    hears("rests: the server ended it");
    open.join(500);
    want("false", "" + open.isAlive());
    want("[]", said.toString());
  }

  private void hears(String text) throws InterruptedException {
    want(text, "" + said.poll(5, TimeUnit.SECONDS));
  }

  private void pausesFor(long time) throws InterruptedException {
    long start = System.nanoTime();
    hears("connects");
    long past = (System.nanoTime() - start) / 1_000_000;
    if (past < time - 100 || past > time + 900) throw new AssertionError("a pause of " + past + " ms, not " + time);
  }

  private static void want(String text, String got) {
    if (!text.equals(got)) throw new AssertionError("\"" + got + "\", not \"" + text + "\"");
  }

  @Override
  public Keeper.Connection connect() {
    BlockingQueue<String> mine = new LinkedBlockingQueue<>();
    ends = mine;
    said.add("connects");
    return new Keeper.Connection() {
      @Override
      public boolean listen() throws IOException {
        try {
          String end = mine.take();
          if (end.equals("one minute later")) slept.addAndGet(60_000);
          if (end.equals("no network")) throw new IOException(end);
          return !end.equals("gone");
        } catch (InterruptedException e) {
          throw new IOException(e);
        }
      }

      @Override
      public void close() {
        mine.add("close");
      }
    };
  }

  @Override
  public void rests(String why) {
    said.add("rests: " + why);
  }

  @Override
  public void refused() {
    said.add("refused");
  }

  @Override
  public long now() {
    return System.nanoTime() / 1_000_000 + slept.get();
  }
}
