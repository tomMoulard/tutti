package app.tutti;

import java.nio.file.Files;
import java.nio.file.Path;
import java.util.Scanner;

/** An app for the test of internal/connector/bridge: it answers one question for each line. */
final class LoginsTest {
  public static void main(String[] args) throws Exception {
    Logins logins = new Logins(Files.readString(Path.of(args[0])));
    Scanner in = new Scanner(System.in);
    while (in.hasNextLine()) System.out.println(answer(logins, in.nextLine().split("\t", -1)));
  }

  private static Object answer(Logins logins, String[] q) {
    return switch (q[0]) {
      case "permits" -> logins.permits(q[1], q[2], Logins.words(q[3]), Logins.words(q[4]));
      case "isIn" -> Logins.isIn(q[1], Logins.words(q[2]));
      case "isUnfinished" -> Logins.isUnfinished(q[1], Logins.words(q[2]));
      case "isRefused" -> Logins.isRefused(q[1]);
      case "place" -> Logins.place(q[1]);
      case "cookies" -> String.join(",", Logins.cookies(q[1], Logins.words(q[2])).values());
      case "problem" -> problem(q[1], q[2]);
      default -> throw new IllegalArgumentException(q[0]);
    };
  }

  /** What the window tells when the first page has an error, and then the second page starts. */
  private static String problem(String first, String second) {
    Problem problem = new Problem();
    problem.set(first, "refused");
    problem.pageStarted(second);
    return problem.or("log in");
  }
}
