// Reads the contacts of this Mac one time and writes them as JSON to the file
// in the first argument. With the second argument "quiet", it asks nothing and
// stays behind the other windows: the user did not start it.
//
// It is an app, not a command, because macOS shows the permission question of
// an app with the name and the reason in Info.plist.
import AppKit
import Contacts

struct Contact: Encodable {
  var name: String
  var phones: [String]
  var emails: [String]
  var photo: Data?  // JSON has it as base64.
}

struct Book: Encodable {
  var region = Locale.current.region?.identifier ?? ""
  var contacts: [Contact] = []
  var denied = false
  var error = ""
}

func read(_ store: CNContactStore) throws -> [Contact] {
  let keys = [
    CNContactFormatter.descriptorForRequiredKeys(for: .fullName),
    CNContactOrganizationNameKey as CNKeyDescriptor,
    CNContactPhoneNumbersKey as CNKeyDescriptor,
    CNContactEmailAddressesKey as CNKeyDescriptor,
    CNContactThumbnailImageDataKey as CNKeyDescriptor,
  ]
  var out: [Contact] = []
  try store.enumerateContacts(with: CNContactFetchRequest(keysToFetch: keys)) { c, _ in
    out.append(
      Contact(
        name: CNContactFormatter.string(from: c, style: .fullName) ?? c.organizationName,
        phones: c.phoneNumbers.map { $0.value.stringValue },
        emails: c.emailAddresses.map { $0.value as String },
        photo: c.thumbnailImageData))
  }
  return out
}

/// Tells if the user permits the contacts. Without asks, nobody sees a question.
func permission(_ store: CNContactStore, asks: Bool, then: @escaping (Bool, Error?) -> Void) {
  if asks {
    store.requestAccess(for: .contacts, completionHandler: then)
  } else {
    then(CNContactStore.authorizationStatus(for: .contacts) == .authorized, nil)
  }
}

guard CommandLine.arguments.count >= 2 else { exit(2) }
let target = URL(fileURLWithPath: CommandLine.arguments[1])
let app = NSApplication.shared
app.setActivationPolicy(.accessory)
let asks = !CommandLine.arguments.contains("quiet")
if asks { app.activate(ignoringOtherApps: true) }
let store = CNContactStore()
permission(store, asks: asks) { granted, problem in
  var book = Book()
  if granted {
    do { book.contacts = try read(store) } catch { book.error = error.localizedDescription }
  } else {
    book.denied = true
    book.error = problem?.localizedDescription ?? ""
  }
  do { try JSONEncoder().encode(book).write(to: target, options: .atomic) } catch { exit(1) }
  exit(0)
}
app.run()
