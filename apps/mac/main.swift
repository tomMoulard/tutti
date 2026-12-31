// A window for the web app of the server. It holds no screen of Tutti, so a
// change of the web app needs no new install.
import AppKit
import WebKit

final class App: Page, NSApplicationDelegate, NSWindowDelegate {
  var window: NSWindow!
  let globalKeys = GlobalKeys()
  // Without it, macOS slows the app down while its window is closed, and the
  // notifications arrive late.
  var awake: NSObjectProtocol?

  func applicationDidFinishLaunching(_: Notification) {
    awake = ProcessInfo.processInfo.beginActivity(
      options: .userInitiatedAllowingIdleSystemSleep, reason: "Tutti receives messages")
    center.delegate = self
    NSApp.mainMenu = menu()
    globalKeys.onPress = { [weak self] id in
      self?.show()
      self?.page.evaluateJavaScript("window.tuttiGlobalKey?.(\"\(id)\")")
    }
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
    makePage(permission) { _ in }
    window.contentView = page
    window.makeFirstResponder(page)
    #if CHECK
      check()
    #else
      window.makeKeyAndOrderFront(nil)
      NSApp.activate()
    #endif
  }

  // MARK: what a Mac does in its own way

  override var contactSettings: String { "System Settings, Privacy & Security, Contacts" }
  override func openOutside(_ u: URL) { NSWorkspace.shared.open(u) }
  override func setBadge(_ count: Int) { NSApp.dockTile.badgeLabel = count > 0 ? String(count) : nil }

  override func place(_ name: String) -> URL {
    let folder = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask)[0]
    let name = name as NSString
    var file = folder.appendingPathComponent(name as String)
    var n = 1
    while FileManager.default.fileExists(atPath: file.path) {
      n += 1
      let end = name.pathExtension.isEmpty ? "" : "." + name.pathExtension
      file = folder.appendingPathComponent("\(name.deletingPathExtension) \(n)\(end)")
    }
    return file
  }

  /// The Downloads folder in the Dock then moves, as with a browser.
  override func didSave(_ file: URL) {
    DistributedNotificationCenter.default().post(
      name: .init("com.apple.DownloadFileFinished"), object: file.resolvingSymlinksInPath().path)
  }

  override func tell(_ title: String, _ text: String) {
    let alert = NSAlert()
    alert.messageText = title
    alert.informativeText = text
    alert.beginSheetModal(for: window)
  }

  /// The title of the window is the address of the page, so nothing can hide it.
  override func show(_ login: LoginPage) {
    let new = NSWindow(
      contentRect: NSRect(x: 0, y: 0, width: 520, height: 720),
      styleMask: [.titled, .closable, .resizable], backing: .buffered, defer: false)
    new.isReleasedWhenClosed = false
    new.contentView = login.web
    new.delegate = self
    login.show = { new.title = $0; new.subtitle = $1 }
    login.dismiss = { new.delegate = nil; new.close() }
    new.center()
    new.makeKeyAndOrderFront(nil)
  }

  override func other(_ kind: String, _ values: [String: Any]) {
    guard kind == "globalKeys" else { return }
    let refused = globalKeys.use(values["keys"] as? [String: String] ?? [:])
    call("tuttiKeysRefused", refused.joined(separator: ","))
  }

  // MARK: the window

  /// Closing the window keeps Tutti open, so that notifications arrive.
  func windowShouldClose(_ closing: NSWindow) -> Bool {
    if closing != window {
      login?.close()
      return false
    }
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

  func applicationDidBecomeActive(_: Notification) { retry() }

  override func show() {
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

  func webView(
    _: WKWebView, runOpenPanelWith p: WKOpenPanelParameters, initiatedByFrame _: WKFrameInfo,
    completionHandler: @escaping ([URL]?) -> Void
  ) {
    let panel = NSOpenPanel()
    panel.allowsMultipleSelection = p.allowsMultipleSelection
    panel.canChooseDirectories = p.allowsDirectories
    panel.beginSheetModal(for: window) { completionHandler($0 == .OK ? panel.urls : nil) }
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
