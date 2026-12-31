// What the Mac app and the iPhone app have in common: the window for the web app
// of the server, and what WebKit does not give to a page in an app.
import AVFoundation
import Contacts
import UserNotifications
import WebKit

class Page: NSObject, WKNavigationDelegate, WKUIDelegate, WKDownloadDelegate, WKScriptMessageHandler,
  UNUserNotificationCenterDelegate
{
  let server = URL(string: Bundle.main.object(forInfoDictionaryKey: "TuttiServer") as! String)!
  let center = UNUserNotificationCenter.current()
  var page: WKWebView!
  var failed = false
  /// What the user touched before the page was ready.
  var target = ""
  var ready = false
  var files: [WKDownload: URL] = [:]
  /// One new contact after the other, so the second one finds the first one.
  let newContacts = DispatchQueue(label: "contacts")
  /// The login page that is open.
  var login: LoginPage?

  // MARK: what each system does in its own way

  /// Where the user permits the contacts after a refusal.
  var contactSettings: String { "" }
  func openOutside(_: URL) {}
  func show() {}
  func setBadge(_: Int) {}
  /// The place of a new file with this name.
  func place(_ name: String) -> URL { FileManager.default.temporaryDirectory.appendingPathComponent(name) }
  func didSave(_: URL) {}
  func tell(_ title: String, _ text: String) {}
  /// False when the page shows no notification, because another way brings it.
  func mayNotify() -> Bool { true }
  /// Shows the login page of a network in a window of its own.
  func show(_: LoginPage) {}
  /// A message of page.js for one system only.
  func other(_ kind: String, _: [String: Any]) {}

  // MARK: the page

  func makePage(_ permission: String, _ change: (WKWebViewConfiguration) -> Void) {
    let c = WKWebViewConfiguration()
    c.limitsNavigationsToAppBoundDomains = true  // WKAppBoundDomains in Info.plist
    c.mediaTypesRequiringUserActionForPlayback = []
    c.preferences.inactiveSchedulingPolicy = .none
    c.preferences.isElementFullscreenEnabled = true  // For the button of a video.
    change(c)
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
    load()
  }

  @objc func load() {
    failed = false
    ready = false
    // The service worker of a browser opens the page in the same way.
    page.load(URLRequest(url: target.isEmpty ? server : server.appending(queryItems: [.init(name: "chat", value: target)])))
    target = ""
  }

  func isOurs(_ u: URL) -> Bool { u.scheme == server.scheme && u.host == server.host && u.port == server.port }

  /// Opens a link in the browser or in the app that it belongs to.
  func leave(_ u: URL) {
    let closed = ["file", "javascript", "data", "blob", "about"]
    if let scheme = u.scheme?.lowercased(), !closed.contains(scheme) { openOutside(u) }
  }

  func webView(
    _: WKWebView, decidePolicyFor a: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void
  ) {
    guard let u = a.request.url else { return decisionHandler(.cancel) }
    if a.shouldPerformDownload { return decisionHandler(u.scheme == "blob" || isOurs(u) ? .download : .cancel) }
    if isOurs(u) || u.absoluteString == "about:blank" { return decisionHandler(.allow) }
    decisionHandler(.cancel)
    if a.targetFrame?.isMainFrame ?? true { leave(u) }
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
    if let u = a.request.url, !isOurs(u) { leave(u) }
    return nil
  }

  func webView(_: WKWebView, didFailProvisionalNavigation _: WKNavigation!, withError e: Error) {
    let e = e as NSError
    if e.code == NSURLErrorCancelled || e.domain == "WebKitErrorDomain" { return }
    failed = true
    page.loadHTMLString(
      """
      <meta name="viewport" content="width=device-width"><meta name="color-scheme" content="light dark">\
      <body style="font: 17px system-ui; display: grid; place-content: center; height: 90vh; text-align: center">\
      <p>Tutti does not answer. Make sure that this device has a connection.</p><p><a href="\(server)">Try again</a></p>
      """, baseURL: nil)
  }

  func webView(_: WKWebView, didFinish _: WKNavigation!) { ready = !failed }

  /// The user came back, so the connection is maybe back too.
  func retry() {
    if failed { load() }
  }

  func webViewWebContentProcessDidTerminate(_: WKWebView) { load() }

  func webView(
    _: WKWebView, requestMediaCapturePermissionFor origin: WKSecurityOrigin, initiatedByFrame _: WKFrameInfo,
    type: WKMediaCaptureType, decisionHandler: @escaping (WKPermissionDecision) -> Void
  ) {
    // The system then asks its own question one time.
    decisionHandler(origin.host == server.host && type == .microphone ? .grant : .deny)
  }

  // MARK: the downloads

  func webView(_: WKWebView, navigationAction _: WKNavigationAction, didBecome d: WKDownload) { d.delegate = self }
  func webView(_: WKWebView, navigationResponse _: WKNavigationResponse, didBecome d: WKDownload) { d.delegate = self }

  func download(
    _ d: WKDownload, decideDestinationUsing _: URLResponse, suggestedFilename: String,
    completionHandler: @escaping (URL?) -> Void
  ) {
    let file = place((suggestedFilename as NSString).lastPathComponent)
    files[d] = file
    completionHandler(file)
  }

  func downloadDidFinish(_ d: WKDownload) {
    if let file = files.removeValue(forKey: d) { didSave(file) }
  }

  func download(_ d: WKDownload, didFailWithError e: Error, resumeData _: Data?) {
    files[d] = nil
    tell("Tutti did not save the file", e.localizedDescription)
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
    case "mayContacts":
      call("tuttiContactsMay", mayReadContacts() ? "yes" : "no")
    case "addContact":
      addContact(d["contact"] as? [String: Any] ?? [:]) { self.call("tuttiContactAdded", $0) }
    case "login":
      openLogin(id, d["wish"] as? String ?? "")
    case "closeLogin":
      login?.close()
    case "badge":
      let count = d["count"] as? Int ?? 0
      setBadge(count)
    case "close":
      center.removeDeliveredNotifications(withIdentifiers: [id])
    case "notify":
      guard mayNotify() else { return }
      let content = UNMutableNotificationContent()
      content.fill(
        title: d["title"] as? String ?? "", body: d["body"] as? String ?? "", target: d["target"] as? String ?? "",
        silent: d["silent"] as? Bool ?? false)
      let buttons = (d["actions"] as? [[String: String]] ?? []).map { ($0["id"] ?? "", $0["title"] ?? "") }
      content.add(buttons: buttons) {
        self.center.add(UNNotificationRequest(identifier: id, content: content, trigger: nil))
      }
    default: other(kind, d)
    }
  }

  // MARK: the login page of a network

  func openLogin(_ id: String, _ wish: String) {
    login?.close()
    let new = LoginPage { [weak self] answer in
      self?.login = nil
      self?.call("tuttiLoginEnded", id, String(data: try! JSONEncoder().encode(answer), encoding: .utf8)!)
    }
    guard new.open(wish) else { return }
    login = new
    show(new)
  }

  // MARK: the contacts

  /// Gives the address book as JSON. The first time, the system asks for the permission.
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
            "Tutti has no permission to read your contacts. Permit it in \(self.contactSettings)."
        }
        let text = String(data: try! JSONEncoder().encode(book), encoding: .utf8)!
        DispatchQueue.main.async { then(text) }
      }
    }
  }

  /// Tells if the user permits it. It asks nothing. An iPhone can also permit only some contacts.
  func mayReadContacts() -> Bool {
    ![.notDetermined, .denied, .restricted].contains(CNContactStore.authorizationStatus(for: .contacts))
  }

  /// Adds a contact of the page to the address book, and gives the answer as JSON. The first time,
  /// the system asks for the permission.
  func addContact(_ values: [String: Any], _ then: @escaping (String) -> Void) {
    struct Answer: Encodable {
      var added = false
      var error: String?
    }
    let store = CNContactStore()
    store.requestAccess(for: .contacts) { granted, _ in
      self.newContacts.async {
        var answer = Answer()
        if granted {
          do { answer.added = try store.add(self.contact(values)) } catch { answer.error = error.localizedDescription }
        } else {
          answer.error = "Tutti has no permission to add a contact. Permit it in \(self.contactSettings)."
        }
        let text = String(data: try! JSONEncoder().encode(answer), encoding: .utf8)!
        DispatchQueue.main.async { then(text) }
      }
    }
  }

  /// The contact that page.js describes. shell.ts of the client has its form.
  private func contact(_ values: [String: Any]) -> CNMutableContact {
    let c = CNMutableContact()
    c.givenName = values["firstName"] as? String ?? ""
    c.familyName = values["lastName"] as? String ?? ""
    c.phoneNumbers = (values["phones"] as? [String] ?? []).map {
      CNLabeledValue(label: CNLabelPhoneNumberMobile, value: CNPhoneNumber(stringValue: $0))
    }
    c.emailAddresses = (values["emails"] as? [String] ?? []).map {
      CNLabeledValue(label: CNLabelOther, value: $0 as NSString)
    }
    c.imageData = (values["photo"] as? String).flatMap { Data(base64Encoded: $0) }
    return c
  }

  func userNotificationCenter(
    _: UNUserNotificationCenter, willPresent _: UNNotification,
    withCompletionHandler done: @escaping (UNNotificationPresentationOptions) -> Void
  ) { done([.banner, .list, .sound]) }

  func userNotificationCenter(
    _: UNUserNotificationCenter, didReceive r: UNNotificationResponse, withCompletionHandler done: @escaping () -> Void
  ) {
    DispatchQueue.main.async {
      self.open(r)
      done()
    }
  }

  /// Does what the user selected on a notification.
  func open(_ r: UNNotificationResponse) {
    let button = r.actionIdentifier == UNNotificationDefaultActionIdentifier ? "" : r.actionIdentifier
    let request = r.notification.request
    let target = request.content.userInfo["target"] as? String ?? ""
    if !["archive", "read", "mutehour", "onlynamed"].contains(button) { show() }
    if ready { return call("tuttiClicked", request.identifier, button, target) }
    self.target = target.isEmpty || button.isEmpty ? target : "\(target)#\(button)"
    if page != nil { load() }
  }
}

extension CNContactStore {
  /// Adds a contact where the system puts the new ones. It returns false, and changes nothing, when
  /// a contact has one of the addresses.
  fileprivate func add(_ c: CNMutableContact) throws -> Bool {
    let searches =
      c.phoneNumbers.map { CNContact.predicateForContacts(matching: $0.value) }
      + c.emailAddresses.map { CNContact.predicateForContacts(matchingEmailAddress: $0.value as String) }
    for search in searches {
      if try !unifiedContacts(matching: search, keysToFetch: []).isEmpty { return false }
    }
    let request = CNSaveRequest()
    request.add(c, toContainerWithIdentifier: nil)
    try execute(request)
    return true
  }
}
