# Tutti

One chat per person, across every network. [ADR 17](https://github.com/tomMoulard/tutti/blob/main/docs/adr/0017-server.md) explains the decisions. The repository of Tutti holds these files in `deploy/`, so change them there. `update.sh` replaces them here.

| Address | Content |
|---|---|
| `tutti.SITE` | The landing page, and `/mac/Tutti.zip` for a Mac |
| `app.tutti.SITE` | The app. `/tutti.apk` leads to the Android app of the same version on GitHub |
| `api.tutti.SITE` | The API, the files, and the export |

For a computer at home, one file is enough: see "At home, with one command" below.

This folder is its own Compose project, so `docker compose` in this folder never touches the other services. It uses the network and the certificates of Traefik.

| Path | Content |
|---|---|
| `.env` | The secrets. `setup.sh` creates it. |
| `data/hub/secret.key` | **The key that decrypts the logins of the networks. A backup without it has no login.** |
| `data/hub/bridges/` | The sessions of WhatsApp, Signal, SMS, LinkedIn, Instagram, Messenger, Google Voice, X, Google Chat, and Discord |
| `data/postgres/` | The database |
| `state/` | The time of the last look for a new version, and the last update |
| `backups/` | The last backup of each of the last 14 days, and all the backups of the newest day |

GitHub builds each version, and the server only gets it. Nothing is built here.

## At home, with one command

This needs only Docker. It has no domain, no backup, no free translation, and no text for voice messages. In a new folder:

```sh
curl -fsSLO https://github.com/tomMoulard/tutti/releases/latest/download/compose.yaml && docker compose up -d
```

Then open http://localhost:8080 and create your account. Only this computer can open the page. The file is `compose.home.yml` of this folder.

For a new version, run this in the same folder:

```sh
docker compose pull
docker compose up -d
```

`docker compose down` stops Tutti and keeps the data. **`docker compose down -v` also deletes the messages and the logins.**

## The first start

The server needs:

- Docker, and a Traefik that reads the labels of Docker. Its entry point for HTTPS gets the certificates by itself (`http.tls.certResolver`), because the labels of Tutti name no entry point and no resolver.
- The addresses `tutti.SITE`, `app.tutti.SITE`, and `api.tutti.SITE` in the DNS.
- The name of the Docker network that Traefik uses. `docker network ls` shows the names. In the commands below, it is `traefik`.

Run this in a new folder:

```sh
curl -fsSL https://github.com/tomMoulard/tutti/releases/latest/download/tutti-deploy.tar.gz | tar -xz
./setup.sh example.com traefik
./update.sh
```

Then:

1. Read the temporary password: `grep GATE_PASSWORD .env`
2. Open `https://app.tutti.SITE`. The name is `tutti`.
3. Create your account. It is the administrator. Its password needs 12 characters or more, with one small letter, one capital letter, one digit, and one other character at least, for example `Long-password-1`. Do not use this example.
4. Remove the temporary password: `./gate.sh open`

`./gate.sh close` sets the temporary password again.

`TUTTI_TRAEFIK_NETWORK` in `.env` holds the name of the network. If the network does not exist, `setup.sh` and `update.sh` stop before they change the version.

The apps of a release open `app.tutti.cyprin.eu`, so the landing page of a different server does not offer them. In the Android app, open the menu "Server" below the login, select "Self-hosted server", and enter `app.tutti.example.com`. For the Mac, use the browser, or build the app with your address: `make android SERVER=https://app.tutti.example.com`, and the same with `make mac`.

## A new version

GitHub builds a version from each commit of `main` that passes the tests. The image of the server goes to `ghcr.io`, and the Android app, the Mac app, and these files go in the release. On the server, in this folder:

```sh
./update.sh
```

The script looks for the newest version. If it is newer than the one that runs, it makes a backup, gets the image and the apps, and starts the new version. An older version never replaces a newer one. `TUTTI_REPO` in `.env` names a different repository. The page "Version" of the settings shows the version that runs, and this command when the script is not running.

To get each new version without a command, run this one time in this folder:

```sh
(crontab -l 2> /dev/null; echo "*/5 * * * * cd $PWD && ./update.sh >> update.log 2>&1") | crontab -
```

The server then looks for a new version each five minutes. A commit whose tests fail gives no version, so the server keeps the one that runs. `update.log` shows each update and each problem. The page "Version" shows if the script runs, and the last update. It says "Not running" when the crontab has no line for the script in this folder, or when the script got no answer for 30 minutes. Without this line, a run by hand does not make it "Running". `crontab -e` removes the line.

GitHub signs the Android app with its own key (`docs/human-steps.md`), and Android refuses an update with a different key. An app from `make android` thus needs a new install.

## Sign in with Google

`TUTTI_GOOGLE_ID` and `TUTTI_GOOGLE_SECRET` in `.env` are the registration of this server at Google, for the login to Tutti and for Gmail. `docs/human-steps.md` in the repository explains how to get them. Without them, Tutti does not show the button, and Gmail needs an app password.

## Telegram and Teams

`TUTTI_TELEGRAM_ID` and `TUTTI_TELEGRAM_HASH` in `.env` are the app of this server at Telegram. With them, a user enters only the phone number and the code. `TUTTI_TEAMS_ID` is its app at Microsoft. With it, a user enters only a code on the page of Microsoft. `docs/human-steps.md` in the repository explains how to get them. Without them, each user enters an own app. An account keeps the app that it was made with.

## GIFs

`TUTTI_GIPHY_KEY` in `.env` is the key of this server at GIPHY, for the search of GIFs. `docs/human-steps.md` in the repository explains how to get it. The server asks GIPHY, so GIPHY gets the words of the search, but not the address of the device. Without the key, Tutti shows no search.

## Files as links

A network without files, for example SMS, gets a link to `https://app.tutti.SITE/shared/`, with a long secret. The link opens one file for 7 days. The temporary password also closes this page. So this link works for other people only after `./gate.sh open`.

## Sign in with Apple

`TUTTI_APPLE_TEAM`, `TUTTI_APPLE_LOGIN_ID`, `TUTTI_APPLE_LOGIN_KEY_ID`, and `TUTTI_APPLE_LOGIN_KEY` in `.env` are the registration of this server at Apple, for the login to Tutti. `docs/human-steps.md` in the repository explains how to get them. Without them, Tutti does not show the button.

## Notifications of the Android app

`TUTTI_FIREBASE_ACCOUNT` in `.env` is the key of the service account of a Firebase project, as base64. `docs/human-steps.md` in the repository explains how to get it. The app needs the file `google-services.json` of the same project when it is built. They are optional: without them, the Android app keeps its own connection to this server, at `https://app.tutti.SITE/phone`. It works only while the gate is open.

## Maps and live locations

The hub gets the map and the addresses from OpenStreetMap, so its servers do not see the devices of the users. The public servers are for light use only. For many users, set your own servers in `.env`:

- `TUTTI_MAP_URL`: the pictures of the map, for example `https://tile.openstreetmap.org/{z}/{x}/{y}.png`.
- `TUTTI_PLACES_URL`: a Nominatim server, for the search and the address of a point.
- `TUTTI_NEAR_URL`: an Overpass server, for the places near a point. Without it, Tutti shows none.

A person whose network has no live location gets a link to `https://app.tutti.SITE/live/`, with a long secret. The temporary password also closes this page. So this link works for other people only after `./gate.sh open`.

## Backup

The service `tutti-backup` writes two files each day: `tutti-DATE.dump` is the database, and `tutti-DATE.files.tar.gz` has the key and the sessions of the bridges. Keep the two files together, and keep a copy on a different disk. Each person with both files can read your messages and use your accounts.

To make a backup now:

```sh
docker compose exec tutti-backup /backup.sh now
```

`.env` is not in the backup. If you lose it, `setup.sh` creates new secrets. Then set the new password in the database.

## Restore

This replaces all the data of now.

```sh
name=tutti-2026-12-31-030000 # Select one from backups/
docker compose stop tutti tutti-backup
docker compose exec -T tutti-db dropdb -U tutti --force tutti
docker compose exec -T tutti-db createdb -U tutti tutti
docker compose exec -T tutti-db pg_restore -U tutti -d tutti --exit-on-error < "backups/$name.dump"
tar -xzf "backups/$name.files.tar.gz" -C data/hub
docker compose up -d
```

## Go back to an older version

`docker image ls tutti` shows the versions. A new version can change the database, and an older one does not know this change. Thus restore the backup from before the update too.

1. Set the older version in `TUTTI_VERSION` in `.env`.
2. Do the steps of "Restore" with the backup that `update.sh` made before the update.

## A lost password of the administrator

The next visitor can create the first account again, so close the gate first.

```sh
./gate.sh close
docker compose exec tutti ./hub -forget-first-password
```

Create the account again in the app, then run `./gate.sh open`.

## Remove Tutti

`docker compose down` stops all its services and keeps the data. The other services of the server continue.
