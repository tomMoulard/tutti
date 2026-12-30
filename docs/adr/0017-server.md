# 17. Tutti on a server on the internet

## Context

Tutti ran only at home, with one address, and without HTTPS. The user has a server with Traefik (a proxy that gets the certificates). The user wants a landing page, the app, and the API at three names of his domain.

## Decision

- `tutti.DOMAIN` is a page that shows what Tutti is. It is one static file with its own font, so it asks no other site. It offers an own server and the hosting on this server, and it says who can read what in each case. It names only the networks of `internal/core/network.go`, and `e2e/landing.spec.ts` makes sure of this. Its button opens the installed Android or Mac app with the address `tutti://open`, and then offers the browser. The page never opens the app by itself, and the address does nothing but open the app. The page also has the Android app, the Mac app ([ADR 18](0018-mac-app.md)), and the steps for the home screen of an iPhone, because Tutti has no iPhone app. Each own server shows the same page. The Android and Mac apps of a release open only our hosting, so the page offers them only there, and "Use our hosting" always leads there.
- `app.tutti.DOMAIN` serves only the files of the client and the Android app. `api.tutti.DOMAIN` serves the rest. One hub answers for both names, and refuses each other name.
- `TUTTI_APP_URL` and `TUTTI_API_URL` give the two names to the hub. The hub writes the address of the API in the page when it serves the page. Thus one build works at home and on each server. Without the two variables, all stays as before.
- Only the origin of the app can read the answers of the API (CORS). The check against other sites stays, also for the other sites of the same domain.
- On the internet, the session cookie is `__Host-tutti`. It is for the API only, and the browser sends it only with HTTPS. The three names belong to one site, so `SameSite=Strict` works.
- Behind the proxy, all connections have the address of the proxy. The hub reads the last address in `X-Forwarded-For`, which the proxy writes. Otherwise, one person who tries passwords locks all the others.
- Each person can be a user, so an address that a user enters must be public there: a model, a calendar, a web page of a workflow, and a mail server. The hub tests the address of each connection, and not the name, because a name can change its address. At home, all addresses work, because a model or a mail server can be on the same computer.
- A visitor sends 64 KB in 20 seconds at most, and a user sends 32 MB in 10 minutes at most.
- A passkey belongs to the name in the address, so each user adds a new one for the server.
- The Android app opens an `https://` address without its tunnel, because the page then has all its functions.

## The gate

In a new Tutti, the first visitor becomes the administrator. Thus Traefik asks for a temporary password at the start. Only the page asks for it. The answer to the correct password holds a second cookie, and Traefik opens the API only with this cookie. A password question at the API does not work, because the page tries again each second, and the server blocks an address after 20 refused requests.

`gate.sh open` removes the gate. It refuses to do this while the first account does not exist.

## Consequences

- An app that was installed before `tutti://` existed does not open from the landing page. It needs a new install. The browser is the way until then.
- The hosting has no move of the data to an own server, so the landing page does not promise one. The user connects the accounts there again.
- The server has its own database and starts empty. The Tutti at home and the Tutti on the server do not know each other.
- The Messages app of a Mac does not work on the server. The contacts come from the phone app, the Mac app, or a file.
- After the gate opens, each person on the internet can create an account, as at home. The first user can close this with "New people can join" on the page "Your account".
- A mail server or a model in the private network of the server does not work.
- The proxy stops an upload after 60 seconds, which is its default. A file of 25 MB thus needs 3.5 Mbit/s. The option `respondingTimeouts.readTimeout` of the entry point changes this.
- The proxy blocks an address for three hours after 20 answers with an error in 10 minutes, on all the sites of the server. Many refused actions in Tutti can cause this.
- The server of the user has an old processor. It needs 47 seconds to write a voice message of 10 seconds as text.
