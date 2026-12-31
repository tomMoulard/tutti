# 0023: The Android app opens the hosted server or one other

## Context

The Android app opened one address only, which the build writes in it. A person with an own server had to build the app. The mockups of the login and of the sign-up on the phone show two choices: "Hosted by Tutti" and "My own server" with its address.

## Decision

- The address of the build stays the hosted one. The app keeps one other address, also while the hosted one is open (`Servers.java`).
- An app from before this choice has no other address, so it opens the same server and the same login. It shows no new question. The choice is a part of the form of the login only.
- The page belongs to its server, so a different choice opens the page of the other server. The page shows the fields of the name and the password only while the selected server is its own server. Thus the password goes only to the address that the user sees.
- The other address needs HTTPS with a certificate that Android accepts. The app also refuses an address where no Tutti answers `GET /phone`, and the page then shows the reason.
- A change stops the notifications of the old server, and forgets the presses on their buttons. Each server has its own login, and the login of the old server stays.
- When the other server does not answer, the screen with the problem has the button "Open the hosted Tutti". So nobody is stuck on a wrong address.
- A page in a browser came from its server, so it has no choice.

## Consequences

- After a change during a sign-up, the page of the other server starts with "Log in". The user selects "Create an account" again.
- The app does not open a hub at home that has only HTTP. Use the browser of the phone for that, or give the hub a domain with HTTPS.
- The iPhone app and the Mac app keep one address. Their build fixes the domains that WebKit gives the functions of an app to (`WKAppBoundDomains`), and an app cannot change this list later.
- Firebase works only for the server with the same project as the app. The server tells the name of its project (`GetPushKey`), and the page compares it with the one of the app. For each other server, the app keeps its own connection.
