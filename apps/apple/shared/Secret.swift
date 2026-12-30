import CryptoKit
import Foundation

/// Reads the notifications that the hub encrypted for this phone, as a browser
/// does (RFC 8291). Apple carries them and cannot read them.
struct Secret {
  /// The private key, which never leaves the phone.
  let own: P256.KeyAgreement.PrivateKey
  /// A secret of 16 bytes that the hub also has.
  let auth: Data
  /// The public key, as a point of 65 bytes.
  var open: Data { own.publicKey.x963Representation }

  init() {
    own = P256.KeyAgreement.PrivateKey()
    auth = SymmetricKey(size: .bits128).withUnsafeBytes { Data($0) }
  }

  struct NotForThisPhone: Error {}

  /// The body is a salt (16), the size of a part (4), the length of a key (1), a key (65), and the text.
  func read(_ body: Data) throws -> Data {
    let body = Data(body)  // The first byte is the number 0.
    guard body.count >= 86 + 17, body[20] == 65 else { throw NotForThisPhone() }
    let salt = body[0..<16], sender = body[21..<86]
    let both = try own.sharedSecretFromKeyAgreement(with: .init(x963Representation: sender))
    let secret = both.hkdfDerivedSymmetricKey(
      using: SHA256.self, salt: auth, sharedInfo: Data("WebPush: info\0".utf8) + open + sender, outputByteCount: 32)
    func derive(_ info: String, _ size: Int) -> SymmetricKey {
      HKDF<SHA256>.deriveKey(
        inputKeyMaterial: secret, salt: salt, info: Data("Content-Encoding: \(info)\0".utf8), outputByteCount: size)
    }
    let nonce = try derive("nonce", 12).withUnsafeBytes { try AES.GCM.Nonce(data: $0) }
    let box = try AES.GCM.SealedBox(nonce: nonce, ciphertext: body[86..<(body.count - 16)], tag: body.suffix(16))
    let text = try AES.GCM.open(box, using: derive("aes128gcm", 16))
    // A 2 ends the text, and zeros can follow it.
    guard let end = text.lastIndex(where: { $0 != 0 }) else { throw NotForThisPhone() }
    return Data(text[text.startIndex..<end])
  }

  // MARK: the keychain, which the app and its extension share

  private static let place: [CFString: Any] = [
    kSecClass: kSecClassGenericPassword, kSecAttrService: "push", kSecAttrAccount: "secret",
    kSecUseDataProtectionKeychain: true,
  ]

  static func kept() -> Secret? {
    var found: CFTypeRef?
    let question = place.merging([kSecReturnData: true]) { $1 }
    guard SecItemCopyMatching(question as CFDictionary, &found) == errSecSuccess, let data = found as? Data,
      data.count == 48, let own = try? P256.KeyAgreement.PrivateKey(rawRepresentation: data.prefix(32))
    else { return nil }
    return Secret(own: own, auth: Data(data.suffix(16)))
  }

  private init(own: P256.KeyAgreement.PrivateKey, auth: Data) {
    self.own = own
    self.auth = auth
  }

  /// False when the phone cannot keep it.
  func keep() -> Bool {
    Secret.forget()
    // A locked phone also shows notifications, from the first time that the user opened it.
    let item = Secret.place.merging([
      kSecValueData: own.rawRepresentation + auth,
      kSecAttrAccessible: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly,
    ]) { $1 }
    return SecItemAdd(item as CFDictionary, nil) == errSecSuccess
  }

  static func forget() { SecItemDelete(place as CFDictionary) }
}
