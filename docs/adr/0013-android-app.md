# 0013: The Android app is a window for the web app

## Decision

The Android app has no screen of Tutti. It shows the web app that the hub serves, in a WebView (the browser part of Android). A change of the web app arrives on the phone without a new install.

The page looks for a new version when the user comes back to it, and when the hub answers again after a restart. If there is a new version, the page loads again. It waits while the user writes or has a window open. A browser on a computer does the same.

The app adds only the things that a page cannot do in a WebView: notifications, files in Downloads, the file selection, what other apps share, the microphone, the contacts, the back button, and links that open in other apps. `Shell.java` and `apps/client/src/shell.ts` hold the same list of methods. An installed app can be older than the page, so nobody removes a method.

Other apps of the phone can share a text, a link, pictures, videos, and files with Tutti. The app keeps what was shared and tells the page. The page takes it only after the login and the lock, then asks for the chat in the "Send to" window. The chat opens with the files and the text in the composer, and nothing leaves before the user sends it. A file goes to the page in parts. The app refuses a file above 25 MB, the limit of the hub for an upload (`maxFileSize` in `internal/hub/files.go`), and takes 100 MB at one time, because the page holds the files in memory. It reads only the addresses that the other app gave. It refuses an address of the contacts when it has the permission for the contacts and the other app cannot read that address itself, which Android tells from version 15. When the user cancels or logs out, the app forgets all of it. It also forgets a share that waited more than 10 minutes for the login or the lock, and a share that the page was reading when its process ended.

The app opens one address only, which `scripts/build-android.sh` writes in it, for example `https://app.tutti.example.com`. It has no form for a different address. A page gets the microphone and the clipboard only with HTTPS or with `localhost`.

The app has no library, so the build uses the tools of the SDK and not Gradle.

## Why not a native app

A native app gives faster gestures, but each screen then needs its work and its tests two times. The client uses functions of the browser in many places. The app can get native parts later, for example a screen for incoming calls.

## Consequences

- The app works only while the phone can reach the hub.
- Android stops the page some time after the user leaves the app. Then no notification arrives. A permanent service or a push service can change this.
- A notification stays on the screen after Android stopped the page. The buttons "Archive" and "Mark as read" then still take the press (`Buttons.java`, on Android 13 and newer): the notification goes away, the press waits on the phone, and the page does it at its next start. The page keeps the press until the hub did it. "Mark as read" reads the messages up to the time of the notification, and the later ones stay unread.
- The app does not open a hub at home. Use the browser of the phone for that.
- A change in `apps/android/` needs a new install. The build signs each version with the debug key of this computer, because Android refuses an update with a different key.
