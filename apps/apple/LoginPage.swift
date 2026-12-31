// The login page of a network, in a window of its own. The user logs in there, and
// Tutti gets only the cookies that Logins permits. It never sees the password: no
// script of Tutti runs in the page, and the page cannot call the app.
import WebKit

final class LoginPage: NSObject, WKNavigationDelegate, WKUIDelegate {
  /// The cookies, an error, or nothing after a cancel.
  struct Answer: Encodable {
    var cookies: [String: String]?
    var error: String?
  }
  /// LoginWindow of the API with the name of the network.
  struct Wish: Decodable {
    var name, start, site: String
    var domains, needed, optional, unfinished: [String]
  }

  private static let limitMinutes = 15.0

  /// It ends with the login, and its cookies end with it.
  private(set) var web: WKWebView!
  private(set) var name = ""
  /// The window shows the address and the state of the login.
  var show: (_ address: String, _ state: String) -> Void = { _, _ in }
  /// Closes the window.
  var dismiss: () -> Void = {}
  private let done: (Answer) -> Void
  private var wish: Wish!
  private var missing: [String] = []
  /// Why the page does not continue. The next page removes it.
  private var problem: String?
  private var clock: Timer?
  private var end = Date.distantFuture
  private var isOver = false

  init(done: @escaping (Answer) -> Void) { self.done = done }

  /// False when the app refuses the login.
  func open(_ text: String) -> Bool {
    let rules = Logins(try! String(contentsOf: Bundle.main.url(forResource: "logins", withExtension: "txt")!, encoding: .utf8))
    guard let wish = try? JSONDecoder().decode(Wish.self, from: Data(text.utf8)),
      rules.permits(start: wish.start, site: wish.site, domains: wish.domains, cookies: wish.needed + wish.optional)
    else {
      finish(Answer(error: "This app does not permit the login that the server asks for. Update the app."))
      return false
    }
    self.wish = wish
    name = wish.name
    missing = wish.needed
    let c = WKWebViewConfiguration()
    c.websiteDataStore = .nonPersistent()  // Its own cookies, only in the memory.
    web = WKWebView(frame: .zero, configuration: c)
    web.navigationDelegate = self
    web.uiDelegate = self
    web.allowsBackForwardNavigationGestures = true
    web.load(URLRequest(url: URL(string: wish.start)!))
    end = Date(timeIntervalSinceNow: Self.limitMinutes * 60)
    clock = Timer.scheduledTimer(withTimeInterval: 0.5, repeats: true) { [weak self] _ in self?.look() }
    return true
  }

  /// The user closed the window, or a new login starts.
  func close() { finish(Answer()) }

  private func finish(_ answer: Answer) {
    if isOver { return }
    isOver = true
    clock?.invalidate()
    web?.stopLoading()
    dismiss()
    (show, dismiss, web) = ({ _, _ in }, {}, nil)
    done(answer)
  }

  /// Looks at the address and at the names of the cookies until the login is complete.
  private func look() {
    web.configuration.websiteDataStore.httpCookieStore.getAllCookies { [weak self] in self?.look(at: $0) }
  }

  private func look(at all: [HTTPCookie]) {
    if isOver { return }
    let at = web.url?.absoluteString ?? ""
    let found = Logins.cookies(all, of: wish.site, named: wish.needed + wish.optional)
    missing = wish.needed.filter { found[$0] == nil }
    let isReady = !web.isLoading && Logins.isIn(at, wish.domains) && !Logins.isUnfinished(at, wish.unfinished)
    if missing.isEmpty && isReady { return finish(Answer(cookies: found)) }
    if Date() > end { return finish(Answer(error: late())) }
    if Logins.isRefused(at) { problem = "Google refused this window. Tutti cannot change that." }
    show(Logins.place(at), problem ?? progress())
  }

  private func progress() -> String {
    if missing.isEmpty { return "You are logged in. Finish what this page asks." }
    return "Log in on this page. Tutti waits for \(missing.joined(separator: ", "))."
  }

  private func late() -> String {
    let names = missing.isEmpty ? "" : " The page did not give \(missing.joined(separator: ", "))."
    return "The login took longer than \(Int(Self.limitMinutes)) minutes.\(names)"
  }

  // MARK: the pages

  func webView(
    _: WKWebView, decidePolicyFor a: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void
  ) {
    let to = a.request.url?.absoluteString ?? ""
    if let frame = a.targetFrame, !frame.isMainFrame {
      let isSafe = ["https", "about", "data", "blob"].contains(a.request.url?.scheme ?? "")
      return decisionHandler(isSafe ? .allow : .cancel)
    }
    if Logins.isIn(to, wish.domains) { return decisionHandler(.allow) }
    decisionHandler(.cancel)
    let host = Logins.host(to)
    let what = host.isEmpty ? "This link" : host
    problem = "\(what) is not a part of this login, so Tutti did not open it. Log in with the password of the network."
  }

  func webView(
    _: WKWebView, decidePolicyFor r: WKNavigationResponse,
    decisionHandler: @escaping (WKNavigationResponsePolicy) -> Void
  ) {
    if r.isForMainFrame, let answer = r.response as? HTTPURLResponse, answer.statusCode >= 400 {
      problem = "\(answer.url?.host ?? "") answered with the error \(answer.statusCode). It can refuse a window in an app."
    }
    decisionHandler(r.canShowMIMEType ? .allow : .cancel)
  }

  /// A page that opens a new window continues in this one.
  func webView(
    _: WKWebView, createWebViewWith _: WKWebViewConfiguration, for a: WKNavigationAction, windowFeatures _: WKWindowFeatures
  ) -> WKWebView? {
    if a.targetFrame == nil { web?.load(a.request) }
    return nil
  }

  func webView(_: WKWebView, didStartProvisionalNavigation _: WKNavigation!) { problem = nil }

  func webView(_: WKWebView, didFailProvisionalNavigation _: WKNavigation!, withError e: Error) {
    let e = e as NSError
    if e.code == NSURLErrorCancelled || e.domain == "WebKitErrorDomain" { return }
    problem = "The page did not open: \(e.localizedDescription)"
  }

  func webViewWebContentProcessDidTerminate(_: WKWebView) {
    finish(Answer(error: "The login page stopped. Try again."))
  }
}
