# Tutti

Tutti puts all your messages and calls in one app. The person is the main object. The network (WhatsApp, SMS, Slack) is only a label on each message.

The license of Tutti is the GNU Affero General Public License, version 3 (`LICENSE`).

## Commands

| Command | Use |
|---|---|
| `make check` | The only gate. Generated code, linters, types, Go tests, builds, browser tests, then the coverage. It fails when the tests run less than 95% of the statements of Go or of the client. |
| `make dev` | Starts the hub with simulated networks and example data on http://127.0.0.1:7800. |
| `make run` | Starts the hub with real accounts and a separate database on http://127.0.0.1:7801. Never use it for tests. |
| `./bin/mailserver` | Starts simulated servers for mail, Zulip, IRC, and Bluesky, and prints their logins, to try a real account. |
| `make android` | Builds `bin/Tutti.apk`, the Android app. A phone downloads it at `/tutti.apk` of the hub. |
| `make mac` | Builds `bin/Tutti-mac.zip`, the Mac app. `CHECK=1 ./scripts/build-mac.sh` opens the live page in it without a window, and prints what the page finds. |
| `make ios` | Makes sure that the iPhone app builds. It needs Xcode. The job `ios` of the CI sends each version to TestFlight with `scripts/build-ios.sh upload`. |
| `make gen` | Generates the Go, TypeScript, and SQL code again. Run it after a change in `proto/` or `internal/store/`. |
| `make fmt` | Formats all the code. |
| `make db` | Starts Postgres on port 55433. The tests need it. |
| `make e2e` | Builds, then runs the browser tests only. |
| `./scripts/check-coverage.sh -v` | After `make check`: shows the Go lines that no test runs. For the client, open `coverage/client/index.html`. |
| `./bin/tutti help` | Lists all the API methods, and how to get a session. The command prints JSON. |
| `goreleaser release --snapshot --clean` | Builds a version as the CI does, without a publication. `.goreleaser.yaml` describes it. The job `release` of the CI publishes one for each commit of `main` that passes the tests, and `deploy/update.sh` installs it on a server. A server never builds: GitHub provides, and the server gets. |
| `./bin/hub -forget-first-password` | For a lost password: the next visitor creates the first account again and gets its data. Needs the same database variable as the hub. |

You need Go, Node, pnpm, Docker, a JDK, and the Android SDK (platform 36 and its build tools). The other tools are pinned in `tools/`.

## Map

| Path | Content |
|---|---|
| `proto/tutti/v1/tutti.proto` | The public API. Start here for a new feature. |
| `proto/tutti/v1/users.proto` | The accounts and the sessions. The only API without a login. |
| `proto/tutti/v1/fake.proto` | The control of the simulated networks. |
| `internal/core/` | The product rules. Pure functions, no I/O. |
| `internal/connector/` | The contract of a network. `contracttest/` is its test suite, `fake/` is the simulation, `email/` is IMAP and SMTP (`google.go` is the sign-in with Google, and `mailtest/` simulates the servers and this page), `telegram/` is the user API of Telegram (`telegramtest/` is a server with the same protocol), `slack/`, `teams/`, `zulip/`, and `bluesky/` use the official APIs (`zuliptest/` simulates Zulip, and `blueskytest/` simulates Bluesky), `irc/` is an IRC program (`irctest/` simulates a server), `applemessages/` uses the Messages app of a Mac, `bridge/` starts the programs of `bridges/`. |
| `bridges/` | A separate Go module with one program for each of WhatsApp, Signal, SMS (Google Messages), LinkedIn, Instagram, Messenger, Google Voice, and X. `internal/meta/` has what Instagram and Messenger share, and `internal/web/` gets a file up to a limit. `signal/` operates `signal-cli`, which `make run` downloads with `scripts/get-signal-cli.sh`. The libraries have the GPL or the AGPL license, so the hub cannot import them. |
| `internal/store/` | The migrations, the queries, and the generated `db/` package. |
| `internal/hub/` | The server: users and sessions (`users.go`), one hub for each user (`server.go`), events (`ingest.go`), sending (`send.go`), the merges and splits of persons (`people.go`), the changes of a team (`teamchange.go`), emails with many people (`mail.go`), files, questions about a file (`askfile.go`), files that arrive by themselves and the photos for a phone (`savefiles.go`), threads, activity, teams, the page of each network (`networks.go`), older messages (`history.go`), calls, models (`models.go`), calendars, notifications while Tutti is closed (`push.go`, and `direct.go` for the own connection of the Android app), link previews, receipts, reminders, summaries of the quiet messages (`summary.go`), the digest of all the chats (`digest.go`), space and old messages (`storage.go`), the sign-in with Google for Gmail and the page `/google` (`google.go`), the login to Tutti with Google (`googlelogin.go`), translations (`translate.go`), the topics of a person and their sort (`topics.go`), the names in a message (`mentions.go`), the edit, the deletion, and the star of a message (`change.go`), pictures between devices (`pictures.go`), the small form of the files of the page (`compress.go`), contact photos (`photos.go`), how the server gets a new version (`install.go`), export, workflows, assistant, lock. |
| `internal/hubtest/` | Starts a complete hub for a Go test. `EachFault` makes each database query of a call fail, one after the other. |
| `internal/photo/` | Makes a small copy of a contact photo. `internal/hub/photos.go` gets the photos from the networks, a few at a time, and `core/faces.go` selects the one of a person. |
| `internal/translate/` | The free translation with a LibreTranslate server, which `make run` starts. Without it, the model of the user translates. |
| `internal/transcribe/` | Writes voice messages as text with `ffmpeg` and `whisper-cli` of this computer. `make run` downloads the model. Without them, a voice message has no text. `internal/hubtest/voice/` holds programs that take their place in a test. |
| `internal/ollama/` | Downloads a local model with the Ollama program of this computer. `core/localmodel.go` holds the fixed list and the rule for the disk, and `internal/hub/localmodels.go` runs one download at a time. Only the first user of a hub at home has it. |
| `internal/webpush/` | Sends an encrypted notification to a browser without an open page. The push service of the browser carries it. |
| `internal/firebase/` | Sends the same notification to the Android app while it is closed, with Firebase Cloud Messaging. Google cannot read it. `firebasetest/` simulates Firebase. |
| `internal/apple/` | Sends the same notification to the iPhone app, with the push service of Apple. Apple cannot read it. `appletest/` simulates it. |
| `internal/webpage/`, `internal/calendar/` | Read a web page for a link preview, and an iCal calendar. `webpage` refuses the private addresses of the network. On the internet, its `Dial` and `Transport` also protect each address that a user enters. |
| `cmd/hub/`, `cmd/tutti/` | The server and the command line client. |
| `apps/client/` | The Expo client. `src/gen/` is generated. `kit/` holds the parts of the screens, one file for each family (`Gallery.tsx` shows them, and `ui.tsx` is their old name), `theme.ts` the colors, `fonts.ts` the fonts, `look.tsx` the background and the options of the look, `pictures.ts` the pictures that stay on the device, `icons.tsx` the icons, `Login.tsx` the login, `google.tsx` the button "Continue with Google" and its steps, `password.tsx` the rule for a new password (the hub decides with `internal/core/password.go`) and the question who is at the screen, `AppLock.tsx` the locked screen, `Settings.tsx` the settings (`LookPage.tsx`, `ChatsPage.tsx`, `NotifyPage.tsx`, `PrivacyPage.tsx`, and `GesturesPage.tsx` are its largest pages), `NetworksPage.tsx` the networks and their accounts, `Accounts.tsx` the logins, `notify.ts` the notifications and the badge, `push.ts` the notifications while Tutti is closed, `public/notify.js` the service worker (the page without a connection, the notifications while Tutti is closed, and their buttons), `saved.ts` the copy of the messages on the device, `saving.ts` the files that Tutti saves by itself and the photos of the phone, `drafts.ts` the drafts, `kept.ts` the names of what the device keeps, `SearchPage.tsx` the search in people, messages, and files, `match.tsx` the marked words of a search, `Calls.tsx` the list of the calls, `CallSheet.tsx` the ways to call a person or a member of a group, `SectionMenu.tsx` the menu of a section, `order.ts` the orders of the chats, `Vip.tsx` the mark and the switch of a VIP, `Swipe.tsx` the swipes, `back.tsx` the way back of each page, `gestures.tsx` the actions of a gesture on a chat, `Rules.tsx` the values of each network, `Keep.tsx` how long messages stay and the question before a deletion, `options.ts` the list of the options for the search of the settings, `Album.tsx` the files on the complete screen, `Once.tsx` the file that opens one time, `files.tsx` the files of a message and their uploads, `AttachSheet.tsx` the sheet that selects them, `onway.ts` the messages that wait for their uploads, `Preview.tsx` the pages of a PDF, `pdf.ts` the reader of PDF files (pdf.js, which `scripts/copy-pdf.sh` puts in the build), `AskFile.tsx` the questions about a file, `Analyze.tsx` the digest of all the chats and the questions about one chat, `FilesAndLinks.tsx` the files and links of a person, `Topics.tsx` the topics of a person, `markdown.tsx` the text of a message, `languages.ts` the languages of a translation and `LanguageSheet.tsx` their list, `mentions.tsx` the list of names after an "@" and the names in a message, `Share.tsx` the chat for what another app of the phone shared, `read.ts` what makes a message read, `Pinned.tsx` the pinned messages, `change.tsx` the edit, the deletion, the star, and the login code of a message, `ContactPage.tsx` the form of a contact, `photos.ts` the photos of the avatars, `ContactPhoto.tsx` the choice of a photo, `Contacts.tsx` the import of the contacts, `vcard.ts` the contacts of a file, `Merge.tsx` the suggestions below the chat list and the merge of chats, `undo.tsx` the bar with the way back, `LocalModel.tsx` the download of a local model, `NewTeam.tsx` a new team and the first messages, `TeamPage.tsx` the changes of a team, `mail.tsx` the people of an email and who gets a reply, `Selection.tsx` the selection of many messages, `near.tsx` the parts of a long list that are drawn when the user comes near them, `Sections.tsx` the groups of the chat list, `drag.ts` the moves with the mouse, `update.ts` the new versions of the page, `Version.tsx` the page of the version, `Updates.tsx` how the server gets a new one. `scripts/stamp-version.sh` writes the version in the page, and `scripts/list-changes.sh` its new things. |
| `apps/android/` | The Android app. It is only a window for the web app of the hub, so a change in `apps/client/` needs no new install. While the app is closed, `Push.java` gets the notifications of Firebase, or `Direct.java` keeps a connection to the hub for them (`Keeper.java` connects again after each end, `Line.java` is one connection, and `Wake.java` starts it all again). `Inbox.java` shows them, and `Secret.java` decrypts them. `libraries.txt` holds the Firebase libraries with their checksums, and `scripts/list-android-libraries.mjs` writes it. `src/shell.ts` of the client holds the methods that the two share. |
| `apps/mac/` | The Mac app, also only a window for the web app. |
| `apps/ios/` | The iPhone app, the same window. `Notice/` decrypts the notifications of Apple before the phone shows them. |
| `apps/apple/` | What the Mac app and the iPhone app share. `Page.swift` is the window, and `page.js` gives the page the notifications and the badge that WebKit does not have in an app. `shared/` is also for `Notice`. `icon.svg` is the icon of all the apps, and `scripts/draw-icons.sh` draws the PNG files from it. |
| `internal/contacts/`, `apps/contacts-mac/` | Reads the contacts of the Mac that the hub runs on. A phone, the Mac app, and a file give theirs with `ImportContacts` (`internal/hub/contacts.go`). |
| `e2e/` | The Playwright tests. `hub.ts` gives each test its own hub. `kit.spec.ts` has the parts of `kit/` and their gallery. `users.spec.ts` has the login, also with Google, and all the other tests are logged in. `shell.spec.ts` acts as the Android app, also when another app shares with Tutti. `options.spec.ts` shows what the options do, `activity.spec.ts` has the activity, `analysis.spec.ts` has the analysis, `search.spec.ts` has the search page, `calls.spec.ts` has the calls, `gestures.spec.ts` has the gestures, `messages.spec.ts` has the actions on a message, `mail.spec.ts` has the emails with many people, `assistant.spec.ts` has the look of the assistant and of the workflows, `attach.spec.ts` has the files, the recordings, and their uploads, `composer.spec.ts` has the look of the send bar, `mentions.spec.ts` has the names in a message, `topics.spec.ts` has the topics of a person, `zulip-irc.spec.ts` has the login and the chats of Zulip and IRC, `messenger.spec.ts` has the ones of Messenger, `bluesky.spec.ts` has the ones of Bluesky, `gvoice-x.spec.ts` has the ones of Google Voice and X, `viewer.spec.ts` has the files on the complete screen and the questions about them, `once.spec.ts` has the files that open one time, `local-model.spec.ts` has the download of a local model, `nav.spec.ts` has the navigation bar, `values.spec.ts` has the values of a network and of a person and the search of the options, `contacts.spec.ts` has the contacts, `photos.spec.ts` has the contact photos, `notify.spec.ts` has the notifications, `networks.spec.ts` has the page of the networks, `privacy.spec.ts` has the lock, the hidden chats, and the deletion, `offline.spec.ts` has the work without a connection, `speed.spec.ts` has what the page loads, draws again, and keeps in memory, `vip.spec.ts` has the VIPs and the menu of a section, `people.spec.ts` has the merges, the splits, and the teams, `details.spec.ts` has the list of the options, the shortcuts, and the problems. `bridges/` holds a simulated bridge. |
| `deploy/` | Tutti on a server on the internet: the image, the services, the landing page, and the backup. `compose.home.yml` is Tutti at home with one command, and each release has it as `compose.yaml`. The server has one address for the page and one for the API, see `internal/hub/site.go`. `site.spec.ts` tests this, and `landing.spec.ts` tests the landing page, which is one file without a build. |
| `docs/` | The decisions, the settings list, and the steps that need a human. |

## Rules that you must keep

1. Never send a message on a network that the user did not select, or from an account that the user does not see. Use `pickLink` for a new message and `linkOf` for an existing conversation. A failed message stays failed until the user tries again.
2. Never show or forward a private message in a team. In a direct conversation, only a message with the team tag goes to the team.
3. Send each delivery one time at most. If the result is unknown, mark it as failed and let the user decide.
4. Give the LLM only the messages of the active filter, or of the network of the workflow. A translation gives it one message at a time, and nothing when the free translation is on. A question about a file gives it this file, and the files of the same chat that the question names, but no message. The assistant reads a chat only where its level is not off. It reads a hidden chat only when the user turned that option on, and only while the hidden chats are open. The sort by topic gives it the messages of one person, on the networks where its level is not off.
5. Call `guard` or `hiddenNow` in each new API method that returns the content or the name of a chat.
6. Never mix two users. A `Hub` belongs to one user, so give `h.ownerID` to each query, add each job with `h.insert`, and keep no data of a user outside the `Hub`. The contacts of the Mac are for the first user only, and another user gets its Messages app only after a question on the screen of the Mac.
7. Do not import GPL or AGPL code in this module. It belongs in `bridges/`, and runs as a separate process.
8. In the client, the highlight color (`t.signal`, yellow at the start) always means "the next message goes here", and red always means an error or a deletion. Take each color and each font from the theme, because the user can change them. A network is an icon with the mark and the color of its network. Show it with `Net` only, which takes the color from `t.networks`, and use this color for nothing else. The color of a network never tells where the next message goes: the icon of that network is on a tile in the highlight color.

The linter enforces the import rules. The tests in `internal/hub/` enforce the rules 1 to 6.

## How the code looks

Code is art. The user wants beautiful code, so read your change again as a reader who sees it for the first time.

- One function does one thing, and its name says what. If a comment must explain what the code does, write the code again. A comment tells only why.
- The normal case reads from top to bottom. An error leaves early.
- Write a thing one time. Use a part that exists before you make a new one, and make a new one before you copy.
- Remove what your change makes useless: old names, options, branches, tests, and documents.
- Make a screen from the parts of `apps/client/src/kit/`. Is a part or a state missing? Add it there, and show it in `kit/Gallery.tsx`. `make dev` shows the gallery at http://127.0.0.1:7800/kit. The linter refuses a `Pressable` or a `TextInput` outside `kit/`. `biome.json` lists the files that do not follow this rule yet, and this list only gets shorter.
- Prefer less: fewer lines, states, parameters, and files, but never a short form that hides the meaning.
- A new part looks like the code around it. If the code around it is not beautiful, improve what you touch.

## How to add a feature

1. Change `tutti.proto` and the SQL files, then run `make gen`.
2. Put the decision logic in `internal/core/` with a table test.
3. Add the method in `internal/hub/` and a test that uses `hubtest.Start`.
4. Add the screen in `apps/client/src/` and a browser test.
5. If the user can do it from the keyboard, add it to `actionList` in `apps/client/src/actions.ts` and to `useActions` in its screen. Quick access and the Shortcuts page then show it.
6. Run `make check`.

A new option for the user is one field in the `Settings` message, and one line in `options.ts`. The database keeps the message as JSON, so an option needs no migration. The default must be the zero value.

To add a network, write one package in `internal/connector/` that passes `contracttest.Run`, and add the network to `internal/core/network.go`. Then write a `connector.Driver`, which describes its login form (a `connector.Limiter` when the user enters the address of the server), and add it to `realNetworks` in `cmd/hub/main.go`. The client shows the form without a change. If the library has the GPL or the AGPL license, write the program in `bridges/`, and add it to `internal/connector/bridge/known.go` and to the Makefile.

The user has real data in the database of `make run`. For each change of the schema, add a new migration file. Never change an old one.
