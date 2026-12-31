# 0013: The Android app is a window for the web app

## Decision

The Android app has no screen of Tutti. It shows the web app that the hub serves, in a WebView (the browser part of Android). A change of the web app arrives on the phone without a new install.

The page looks for a new version when the user comes back to it, and when the hub answers again after a restart. If there is a new version, the page loads again. It waits while the user writes or has a window open. A browser on a computer does the same.

The app adds only the things that a page cannot do in a WebView: notifications, files in Downloads, the file selection, what other apps share, the microphone, the contacts, the back button, and links that open in other apps. `Shell.java` and `apps/client/src/shell.ts` hold the same list of methods. An installed app can be older than the page, so nobody removes a method.

Other apps of the phone can share a text, a link, pictures, videos, and files with Tutti. The app keeps what was shared and tells the page. The page takes it only after the login and the lock, then asks for the chat in the "Send to" window. The chat opens with the files and the text in the composer, and nothing leaves before the user sends it. A file goes to the page in parts. The app refuses a file above 25 MB, the limit of the hub for an upload (`maxFileSize` in `internal/hub/files.go`), and takes 100 MB at one time, because the page holds the files in memory. It reads only the addresses that the other app gave. It refuses an address of the contacts when it has the permission for the contacts and the other app cannot read that address itself, which Android tells from version 15. When the user cancels or logs out, the app forgets all of it. It also forgets a share that waited more than 10 minutes for the login or the lock, and a share that the page was reading when its process ended.

`scripts/build-android.sh` writes the address of the hosted server in the app, for example `https://app.tutti.example.com`. The user can select one other server, see ADR 0023. A page gets the microphone and the clipboard only with HTTPS or with `localhost`.

The build uses the tools of the SDK and not Gradle. The only libraries are the ones of Firebase.

## Notifications while the app is closed

Android stops the page some time after the user leaves the app. There are two ways for the notifications after that. The app uses Firebase when the server has an account there, the app has the values of the same project, and the phone has the services of Google. In each other case, it keeps its own connection to the server. When Firebase does not answer in 10 seconds, the phone also takes the own connection, until the next start of the page. The page selects the way at each start and after each new connection, so a phone follows a server that gets Firebase later or loses it. The hub has one way for each phone, so nothing arrives two times. The page tells the way that it uses.

### The own connection

- Android lets the connection live as long as a small permanent notification shows (a "foreground service"). Its channel has the importance "low". With a lower one, Android shows its own, larger notification.
- The app makes its address: a secret of 32 bytes. The page gives it to the hub after the login, and the hub keeps only its hash. The connection (`GET /phone`) has no cookie: the address is the proof. The hub accepts it only while the session of the login is good. A log out, the removal of the device, and the switch end the connection. The hub then answers "gone", and the app stops.
- The text is encrypted as for Firebase, although no other service is in between. Thus the app reads both in the same way (`Inbox.java`).
- A phone has one connection, and the newest one wins. The hub keeps the lines of 20 phones for each user. After that, the phone that waits longest loses its line.
- The hub sends a sign of life each 4 minutes, because many networks drop a connection that is silent for 5 minutes. The app connects again after 5 minutes of silence. An alarm does the same after 6 minutes, because a phone that sleeps does not count the time. A proxy in front of the hub must permit an answer that is silent for 4 minutes. If it does not, the app connects again each time, which needs more of the battery.
- After a problem, the app waits 1 second, then 2, then 4, and 5 minutes at most. When the network comes back or changes, it connects at once. It also starts after a restart of the phone and after an update of the app. `Keeper.java` holds these rules without Android, so a test of the hub runs them.
- The hub keeps the last 50 notifications of a phone for 24 hours, in memory only. The app tells the last one that it has, and gets the ones after it. A message that the user read on another device does not wait any more. So nothing is lost when the phone changes its network. A restart of the hub forgets the ones that wait. The messages are still in Tutti.
- When the user turns off the notifications of Tutti in Android, the connection ends. It comes back with the permission.
- From version 12, Android can refuse to start the connection while Tutti is closed, for example after it stopped the process to get memory. The app then tries again each 6 minutes, and connects for sure when the user opens it. Until then, nothing arrives. This does not occur when Android lets Tutti run in the background, which is the permission of the next point.
- Without the permission of the user, Android holds the connection back while the phone sleeps, for some minutes or more. The page tells this and has a button for the question of Android. It shows only for this way, after the user turned it on, and only while the permission is missing.

### Firebase

Firebase Cloud Messaging brings the notifications as the push service of a browser does (`internal/firebase/` and `Push.java`).

- Google cannot read a notification. The app creates a key, and the hub encrypts the text for it as for a browser (RFC 8291). Firebase sees the address of the phone, the time, and the size.
- The hub sends the same text as to a browser, but at most 2900 bytes, because Firebase takes 4096 bytes after the encryption. A longer message is shorter in the notification.
- The address of the phone is its Firebase installation ID. Google replaced the older tokens with it. The app asks for it only after the user permits the notifications.
- The page gives the address to the hub, as in a browser. If the address changes while the app is closed, nothing arrives until the user opens Tutti.
- The hub also sends whether the watch and the locked screen show the notification. The app is closed, so it does not know a change that the user made on another device. A browser does not get these two values.
- The page can also run while the app is in the background. Then it shows the notification, and the app shows one with the same number one time only.
- A button of such a notification opens the app, because the page does the work of the button. The button has the time of the notification, so "Mark as read" does not read the later messages.

Google describes the build with Gradle only, but the libraries are normal files, and Google also describes how to write the values without its plugin. `apps/android/libraries.txt` has the address and the checksum of each library. `scripts/build-android.sh` tests the checksums, and stops when `AndroidManifest.xml` misses an entry of a library, because Gradle does this work in other apps. R8, a part of the SDK, removes the code that the app does not use. Gradle has more steps and downloads hundreds of files for the build itself.

For a new version of Firebase, run `scripts/list-android-libraries.mjs` with this version. Then build the app and test a notification on a phone.

## Why not a native app

A native app gives faster gestures, but each screen then needs its work and its tests two times. The client uses functions of the browser in many places. The app can get native parts later, for example a screen for incoming calls.

## Consequences

- The app works only while the phone can reach the hub.
- Without Firebase, a small notification of Tutti always shows, and the connection needs some of the battery. The user can turn both off with "Remove" in the list "Devices that get notifications". Then no notification arrives after Android stops the page.
- A notification stays on the screen after Android stopped the page. The buttons "Archive" and "Mark as read" then still take the press (`Buttons.java`, on Android 13 and newer): the notification goes away, the press waits on the phone, and the page does it at its next start. The page keeps the press until the hub did it. "Mark as read" reads the messages up to the time of the notification, and the later ones stay unread.
- The app does not open a hub without HTTPS, for example one at home. Use the browser of the phone for that.
- The login page of a network opens in `Login.java`, in a process of its own, because Android gives one store of cookies to each process. The app removes this store after the login. The window also has its own task. In the task of Tutti, a tap on the icon of Tutti closes it, for example after the user opened a different app to get a code. Tutti brings the open window back to the front. See ADR 0011. A test covers the fixed list and the texts of the window (`Logins.java` and `Problem.java`), but no test opens the window itself. A person must try it on a phone, see `docs/human-steps.md`.
- A change in `apps/android/` needs a new install. The build signs each version with the debug key of this computer, because Android refuses an update with a different key.
