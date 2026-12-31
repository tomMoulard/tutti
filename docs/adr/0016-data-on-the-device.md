# 16. Data on the device

The hub holds the data. Each device also keeps a copy of what its screens show, so that Tutti opens at once and works without a connection.

- `saved.ts` keeps the last answers of the hub in IndexedDB. A screen shows the copy first, and then the answer of the hub. After the first list, the device also gets the 100 newest chats, one after the other.
- A chat opens at its first unread message. Thus a chat from the copy shows at once only when it has all that the list tells. An older copy shows only when the hub does not answer.
- Files stay on the device after the user opened them: 25 MB for one file, 300 MB for all. The oldest files go first. A small record for each file has its size and its last use, so the device does not read or write a file to count the space.
- `drafts.ts` keeps the drafts. A draft has the ID of its message from the start, so the hub never sends it two times. A draft also has the people of an email reply and the members that its names mean. All the windows of a browser share the drafts: a window writes only the draft that it changed, and it learns when a different window sent or removed one. A text that stays in the field of a window after that keeps its ID until the user changes it, so a second press on Send sends nothing.
- `public/notify.js` is the service worker. It keeps the page and its files. A browser accepts it only on a safe address: `https`, or `localhost`. The Android app uses `localhost`. A plain browser on `http://` and an address of the home network opens Tutti only with a connection.

Tutti sends nothing by itself when the connection comes back. A message without a connection fails, and its text stays in the field. The user looks at the target again and sends it. An automatic send after some hours can reach a person at a bad time or answer an old message.

The copy has no encryption of its own, because a key in the browser protects nothing. The device protects it. For this reason:

- A hidden chat never goes into the copy, and its draft stays in memory. The user can hide a chat while the hidden chats are locked, so the draft of a chat that is not in the list of the hub stays in memory too, and the lists, threads, and files of the copy go away when a chat leaves the list. The list of a space has only a part of the chats, so a draft keeps the last space that had its chat, and it leaves the disk when the list of this space does not have the chat any more. The rest of the copy has only the open space. While the hidden chats are open, the device keeps no new answer, except the options.
- A log out, or the end of the session on a different device, removes the copy and the drafts at the next contact with the hub.
- "Keep a copy on this device" in the privacy page turns it off for one device.
- The lock of the screen covers the copy. The options on the device can be old, so each touch counts, and the lock closes when the hub gives newer options. It does not protect the files of the browser from a person who can read the disk.

A search in the messages, a translation, and the passphrase of the hidden chats need the hub.
