# Steps that need a human

An agent cannot do these steps. The simulated networks need no step.

| Milestone | Step |
|---|---|
| 2 | Connect Telegram in the settings, and enter the code that Telegram sends. If the server has no app at Telegram, create an API ID at my.telegram.org first. See "One app for Telegram and for Teams" below. |
| 2 | Permit the notifications of Tutti in the browser. |
| 2 | To use a passkey, open Tutti at http://localhost with the port. A browser refuses a passkey for 127.0.0.1. |
| 2 | Create an app password for each email account, then connect the account in the settings. |
| 2 | Gmail without an app password: create the registration of the hub at Google one time. See "Sign in with Google" below. |
| 2 | WhatsApp: scan the QR code with the phone, in "Linked devices". If the phone is your only device, enter its number in Tutti. Then select "Link with phone number instead" in WhatsApp, and enter the code of Tutti. WhatsApp can block an account that uses an unofficial app. |
| 2 | Signal: install Java 25 or newer (`brew install openjdk`), and start Tutti with `make run`, which downloads signal-cli. Then scan the QR code with the phone, in "Settings", "Linked devices". If you disconnect Signal in Tutti, also remove the device "Tutti" on the phone. |
| 2 | SMS with Android: in the Android, Mac, or iPhone app of Tutti, select "Log in to Google". In a browser, copy one request, as the form tells. Then select the emoji in Google Messages on the phone. The login opens your complete Google account. If the phone removes Tutti later, select "Sign in again". Tutti then needs only the emoji, while Google accepts the session. |
| 2 | SMS from the Android phone itself: see "SMS from the Android phone" below. |
| 2 | SMS and iMessage with an iPhone: log in to Messages on the Mac, and turn on Text Message Forwarding on the iPhone. Then give Full Disk Access to the program that starts Tutti. |
| 2 | Messages of the Mac for another user: when the Mac shows the question of Tutti, its owner permits or refuses it. This user then reads the messages of the owner. |
| 3 | Create an account at a telephony provider and buy a number. |
| 4 | Join the Apple Developer Program and create the signing certificates. |
| 4 | Optional: create a Firebase project for the notifications of the Android app while it is closed. See "Firebase for the Android app" below. Without it, the app keeps its own connection to the server, and Android shows a small permanent notification for it. |
| 4 | The versions of GitHub: the secret `ANDROID_KEYSTORE` of the repository holds the key of the Android app, as base64. Without it, a version has no Android app. A lost key means that each phone removes Tutti and installs it again. To make a new one: `keytool -genkeypair -keystore key -storepass android -keypass android -alias androiddebugkey -keyalg RSA -keysize 2048 -validity 10000 -dname CN=Tutti`, then `base64 < key \| gh secret set ANDROID_KEYSTORE`. |
| 4 | The image of the server: after the first version, open the package `tutti` in "Packages" of the GitHub account and make it public. Without this step, the server needs `docker login ghcr.io`. |
| 5 | Slack: create the Slack app with the button in the settings, then copy its two tokens. |
| 5 | Teams: if the server has no app at Microsoft, register one in Microsoft Entra, then copy its ID. This works only with an account of a company or a school. |
| 5 | Zulip: in Zulip, open the personal settings, then "Account & privacy". Select "Show/change your API key" and enter your password. Then open Tutti, Settings, Networks, Zulip, and enter the address of the server, your email address, and the key. If you log in to Zulip with Google or GitHub only, create a password first with "Forgot your password?" on the login page of Zulip. |
| 5 | IRC: choose a server and a nickname. To keep the nickname, register it one time in an IRC program: `/msg NickServ REGISTER password address`, then follow the email. Then open Tutti, Settings, Networks, IRC, and enter the server, the nickname, its password, and your channels. The server must accept TLS, usually on port 6697. To change the channels later, select "Add another account", then enter the same server and nickname, and all your channels. |
| 5 | Get the approval of the company for Slack and Teams, if its administrator asks for it. |
| 5 | LinkedIn: enter your email address, your password, and the code that LinkedIn sends. If LinkedIn refuses this, select "Log in to LinkedIn" in the Android, Mac, or iPhone app, or copy one request in a browser, as the form tells. Use a private window for the copy and close it after. LinkedIn does not permit this and can close the account. |
| 5 | Instagram: in the Android, Mac, or iPhone app of Tutti, select "Log in to Instagram". In a browser, copy one request, as the form tells. The text of its header `Cookie` is also good. Tutti keeps only the cookies `sessionid`, `csrftoken`, `ds_user_id`, `mid`, and `ig_did`. Instagram does not permit this and can close the account. Then stay logged in: if you log out in the browser, Tutti loses its session too. |
| 5 | Messenger: in the Android, Mac, or iPhone app of Tutti, select "Log in to Messenger". In a browser, copy one request, as the form tells. Tutti keeps only the cookies `c_user`, `xs`, and `datr`. Meta does not permit this and can close the account, on Facebook too. Then stay logged in, as for Instagram. Messenger shows Tutti as a new device in its list of devices. If you disconnect Messenger in Tutti, also remove this device there. |
| 5 | Bluesky: in Bluesky, open Settings, then "Privacy and security", then "App passwords". Make a new one, and select "Allow access to your direct messages". Then open Tutti, Settings, Networks, Bluesky, and enter your handle and this app password. If your account is on another server than bsky.social, also enter its address. Bluesky permits this. Tutti shows the direct messages and the group chats only. It has no files, no edit, no typing signal, and no read receipt of the other person, because Bluesky has none for a program. When you delete a message in Bluesky, it stays in Tutti. If Tutti does not run for some months, or if you remove the app password, make a new one and connect again. |
| 5 | Google Chat: in the Android, Mac, or iPhone app of Tutti, select "Log in to Google Chat". In a browser, open a private window of Firefox and log in to chat.google.com. Open the developer tools (F12), then "Network", and load the page again. Click the first request to chat.google.com with the right button, and select "Copy as cURL". Close the window without a log out. Then open Tutti, Settings, Networks, Google Chat, and paste the text. The connection is not official. Google can end the session or restrict your account, and the login opens your complete Google account. If the account shows "Signed out", log in again. Tutti gets the newest messages only. It has no older messages, no calls, and no invitations to a space. Other persons can see you as active while Tutti runs. |
| 5 | Discord: log in to discord.com in the browser of a computer. Open the developer tools (F12), then "Network", and then open a chat. Click the request with the name "messages" with the right button, and select "Copy as cURL". Then open Tutti, Settings, Networks, Discord, and paste the text. Discord does not permit this and can close the account, and the copied text opens your complete account. Then stay logged in, because a log out in the browser or a new password also ends the session of Tutti. If the account shows "Signed out", copy a new request. From a server, Tutti shows only the messages that Discord notifies you about. To get all the messages of a channel, open its notification settings in Discord and select "All Messages". Tutti has no calls on Discord. |
| 5 | Google Voice: in the Android, Mac, or iPhone app of Tutti, select "Log in to Google Voice". In a browser, copy one request, as the form tells. Use a private window of Firefox for the copy, and close it after without a log out. Your Google account needs a Google Voice number, which Google gives only in some countries. It reaches only the numbers of the United States and Canada. A message can have one picture of 2 MB at most, and no video and no voice message. A chat that you read in Tutti stays unread on the website of Google Voice. The connection is not official. |
| 5 | X: in the Android, Mac, or iPhone app of Tutti, select "Log in to X". In a browser, copy one request, as the form tells. Tutti keeps only the cookies `auth_token`, `ct0`, and `twid`. X does not permit this and can close the account. Then stay logged in, as for Instagram. Tutti cannot read the encrypted chats of X, so keep the app of X for them. A message can have one JPEG, PNG, or WebP picture of 5 MB at most, and no GIF, no video, and no voice message. Tutti cannot create a group on X. |

To start, open Tutti and create the first account, with a password, with Google, or with Apple. It gets the chats and the networks that are in Tutti already. Then each other person creates an account on the login page. On each device, a person logs in with the same account.

If you forget the password of the first account, run `TUTTI_DATABASE_URL=postgres://tutti:tutti@127.0.0.1:55434/tutti ./bin/hub -forget-first-password` on the computer of the hub. This also disconnects its Google account and its Apple account. Then open Tutti at once and create the account again, because the next visitor gets its data. The first user gives a new password to each other user in the settings. Each new password needs 12 characters or more, with one small letter, one capital letter, one digit, and one other character at least. A password from before this rule continues to work.

To use the AI functions with a real model, create an API key at the provider. Then add the model in Settings, Assistant.

To use a model that runs on the computer of Tutti, install Ollama from `https://ollama.com/download` and open it. Then select "Set up" beside "Local model" in Settings, Assistant, and "Next". Only the first user can do this, and not on a server on the internet. If Ollama has a different address on this computer, set `TUTTI_OLLAMA_URL`. Tutti finds the usual folder of the models, also when Ollama is a service of Linux with the models in `/usr/share/ollama`. If Ollama keeps them in a different folder, give the same `OLLAMA_MODELS` to Tutti, so that Tutti looks at the correct disk.

To use your calendar, copy its private address in the iCal format from the calendar service. Then add it in Settings, Advanced. Each person with this address can read your calendar, so do not share it.

To install Tutti on a phone or on a Mac, open `https://tutti.example.com`. Android asks you to permit the browser to install apps. macOS blocks the Mac app at the first start, so open System Settings, Privacy & Security, and click "Open Anyway". You do this one time, because the two apps show the web app and get each new version from it.

## Try the login window

No test opened the real login page of a network, so a person must try each one. Install the new Android app from `/tutti.apk` of the server first. Use accounts that are not important to you. In Settings, Networks, select "Connect" beside the network, then "Log in to" with its name.

| Network | What to look at |
|---|---|
| X | Try it first, because it needs the fewest steps. The window closes after the login, and the chats arrive. |
| Instagram | Log in with the password of Instagram. The button "Log in with Facebook" stays in the same window. |
| Messenger | Log in on facebook.com. If Facebook asks for a code or for an approval, the window waits for it. |
| LinkedIn | Look at the account again after one hour and after one day. LinkedIn ended a session before when it was not complete. |
| SMS | Log in to Google with the account of your phone. Then select the emoji in Google Messages. |
| Google Voice | It needs a Google account with a Google Voice number. |
| Google Chat | Look at the account again after one day, because Google changes this session often. |

One time, leave the login window before the end: open a different app, then tap the icon of Tutti. The login window must come back as it was.

For each network, also close the window before the end one time. Tutti then shows the form again without an error. The window does not open the login with Google or Apple on the page of a different network.

If a login fails, send back:

1. The name of the network, and the version in Settings, Version.
2. The text below the address in the window, and the red text in the form. They have the names of the missing cookies, but never their values.
3. The address at the top of the window, without the part after a question mark.
4. The last thing that the page showed, for example a code, a puzzle, or "This browser may not be secure".

Do not send a picture with your password or a code. A network can refuse a window in an app, or a server in a different country than the phone. Then paste a request.

## SMS from the Android phone

The app of Tutti can read and send the SMS of its own phone. No test on a computer has a real phone, so you try this one time. An SMS costs what your phone plan says.

1. Install the newest app from `/tutti.apk` of your server. An older app shows only the way with Google Messages.
2. In the app, open Settings, Networks, select "Add an account", then SMS. On the first screen, select "Connect" beside SMS.
3. Select "Continue", and permit SMS when Android asks.
4. If Android shows "Restricted setting", open the Android settings, Apps, Tutti. Open the menu with three dots, and select "Allow restricted settings". Then open Permissions, SMS, and select "Allow". Android 15 and newer versions do this for an app that does not come from a store.
5. Look for "SMS works on this phone". The messages of the last month arrive.

Then try these things:

| Try | What to look at |
|---|---|
| Get an SMS while Tutti is closed | It arrives in Tutti on a different device. |
| Send an SMS from the computer to your own second number | It arrives one time, and the Messages app of the phone also shows it. |
| Send a text of more than 160 letters | It arrives as one message. |
| Turn on the airplane mode, then send an SMS from the computer | The message waits. It leaves after you turn the mode off. |
| Turn off only the mobile network, and keep the Wi-Fi | The message fails with "The phone has no mobile network." |
| Restart the phone and do not open Tutti | After some minutes, an SMS from the computer leaves. |
| Leave the phone on the table for one hour | An SMS arrives with a delay of some minutes at most. If it does not, let Tutti run in the background: Android settings, Apps, Tutti, Battery, "Unrestricted". |

To stop it, disconnect the account in Tutti, or take the permission back in the Android settings.

### The limits of Google Play

Tutti is not on Google Play, and the app from your server needs no approval. These rules are for the day when you publish it there. Their text is at https://support.google.com/googleplay/android-developer/answer/10208820.

- Google Play permits `READ_SMS` and `SEND_SMS` only to the app for SMS that the user selected, or to an app with an exception. Tutti is not the app for SMS.
- The exception that fits is "Cross-device synchronization or transfer of SMS or calls". Google decides, and can take the exception back.
- Declare the two permissions in the Permissions Declaration Form of the Play Console. Do this again after each change of their use.
- The app must tell the user why it needs the SMS before Android asks. The page "SMS on this phone" does this. The privacy policy must tell it too.
- Google forbids a sale of this data and its use for advertisements.
- If Google refuses, publish an app without these two permissions. Then SMS works with Google Messages or with a Mac.

Google Play Protect can also stop the installation of an app that asks for SMS and does not come from a store. Google does this in some countries. If the installation stops for this reason, use the way with Google Messages and tell the developer, because the app then needs a version without these permissions.

## Sign in with Google

The person who operates the hub does these steps one time. Then each user connects a Gmail account with the button "Sign in with Google", and each person can log in to Tutti with the button "Continue with Google". For this login only, step 3 is not necessary. Google has no such permission for SMS, so Google Messages keeps its own login.

1. Open `https://console.developers.google.com/auth/clients` and create a project.
2. Enter the name of the app and your address. Select "External" as the audience.
3. On the page "Data Access", add the scopes `openid`, `email`, `profile`, and `https://mail.google.com/`.
4. On the page "Audience", publish the app. In the state "Testing", Google ends each permission after seven days.
5. On the page "Clients", create a client of the type "Web application". Its redirect address is `https://api.tutti.example.com/google` for the server, and `http://localhost:7801/google` for `make run`. One client can have the two addresses.
6. Copy the client ID and the secret. On the server, add the two lines below to `.env`, then run `docker compose up -d tutti`. For `make run`, put them in `.tutti/google.env`.

```sh
TUTTI_GOOGLE_ID=...
TUTTI_GOOGLE_SECRET=...
```

Google did not examine the app, so it shows a warning before the sign-in. Select "Advanced", then continue. Without this examination, 100 persons at most can sign in. The administrator of a company can refuse the app for the accounts of the company.

A user who has an account already logs in with the password first, then connects Google in Settings, Account. Tutti does not connect the two by itself, also when the address is the same.

With `make run`, sign in on the computer of the hub, because Google opens `localhost` after the sign-in. A phone that opens this hub by its address on the Wi-Fi does not show the button "Continue with Google".

## One app for Telegram and for Teams

This is optional. The person who operates the hub does these steps one time. Then no user must create an app. An account that exists keeps the app that it was made with.

For Telegram:

1. Open `https://my.telegram.org/apps` and log in with your phone number.
2. Create an application. Any name and any platform are good.
3. Copy `api_id` and `api_hash`. The hash is a secret. Telegram can block an ID that many programs use, so do not publish it.

For Teams:

1. Open `https://entra.microsoft.com`, then "App registrations", and register an app. It needs no redirect address. Select the accounts of any organization, or of one company only.
2. In "Authentication", permit public client flows.
3. In "API permissions", add the delegated permissions `User.Read`, `User.ReadBasic.All`, `Chat.ReadWrite`, and `Files.ReadWrite`.
4. Copy the "Application (client) ID" from "Overview". For an app of one company, also copy the "Directory (tenant) ID". They are not secrets.

On the server, add the lines below to `.env`, then run `docker compose up -d tutti`. For `make run`, put them in `.tutti/telegram.env` and `.tutti/teams.env`. The hub does not start with a value that is wrong, and it tells the reason in its log.

```sh
TUTTI_TELEGRAM_ID=...
TUTTI_TELEGRAM_HASH=...
TUTTI_TEAMS_ID=...
TUTTI_TEAMS_TENANT=... # Only for an app of one company.
```

## A search of GIFs

This is optional. The person who operates the hub does these steps one time. Without them, Tutti shows no search of GIFs.

1. Open `https://developers.giphy.com`, create an account, and create an app. Select "API", not "SDK".
2. Copy the API key. It is a secret. A new key permits a small number of searches for each hour.

On the server, add `TUTTI_GIPHY_KEY=...` to `.env`, then run `docker compose up -d tutti`. For `make run`, put it in `.tutti/giphy.env`.

## Sign in with Apple

The person who operates the hub does these steps one time. Then each person can log in to Tutti with the button "Continue with Apple". You need a paid account of the Apple Developer Program, and a server with a domain and HTTPS. Apple refuses `localhost` and an address of numbers, so `make run` does not show this button.

1. Open `https://developer.apple.com/account/resources/identifiers/list`. If the iPhone app has an App ID already, open it. If not, create one: select "App IDs", then "App", and enter a name and an identifier, for example `com.example.tutti`.
2. In the App ID, select the capability "Sign in with Apple" and save.
3. Create an identifier of the type "Services IDs". Enter the name that people see, for example "Tutti", and an identifier, for example `com.example.tutti.login`.
4. Open this Services ID, select "Sign in with Apple", then "Configure". Select the App ID of step 1 as the primary one. The domain is `api.tutti.example.com`, and the return URL is `https://api.tutti.example.com/apple`. Save, then select "Continue" and "Save" on the page of the Services ID.
5. Open the page "Keys" and create a key. Select "Sign in with Apple", then "Configure", and select the same App ID.
6. Download the key. Apple gives the file `AuthKey_....p8` one time only. Keep it in your password manager. The page shows its Key ID.
7. The Team ID is on the page "Membership details" of the account.
8. Write the key as one line with `base64 < AuthKey_....p8 | tr -d '\n'`. Then add these lines to `.env` on the server, and run `docker compose up -d tutti`. If `TUTTI_APPLE_TEAM` is there already for the notifications, keep it: the two use the same team.

```sh
TUTTI_APPLE_TEAM=...
TUTTI_APPLE_LOGIN_ID=com.example.tutti.login
TUTTI_APPLE_LOGIN_KEY_ID=...
TUTTI_APPLE_LOGIN_KEY=...
```

The hub does not start when one of these values is absent and the key is there. A user who has an account already logs in with the password first, then connects Apple in Settings, Account. Tutti does not connect the two by itself.

## The iPhone app on TestFlight

The person who operates the hub does these steps one time. They need a paid account of the Apple Developer Program.

1. At `https://developer.apple.com/account/resources/identifiers`, register the app ID. The name is in `apps/ios/Tutti.xcodeproj/project.pbxproj`, on the line `PRODUCT_BUNDLE_IDENTIFIER`.
2. At `https://appstoreconnect.apple.com`, create an iOS app with this ID. The SKU is a free text, for example `tutti-ios`.
3. In "Users and Access", "Integrations", create a team key with the role "Admin". With a smaller role, Apple does not sign the app. Download the file `.p8`, which Apple gives one time only.
4. Run these commands in the repository. The team ID is in "Membership details" of `https://developer.apple.com/account`.

```sh
gh secret set APPLE_TEAM_ID
gh secret set APPLE_API_KEY_ID
gh secret set APPLE_API_ISSUER
gh secret set APPLE_API_KEY < AuthKey_XXXX.p8
```

5. In TestFlight, create a group of internal testers with automatic distribution, and add your Apple account. Then install the app TestFlight on the iPhone.

6. For the notifications while the app is closed, create a key at `https://developer.apple.com/account/resources/authkeys/list`, with "Apple Push Notifications service (APNs)". Select the environment "Sandbox & Production". It is not the key of App Store Connect. Download its file `.p8`, and write it on one line: `base64 < AuthKey_XXXX.p8 | tr -d '\n'`.
7. On the server, add the lines below to `.env`, then run `docker compose up -d tutti`. For `make run`, put them in `.tutti/apple.env`. For an app with a different ID, also set `TUTTI_APPLE_APP`.

```sh
TUTTI_APPLE_TEAM=...
TUTTI_APPLE_KEY_ID=...
TUTTI_APPLE_KEY=...
```

The job `ios` of GitHub sends each commit of `main` that passes the tests. Without the secrets, it only builds the app.

## Firebase for the Android app

This is optional. Without Firebase, the app keeps its own connection to the server, and the notifications arrive without a service of Google. With Firebase, there is no permanent notification, and the phone needs less of its battery. The app changes to Firebase by itself when the server and the app have it.

The person who operates the hub does these steps one time. Firebase is a service of Google, and this part of it is free. It carries the notifications to the phone, and it cannot read them. It sees the address of the phone, the time, and the size of each notification.

There are two values. The app and the server must use the same project.

| Value | What it is | Where it goes |
|---|---|---|
| `google-services.json` | The names of the project, for the app. Each installed app holds them, so they are not a secret. | The file `apps/android/google-services.json` for a build on your computer, and the secret `ANDROID_FIREBASE` for the builds of GitHub |
| The key of the service account | A secret. A person with this key can send notifications to the app. | `TUTTI_FIREBASE_ACCOUNT` of the server |

### Create the project

1. Open `https://console.firebase.google.com` and select "Create a project". Give it a name. Turn off Google Analytics, because Tutti does not use it.
2. On the page of the project, select "Add app", then Android.
3. Enter `app.tutti` as the package name. The other fields stay empty. Select "Register app".
4. Select "Download google-services.json". Then continue to the end, and ignore the steps about Gradle.
5. Open "Project settings", then "Cloud Messaging". The line "Firebase Cloud Messaging API (V1)" must show "Enabled". If it does not, open its menu, select "Manage API in Google Cloud Console", and enable it.
6. Open "Project settings", then "Service accounts". Select "Generate new private key", and download the file. Keep it out of the repository.

### Give the value to the app

1. For a build on your computer (`make android`), copy `google-services.json` to `apps/android/google-services.json` in the repository. Git ignores this file.
2. For the builds of GitHub, run `gh secret set ANDROID_FIREBASE < google-services.json` in the repository. Without this secret, the build works, and its app keeps its own connection.
3. Build the app again, and install it on the phone. A phone keeps its old app until you install the new one.

### Give the value to the server

1. Write the key on one line: `base64 < service-account.json | tr -d '\n'`.
2. On the server, add the line below to `.env`, then run `docker compose up -d tutti`. For `make run`, put it in `.tutti/firebase.env`.

```sh
TUTTI_FIREBASE_ACCOUNT=...
```

The hub does not start with a value that is wrong, and it tells the reason in its log.

### Test it

1. Open the app on the phone, then Settings, Notifications. Permit the notifications.
2. The list "Devices that get notifications" must have the phone, with "You are here". The text below it must tell that the notifications go through Firebase. If it tells that the app keeps a connection, then the server or the app does not have its value, their projects are different, or the phone has no services of Google.
3. Remove Tutti from the list of the open apps. Do not use "Force stop" in the settings of the phone, because Android then gives nothing to an app until you open it again.
4. Ask a person to write to you.
