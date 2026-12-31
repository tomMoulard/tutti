// An app for the test of internal/connector/bridge: it answers one question for each line.
import Foundation

let logins = Logins(try! String(contentsOfFile: CommandLine.arguments[1], encoding: .utf8))
while let line = readLine() {
  let q = line.split(separator: "\t", omittingEmptySubsequences: false).map(String.init)
  switch q[0] {
  case "permits": print(logins.permits(start: q[1], site: q[2], domains: Logins.words(q[3]), cookies: Logins.words(q[4])))
  case "isIn": print(Logins.isIn(q[1], Logins.words(q[2])))
  case "isUnfinished": print(Logins.isUnfinished(q[1], Logins.words(q[2])))
  case "isRefused": print(Logins.isRefused(q[1]))
  case "place": print(Logins.place(q[1]))
  default: fatalError(q[0])
  }
}
