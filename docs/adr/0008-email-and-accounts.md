# 8. Accounts and email

The user connects an account in the settings. The hub makes sure that the login works, then stores it encrypted. No API method returns a password. The hub connects each network again after a failure. After a refused login, it waits for the user, because many wrong logins can block an account.

A hub with simulated networks accepts no real account. Thus example data never mixes with real people, and a test never sends a real message.

Tutti connects a mail account with IMAP and SMTP. These rules apply:

- Mail from one person goes to the chat of that person. Mail between several people is a group.
- Tutti ignores newsletters and automatic mail. It shows the report of a failed delivery.
- At each start, Tutti reads the last 30 days again, 1000 mails per folder at most. The hub ignores the mail that it has. If Tutti is off for more than 30 days, it misses the older mail.
- A message answers the last mail of the chat, so the other person sees one discussion.
- The chat hides the copy of the earlier mail in an answer. It shows the names of the attached files, but not the files.
- Mail in the inbox that says it comes from the user is ignored, because the sender of a mail can be false. The folder of sent mail is the only source for the mail of the user.
- Tutti marks nothing as read, and deletes nothing.

Tutti knows the servers of the large providers. For another domain, it looks at the public mail records only to recognize Google, Apple, Fastmail, and Microsoft. It never sends a password to a server that only DNS names. Microsoft accepts only OAuth (a login on its own page), which Tutti does not have yet.
