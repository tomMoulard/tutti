# 0018: The Mac app and the iPhone app are windows for the web app

## Decision

The Mac app is one Swift file with a WebKit window. It opens one address only, for example `https://app.tutti.example.com`, and it opens each other link in the browser. The first plan was Tauri, but Tauri adds Rust and a second build system for the same WebKit window.

The address `tutti://open` shows its window. The landing page uses it.

WebKit gives an app no notifications and no badge. `apps/apple/page.js` adds them in the form of a browser, so the page has no code for the Mac app. It also gives the contacts of the Mac to the page, and adds a new contact of the page to them. The app has no sandbox, so this needs only a text in `Info.plist`. macOS can ask for the permission again after each new install, because the app has no certificate.

The app continues when the user closes its window, so that notifications arrive. Command and Q stops it.

The iPhone app (`apps/ios`) is the same window, with the parts of `apps/apple` that the two apps share. It gives a saved file to the share sheet, because an iPhone has no folder that is always the right one. A script builds it with Xcode on a Mac of GitHub, then sends it to TestFlight. The archive has no signature: Apple keeps the certificate and signs at the export, so no certificate is in a secret of GitHub.

An iPhone stops the app some time after the user leaves it. The hub then sends the notifications to the push service of Apple, with no library and without Firebase. The app creates a key, and the hub encrypts the text for it as for a browser (RFC 8291). The small program `Notice` in the app decrypts it before the phone shows it. Apple sees the address of the phone, the time, the size, and a code that is the same for each notification of one chat. It sees no name and no text.

## Consequences

- The app has no Apple certificate, because this needs a paid Apple developer account. Thus macOS blocks the first start until the user permits it in the system settings.
- Touch ID does not open the hidden chats in the app, because a passkey also needs the certificate. The passphrase works.
- Without a key of Apple on the server, an iPhone shows notifications only while the app is open.
- Apple can refuse an app that is only a window for a page. The internal testers of TestFlight get it without this examination.
- A build of TestFlight stops after 90 days. Each commit of `main` makes a new one.
- A change in `apps/mac/`, `apps/ios/`, or `apps/apple/` needs a new install.
- The login page of a network opens in `LoginPage.swift`, with a store of cookies that is only in the memory. See ADR 0011. An iPhone gives the cookies only of the websites in `WKAppBoundDomains`, so `apps/ios/Info.plist` names them.
- On a Mac, a test logs in to a simulated website with `LoginPage.swift`. No other automatic test covers the two apps. The browser tests cover `page.js`, and each build makes sure that the code compiles.
