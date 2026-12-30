# 2. People and chats

A chat is a query, not a stored object. The chat of a person holds the direct messages of all their identities. All groups and teams with exactly the same people are one chat, on any network. A merge or its undo changes the chats immediately, because nothing is copied.

Tutti merges two persons alone in one case only: the address book of the user says that they are one contact. For all the other reasons, it asks. It suggests a merge for an equal phone number, email address, or name, and when an unknown number writes its name, for example "It is Noor". The chat list shows one suggestion at a time, and the People page of the settings shows all of them. A weaker reason, such as the same family name, shows only when the user opens the merge of this person.

The user sees the merged chat before the merge. A split gives one address its own chat again. When this address came with a merge, the split brings the old person back. The chat that leaves keeps the silence, the hidden state, and the assistant level of the merged chat. It also has no automatic translation when the merged chat has none. After a split, Tutti does not suggest the same two persons again.

The user can also give Tutti an address book. If two persons have an address in one contact, Tutti merges them at the import, and the People page shows the merge with a way back. A new address of this contact later goes to the same chat. Tutti keeps only the name, the phone numbers, and the email addresses of a contact. It keeps no contact without an address. Tutti does not merge in three cases: one of the chats is hidden, the user split the two persons or refused the suggestion, or the address book has the address under two names. Such an address is the number of a family or a company.

The device reads the contacts, because the hub can be a server without any. The Android app and the Mac app ask for the permission when the user selects "Use my contacts", and send the list to the hub of this user. Each browser can import a vCard file (`.vcf`), and Chrome on Android can also select some contacts. The page reads the file, so the photos and the postal addresses in it never leave the device. When the hub itself is a Mac at home, it can also start a small helper app, `apps/contacts-mac`. Only the first user has this last way.

A new import replaces only the contacts of the same source: the phone, the Mac app, or the computer of the hub. A file replaces only the contacts of an earlier file with the same addresses.

The user can also make a contact in Tutti, or change one. This contact wins over the imported ones and stays after each import. It never goes back to the address book of the phone. It can link a number to a person, so the first chat with this number goes in the chat of this person. A message from a number that is in no contact is a new person.

A contact names a person who has only a number or an address. A contact that the user makes always names its person. The name changes only the person, and not the identity on the network. Thus the text that Tutti sends to a network, for example the notice of a relay team or the author of a forwarded message, has the name of the network. In a group, a message also shows this name. The assistant sees the name of a chat that it can read, but not the list of the contacts and not the notes.

The send selector of a team chat lists each group, because one network can have two groups with the same people.
