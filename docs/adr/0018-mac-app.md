# 0018: The Mac app is a window for the web app

## Decision

The Mac app is one Swift file with a WebKit window. It opens one address only, for example `https://app.tutti.example.com`, and it opens each other link in the browser. The first plan was Tauri, but Tauri adds Rust and a second build system for the same WebKit window.

The address `tutti://open` shows its window. The landing page uses it.

WebKit gives an app no notifications and no badge. `apps/mac/page.js` adds them in the form of a browser, so the page has no code for the Mac app. It also gives the contacts of the Mac to the page. The app has no sandbox, so this needs only a text in `Info.plist`. macOS can ask for the permission again after each new install, because the app has no certificate.

The app continues when the user closes its window, so that notifications arrive. Command and Q stops it.

## Consequences

- The app has no Apple certificate, because this needs a paid Apple developer account. Thus macOS blocks the first start until the user permits it in the system settings.
- Touch ID does not open the hidden chats in the app, because a passkey also needs the certificate. The passphrase works.
- A change in `apps/mac/` needs a new install.
- No automatic test covers the app, because the tests on GitHub use Linux.
