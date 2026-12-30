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
}

final class Window: Page, UIWindowSceneDelegate {
  var window: UIWindow?
  let screen = Screen()
  var color: NSKeyValueObservation?

  func scene(_ s: UIScene, willConnectTo _: UISceneSession, options _: UIScene.ConnectionOptions) {
    guard let s = s as? UIWindowScene else { return }
    center.delegate = self
    window = UIWindow(windowScene: s)
    window?.rootViewController = screen
    window?.makeKeyAndVisible()
    permission { self.start($0) }
  }

  func start(_ permission: String) {
    makePage(permission) { $0.allowsInlineMediaPlayback = true }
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

  func sceneDidBecomeActive(_: UIScene) { retry() }

  // MARK: what an iPhone does in its own way

  override var contactSettings: String { "Settings, Apps, Tutti, Contacts" }
  override func openOutside(_ u: URL) { UIApplication.shared.open(u) }
  override func setBadge(_ count: Int) { center.setBadgeCount(count) }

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
