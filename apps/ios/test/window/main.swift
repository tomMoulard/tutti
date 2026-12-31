// The login window for the test of internal/connector/bridge, which gives it a
// simulated website. It prints each state one time, then the answer.
import AppKit
import WebKit

extension LoginPage {
  // The certificate of the simulated website is not a real one.
  func webView(
    _: WKWebView, didReceive c: URLAuthenticationChallenge,
    completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void
  ) { completionHandler(.useCredential, c.protectionSpace.serverTrust.map(URLCredential.init(trust:))) }
}

setbuf(stdout, nil)
let login = LoginPage { answer in
  print(String(data: try! JSONEncoder().encode(answer), encoding: .utf8)!)
  exit(0)
}
var last = ""
login.show = { address, state in
  if last != address + state { print(address, state) }
  last = address + state
}
NSApplication.shared.setActivationPolicy(.prohibited)
if login.open(CommandLine.arguments[1]) {
  login.web.configuration.preferences.inactiveSchedulingPolicy = .none  // No screen shows it.
  NSApp.run()
}
