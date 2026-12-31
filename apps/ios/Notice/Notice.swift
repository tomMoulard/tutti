import UserNotifications

/// The iPhone starts this for each notification of Apple, before it shows it.
/// internal/hub/push.go writes the text, and apps/client/public/notify.js does
/// the same in a browser.
final class Notice: UNNotificationServiceExtension {
  struct Text: Decodable {
    struct Button: Decodable { var action, title: String }
    var title, body, target: String
    var silent: Bool
    var actions: [Button]?
    var test: Bool?
  }

  private var show: ((UNNotificationContent) -> Void)?
  private var content: UNNotificationContent?

  override func didReceive(
    _ r: UNNotificationRequest, withContentHandler then: @escaping (UNNotificationContent) -> Void
  ) {
    show = then
    content = r.content
    // The words of the hub for Apple tell only that there is a message.
    guard let body = (r.content.userInfo["text"] as? String).flatMap({ Data(base64Encoded: $0) }),
      let words = try? Secret.kept()?.read(body), let n = try? JSONDecoder().decode(Text.self, from: words),
      let new = r.content.mutableCopy() as? UNMutableNotificationContent
    else { return then(r.content) }
    new.fill(n)
    content = new
    new.add(buttons: (n.actions ?? []).map { ($0.action, $0.title) }) { then(new) }
  }

  /// The time is over: the phone shows what is ready.
  override func serviceExtensionTimeWillExpire() {
    if let content { show?(content) }
  }
}

extension UNMutableNotificationContent {
  func fill(_ n: Notice.Text) {
    fill(title: n.title, body: n.body, target: n.target, silent: n.silent)
    if n.test == true { userInfo[testMark] = true }
  }
}
