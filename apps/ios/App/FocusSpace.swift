// The filter of Tutti in a Focus of the iPhone. The user writes the name of a space
// in it, and the page opens this space while the Focus is on.
import AppIntents
import Foundation

struct FocusSpace: SetFocusFilterIntent {
  static let title: LocalizedStringResource = "Open a space"
  static let description: IntentDescription? = "Tutti opens this space while the Focus is on."

  /// Empty after the end of the Focus, because iOS then sends the filter without a value.
  @Parameter(title: "Name of the space") var space: String?

  var displayRepresentation: DisplayRepresentation {
    DisplayRepresentation(title: "\(space ?? "No space")")
  }

  func perform() async throws -> some IntentResult {
    Self.now = space ?? ""
    await MainActor.run { NotificationCenter.default.post(name: Self.changed, object: nil) }
    return .result()
  }

  static let changed = Notification.Name("tutti.focus")
  /// iOS can run the filter without a window, so the name stays for the next page.
  static var now: String {
    get { UserDefaults.standard.string(forKey: "focusSpace") ?? "" }
    set { UserDefaults.standard.set(newValue, forKey: "focusSpace") }
  }
}
