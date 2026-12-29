# 0013: The Android app is a window for the web app

## Decision

The Android app has no screen of Tutti. It shows the web app that the hub serves, in a WebView (the browser part of Android). A change of the web app arrives on the phone without a new install.

The page looks for a new version when the user comes back to it, and when the hub answers again after a restart. If there is a new version, the page loads again. It waits while the user writes or has a window open. A browser on a computer does the same.

The app adds only the things that a page cannot do in a WebView: notifications, files in Downloads, the file selection, the microphone, the back button, and links that open in other apps. `Shell.java` and `apps/client/src/shell.ts` hold the same list of methods. An installed app can be older than the page, so nobody removes a method.

With an `https://` address, the app opens the page directly. Otherwise, it opens the page at `http://localhost:47801`, and `Tunnel.java` sends each connection to the hub. A page gets the microphone and the clipboard only with HTTPS or with `localhost`. The data of the page, for example the background pictures, also stays when the address of the hub changes.

The app has no library, so the build uses the tools of the SDK and not Gradle.

## Why not a native app

A native app gives faster gestures, but each screen then needs its work and its tests two times. The client uses functions of the browser in many places. The app can get native parts later, for example a screen for incoming calls.

## Consequences

- The app works only while the phone can reach the hub.
- Android stops the page some time after the user leaves the app. Then no notification arrives. A permanent service or a push service can change this.
- At home, the connection to the hub has no encryption, as in a browser.
- A change in `apps/android/` needs a new install. The build signs each version with the debug key of this computer, because Android refuses an update with a different key.
