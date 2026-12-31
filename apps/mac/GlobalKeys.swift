// The keys that work while a different app is in front. The page selects them,
// and macOS asks no permission for them, because the app hears only these keys.
import Carbon.HIToolbox

final class GlobalKeys {
  var onPress: (String) -> Void = { _ in }
  private var taken: [EventHotKeyRef] = []
  private var ids: [String] = []

  init() {
    var pressed = EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyPressed))
    InstallEventHandler(
      GetApplicationEventTarget(),
      { _, event, me in
        var key = EventHotKeyID()
        GetEventParameter(
          event, EventParamName(kEventParamDirectObject), EventParamType(typeEventHotKeyID), nil,
          MemoryLayout<EventHotKeyID>.size, nil, &key)
        Unmanaged<GlobalKeys>.fromOpaque(me!).takeUnretainedValue().press(Int(key.id))
        return noErr
      }, 1, &pressed, Unmanaged.passUnretained(self).toOpaque(), nil)
  }

  private func press(_ number: Int) {
    if ids.indices.contains(number) { onPress(ids[number]) }
  }

  /// Takes these keys in place of the ones before. Each command has keys such as "alt+shift+space".
  /// Returns the commands whose keys macOS does not give to this app.
  func use(_ keys: [String: String]) -> [String] {
    taken.forEach { UnregisterEventHotKey($0) }
    taken = []
    ids = keys.keys.sorted()
    return ids.enumerated().filter { number, id in !keys[id]!.isEmpty && !take(keys[id]!, number) }.map(\.element)
  }

  private func take(_ keys: String, _ number: Int) -> Bool {
    guard let (code, modifiers) = read(keys) else { return false }
    var key: EventHotKeyRef?
    // Another app can already have the keys. Then it keeps them.
    RegisterEventHotKey(
      code, modifiers, EventHotKeyID(signature: 0x5455_5454, id: UInt32(number)), GetApplicationEventTarget(),
      OptionBits(kEventHotKeyExclusive), &key)
    guard let key else { return false }
    taken.append(key)
    return true
  }

  private func read(_ keys: String) -> (UInt32, UInt32)? {
    let parts = keys.split(separator: "+").map(String.init)
    let modifiers = ["mod": cmdKey, "alt": optionKey, "shift": shiftKey]
    guard let last = parts.last, let code = named[last] ?? codes()[last] else { return nil }
    let held = parts.dropLast().compactMap { modifiers[$0] }.reduce(0, |)
    return held == 0 || held == shiftKey ? nil : (UInt32(code), UInt32(held))
  }

  private let named = [
    "space": kVK_Space, "arrowup": kVK_UpArrow, "arrowdown": kVK_DownArrow, "arrowleft": kVK_LeftArrow,
    "arrowright": kVK_RightArrow,
  ]

  /// The key of each character on the keyboard of the user, for example "a" on AZERTY.
  private func codes() -> [String: Int] {
    guard let source = TISCopyCurrentASCIICapableKeyboardLayoutInputSource()?.takeRetainedValue(),
      let data = TISGetInputSourceProperty(source, kTISPropertyUnicodeKeyLayoutData)
    else { return [:] }
    let layout = Unmanaged<CFData>.fromOpaque(data).takeUnretainedValue() as Data
    return layout.withUnsafeBytes { bytes in
      let keys = bytes.bindMemory(to: UCKeyboardLayout.self).baseAddress!
      var all: [String: Int] = [:]
      for code in 0..<Int(kVK_ANSI_KeypadDecimal) {
        // The number keys of AZERTY need Shift, and the page calls each one by its number.
        for shift in [0, UInt32(shiftKey >> 8)] {
          var dead: UInt32 = 0
          var length = 0
          var text = [UniChar](repeating: 0, count: 4)
          UCKeyTranslate(
            keys, UInt16(code), UInt16(kUCKeyActionDisplay), shift, UInt32(LMGetKbdType()),
            OptionBits(kUCKeyTranslateNoDeadKeysMask), &dead, text.count, &length, &text)
          let character = String(utf16CodeUnits: text, count: length).lowercased()
          if !character.isEmpty && all[character] == nil { all[character] = code }
        }
      }
      return all
    }
  }
}
