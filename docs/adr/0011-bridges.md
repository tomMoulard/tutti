# 11. Bridges and the new networks

WhatsApp, Signal, Google Messages, LinkedIn, Instagram, Messenger, Google Voice, and Discord have no official API for a personal account. The one of X needs a paid app, and the one of Google Chat needs the account of a company. The good libraries for them have the GPL or the AGPL license. A program that contains such a library gets the same license. For this reason, each of these networks is a separate program in `bridges/`, which is a separate Go module. The hub starts the program and speaks to it with lines of JSON on its standard input and output. The hub contains no line of these libraries. This is a common approach, not legal advice. Get a legal opinion before you sell Tutti.

A bridge uses the contract of a connector, so the same contract tests apply. The hub gives the login to the bridge at each start. The bridge gets no variable of the hub, because the variables can hold the password of the database. The hub shows a network only when its program is in `bin/bridges/`.

The earlier plan used Synapse (a Matrix server) with the complete mautrix bridges. Tutti uses only the libraries of these bridges. Thus there is no second server and no second database.

The rules of the networks are different:

- WhatsApp: Tutti is a linked device. The library keeps its keys in a file without encryption, in the folder `bridges/whatsapp` next to the key file. Only your user account can read the file. Tutti sends no typing signal, because the phone then stops its own notifications. If you disconnect WhatsApp in Tutti, also remove the device on the phone.
- Signal: Tutti is a linked device, and signal-cli does the work. The section below has the details.
- SMS: an Android phone connects with Google Messages. The answer of the phone to a request does not mean that the message left. Thus Tutti waits for the state of the message, one minute at most. Without an answer, the message fails, and the user looks at the phone.
- Messages on a Mac: Tutti reads the database of the Messages app and sends with AppleScript. This needs Full Disk Access.
- LinkedIn: the user enters the email address and the password, and then the code that LinkedIn sends. Tutti gives the password to LinkedIn one time and never keeps it. The session stays. The session of a browser also works: Tutti then uses the complete one of one window: all its cookies, and the name of the browser. With two cookies only, LinkedIn ended a real session after some requests. The user closes the window, because two programs cannot share one session. It reads one chat at a time and waits between two chats. LinkedIn creates a chat only together with a message. Tutti never writes a message that the user did not write, so the first message of a new chat starts on LinkedIn.
- Instagram: the official API is only for the accounts of a business, so Tutti uses the cookies of the browser. It speaks to the website of Instagram, not to the app of the phone.
  - A message has one file or one text. A file is a picture, a video, or a sound. A new chat starts with a text. A text has 1000 characters at most.
  - Instagram takes a voice message as MP4 only. Chrome records in WebM, so a voice message from Chrome fails with a clear error. Tutti does not convert it.
  - Tutti has no calls, no edits, and no deletions from here. It shows the edits and the deletions of the other people.
  - A picture or a video that a person sent to open one time is a card in Tutti. A press opens it one time on the complete screen. From this moment, each device shows "Opened". Tutti keeps no copy: the hub downloads it at the press, gives it to this one page, and forgets its address. When the hub stops during this download, nobody saw the picture, so the card comes back after two minutes. The database, the copy of the device, the export, a forward, and the assistant never get it. There is no option to keep it, because the sender expects that it goes away.
  - Tutti cannot tell Instagram that you opened such a picture. The library has this request only for a login as the app of the phone (`MarkVisualItemSeen` needs a "native session"), and Tutti logs in as the website. Thus the sender does not see "Opened", and the picture can open one more time in the app of Instagram. When the website of Instagram does not give the address of the picture, the card has a button that opens Instagram. A download that fails does not use the one time. A page that stops during the transfer after the download loses the picture in Tutti.
  - A picture that you sent to open one time is only a line of text, because Instagram does not show it to its sender.
  - Tutti reads no chat with end-to-end encryption. The library cannot do it, and Instagram stopped these chats on 8 May 2026. Thus Meta can read each message.
  - The library repeats a request without an answer. Tutti turns this off for a message, because the first request can have sent it. Such a message fails, and the user looks at Instagram.
  - The library imitates the encrypted connection of Chrome, so that Instagram sees no difference. Tutti replaces this part with the normal connection of Go, because Tutti does not hide. The requests still have the headers of a browser, as for LinkedIn. Instagram can refuse such a connection. In that case, the login fails.
- Messenger: the official API is only for the page of a business, so Tutti uses the cookies of facebook.com or messenger.com. Most chats have end-to-end encryption, so Tutti also becomes a device of the account.
  - The website gives the list of the chats, and the chats without encryption. The encrypted chats use the protocol of WhatsApp, with the library whatsmeow. `bridges/internal/meta/` holds the parts that Instagram and Messenger share.
  - The keys are in the folder `bridges/messenger`, in one file for each account, without encryption. Only your user account can read the file. It also holds who wrote each message, but no text. A new login of the same account keeps the keys. A disconnection removes them.
  - A new device gets no older encrypted messages. Such a chat shows one line with the reason. Messenger can keep these messages on its servers behind a PIN. Tutti does not read this copy.
  - A chat that moves to encryption stays one chat in Tutti. The program stores the IDs of the two forms. It selects the form one time for each message, and never tries the other one. A reaction, an edit, or a deletion goes to the form that has the message. An encrypted answer cannot show a question from before the encryption.
  - A message has one file or one text. The website of Messenger does not show the text below an encrypted picture. A file has 25 MB at most, or 100 MB in an encrypted chat.
  - Tutti shows no typing signal of the other person in an encrypted chat. Messenger gives this signal only to a device that is "online", and the phone then stops its own notifications.
  - When the keys do not open a message, the library asks for a second copy. After one minute without it, Tutti shows a line with the reason. The second copy then takes the place of this line, also after a restart.
  - The servers of Messenger cannot read an edit or a deletion of an encrypted message, so they cannot check it. Tutti accepts one only from the author of the message.
  - When Messenger removes the device, Tutti registers a new one. If this occurs two times in one hour, or if Messenger refuses the new device, the account shows "Signed out", so that Tutti does not register again and again. A temporary block of the account and a version that is too old also show "Signed out".
  - The account is connected only when the website and the encrypted chats work. Until then, Tutti waits longer after each problem, up to five minutes.
  - Tutti sends each message one time, and never repeats it. The library sends an encrypted message again after a lost connection, so Tutti ends the send when the connection ends. Without an answer, the message fails, and the user looks at Messenger.
  - Tutti has no calls, no polls, and no channels of a community. The connection of Tutti is the normal one of Go, as for Instagram.
- Google Voice: there is no API, so Tutti uses the session of voice.google.com. The library is libgv of mautrix-gvoice, at a commit after its last version, because that version loses the cookies without an end date.
  - The number is one of the United States, and it reaches only numbers that start with +1. Tutti refuses the other ones before it asks Google.
  - The website of Google proves with each message that it is a real browser. The library can do this only with Electron, a complete browser. Tutti does not imitate this proof, so Google can refuse or limit the messages of Tutti. Tutti then shows the refusal, and the message stays failed.
  - The library repeats a request without an answer. Tutti stops this for a message, because the first request can have sent it. Such a message fails, and the user looks at Google Voice.
  - Google keeps each call in its own thread. Tutti puts the calls, the voicemails, and the texts with a person in one chat. The ID of a chat is its numbers, so Tutti knows it before the first message.
  - A message has one picture, with 2 MB at most. Google Voice has no read receipts. Thus Tutti has no such option for it, and a chat that the user reads in Tutti stays unread on the website.
- Google Chat: Tutti uses the session of chat.google.com. See the section below.
- Discord: Tutti uses the session of discord.com, from one copied request. See the section below.
- X: Tutti uses the cookies of x.com, and it reads only the messages without encryption.
  - X moves its chats to end-to-end encryption, and [names 31 December 2026 as the last day](https://docs.x.com/xchat/migrate-from-legacy-dms) before the direct chats between two persons with X Chat change. These chats never go back. The keys are behind a passcode of the user. X tells programs never to ask for it, and some wrong tries delete the keys. Thus Tutti does not ask.
  - The chats without encryption are the message requests, the chats with a person who has no X Chat, some groups, and the older messages. For these chats, the older service continues, and X tells no end date for it.
  - For a new encrypted message, Tutti shows one line that tells it. The line can also be for a reaction, because only the keys tell the difference. Tutti refuses to write in such a chat, because the other person does not expect a message without encryption there. The list of X has only the 20 newest chats, so Tutti asks X about the chat before each message and each reaction. Without a clear answer, the message fails.
  - The official way is a "connected app", which reads the direct chats without the passcode. It needs an app of a developer and money for each message, and it reads no group. Tutti does not use it.
  - The older service has no live connection, so Tutti asks for the changes each one to two minutes, as the library does.
  - The website of X computes a code for each request, against programs, and sends measurements of its page. The library can imitate the two. Tutti does not call this part, and its connection is the normal one of Go, as for Instagram. X can refuse such a connection. In that case, the login fails.
  - Tutti sends a JPEG, PNG, or WebP picture, and no video. For a video that X cannot read, the library waits without an end.
- Slack and Teams: Tutti uses the official API with an app that the user creates. For Teams, the server can have one app for all its users. Teams gives no events to a program on a personal computer, so Tutti asks each five seconds.
- Bluesky: Tutti uses the official API (`chat.bsky`) with an app password, for the direct messages and the group chats only.
  - Tutti accepts only the form of an app password, so the password of the account never leaves by mistake. It does not store the app password. It stores the session, which renews itself, and asks for a new login when Bluesky ends it.
  - A person can change the handle, so the address of the account is the DID, which stays. Tutti shows the present handle.
  - Bluesky tells nobody who read a message. The option for the read messages only marks them as read in the other apps of the user, and its text tells this.
  - Bluesky gives no events for these messages, so Tutti asks each five seconds.
  - A text has 1000 characters at most. Tutti refuses a longer one before it leaves, because two parts can leave with a problem between them.
  - A deletion in Bluesky is for the owner only. The other person keeps the message, and Tutti too.
  - A link in a message can show a different text. Tutti shows the real address.

## Signal

Signal has no official API. There are two ways to become a linked device, and both are possible:

| | signalmeow of mautrix-signal | signal-cli |
|---|---|---|
| License | AGPL 3.0 | GPL 3.0 or later, with AGPL 3.0 libraries |
| To build | cgo, Rust, cmake, protoc, and a C++ compiler. Libsignal takes 3.5 minutes on a Mac with six jobs, and 1.7 GB. The library has 130 MB. | Nothing. It is a download of 131 MB with a checksum. |
| To run | Nothing | Java 25 or newer |
| To update | The version of libsignal must be exactly the version of signalmeow. It has no stable interface. | One version and one checksum. The JSON-RPC interface has a manual. |
| Old messages | The phone can send them at the login. | No |

Tutti uses signal-cli 0.14.11. Signal refuses old clients after some months, so the update must be easy, and it must not need a new compiler in CI. The price is that Tutti has no Signal message from before the login. If this becomes important, `bridges/signal` can use signalmeow, and the hub does not change.

- `bridges/signal` contains no code of signal-cli. It starts signal-cli and exchanges lines of JSON-RPC with it. The tests use a simulated signal-cli, so CI needs no Java.
- The download works on a Mac, and on Linux with an x86-64 processor. For Linux with an ARM processor, it has no library.
- The keys are in `bridges/signal` next to the key file, in one folder for each login, without encryption. Only your user account can read them. A disconnect or a new login removes the folder, also the received files. Two users of Tutti can link the same account, because each login is its own device. Signal lets only the phone remove a device, so also remove it there.
- The conversation has the account ID (ACI) of the person as its name, because a person can change or hide the number. The address of the person is the number when Signal gives it, and the account ID in the other case. The number also goes in the phone field, for the merge suggestions.
- Signal names a message with its author and its time. The bridge selects the time before it sends, so it knows the message also when the answer comes late.
- signal-cli gives each event one time. The bridge writes the event in its database first, and removes it after the hub accepted it.
- A person with a new phone has a new key. Tutti accepts the new key without a question, also for a person that you verified. Without this, signal-cli does not show the messages of this person, and Tutti has no question for it. Signal on the phone still shows the change of the safety number.
- If one person of a group gets a message, it counts as sent. A second try would give it to this person two times.
- A message with a timer also goes away in Tutti at the end of its time, unless the user keeps such messages. The time of a received message starts when the user reads it. Tutti does not show a message that a person can see one time only.
- Calls, stories, and the length of a voice message do not come to Tutti.

## Google Chat

Google Chat has an official API, so there are two ways:

| | The official API, with the login of the user | The protocol of the website |
|---|---|---|
| Account | The person who makes the app needs [a Business or Enterprise account of Google Workspace](https://developers.google.com/workspace/chat/quickstart/go). A private person has none. | Each Google account |
| Before the first login | A project of Google Cloud, a Chat app, a page of consent, and a Pub/Sub topic for the events | One login on the page of Google |
| New messages | Google sends them to the Pub/Sub topic. Without it, Tutti asks again and again. | A live connection, as in the browser |
| Risk for the account | None | Google can end the session or restrict the account |

Tutti uses the website, because the user has a private account. If the user gets a Workspace account, the official API is the better way.

- The library is gchatmeow of Deniel9204/mautrix-googlechat, at v0.2609.2. The bridge of the mautrix project is a Python program, and its new version in Go is not complete. Tutti takes the messages, the format, and the parts of the live connection from the library. It has its own HTTP client, for two reasons. The library changes the case of the names of the cookies, and it repeats a message after a lost answer.
- Google changes a cookie of the session often, and ends a session that continues with the old one. Tutti stores each new value at once. For the same reason, the browser must not use the same session, so it comes from the login window of the app, or from a private window. A new Chrome can bind a session to one computer, so the form names Firefox.
- The session opens the complete Google account. Tutti sends it only to google.com, with HTTPS. The files are on googleusercontent.com, which gets no cookie and no token of the page.
- Google asks for the key of its page with each request. The key is public and the same for everybody, but it has the form of a secret, so this repository does not contain it. The build copies it from the source code of the library on the disk (`scripts/get-googlechat-key.sh`), so a login asks no other website for it.
- Tutti sends each message one time. It repeats a request only after Google refused the token of the page, because Google did nothing then. Without an answer, the message fails, and the user looks at Google Chat.
- Google Chat has topics in each chat. A new message starts a topic. An answer to the first message of a topic is a quote in a new topic, as in a chat. An answer to a message inside a thread goes in this thread.
- At the start, Tutti reads the 200 chats with the newest messages, with 20 topics each. The protocol gives no way to the older topics, so Tutti has no older messages.
- Tutti tells Google that a page is open, because Google sends no events without it. The other persons can thus see the user as active.
- An invitation to a space, a person in the list of blocked people, and a hidden chat do not come to Tutti. Accept the invitation in Google Chat first.
- A message that Tutti cannot read, for example the card of an app, shows a line that tells it. Tutti has no calls, no own emoji of a company, and no picture of a space. It does not convert bold text.

## Discord

The official API of Discord is for bots. A bot has its own account, and it cannot read the direct messages of a person. Discord [closes an account that a program operates](https://support.discord.com/hc/en-us/articles/115002192352-Automated-User-Accounts-Self-Bots) when it finds one. The form tells this.

- Tutti does not use the library of mautrix-discord. This library tells Discord that it is Chrome on Windows, makes a false proof of an unchanged app, and imitates the encrypted connection of Chrome. Tutti does not hide, as for Instagram. The library also repeats a message after a problem of the server. The protocol is JSON on HTTPS and on one WebSocket, so `bridges/discord` speaks it itself. It contains no code with a copyleft license.
- The requests have the token, the name of the browser, and the description of the browser from the copied request. This description gets older while the real browser gets new versions. A new copy of the request makes it new.
- Discord has no login window in the apps. The window reads only cookies, and the page of Discord keeps its token in its own storage. Thus the user pastes a request in the apps too.
- Tutti sends the token only to discord.com and to the live connection on discord.gg. The files are on two other sites, which get no token.
- Tutti shows the direct messages and the groups. A server can have thousands of messages each day. Thus Tutti shows a message of a server only if Discord notifies the user about it. The settings of Discord decide: the level of the channel, of its category, or of the server, then the pauses. A mention of the user, of a role, or of everyone counts as in Discord.
- For a large server, Discord can send the messages only after a program asks for its channels. Tutti does not ask, because this is a sign of a program that collects messages. Such a server can thus show only the mentions.
- Tutti tells Discord that the user is invisible and away. Thus the phone continues to get its notifications, and the other persons do not see the user as online because of Tutti.
- At the start, Tutti reads the chats with a new message, 30 at most, or 200 for a long period. It reads 100 messages of each one, and waits two seconds between two chats. When Discord asks for a longer wait, Tutti waits, and when Discord refuses a chat, Tutti goes to the next one. The older messages arrive when the user asks for them.
- After the end of a connection, the program continues the same session, and Discord gives what is new. A new login occurs only when the session ended, or after five connections in a row that give nothing.
- Each request names the persons that Discord notifies. An "@everyone" that the user did not select, for example in the text of another person, stays a text.
- Tutti sends each message one time. It repeats a request only after Discord refused it because of too many requests, and only for a short wait. Without an answer, the message fails, and the user looks at Discord. When Discord asks for a proof that the user is a person, the message fails too, and the user continues in Discord.
- Discord tells nobody who read a message. The option for the read messages only marks them as read in the other apps of the user.
- The end of a block uses the same request as the end of a friendship. Tutti sends it only for a person that the user blocked.
- Tutti has no calls on Discord. A voice message from Tutti arrives as a sound file. A reaction with the own emoji of a server shows its name.

An unofficial network can block the account of the user. The form shows this before the login, and no network connects without the user.

## The login window

LinkedIn is the only network here whose form asks for the password. Instagram, Messenger, X, Google Voice, Google Chat, and SMS open their real page in a window of the app. LinkedIn does this too, as the second way. After the login, the window closes. The page gives the cookies of the session to the hub, as a paste does.

- An `iframe` cannot do this: the networks refuse to load in one, and a page cannot read the cookies of a different website.
- The window has its own empty store of cookies, and the app empties it at the end. Thus one network can have two accounts, and no login stays on the device.
- The window always shows the address. No script of Tutti runs in the page, and the page cannot call the app. The window looks only at the address and at the cookies. "Cancel" in the form also closes the window, and its cookies then go nowhere.
- `internal/connector/bridge/windows.go` has the address and the names of the cookies for each network. The app has its own list in `apps/apple/logins.txt`, and refuses all that is not there. A wrong hub thus cannot ask for the cookies of a bank. A new network needs a change of the two lists, and a new version of the app.
- The cookies are as strong as a password. They are in no log, no error, and no storage of the page. An error gives only the names of the missing cookies.
- The window keeps the honest name of the program. Google and Meta can refuse a window in an app. Tutti does not imitate a browser to change that, and a paste stays possible.
- The window refuses an address that is not a website of the network. Thus the login with Google or Apple on the page of X does not work, and the login through the page of a company neither.
- LinkedIn sends two more headers from its own page. The window cannot read them without a script, so the bridge uses the values of its library.
- Zulip still needs its API key. The page of Zulip has no public way to give it to an app, and Tutti does not ask for the password in its place.
