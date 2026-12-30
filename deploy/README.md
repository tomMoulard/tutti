# Tutti

One chat per person, across every network. [ADR 17](https://github.com/tomMoulard/tutti/blob/main/docs/adr/0017-server.md) explains the decisions. The repository of Tutti holds these files in `deploy/`, so change them there. `scripts/deploy.sh` replaces them here.

| Address | Content |
|---|---|
| `tutti.SITE` | The landing page, and `/mac/Tutti.zip` for a Mac |
| `app.tutti.SITE` | The app, and `/tutti.apk` for Android |
| `api.tutti.SITE` | The API, the files, and the export |

This folder is its own Compose project, so `docker compose` in this folder never touches the other services. It uses the network and the certificates of Traefik.

| Path | Content |
|---|---|
| `.env` | The secrets. `setup.sh` creates it. |
| `data/hub/secret.key` | **The key that decrypts the logins of the networks. A backup without it has no login.** |
| `data/hub/bridges/` | The sessions of WhatsApp, Signal, SMS, LinkedIn, and Instagram |
| `data/postgres/` | The database |
| `backups/` | The last backup of each of the last 14 days, and all the backups of the newest day |
| `src/` | The source code of the version that runs |

## The first start

1. Read the temporary password: `grep GATE_PASSWORD .env`
2. Open `https://app.tutti.SITE`. The name is `tutti`.
3. Create your account. It is the administrator. Its password needs 12 characters or more, with one small letter, one capital letter, one digit, and one other character at least, for example `Long-password-1`. Do not use this example.
4. Remove the temporary password: `./gate.sh open`

`./gate.sh close` sets the temporary password again.

## A new version

GitHub builds a version from each commit of `main` that passes the tests. The image of the server goes to `ghcr.io`, and the Android app, the Mac app, and these files go in the release. On the server, in this folder:

```sh
./update.sh
```

The script looks for the newest version. If it is newer than the one that runs, it makes a backup, gets the image and the apps, and starts the new version. An older version never replaces a newer one. `TUTTI_REPO` in `.env` names a different repository. The page "Version" of the settings shows the version that runs.

To get each new version without a command, run this one time in this folder:

```sh
(crontab -l 2> /dev/null; echo "*/5 * * * * cd $PWD && ./update.sh >> update.log 2>&1") | crontab -
```

The server then looks for a new version each five minutes. A commit whose tests fail gives no version, so the server keeps the one that runs. `update.log` shows each update and each problem. `crontab -e` removes the line.

GitHub signs the Android app with its own key (`docs/human-steps.md`), and Android refuses an update with a different key. Thus do not mix the apps of the two ways.

### Without GitHub

On your computer, in the repository of Tutti, with all the changes committed:

```sh
scripts/deploy.sh my-server tutti example.com
```

The script sends the last commit, builds it on the server, makes a backup, and starts the new version. It also builds the Android app with the key of your computer, because Android refuses an update with a different key. It builds the Mac app too, so your computer must be a Mac. `SKIP_APPS=1` keeps the two old apps.

## Sign in with Google

`TUTTI_GOOGLE_ID` and `TUTTI_GOOGLE_SECRET` in `.env` are the registration of this server at Google. `docs/human-steps.md` in the repository explains how to get them. Without them, Tutti does not show the button, and Gmail needs an app password.

## Notifications of the Android app

`TUTTI_FIREBASE_ACCOUNT` in `.env` is the key of the service account of a Firebase project, as base64. `docs/human-steps.md` in the repository explains how to get it. The app needs the file `google-services.json` of the same project when it is built. Without them, the Android app gets notifications only until Android stops it.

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
2. Do the steps of "Restore" with the backup that `deploy.sh` made before the update.

## A lost password of the administrator

The next visitor can create the first account again, so close the gate first.

```sh
./gate.sh close
docker compose exec tutti ./hub -forget-first-password
```

Create the account again in the app, then run `./gate.sh open`.

## Remove Tutti

`docker compose down` stops all its services and keeps the data. The other services of the server continue.
