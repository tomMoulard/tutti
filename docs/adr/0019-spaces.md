# 19. Spaces

A space, such as Work or Private, holds some of the accounts of the user. In a space, Tutti shows only the chats, messages, calls, activity, and numbers of these accounts. "Everything" is the view of all the accounts, and the only view of a user without a space.

- The hub does the filter, and not the client. `closed` in `spaces.go` gives the accounts and the teams that the open space does not show, and each query of chats, messages, or numbers gets them. `TestClosedSpaceIsInNoAnswer` calls each method of the API in a space.
- The open space is a state of the user, so all the devices show the same space. A notification does not depend on the device that made the change.
- An account can be in more than one space. An account without a space shows only in "Everything". A team that has a chat on a closed account is closed too, because its messages go to all its networks.
- A person stays one person. Contacts and the hidden, muted, and archived chats are the same in each space. Pins and sections belong to a space. A suggestion to merge has only persons, addresses, and reasons that the open space shows. A merge joins the two persons in each space.
- Rule 1 stays: the hub refuses a message from a closed account. A chat tells where its other half is, and only the user opens it.
- A workflow and a conversation with the assistant belong to the space where the user made them, and read only this space. "Everything" shows all the workflows, and it has its own conversation. This conversation is always visible, so it never reads a space that asks for the passkey.
- A run of a workflow or of the assistant keeps the accounts that it used. A view that does not show one of them does not show the run.
- When the user deletes a space, its workflows stop and its conversation with the assistant goes. In "Everything", a workflow could write from an account that the user did not select for it.
- A closed space gives no notification and no ring. The option of the user adds a dot or a number. A message that was not sent always shows, because the user must know.
- A space can have hours, in the time zone of the user. Outside them, an account that is in no other open space is quiet, as in the quiet hours. A VIP, a word, or a chat that always tells the user acts there as in the quiet hours.
- The hours of a space can also open and close it. `core.SpaceAt` looks only at the last start or end since the user opened a space, so the choice of the user holds until the next one. New hours count from the time of the change. "Everything" never closes by itself. "Stay" stops the switches until the user opens a space again, also when the hours change.
- A chat that can always reach the user gives its notification in each space. The notification has the space of the chat, and a click opens this space first. It has no button that acts on the chat, because the open space does not show it. A space that asks for the passkey gives no name.
- A forward to a different space asks each time. The hub decides it: `ForwardMessage` sends nothing and returns the two spaces, until the user agrees. An account in the two spaces needs no question.
- A message for later and a draft with a time leave at their time in each space, because the user already selected their account.
- Tutti does not follow the Focus of a device. No app gives its name to the page: a browser and the apps for the Mac and the iPhone tell nothing, and the Android app tells only if it is quiet.
- A space is not a lock. A space with "Ask for my passkey" uses the lock of the hidden chats: one unlock opens both. Without it, "Everything" does not show its accounts, and Tutti tells nothing about them except a message that was not sent.
