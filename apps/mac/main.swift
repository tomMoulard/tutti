// A window for the web app of the server. It holds no screen of Tutti, so a
// change of the web app needs no new install.
import AVFoundation
import AppKit
import Contacts
import UserNotifications
import WebKit

final class App: NSObject, NSApplicationDelegate, NSWindowDelegate, WKNavigationDelegate, WKUIDelegate,
  WKDownloadDelegate, WKScriptMessageHandler, UNUserNotificationCenterDelegate
{
  let server = URL(string: Bundle.main.object(forInfoDictionaryKey: "TuttiServer") as! String)!
  let center = UNUserNotificationCenter.current()
  var window: NSWindow!
  var page: WKWebView!
  var failed = false
  // Without it, macOS slows the app down while its window is closed, and the
  // notifications arrive late.
  var awake: NSObjectProtocol?
  var files: [WKDownload: URL] = [:]

  func applicationDidFinishLaunching(_: Notification) {
    awake = ProcessInfo.processInfo.beginActivity(
      options: .userInitiatedAllowingIdleSystemSleep, reason: "Tutti receives messages")
    center.delegate = self
    NSApp.mainMenu = menu()
    window = NSWindow(
      contentRect: NSRect(x: 0, y: 0, width: 1200, height: 800),
      styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
    window.title = "Tutti"
    window.minSize = NSSize(width: 380, height: 480)
    window.isReleasedWhenClosed = false
    window.delegate = self
    window.center()
    window.setFrameAutosaveName("main")
    permission { self.start($0) }
  }

  func start(_ permission: String) {
    let c = WKWebViewConfiguration()
    c.limitsNavigationsToAppBoundDomains = true  // WKAppBoundDomains in Info.plist
    c.mediaTypesRequiringUserActionForPlayback = []
    c.preferences.inactiveSchedulingPolicy = .none
    c.preferences.isElementFullscreenEnabled = true  // For the button of a video.
    let script =
      "var tuttiPermission = \"\(permission)\";\n"
      + (try! String(contentsOf: Bundle.main.url(forResource: "page", withExtension: "js")!, encoding: .utf8))
    c.userContentController.addUserScript(
      WKUserScript(source: script, injectionTime: .atDocumentStart, forMainFrameOnly: true))
    c.userContentController.add(self, name: "tutti")
    page = WKWebView(frame: .zero, configuration: c)
    page.navigationDelegate = self
    page.uiDelegate = self
    page.allowsBackForwardNavigationGestures = false  // The page has its own swipes.
    window.contentView = page
    window.makeFirstResponder(page)
    load()
    #if CHECK
      check()
    #else
      window.makeKeyAndOrderFront(nil)
      NSApp.activate()
    #endif
  }

  @objc func load() {
    failed = false
    page.load(URLRequest(url: server))
  }

  func isOurs(_ u: URL) -> Bool { u.scheme == server.scheme && u.host == server.host && u.port == server.port }

  /// Opens a link in the browser or in the app that it belongs to.
  func openOutside(_ u: URL) {
    let closed = ["file", "javascript", "data", "blob", "about"]
    if let scheme = u.scheme?.lowercased(), !closed.contains(scheme) { NSWorkspace.shared.open(u) }
  }

  // MARK: the window

  /// Closing the window keeps Tutti open, so that notifications arrive.
  func windowShouldClose(_: NSWindow) -> Bool {
    NSApp.hide(nil)
    return false
  }

  func applicationShouldHandleReopen(_: NSApplication, hasVisibleWindows: Bool) -> Bool {
    show()
    return false
  }

  /// "Open Tutti" on the landing page. The address only opens the app, and a
  /// new start shows the window itself.
  func application(_: NSApplication, open _: [URL]) {
    if page != nil { show() }
  }

  func applicationDidBecomeActive(_: Notification) {
    if failed { load() }
  }

  func show() {
    NSApp.activate()
    window.makeKeyAndOrderFront(nil)
  }

  func menu() -> NSMenu {
    let bar = NSMenu()
    func add(_ title: String, _ items: [(String, Selector, String)?]) {
      let m = NSMenu(title: title)
      for item in items {
        if let (name, action, key) = item {
          m.addItem(withTitle: name, action: action, keyEquivalent: key)
        } else {
          m.addItem(.separator())
        }
      }
      let top = NSMenuItem()
      top.submenu = m
      bar.addItem(top)
    }
    add("Tutti", [
      ("About Tutti", #selector(NSApplication.orderFrontStandardAboutPanel(_:)), ""), nil,
      ("Hide Tutti", #selector(NSApplication.hide(_:)), "h"),
      ("Quit Tutti", #selector(NSApplication.terminate(_:)), "q"),
    ])
    add("Edit", [
      ("Undo", Selector(("undo:")), "z"), ("Redo", Selector(("redo:")), "Z"), nil,
      ("Cut", #selector(NSText.cut(_:)), "x"), ("Copy", #selector(NSText.copy(_:)), "c"),
      ("Paste", #selector(NSText.paste(_:)), "v"), ("Select All", #selector(NSText.selectAll(_:)), "a"),
    ])
    add("Window", [
      ("Load Again", #selector(load), "r"), nil,
      ("Close", #selector(NSWindow.performClose(_:)), "w"),
      ("Minimize", #selector(NSWindow.performMiniaturize(_:)), "m"),
      ("Full Screen", #selector(NSWindow.toggleFullScreen(_:)), "f"),
    ])
    bar.items[2].submenu?.items.last?.keyEquivalentModifierMask = [.command, .control]
    return bar
  }

  // MARK: the page

  func webView(
    _: WKWebView, decidePolicyFor a: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void
  ) {
    guard let u = a.request.url else { return decisionHandler(.cancel) }
    if a.shouldPerformDownload { return decisionHandler(u.scheme == "blob" || isOurs(u) ? .download : .cancel) }
    if isOurs(u) || u.absoluteString == "about:blank" { return decisionHandler(.allow) }
    decisionHandler(.cancel)
    if a.targetFrame?.isMainFrame ?? true { openOutside(u) }
  }

  func webView(
    _: WKWebView, decidePolicyFor r: WKNavigationResponse,
    decisionHandler: @escaping (WKNavigationResponsePolicy) -> Void
  ) {
    decisionHandler(r.canShowMIMEType ? .allow : .download)
  }

  /// A new window: the page then opens its own chats in this one.
  func webView(
    _: WKWebView, createWebViewWith _: WKWebViewConfiguration, for a: WKNavigationAction, windowFeatures _: WKWindowFeatures
  ) -> WKWebView? {
    if let u = a.request.url, !isOurs(u) { openOutside(u) }
    return nil
  }

  func webView(_: WKWebView, didFailProvisionalNavigation _: WKNavigation!, withError e: Error) {
    let e = e as NSError
    if e.code == NSURLErrorCancelled || e.domain == "WebKitErrorDomain" { return }
    failed = true
    page.loadHTMLString(
      """
      <meta name="color-scheme" content="light dark"><body style="font: 17px system-ui; display: grid; place-content: center; \
      height: 90vh; text-align: center"><p>Tutti does not answer. Make sure that this Mac has a connection.</p>\
      <p>Press Command and R to try again.</p>
      """, baseURL: nil)
  }

  func webViewWebContentProcessDidTerminate(_: WKWebView) { load() }

  func webView(
    _: WKWebView, requestMediaCapturePermissionFor origin: WKSecurityOrigin, initiatedByFrame _: WKFrameInfo,
    type: WKMediaCaptureType, decisionHandler: @escaping (WKPermissionDecision) -> Void
  ) {
    // macOS then asks its own question one time.
    decisionHandler(origin.host == server.host && type == .microphone ? .grant : .deny)
  }

  func webView(
    _: WKWebView, runOpenPanelWith p: WKOpenPanelParameters, initiatedByFrame _: WKFrameInfo,
    completionHandler: @escaping ([URL]?) -> Void
  ) {
    let panel = NSOpenPanel()
    panel.allowsMultipleSelection = p.allowsMultipleSelection
    panel.canChooseDirectories = p.allowsDirectories
    panel.beginSheetModal(for: window) { completionHandler($0 == .OK ? panel.urls : nil) }
  }

  // MARK: the downloads

  func webView(_: WKWebView, navigationAction _: WKNavigationAction, didBecome d: WKDownload) { d.delegate = self }
  func webView(_: WKWebView, navigationResponse _: WKNavigationResponse, didBecome d: WKDownload) { d.delegate = self }

  func download(
    _ d: WKDownload, decideDestinationUsing _: URLResponse, suggestedFilename: String,
    completionHandler: @escaping (URL?) -> Void
  ) {
    let folder = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask)[0]
    let name = (suggestedFilename as NSString).lastPathComponent as NSString
    var file = folder.appendingPathComponent(name as String)
    var n = 1
    while FileManager.default.fileExists(atPath: file.path) {
      n += 1
      let end = name.pathExtension.isEmpty ? "" : "." + name.pathExtension
      file = folder.appendingPathComponent("\(name.deletingPathExtension) \(n)\(end)")
    }
    files[d] = file
    completionHandler(file)
  }

  func downloadDidFinish(_ d: WKDownload) {
    guard let file = files.removeValue(forKey: d) else { return }
    // The Downloads folder in the Dock then moves, as with a browser.
    DistributedNotificationCenter.default().post(
      name: .init("com.apple.DownloadFileFinished"), object: file.resolvingSymlinksInPath().path)
  }

  func download(_ d: WKDownload, didFailWithError e: Error, resumeData _: Data?) {
    files[d] = nil
    let alert = NSAlert()
    alert.messageText = "Tutti did not save the file"
    alert.informativeText = e.localizedDescription
    alert.beginSheetModal(for: window)
  }

  // MARK: the notifications

  func permission(_ then: @escaping (String) -> Void) {
    center.getNotificationSettings { s in
      let answers: [UNAuthorizationStatus: String] = [.notDetermined: "default", .denied: "denied"]
      DispatchQueue.main.async { then(answers[s.authorizationStatus] ?? "granted") }
    }
  }

  /// Calls a function of page.js.
  func call(_ name: String, _ values: String...) {
    let list = String(data: try! JSONEncoder().encode(values), encoding: .utf8)!
    page.evaluateJavaScript("\(name)(...\(list))")
  }

  func userContentController(_: WKUserContentController, didReceive m: WKScriptMessage) {
    guard m.frameInfo.isMainFrame, m.frameInfo.securityOrigin.host == server.host,
      let d = m.body as? [String: Any], let kind = d["kind"] as? String
    else { return }
    let id = d["id"] as? String ?? ""
    switch kind {
    case "ask":
      center.requestAuthorization(options: [.alert, .sound, .badge]) { _, _ in
        self.permission { self.call("tuttiAllowed", $0) }
      }
    case "contacts":
      readContacts { self.call("tuttiContactsRead", $0) }
    case "badge":
      let count = d["count"] as? Int ?? 0
      NSApp.dockTile.badgeLabel = count > 0 ? String(count) : nil
    case "close":
      center.removeDeliveredNotifications(withIdentifiers: [id])
    case "notify":
      let actions = (d["actions"] as? [[String: String]] ?? []).map {
        UNNotificationAction(identifier: $0["id"] ?? "", title: $0["title"] ?? "")
      }
      let content = UNMutableNotificationContent()
      content.title = d["title"] as? String ?? ""
      content.body = d["body"] as? String ?? ""
      if d["silent"] as? Bool != true { content.sound = .default }
      // macOS keeps the notification longer than the page lives, so it keeps the target too.
      content.userInfo = ["target": d["target"] as? String ?? ""]
      // The same buttons always have the same name.
      content.categoryIdentifier = actions.map(\.identifier).joined(separator: ",")
      center.getNotificationCategories { old in
        let new = UNNotificationCategory(
          identifier: content.categoryIdentifier, actions: actions, intentIdentifiers: [])
        self.center.setNotificationCategories(old.filter { $0.identifier != new.identifier }.union([new]))
        self.center.add(UNNotificationRequest(identifier: id, content: content, trigger: nil))
      }
    default: break
    }
  }

  // MARK: the contacts

  /// Gives the address book as JSON. The first time, macOS asks for the permission.
  func readContacts(_ then: @escaping (String) -> Void) {
    struct Person: Encodable {
      var name: String
      var phones: [String]
      var emails: [String]
      var photo: Data?  // JSON has it as base64.
    }
    struct Book: Encodable {
      var region = Locale.current.region?.identifier ?? ""
      var contacts: [Person] = []
      var error: String?
    }
    let store = CNContactStore()
    store.requestAccess(for: .contacts) { granted, _ in
      DispatchQueue.global(qos: .userInitiated).async {
        var book = Book()
        let keys = [
          CNContactFormatter.descriptorForRequiredKeys(for: .fullName),
          CNContactOrganizationNameKey as CNKeyDescriptor,
          CNContactPhoneNumbersKey as CNKeyDescriptor,
          CNContactEmailAddressesKey as CNKeyDescriptor,
          CNContactThumbnailImageDataKey as CNKeyDescriptor,
        ]
        if granted {
          do {
            try store.enumerateContacts(with: CNContactFetchRequest(keysToFetch: keys)) { c, _ in
              book.contacts.append(
                Person(
                  name: CNContactFormatter.string(from: c, style: .fullName) ?? c.organizationName,
                  phones: c.phoneNumbers.map { $0.value.stringValue },
                  emails: c.emailAddresses.map { $0.value as String },
                  photo: c.thumbnailImageData))
            }
          } catch { book.error = error.localizedDescription }
        } else {
          book.error =
            "Tutti has no permission to read your contacts. Permit it in System Settings, Privacy & Security, Contacts."
        }
        let text = String(data: try! JSONEncoder().encode(book), encoding: .utf8)!
        DispatchQueue.main.async { then(text) }
      }
    }
  }

  func userNotificationCenter(
    _: UNUserNotificationCenter, willPresent _: UNNotification,
    withCompletionHandler done: @escaping (UNNotificationPresentationOptions) -> Void
  ) { done([.banner, .list, .sound]) }

  func userNotificationCenter(
    _: UNUserNotificationCenter, didReceive r: UNNotificationResponse, withCompletionHandler done: @escaping () -> Void
  ) {
    let button = r.actionIdentifier == UNNotificationDefaultActionIdentifier ? "" : r.actionIdentifier
    let request = r.notification.request
    let target = request.content.userInfo["target"] as? String ?? ""
    DispatchQueue.main.async {
      if button != "archive" && button != "read" { self.show() }
      if self.page != nil { self.call("tuttiClicked", request.identifier, button, target) }
      done()
    }
  }

  #if CHECK
    /// For scripts/build-mac.sh with CHECK: tells what the page finds, takes a
    /// picture of it, and stops. No window opens.
    func check() {
      DispatchQueue.main.asyncAfter(deadline: .now() + 8) {
        let question = """
          return JSON.stringify({ at: location.href, text: document.body.innerText.slice(0, 200),
            permission: Notification.permission, worker: "serviceWorker" in navigator,
            workers: "serviceWorker" in navigator ? (await navigator.serviceWorker.getRegistrations()).length : 0,
            badge: typeof navigator.setAppBadge, microphone: Boolean(navigator.mediaDevices?.getUserMedia) })
          """
        self.page.callAsyncJavaScript(question, in: nil, in: .page) { answer in
          print(answer)
          self.page.takeSnapshot(with: nil) { image, _ in
            let bits = image.flatMap { $0.tiffRepresentation }.flatMap { NSBitmapImageRep(data: $0) }
            try? bits?.representation(using: .png, properties: [:])?
              .write(to: URL(fileURLWithPath: ProcessInfo.processInfo.environment["PICTURE"]!))
            exit(0)
          }
        }
      }
    }
  #endif
}

let app = App()
NSApplication.shared.delegate = app
#if CHECK
  NSApp.setActivationPolicy(.accessory)
#endif
NSApp.run()
