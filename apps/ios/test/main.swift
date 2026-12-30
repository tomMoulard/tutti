// A phone for the test of internal/webpush: it prints its key and its secret,
// then reads one text for each line.
import Foundation

setbuf(stdout, nil)
let secret = Secret()
print(secret.open.base64EncodedString())
print(secret.auth.base64EncodedString())
while let line = readLine() {
  print(Data(base64Encoded: line).flatMap { try? secret.read($0) }?.base64EncodedString() ?? "error")
}
