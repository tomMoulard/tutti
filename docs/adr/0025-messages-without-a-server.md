# 25. Data on the device, and messages without a server

This decision takes the place of number 16.

The hub holds the data. Each device also keeps a copy of what its screens show, so that Tutti opens at once and works without a connection.

- `saved.ts` keeps the last answers of the hub in IndexedDB. A screen shows the copy first, and then the answer of the hub. After the first list, the device also gets the 100 newest chats, one after the other.
- A chat opens at its first unread message. Thus a chat from the copy shows at once only when it has all that the list tells. An older copy shows only when the hub does not answer.
- Files stay on the device after the user opened them: 25 MB for one file, 300 MB for all. The oldest files go first. A small record for each file has its size and its last use, so the device does not read or write a file to count the space.
- `drafts.ts` keeps the drafts. A draft has the ID of its message from the start, so the hub never sends it two times. A draft also has the people of an email reply and the members that its names mean. All the windows of a browser share the drafts: a window writes only the draft that it changed, and it learns when a different window sent or removed one. A text that stays in the field of a window after that keeps its ID until the user changes it, so a second press on Send sends nothing.
- `public/notify.js` is the service worker. It keeps the page and its files. A browser accepts it only on a safe address: `https`, or `localhost`. The Android app uses `localhost`. A plain browser on `http://` and an address of the home network opens Tutti only with a connection.

## A message without a server

`outbox.ts` keeps a message that the hub cannot get. The user selected its text, network, and account, so it leaves by itself when the hub answers again, and never on a different network. The messages of a chat keep their order. Before, such a message failed, and the user sent it again by hand.

- The hub gets the message with the ID of its first try, so it sends it one time at most, also when only the answer was lost.
- A message that waited more than one hour asks first. After some hours, it can reach a person at a bad time or answer an old message.
- "Do not send" takes the message off the screen, and the field stays as it is. For some seconds, "Undo" lets the message wait again at its old place. It keeps its ID, so it leaves one time at most, also when the hub possibly has it: the line below the bubble tells so. A message that waits on the hub for a network still gives its text back to the field, because the hub does not keep a stopped message.
- When the hub refuses the message, it stays with its error until the user tries again.
- A place does not wait, because it is old when it arrives. A reaction and a forward do not wait either: they fail, and the user sees it.
- A message to a hidden chat waits in memory only. A chat that left the list of its space counts as hidden, as for a draft.

One bar tells what does not answer: the device, the server, or a network of the open chat (`hubState.ts`). ADR 4 has the messages that wait on the hub for a network.

## The safety of the copy

The copy has no encryption of its own, because a key in the browser protects nothing. The device protects it. For this reason:

- A hidden chat never goes into the copy, and its draft stays in memory. The user can hide a chat while the hidden chats are locked, so the draft of a chat that is not in the list of the hub stays in memory too, and the lists, threads, and files of the copy go away when a chat leaves the list. The list of a space has only a part of the chats, so a draft keeps the last space that had its chat, and it leaves the disk when the list of this space does not have the chat any more. The rest of the copy has only the open space. While the hidden chats are open, the device keeps no new answer, except the options.
- A log out, or the end of the session on a different device, removes the copy and the drafts at the next contact with the hub.
- "Keep a copy on this device" in the privacy page turns it off for one device.
- The lock of the screen covers the copy. The options on the device can be old, so each touch counts, and the lock closes when the hub gives newer options. It does not protect the files of the browser from a person who can read the disk.

A search in the messages, a translation, and the passphrase of the hidden chats need the hub.
