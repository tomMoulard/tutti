# 8. Accounts and email

The user connects an account in the settings. The hub makes sure that the login works, then stores it encrypted. No API method returns a password. The hub connects each network again after a failure. After a refused login, it waits for the user, because many wrong logins can block an account.

A hub with simulated networks accepts no real account. Thus example data never mixes with real people, and a test never sends a real message.

Tutti connects a mail account with IMAP and SMTP. These rules apply:

- Mail from one person goes to the chat of that person. Mail between several people is a group.
- Tutti ignores newsletters and automatic mail. It shows the report of a failed delivery.
- At each start, Tutti reads the last 30 days again, 1000 mails per folder at most. The hub ignores the mail that it has. If Tutti is off for more than 30 days, it misses the older mail.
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
