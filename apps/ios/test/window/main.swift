// The login window for the test of internal/connector/bridge, which gives it a
// simulated website. It prints each state one time, then the answer, then if the
// page is still in the memory.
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
weak var page: WKWebView?
let login = LoginPage { answer in
  print(String(data: try! JSONEncoder().encode(answer), encoding: .utf8)!)
  Timer.scheduledTimer(withTimeInterval: 0.1, repeats: true) { _ in
    if page != nil { return }
    print("The page is gone.")
    exit(0)
  }
  Timer.scheduledTimer(withTimeInterval: 10, repeats: false) { _ in exit(1) }
}
var last = ""
login.show = { address, state in
  if last != address + state { print(address, state) }
  last = address + state
}
NSApplication.shared.setActivationPolicy(.prohibited)
let opens = autoreleasepool {
  let opens = login.open(CommandLine.arguments[1])
  page = login.web
  page?.configuration.preferences.inactiveSchedulingPolicy = .none  // No screen shows it.
  return opens
}
if opens { NSApp.run() }
