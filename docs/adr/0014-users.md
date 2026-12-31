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

## The login with Google and Apple

A user can continue with Google or Apple in place of the name and the password. The hub shows a button only when it has a registration at this service. The two services follow the same rules and the same code (`internal/hub/loginwith.go`). The points below tell about Google, and the part "What is different with Apple" tells the rest. Google uses the page `/google`, which the connection of Gmail also uses, because Google accepts only registered addresses.

- The hub asks Google for `openid email profile` only. It gets no mail and no lasting permission, and it keeps no token. The connection of Gmail is a separate permission.
- The `sub` of the ID token identifies the account, never the address or the name. An address can move to another person. Tutti never gives an existing user to a Google account: the user logs in with the password first, then connects Google in the settings. The hub asks for the account password before a connection and before a disconnection, as for a new password. A passkey opens the hidden chats only, so it asks for their passphrase, but a Google account opens the complete account. A disconnection also ends the other sessions of the user, because this Google account possibly opened them.
- A stranger who took a session and the password can connect a Google account. So a password that the first user gives to a person always disconnects Google and Apple. When a user changes the password, the form shows the address of the connected account and asks if Tutti must also disconnect it.
- A Google account without a user can create one, with the rules of the first account and of the sign-up. It enters a name first. This question also stops a user who has an account already and did not connect Google.
- The hub offers Google only at an address where the browser can come back. Google opens only the registered address. For a hub at home this is `localhost`, so a phone that uses the numbers of the address gets no button.
- The hub makes sure that the token is from Google, for this hub, not too old, and the answer to this login (nonce). It uses a state and PKCE. The token comes directly from Google with HTTPS, so the hub does not test its signature, as OpenID Connect permits.

**What is different with Apple.**

- Apple sends the answer as a form to the page `/apple`, from its own site. This is the only request of a different site that the hub accepts. The hub answers with a page that sends the same form to `/apple/back`, because the browser gives the key of rule 1 below only to a request of the hub itself.
- Apple describes no PKCE. The state, the nonce, and the secret of the hub protect the login. This secret is a token that the hub signs with its key for each login, so it is never old.
- Apple gives the name one time only, at the first login. Tutti puts it in the form of the new account. The address can be a private one of Apple, or absent.
- Apple accepts only a domain with HTTPS. A hub at home without a domain has no button.
- The key for the login is separate from the key for the notifications of the iPhone, because an operator can have only one of the two.

**Who gets the session.** Google refuses its login in the window of an app, so an app opens the page of Google in a different browser. A stranger can also start a login and send its page to a person. The stranger must not get the session of this person. Two rules stop this:

1. The browser that starts a login gets a random key in a cookie that no script reads. Only a request with this key gets the session. The browser that comes back from Google never gets it by itself.
2. When the browser that comes back has the key, it is the browser that started, and nobody must enter anything. A stranger cannot put the key in the browser of a person: the prefix `__Host-` stops the other sites of the domain, and the hub refuses a request of another site. When the browser has no key, it shows a code of 8 digits with a warning, and the user enters it in Tutti. This is the same protection as for Gmail.

The same rules protect the connection in the settings. Without them, a stranger could connect the Google account of a person to an account of the stranger, and this person would then write in it.

The code has 5 tries, and a login lasts 10 minutes. The hub asks Google to show the list of the accounts, but a stranger can change the address of the page and remove this question. A page of the stranger can then send the browser of a person through Google again and again, with 5 new tries each time. For this reason the code has 8 digits and not 6: a page that does this 1000 times has a chance of 1 in 20,000. The hub keeps 10 open logins for each site of visitors, and 10,000 for all the visitors, because a visitor has no session. A site is one address with IPv4, and the first 48 bits with IPv6, because a provider can give 65,536 networks to one customer. The logins of a user with a session do not count there: each user has 10. So the memory stays limited, and visitors cannot stop a user who confirms with Google. A person with 1000 sites can still use all the places for 10 minutes. Then a new login with Google must wait, and the password continues to work.

**A user without a password.** The first account without a password still belongs to its user, so nobody can create it again. Where the hub asks for the password, this user continues with the same Google account in place of it. The confirmation is for this session only and lasts 5 minutes. It proves little on an unlocked computer: the hub asks Google for the list of the accounts (`prompt=select_account`), and a browser that is logged in at Google asks for no password there. A person at this computer can thus confirm with two clicks. The confirmation stops a stolen session on a different computer, and an accident. A user who wants more sets a password. Such a user can set a password, and must do it before the disconnection of Google. When the Google account is lost, the first user gives a new password to the other users. For the first user, `-forget-first-password` removes the password, the Google account, and the Apple account.

## Consequences

- The address uses HTTP, so a person who records the Wi-Fi traffic can read the password and the messages. A server on the internet needs HTTPS.
- The person who controls the computer can read the database, and can replace each password.
- A user changes the own name with `ChangeName`, without the password, because the name gives no access. It is also the name for the login. Nobody can remove the first user.
- The simulated hub gives each user separate simulated networks and example data.
