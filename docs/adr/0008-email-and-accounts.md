# 8. Accounts and email

The user connects an account in the settings. The hub makes sure that the login works, then stores it encrypted. No API method returns a password. The hub connects each network again after a failure. After a refused login, it waits for the user, because many wrong logins can block an account.

A hub with simulated networks accepts no real account. Thus example data never mixes with real people, and a test never sends a real message.

Tutti connects a mail account with IMAP and SMTP. These rules apply:

- Mail from one person goes to the chat of that person. Mail between several people is a group.
- Tutti ignores newsletters and automatic mail. It shows the report of a failed delivery.
- At each start of the hub, Tutti reads the last 30 days again, or a longer period that the user selected, 1000 mails per folder at most. The hub ignores the mail that it has. After a lost connection, Tutti reads the new mail only. If Tutti is off for more than this period, it misses the older mail.
- A message answers the last mail of the chat, so the other person sees one discussion.
- The chat hides the copy of the earlier mail in an answer. The attached files show in the chat.
- Mail in the inbox that says it comes from the user is ignored, because the sender of a mail can be false. The folder of sent mail is the only source for the mail of the user.
- Tutti marks nothing as read, and deletes nothing.

Tutti knows the servers of the large providers. For another domain, it looks at the public mail records only to recognize Google, Apple, Fastmail, and Microsoft. It never sends a password to a server that only DNS names. Microsoft accepts only OAuth (a login on its own page), which Tutti does not have yet.

## Many accounts on one network

A user can connect many accounts on one network, for example a private and a work email address. The address identifies the account, so a second login with the same address replaces the first one and its chats continue.

A person stays one chat. Each conversation belongs to one account, and all that happens in it (a reply, a reaction, a receipt, a file) uses this account. If the account is not connected, Tutti gives an error. It never uses a different account, because the other person would see a different sender.

For a new message, the selector shows one entry for each account. It starts on the account of the latest message with this person.

Messages of the Mac and Google Messages permit one account only. The Mac has one Messages app, and the login of Google Messages has no number that identifies the phone.

## Older messages

Each network has a period for the import: a year at the start, and all the messages at most. An account from before this start value keeps its 30 days if the user selected nothing. At its start, an account reads the complete period, but 5 years at most. During a pause, it reads the last 30 days only. What is left comes page after page. Some networks give only a part of it, because they limit how much a program can read. Signal gives no old messages to a new device. WhatsApp is different: the phone sends its old messages one time, after the login. Tutti asks for all of them and keeps all of them. The phone decides how much it sends, usually 1 to 3 years.

When a chat has no more messages in Tutti, "Show older messages" asks each network of the chat for the messages from before the oldest one. The user decides this for each chat, so Tutti does not read years of messages that nobody opens. An open chat that is shorter than the window asks by itself until the window is full, so a short chat has no button. If the networks give nothing, the button comes, and it tells why.

An old message is only history. It is read, it makes no notification and no activity, and it does not go to the members of a relay team.

## Names, order, and the state of an account

The name of an account is for the user only, and it never goes to a network. The account for new chats comes first in the list of its network. The page of a network shows the time of the last event as "Last sync". A login that the network refused shows as "Signed out", and all other failures as "No answer".

If a message cannot be sent, Tutti keeps it and asks the user. The page shows this as a fixed text and not as a choice, because Tutti never sends a message on a different network.
