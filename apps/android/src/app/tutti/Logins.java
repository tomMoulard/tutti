package app.tutti;

import java.util.Arrays;
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * The rules of the login window. apps/apple/logins.txt holds what the app permits, so a wrong hub cannot
 * take the cookies of a different website. apps/apple/Logins.swift has the same rules.
 */
final class Logins {
  /** An address with a user name, or with http, is not one of these. */
  private static final Pattern ADDRESS = Pattern.compile("https://([a-z0-9.:-]+)([/?#].*)?", Pattern.DOTALL);

  private static final Pattern COUNTRY = Pattern.compile("((com|co)\\.)?[a-z]{2}");

  private record Site(List<String> domains, List<String> cookies) {}

  private final Map<String, Site> sites = new HashMap<>();

  Logins(String list) {
    for (String line : list.split("\n")) {
      String[] parts = line.split(" ");
      if (parts.length == 3 && !line.startsWith("#")) sites.put(parts[0], new Site(words(parts[1]), words(parts[2])));
    }
  }

  static List<String> words(String text) {
    return Arrays.asList(text.split(","));
  }

  /** True when all of a login is in the list of the app. */
  boolean permits(String start, String site, List<String> domains, List<String> cookies) {
    Site known = sites.get(site);
    return known != null
        && known.domains.containsAll(domains)
        && known.cookies.containsAll(cookies)
        && isIn(start, domains);
  }

  static boolean isIn(String address, List<String> domains) {
    String host = host(address);
    return domains.stream().anyMatch(d -> covers(d, host));
  }

  /** "accounts.google.*" is this website in each country. */
  private static boolean covers(String domain, String host) {
    if (!domain.endsWith(".*")) return host.equals(domain) || host.endsWith("." + domain);
    String name = domain.substring(0, domain.length() - 1);
    return host.startsWith(name) && COUNTRY.matcher(host.substring(name.length())).matches();
  }

  /** The host of a safe address, or an empty text. */
  static String host(String address) {
    Matcher m = ADDRESS.matcher(address);
    return m.matches() ? m.group(1) : "";
  }

  /** The address without its question, which can be long and private. */
  static String place(String address) {
    return address.split("[?#]", 2)[0];
  }

  /** True while the network still asks something. A beginning is a path or a host. */
  static boolean isUnfinished(String address, List<String> beginnings) {
    String host = host(address);
    String path = place(address).substring("https://".length() + host.length());
    return beginnings.stream().anyMatch(b -> path.startsWith(b) || host.startsWith(b));
  }

  /** Google sends a window that it does not accept to this page. */
  static boolean isRefused(String address) {
    return place(address).contains("/signin/rejected");
  }

  /** Takes the cookies with these names from the header of a request. */
  static Map<String, String> cookies(String header, List<String> names) {
    Map<String, String> all = new LinkedHashMap<>();
    for (String cookie : header.split("; ")) {
      String[] parts = cookie.split("=", 2);
      if (parts.length == 2 && !parts[1].isEmpty() && names.contains(parts[0])) all.put(parts[0], parts[1]);
    }
    return all;
  }
}
