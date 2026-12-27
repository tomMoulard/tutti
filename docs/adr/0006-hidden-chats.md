# 6. Hidden chats

The hub enforces the lock. Without an unlock token, the API does not list a hidden chat and refuses its content. The client keeps the token in memory only.

This protects against a person who uses your open app. It does not encrypt the messages in the database. A person with access to the computer files can read them.

There is no recovery for a forgotten passphrase in the app. A person with access to the database can remove it.
