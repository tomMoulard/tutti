# 0014: Many users on one server

## Context

Tutti had one owner and no login. Each device on the Wi-Fi saw all the messages. Many persons want to use one server, each with their own networks.

## Decision

- One `Server` holds one `Hub` for each user. A hub has its own connectors, job queues, events, and locks. A request goes to the hub of its session. Thus no method of the API needs to think about a different user.
- Each query has the owner in its condition. A test reads the SQL files and fails for a query without it, unless the query is in a short list of internal queries.
- The owner `me`, from before the accounts, is the first user. The first visitor creates this account and gets its data. After that, each person who can open the address can create an account. The first user can also add a user, give a new password to a user, and remove a user with all the data. The first user can close the sign-up. It is open at the start.
- A new password has 12 characters or more, with one small letter, one capital letter, one digit, and one other character at least. `internal/core/password.go` holds the rule, and the hub applies it only where a password is set: the first account, the sign-up, a change of the password, and a password that the first user gives to a person. The login does not apply it, so a password from before the rule continues to work. The pages show the rule and the missing parts, but only the hub decides. The passphrase of the hidden chats is a different thing and keeps its own rule. The database holds its Argon2id hash. After five wrong passwords, a device waits 30 seconds.
- A session lasts one year. The browser keeps its token in a cookie that no script can read, and the database holds only the SHA-256 sum. The name of the cookie has the port, because two hubs on one computer share the cookies.
- One device creates 5 accounts in 24 hours at most. With IPv6, all the addresses of one network (the first 64 bits) are one device.
- A user sees the devices with a session, and can log out each one. The name of a device comes from the text that its browser sends. The database changes the time of the last request after 5 minutes only, so not each request writes.
- The end of a session also stops its open streams. The page then loads again and shows the login, so nothing of the user stays in its memory.
- Each user can connect all the networks. The Messages app of the Mac has the messages of its owner, so for another user the Mac shows a question, and the owner must permit it. The contacts of the Mac are for the first user only.
- The chats, the read messages, and the options are in the hub, so all the devices of a user show the same. These stay on one device: a text that is not sent, the last chat, the folded lists, and the background pictures.
- A server has 50 users at most, because the job queue of each user keeps one connection to the database.

## Consequences

- The address uses HTTP, so a person who records the Wi-Fi traffic can read the password and the messages. A server on the internet needs HTTPS.
- The person who controls the computer can read the database, and can replace each password.
- There is no function to change a name. Nobody can remove the first user.
- The simulated hub gives each user separate simulated networks and example data.
