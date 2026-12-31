// The notifications of the iPhone app, for the test of internal/webpush: for each
// text of the hub, it prints if the phone shows it while Tutti is open.
import UserNotifications

while let line = readLine() {
  let content = UNMutableNotificationContent()
  content.fill(try! JSONDecoder().decode(Notice.Text.self, from: Data(line.utf8)))
  print(content.title, content.showsInFront)
}
