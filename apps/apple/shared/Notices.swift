import UserNotifications

/// The mark of a notification that the user asked for with "Test".
let testMark = "test"

extension UNNotificationContent {
  /// While the user looks at Tutti, the numbers in the list are sufficient. But the
  /// user waits for a test in front of the page.
  var showsInFront: Bool { userInfo[testMark] as? Bool == true }
}

extension UNMutableNotificationContent {
  /// Fills a notification from the words of the page or of the hub. The system
  /// keeps it longer than the page lives, so it keeps the target too.
  func fill(title: String, body: String, target: String, silent: Bool) {
    self.title = title
    self.body = body
    sound = silent ? nil : .default
    userInfo = ["target": target]
  }

  /// Adds the buttons, then calls the function. The same buttons always have the same name.
  func add(buttons: [(id: String, title: String)], _ then: @escaping () -> Void) {
    let center = UNUserNotificationCenter.current()
    categoryIdentifier = buttons.map(\.id).joined(separator: ",")
    let new = UNNotificationCategory(
      identifier: categoryIdentifier,
      actions: buttons.map { UNNotificationAction(identifier: $0.id, title: $0.title, options: options($0.id)) },
      intentIdentifiers: [])
    center.getNotificationCategories { old in
      center.setNotificationCategories(old.filter { $0.identifier != new.identifier }.union([new]))
      center.getNotificationCategories { _ in then() }  // The new ones count from here.
    }
  }

  /// The page does the work of a button. On an iPhone it runs only while the app is open.
  private func options(_ button: String) -> UNNotificationActionOptions {
    #if os(iOS)
      return .foreground
    #else
      return []
    #endif
  }
}
