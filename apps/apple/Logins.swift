// The rules of the login window. apps/apple/logins.txt holds what the app permits, so a
// wrong hub cannot take the cookies of a different website. Logins.java of the
// Android app has the same rules.
import Foundation

struct Logins {
  private var sites: [String: (domains: Set<String>, cookies: Set<String>)] = [:]

  init(_ list: String) {
    for line in list.split(separator: "\n") where !line.hasPrefix("#") {
      let parts = line.split(separator: " ").map(String.init)
      if parts.count == 3 { sites[parts[0]] = (Set(Self.words(parts[1])), Set(Self.words(parts[2]))) }
    }
  }

  static func words(_ text: String) -> [String] { text.split(separator: ",").map(String.init) }

  /// True when all of a login is in the list of the app.
  func permits(start: String, site: String, domains: [String], cookies: [String]) -> Bool {
    guard let known = sites[site] else { return false }
    return known.domains.isSuperset(of: domains) && known.cookies.isSuperset(of: cookies)
      && Self.isIn(start, domains)
  }

  static func isIn(_ address: String, _ domains: [String]) -> Bool {
    let host = host(address)
    return domains.contains { covers($0, host) }
  }

  /// "accounts.google.*" is this website in each country.
  private static func covers(_ domain: String, _ host: String) -> Bool {
    guard domain.hasSuffix(".*") else { return host == domain || host.hasSuffix("." + domain) }
    let name = domain.dropLast()
    return host.hasPrefix(name) && host.dropFirst(name.count).wholeMatch(of: #/((com|co)\.)?[a-z]{2}/#) != nil
  }

  /// The host of a safe address, or an empty text. An address with a user name,
  /// or with http, is not safe.
  static func host(_ address: String) -> String {
    guard let found = address.wholeMatch(of: ##/https://([a-z0-9.:\-]+)([/?#][\s\S]*)?/##) else { return "" }
    return String(found.1)
  }

  /// The address without its question, which can be long and private.
  static func place(_ address: String) -> String {
    String(address.prefix { $0 != "?" && $0 != "#" })
  }

  /// True while the network still asks something. A beginning is a path or a host.
  static func isUnfinished(_ address: String, _ beginnings: [String]) -> Bool {
    let host = host(address)
    let path = place(address).dropFirst("https://".count + host.count)
    return beginnings.contains { path.hasPrefix($0) || host.hasPrefix($0) }
  }

  /// Google sends a window that it does not accept to this page.
  static func isRefused(_ address: String) -> Bool { place(address).contains("/signin/rejected") }

  /// Takes the cookies with these names that a request to the site has.
  static func cookies(_ all: [HTTPCookie], of site: String, named names: [String]) -> [String: String] {
    guard let site = URL(string: site), let host = site.host else { return [:] }
    let ours = all.filter { c in
      let domain = c.domain.hasPrefix(".") ? String(c.domain.dropFirst()) : nil
      let isHere = domain.map { host == $0 || host.hasSuffix("." + $0) } ?? (host == c.domain)
      return isHere && site.path.hasPrefix(c.path) && names.contains(c.name) && !c.value.isEmpty
    }
    // The cookie of the complete website wins, as in Logins.java.
    return Dictionary(ours.map { ($0.name, $0) }, uniquingKeysWith: { $0.path.count <= $1.path.count ? $0 : $1 })
      .mapValues(\.value)
  }
}
