# Settings, compared with WhatsApp

The goal is nearly the same settings as WhatsApp. Some settings depend on each real network, so they come with the connectors.

| Setting | State |
|---|---|
| Theme, text size, Enter to send | Done |
| Pin and archive a chat | Done |
| Compact lists, hidden message previews | Done |
| Hidden chats with a passphrase and auto-lock | Done |
| Hidden chats with a face, a fingerprint, or a PIN | Done. A browser uses a passkey. The Android app uses a key in the secure chip of the phone, because its window has no passkeys. |
| Notifications, sounds, quiet hours, mute a chat | Done, also while Tutti is closed in a browser. The Android app gets them while it is closed with its own connection to the server, or through Firebase when the server and the app have the values of a project (`docs/human-steps.md`). The Mac app must be open. The page "Notifications" lists the devices that get them, sends a test to each one, and removes it. |
| Photos, files, voice messages, reactions, replies | Done, on each network that has them |
| Read receipts, typing signal | Done, on each network that has them. Off at the start. When they are off, some networks also hide what other people read. |
| Link previews, export of the chats | Done. The export is on the page "Privacy and data". |
| Lock of the app, blocked screenshots | Done. The app lock needs a passphrase. Blocked screenshots work in the Android app only. |
| Last seen, online status | Done, on Telegram, Slack, and Zulip. WhatsApp tells it only to a person who is online, and then the phone gives no notifications, so Tutti does not ask. Tutti never shows you as online. |
| Disappearing messages | Done, on WhatsApp, Signal, and Telegram. Tutti deletes its copy at the end of the time, unless you keep it. The library of Instagram does not tell the timer. |
| Blocked people | Done, on WhatsApp, Signal, Telegram, LinkedIn, Instagram, and Discord. The page "People" starts and ends a block. Only the app of LinkedIn can end a block there. The library of Instagram gives no list, so Tutti knows only the blocks that you made in Tutti. |
| Profile photo and name | Done. Email and iMessage give no photo, so only your address book has it. Teams needs a new connection for it, because it asks for one more permission. |
| Picture of a group | Done, on WhatsApp, Telegram, Signal, Instagram, Messenger, and Discord. A new picture arrives when the group changes it. Slack, Teams, Bluesky, Google Voice, X, and Google Chat give no picture for a group, and a team that Tutti relays keeps its initials. |
| Group: new name, add or remove a member, leave | Done, where the network permits it. Slack needs the Slack app of the settings again, because it asks for two more permissions. SMS, Google Voice, and the group messages of Slack do not permit it. Tutti cannot change a group on X, or a channel of a server on Discord. |
| Your own name, photo, and status text on a network | Done, on WhatsApp, Signal, and Telegram: "Your profile" in the menu of an account. Slack and Teams need more permissions for it. |
| Your name in Tutti | Done, on the page "Account". It is also the name for the login. |
| Linked devices and login | Done. The page "Account" lists the devices, and logs out each one. |
| Automatic media download | Done, for all the chats, for one network, and for one chat: never, photos only, or all. Off at the start. The computer of Tutti gets the files of a new message before you open them, up to 10 MB for each file. Some networks do not tell the size of a file. Then only a photo arrives by itself. |
| New photos in the photos of the phone | Done, in the Android app only, for all the chats, for one network, and for one chat. Off at the start. The app saves them while it is open, and the photos from before its first start, or from before the option was on, stay in Tutti. Pictures of emails never go there. |
| Voice messages as text | Done, on the computer of Tutti with whisper.cpp and ffmpeg, or on this device with TinyASR (`docs/adr/0020-voice-on-the-device.md`). "Hide text" hides the text of one message, on this device only. |
| A recording before it leaves: hear it, record it again, and send it as voice, text, or both | Done. The text needs whisper.cpp and ffmpeg on the computer of Tutti, or the download on this device. |
| Full quality of photos | Done, for each message, in the sheet "Attach". On at the start. Each network can start with smaller photos. |
| Storage use, deletion of old messages, deletion of all the data | Done |
| Wallpaper, for all the chats and for one chat | Done. The picture stays on your devices. A new device gets it when a device that has it is also online. |
| Starred messages | Done. The list is a command of the command palette. On a phone, the search finds it by its name. |
| Edit and delete a sent message | Done, on each network that permits it and during its time. Each message can go away only in Tutti. A deletion waits 6 seconds in Tutti, so you can undo it. When a network refuses, the message stays with the reason. |
| Language of the app | English only. The page "Appearance" shows it. |

## More than WhatsApp

Tutti also has these options for people who use it all day. The page "Everyday settings" has the 20 that most people change. Many of the others are also in the menu of the thing that they change: the icon of the network, a translation, a thread, a section, the line "New", and a message that did not leave. Each change there has a way back. On the other pages, "More options" holds what few people change, and the search of the settings opens it.

A new user starts with some other values than the table. The order of the chats waits while you look, and the chat list folds by itself. A chat goes to the archived ones after 30 days without a message. Tutti opens on the last chat, and nothing moves. A question comes before the first message to a person on a network. Each message waits 5 seconds. A user from before this change keeps the values of the table until "Reset this page".

The options of a chat have no such bar, because each of them shows its old value beside the new one. The rare options of one person or one team are in "Rules by network", below "Values by person".

| Option | Default |
|---|---|
| Command palette: open a chat, select the network of the next message to a person (`mod+1` to `mod+9` while it is open), or start an action or a workflow from the keyboard. A phone finds it by its name in the search | `mod+k` |
| Search in people, messages, and files. The filters are `from:`, `network:`, `has:file`, and `since:` | `alt+shift+f` |
| A shortcut for each action, which the user can change, or remove with Backspace. The page tells when two actions have the same keys. With the mouse on a message, `e` is for a reaction, and else it archives the chat | See the Shortcuts page |
| Keys that do the same, because a browser, the system, or the keyboard can keep the first ones away: threads, merge, emoji, and fold the chat list. They stop when the user selects different keys | `alt+d`, `alt+shift+m`, `alt+shift+e`, `alt+b` |
| Key set: the keys to start from, of Tutti, Slack, or Gmail, or none | Tutti keys |
| Keys that work while a different app is in front, in the Mac app only: open Tutti, and a quick message | `alt+space`, `alt+shift+space` |
| Filters of the chat list, such as `unread or asks:me` and `has:file since:1st`. They show while the search is open | None |
| Swipe right on a chat, short and long | Draft a reply, pin |
| Swipe left on a chat, short and long | Archive, hide |
| Double tap, hold, and two fingers up on a chat | Call, preview, next unread |
| Swipe right on a message, short and long | Answer, forward |
| Swipe left on a message, short and long | Remind me, copy |
| Two fingers up on a message | Select many |
| Double tap and hold on a message. The mouse selects a word with two clicks, so the reaction is for a finger only | The emoji that you use most, all actions |
| Tap once on an open picture, PDF, or video, and press and hold it | Shows or hides the buttons, opens the menu |
| Double tap an open picture or PDF, and an open video | Zooms, skips 10 seconds |
| Swipe left or right on an open file, swipe down, and two fingers | Next or previous file, closes it, zooms |
| Distance of a short and of a long swipe | 30%, 60% |
| Swipe right on a page, or left in an open chat, where no chat or message takes it. Back is also a choice for each gesture on a message | Back |
| Vibrate, and the speed of a double tap and of a hold | Same as the device |
| Undo after a gesture | 5 s |
| Swap left and right | Off |
| Mouse: swipe with two fingers, middle click, drag a chat onto another, drop a file, point at a chat. The two chats can also become a team, and a file can wait for a question | On, new window, merge, attach, on |
| Hold the send button. Pull down on the list for the search, or for new messages | Send later, search |
| Undo send: hold each message for a time | Off |
| If sending fails: keep it here and ask me, or try again by itself 1, 3, or 5 times, only when it is certain that the message did not leave | Keep it here and ask me |
| Who gets a reply to an email with several people: everyone, the sender, or a question each time | Everyone |
| Warn before a reply to many people, or to a new person outside your company | More than 10 people |
| Sections with a name in the chat list. The mouse moves a chat to a section, and changes the order | None |
| Mute a section from 22:00 to 07:00, and on Saturday and Sunday. The pinned chats have this option too | Off |
| Banner, sound, badge, phone, and watch for each kind of event. A phone uses its own column in place of the banner | See the Notifications page |
| A VIP always tells you, also in a team, a muted chat, and the quiet hours. The quiet hours can win | Nobody is a VIP |
| Follow Do Not Disturb and Focus. A browser does not tell Tutti about it, so the device then plays the sound | On |
| Words that always tell you, for all the networks or for some, and until a day | None |
| Chats that tell you in every space, and also in the quiet hours. A click opens the space of the chat | None |
| One summary of the messages that did not tell you, at fixed times. The assistant can write it, from the chats that it can read | 08:00 and 18:00, the assistant |
| Sound: as the device, a short tone, or none. A different pitch for each network | Same as the device, off |
| Text of a banner: also on a locked phone, or never | Same as the device |
| Buttons on a banner: draft a reply or write one, and archive. No button sends a message | Draft, Archive |
| The badge counts the chats, each message, or nothing | The chats |
| What the activity shows, and when its dot goes away: when you open it, or when you answered each message of the last week | All, when you open it |
| Filters: tabs above the chat list, each with a rule such as `unread network:slack not:muted` | None |
| Remind me: a message comes back in the activity at a later time | |
| Quick reactions: the five emoji that a message offers first. The mouse shows the first three | 👌 ❤️ 👀 😂 👍 |
| Pin a message at the top of its chat, mark it as unread, or select many messages to forward them. Each one is also a choice for a gesture | |
| A chat opens at its oldest unread message. A message is read when the view reaches it | |
| Automatic translation of each received message that you look at. It takes the place of the text, and "Show original" brings the text back | Off |
| Where Tutti translates: the server (LibreTranslate, or the model of the assistant), or this device (`docs/adr/0022-translation-on-the-device.md`) | The server |
| Language of the translations: one language, or the same as the device. One chat can have a different one, or none | The first language that you read |
| Languages that you read. A message in one of them has no automatic translation | English |
| More than one model, and a model for each workflow | None |
| A local model from a list of seven. The first user downloads it to the computer of Tutti, with Ollama. The download needs 2 GB of free space more than the size of the model | None |
| A calendar, for quiet hours, workflows, and the assistant | None |
| Fonts: one for Tutti itself, for the messages, for the emails, and for the code. One chat can have a different one for its messages. Each one is a font of Google Fonts, a file of the user, or the font of the device. The server gets a font of Google one time, and only when a device needs it | Geist, and JetBrains Mono for the code |
| Colors of the app: eight sets, each with a light and a dark version, or your own color for six parts | Tutti |
| Theme: light, dark, or black. High contrast, 24-hour or 12-hour clock | Same as the device |
| Size of the text in pixels, round corners, width of the chat list, longest line of a message | 15, 16, 344, 560 |
| Density: compact, standard, roomy | Standard |
| Messages as bubbles, as lines, or compact with one line for each message | Bubbles |
| Photo of the sender beside the messages that you get, with the icon of the network on it: all chats, teams, or off | All chats |
| Name of the sender above a message: full or short. Two people of a chat with the same first name keep their full names | Short |
| Names in a mention: full or short. Only your screen changes, and the network always gets the full name | Full |
| Contact photo: the photo of the address book, then of the network, or only the initials | Photo, or initials |
| Update contacts by itself: once a day, when you open Tutti. Only from the device that gave its contacts last, or from the Mac of the server | On |
| Name of the network beside the time | Off |
| Icon of the network beside a message: always, never, or while the mouse is on the message | Always |
| Spaces such as Work and Private: each one shows only the chats, calls, activity, and numbers of its accounts. An account can be in more than one. Each space has its own sections and pins | None, so Tutti shows all the accounts |
| Hours of a space: its days, and a start and an end in the time zone of the user. Outside them, its accounts send no notifications, as in the quiet hours | None |
| Follow the Focus of this device, in the iPhone app only: a Focus with the name of a space opens this space, and its end brings back the one from before | Off |
| Switch by itself: a space opens at the start of its hours. At the end, the first space without hours opens. A bar tells it, and "Stay" stops the switches until you open a space | Off |
| What you see of a closed space: nothing, a dot, or a number. A message that was not sent always shows | Nothing |
| A space asks for the passkey. It opens together with the hidden chats | Off |
| "Everything" in the menu of the spaces | On |
| Network icons: each in the color of its network, or all in gray | In their own colors |
| Messages of one person stay together for a time | 5 minutes |
| No movement, style of the dates, first day of the week, time zone | Same as the device |
| The chat list folds in a narrow window, and shows no chats when it is folded. It can also show the names below the photos | Off |
| The Return key of a phone sends. A computer has its own option | Off |
| Order of the chats: newest, unread, or name. A section can have its own. The order can wait while you look | Newest first |
| A new message of a VIP puts the chat at the top of its section | On |
| Threads that tell you about a reply: yours, all, or none | Yours |
| Open a thread beside its chat, or in its place. A thread can also be followed or not, in its menu | Beside the chat |
| The line "New" goes away when you answer, or when you leave the chat | When you answer |
| Hide a section when it is empty | On |
| Mute a chat for 1 hour, in its options | Off |
| Suggest chats of the same person | On |
| Build threads from quotes, on the networks without threads (`docs/adr/0024-threads-from-quotes.md`) | On |
| Quiet chats go to the archived ones after a number of days. A new message brings them back | Never |
| A mark on each chat with a message in its field | On |
| Question before the first message to a person on a network | Off |
| The next message starts on the network of the last message, or on the one that you use most, or you select it each time | Last message |
| An email from the chat answers the newest thread, or starts a new one | Newest thread |
| Markdown in the messages: bold, lists, and code | On |
| Remove the place from a JPEG photo before it leaves | On |
| Videos play by themselves, without sound: never, always, or on Wi-Fi only, where the device tells it | Off |
| Lines of the last message: 0, 1, or 2 | 1 |
| Your own tabs in the activity: a name, the kinds, the networks, only what is new | None |
| Tutti opens on the last chat, the chat list, or the activity | Chat list |
| `:)` into an emoji | Off |
| Correct spelling: as the device, on, or off | Same as the device |
| Say who wrote a message that you forward: yes, no, or a question each time | Yes |
| Speed of a voice message | 1x |
| Order of the networks in the composer. The mouse drags a network in the list, a finger drags its icon, and Shift with an arrow key moves the open row | The order of Tutti |
| Show a network in the composer. A hidden network still answers its own messages | On |
| Signature below each message that you write on a network. A forwarded message does not get it | None |
| Import older messages of a network: 1 month, 1 year, or everything that the network gives. The page "Old messages" also has 3 months, and sets it for all the networks. "Show older messages" in a chat asks the network for the messages from before. A chat that is shorter than the window asks by itself, but not while the import is paused. An account from before this start value keeps 1 month | 1 year |
| Pause the import of older messages. The first 30 days always arrive | Off |
| Name of an account, and the account that starts new chats | The address, the first account |
| Language of the replies of the assistant, for all the networks | The language of the other person |
| Different values for one network: read receipts, typing signal, messages that delete themselves, undo send, if sending fails, quiet hours, time that Tutti keeps the messages, assistant, language of the answers, files, camera roll | Same as everywhere |
| Different values for one person or team: network of the reply, assistant, always tell me, size of the text, undo send, one or more languages of the answers, time that Tutti keeps the messages, files, camera roll. A person wins over a network, and a network wins over everywhere | Same as everywhere |
| The assistant sorts the messages of a person by topic, where it can read them by itself | On |
| When a message arrives, the assistant does nothing, writes a draft, or sends a reply. Its buttons work in every chat | Do nothing |
| A limit in words for what the assistant says to one person | None |
| The assistant asks before it sends more than a number of messages a day, or no such limit | 20 messages |
| Swipe on the icon of the network to change the network | Off |
| All the options as a file (`tutti.toml`): edit, import, export, compare with the default, and go back to an older one | Advanced page |
| Profiles: a full set of values that turns on with a space, or by hand. The lock, the times to keep messages, the time zone, and the options for scripts are the same in each profile | None |
| The API, for a program with a token of your account | On |
| The commands of `tutti` | On |
| Webhooks: Tutti calls an address when a message arrives, or was not sent (`docs/scripts.md`) | None |
| The MCP server, where other agents ask Tutti (`docs/scripts.md`) | Off |
| Your own CSS. It cannot load a file. An address with `?plain` at its end opens Tutti without it | None |
| Logs of the server without message text, for the first user only | Advanced page |
| Voice messages as text | On |
| Voice messages become text | On the server |
| Save files by itself: never, photos only, or all | Never |
| Save photos to the camera roll, in the Android app: at once, or after 1 day, 1 week, or 1 month | Never |
| Save files in: the folder of the device, or a question each time, where the browser can ask | Same as the device |
| Lock Tutti one minute after you leave it. It asks for a passphrase first | Off |
| Lock Tutti when you leave it, or after 1 minute to 1 hour without a touch or a key | Never |
| Lock the hidden chats again when you leave Tutti, after 1 minute to 1 hour, or never | After 5 minutes |
| Lock Tutti now, with a button or a key | `alt+shift+k` |
| Open the locked screen: as the device does, or with the passphrase only. This option is on the advanced page | As the device does |
| Keep a copy on this device, to open Tutti fast and without a connection. Each device has its own choice, on the advanced page | On |
| Blur Tutti in the app switcher | On |
| Block screenshots in the Android app | Off |
| Open hidden chats: in the main list, or in their own section | In the main list |
| Forward from a hidden chat: ask first, allow, or never | Ask first |
| Notification of a hidden chat: no name and no text, the name only, or none | No name and no text |
| Search finds the hidden chats while they are open | On |
| The photos of the hidden chats go to the camera roll while they are open | Off |
| The assistant reads the hidden chats by itself while they are open | Off |
| Keep messages for 1 year or for 90 days. Pinned messages stay. Tutti counts the old messages and asks before it deletes them. When two persons or two networks have different times, the longest time wins. | Always |
| Keep messages that delete themselves, for all the networks, for one network, or for one chat | Off |
| Keep messages that the author deletes, for all the chats or for one chat. This starts with the next deletion. Tutti still deletes a file that opens one time and a message with a timer. | Off |
| A message that a network refuses stays in the chat and asks you. This is not a choice, because Tutti never sends again by itself | Always |
| New people can join: each person who opens the address can create an account. Only the first user has this option, and `SetSignUp` changes it | On |

`mod` is Command on a Mac and Ctrl on other computers. The `tutti` command changes the same options with `GetSettings` and `UpdateSettings`.
