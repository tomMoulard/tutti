# 2. People and chats

A chat is a query, not a stored object. The chat of a person holds the direct messages of all their identities. All groups and teams with exactly the same people are one chat, on any network. A merge or its undo changes the chats immediately, because nothing is copied.

Tutti never merges two persons alone. It suggests a merge for an equal phone number, email address, or name. The suggestions are in the People page of the settings, so that they do not fill the chat list.

The user can also give Tutti the contacts of the computer. If two persons have an address in one contact, Tutti suggests the merge. Tutti keeps only the name, the phone numbers, and the email addresses of a contact. It keeps no contact without an address. A contact never causes a merge alone, because one card can hold the number of a family or a company.

A browser on a Mac cannot read contacts. Thus the hub starts a small helper app, `apps/contacts-mac`, and macOS asks the user for the permission in the name of Tutti. The phone apps of milestone 4 will ask in their own way.

The send selector of a team chat lists each group, because one network can have two groups with the same people.
