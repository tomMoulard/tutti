# Steps that need a human

An agent cannot do these steps. The simulated networks need no step.

| Milestone | Step |
|---|---|
| 2 | Create a Telegram API ID at my.telegram.org. Then connect Telegram in the settings, and enter the code that Telegram sends. |
| 2 | Permit the notifications of Tutti in the browser. |
| 2 | To use a passkey, open Tutti at http://localhost with the port. A browser refuses a passkey for 127.0.0.1. |
| 2 | Create an app password for each email account, then connect the account in the settings. |
| 2 | WhatsApp: scan the QR code with the phone, in "Linked devices". WhatsApp can block an account that uses an unofficial app. |
| 2 | Signal: install Java 25 or newer (`brew install openjdk`), and start Tutti with `make run`, which downloads signal-cli. Then scan the QR code with the phone, in "Settings", "Linked devices". If you disconnect Signal in Tutti, also remove the device "Tutti" on the phone. |
| 2 | SMS with Android: copy one request of your browser, as the form tells, then select the emoji in Google Messages on the phone. The copied text opens your complete Google account. An older version of Google Messages can also scan a QR code, in "Device pairing". |
| 2 | SMS and iMessage with an iPhone: log in to Messages on the Mac, and turn on Text Message Forwarding on the iPhone. Then give Full Disk Access to the program that starts Tutti. |
| 2 | Messages of the Mac for another user: when the Mac shows the question of Tutti, its owner permits or refuses it. This user then reads the messages of the owner. |
| 3 | Create an account at a telephony provider and buy a number. |
| 4 | Join the Apple Developer Program and create the signing certificates. |
| 4 | Create a Firebase project for Android notifications. |
| 5 | Slack: create the Slack app with the button in the settings, then copy its two tokens. |
| 5 | Teams: register an app in Microsoft Entra, then copy its ID. This works only with an account of a company or a school. |
| 5 | Get the approval of the company for Slack and Teams, if its administrator asks for it. |
| 5 | LinkedIn: copy one request of your browser, as the form tells. Use a private window and close it after the copy. LinkedIn does not permit this and can close the account. |
| 5 | Instagram: copy the cookies `sessionid`, `csrftoken`, and `ds_user_id` of your browser (`mid` and `ig_did` are optional). Instagram does not permit this and can close the account. Then stay logged in: if you log out in the browser, Tutti loses its session too. |

To start, open Tutti and create the first account. It gets the chats and the networks that are in Tutti already. Then each other person creates an account on the login page. On each device, a person logs in with the same account.

If you forget the password of the first account, run `TUTTI_DATABASE_URL=postgres://tutti:tutti@127.0.0.1:55434/tutti ./bin/hub -forget-first-password` on the computer of the hub. Then open Tutti at once and create the account again, because the next visitor gets its data. The first user gives a new password to each other user in the settings.

To use the AI functions with a real model, create an API key at the provider. Then add the model in Settings, Assistant.

To use your calendar, copy its private address in the iCal format from the calendar service. Then add it in Settings, Assistant. Each person with this address can read your calendar, so do not share it.

To install Tutti on a phone or on a Mac, open `https://tutti.cyprin.eu`. Android asks you to permit the browser to install apps. macOS blocks the Mac app at the first start, so open System Settings, Privacy & Security, and click "Open Anyway". You do this one time, because the two apps show the web app and get each new version from it.
