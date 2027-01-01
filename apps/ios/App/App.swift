// A window for the web app of the server. It holds no screen of Tutti, so a
// change of the web app needs no new version.
import UIKit
import WebKit

@main final class App: UIResponder, UIApplicationDelegate {
  func application(
    _: UIApplication, configurationForConnecting s: UISceneSession, options _: UIScene.ConnectionOptions
  ) -> UISceneConfiguration {
    let c = UISceneConfiguration(name: nil, sessionRole: s.role)
    c.delegateClass = Window.self
    return c
  }

  // The answers of Apple about the address of this phone.
  static var answer: ((Result<Data, Error>) -> Void)?
  func application(_: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken t: Data) { App.answer?(.success(t)) }
  func application(_: UIApplication, didFailToRegisterForRemoteNotificationsWithError e: Error) { App.answer?(.failure(e)) }
}

final class Window: Page, UIWindowSceneDelegate {
  var window: UIWindow?
  let screen = Screen()
  var color: NSKeyValueObservation?
  /// True when Apple brings the notifications.
  var hasPush = false

  func scene(_ s: UIScene, willConnectTo _: UISceneSession, options o: UIScene.ConnectionOptions) {
    guard let s = s as? UIWindowScene else { return }
    center.delegate = self
    window = UIWindow(windowScene: s)
    window?.rootViewController = screen
    window?.makeKeyAndVisible()
    if let r = o.notificationResponse { open(r) }  // It started the app.
    permission { self.start($0) }
  }

  func start(_ permission: String) {
    NotificationCenter.default.addObserver(forName: FocusSpace.changed, object: nil, queue: .main) { [weak self] _ in
      self?.tellFocus()
    }
    makePage(permission) {
      $0.allowsInlineMediaPlayback = true
      $0.userContentController.addUserScript(
        WKUserScript(source: "var tuttiIsPhone = true;", injectionTime: .atDocumentStart, forMainFrameOnly: true))
    }
    page.scrollView.contentInsetAdjustmentBehavior = .never
    page.translatesAutoresizingMaskIntoConstraints = false
    let view = screen.view!
    view.addSubview(page)
    NSLayoutConstraint.activate([
      page.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor),
      page.leadingAnchor.constraint(equalTo: view.safeAreaLayoutGuide.leadingAnchor),
      page.trailingAnchor.constraint(equalTo: view.safeAreaLayoutGuide.trailingAnchor),
      // The page ends above the keyboard, so the send bar stays visible.
      page.bottomAnchor.constraint(equalTo: view.keyboardLayoutGuide.topAnchor),
    ])
    // The bars of the phone have the color that the user selected in Tutti.
    color = page.observe(\.underPageBackgroundColor, options: .initial) { [screen] page, _ in
      screen.paint(page.underPageBackgroundColor)
    }
  }

  /// Gives the page the space of the Focus that is on, or nothing.
  func tellFocus() { call("tuttiFocus", FocusSpace.now) }

  func sceneDidBecomeActive(_: UIScene) { retry() }

  // MARK: what an iPhone does in its own way

  override var contactSettings: String { "Settings, Apps, Tutti, Contacts" }
  override func openOutside(_ u: URL) { UIApplication.shared.open(u) }
  override func setBadge(_ count: Int) { center.setBadgeCount(count) }

  /// Apple brings the same notification, also a short time after the user left the app.
  override func mayNotify() -> Bool { !hasPush }

  override func other(_ kind: String, _: [String: Any]) {
    switch kind {
    case "push":
      App.answer = { self.answer($0) }
      UIApplication.shared.registerForRemoteNotifications()
    case "focus": tellFocus()
    case "pushStop":
      hasPush = false
      Secret.forget()
      UIApplication.shared.unregisterForRemoteNotifications()
    default: break
    }
  }

  /// Gives the hub, through the page, what it needs to send to this phone.
  func answer(_ r: Result<Data, Error>) {
    var values: [String: String]
    switch r {
    case .failure(let e): values = ["error": "Apple gave no address to this phone. \(e.localizedDescription)"]
    case .success(let token):
      var secret = Secret.kept()
      if secret == nil {
        let new = Secret()
        if new.keep() { secret = new }
      }
      hasPush = secret != nil
      values =
        secret.map {
          [
            "id": token.map { String(format: "%02x", $0) }.joined(), "key": $0.open.base64EncodedString(),
            "auth": $0.auth.base64EncodedString(),
          ]
        } ?? ["error": "The phone cannot keep a key."]
    }
    call("tuttiPushed", String(data: try! JSONEncoder().encode(values), encoding: .utf8)!)
  }

  override func userNotificationCenter(
    _: UNUserNotificationCenter, willPresent n: UNNotification,
    withCompletionHandler done: @escaping (UNNotificationPresentationOptions) -> Void
  ) {
    let isHidden = n.request.trigger is UNPushNotificationTrigger && !n.request.content.showsInFront
    done(isHidden ? [] : [.banner, .list, .sound])
  }

  /// Each file has its own folder, because two files can have the same name.
  override func place(_ name: String) -> URL {
    let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    try? FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
    return folder.appendingPathComponent(name)
  }

  /// An iPhone has no folder for downloads that is always the right one, so the user selects.
  override func didSave(_ file: URL) {
    let sheet = UIActivityViewController(activityItems: [file], applicationActivities: nil)
    sheet.completionWithItemsHandler = { _, _, _, _ in
      try? FileManager.default.removeItem(at: file.deletingLastPathComponent())
    }
    screen.present(sheet, animated: true)
  }

  /// The bar shows the address of the page, so nothing can hide it.
  override func show(_ login: LoginPage) {
    let inside = UIViewController()
    inside.view = login.web
    let close = UIAction { [weak login] _ in login?.close() }
    inside.navigationItem.leftBarButtonItem = UIBarButtonItem(systemItem: .close, primaryAction: close)
    let bar = UINavigationController(rootViewController: inside)
    bar.modalPresentationStyle = .fullScreen
    login.show = { inside.title = $0; inside.navigationItem.prompt = $1 }
    login.dismiss = { bar.dismiss(animated: true) }
    screen.present(bar, animated: true)
  }

  override func tell(_ title: String, _ text: String) {
    let alert = UIAlertController(title: title, message: text, preferredStyle: .alert)
    alert.addAction(UIAlertAction(title: "OK", style: .default))
    screen.present(alert, animated: true)
  }
}

final class Screen: UIViewController {
  private var isDark = true
  override var preferredStatusBarStyle: UIStatusBarStyle { isDark ? .lightContent : .darkContent }

  func paint(_ color: UIColor) {
    view.backgroundColor = color
    var white: CGFloat = 0
    color.getWhite(&white, alpha: nil)
    isDark = white < 0.5
    setNeedsStatusBarAppearanceUpdate()
  }
}
