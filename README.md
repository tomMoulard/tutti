# Tutti

One chat per person, across every network.

Tutti connects email, Telegram, WhatsApp, Signal, SMS, Slack, Teams, Zulip, IRC, LinkedIn, Instagram, Messenger, Bluesky, Google Voice, X, Google Chat, and Discord. Some of these connections are not official. The settings tell you which ones, before you connect. [docs/human-steps.md](docs/human-steps.md) lists what each network needs from you.

## Start it with Docker

```sh
curl -fsSLO https://github.com/tomMoulard/tutti/releases/latest/download/compose.yaml && docker compose up -d
```

Then open http://localhost:8080 and create your account. [deploy/README.md](deploy/README.md) explains the next steps, and how to use Tutti on a server with your domain.

To build it yourself, you need Go, Node, pnpm, and Docker.

## While your server is down

| | |
|---|---|
| Your 100 newest chats, and the chats that you opened | You can read them. |
| Older messages and large files | Not before the server is back. |
| A message you send | It waits on this device, and goes by the network you chose. Tutti never picks another one. |
| Messages for you | Most networks keep them for you. One that deletes itself can be gone. |
| SMS | They still arrive in the SMS app of your phone. |
| Assistant, workflows, later messages | They stop, and start again with the server. A late message asks you first. |

If you run the server, see if it runs, start it, and read why it stopped. Run these commands in the folder of `compose.yaml`:

```sh
docker compose ps -a
docker compose start tutti
docker compose logs --tail 50 tutti
```

## Your real accounts

```sh
make run
```

Then open http://127.0.0.1:7801 and select "Connect an account". Most mail providers need an app password. An app password is a second password for one program.

The real data is in its own database. The file `.tutti/live.key` decrypts your logins, so keep a copy of it.

## Simulated networks

To try all the networks with example data, run:

```sh
make dev
```

Then open http://127.0.0.1:7800.

To simulate a message from another person, run this in a second terminal:

```sh
./bin/tutti Receive network=whatsapp fromAddress=+33600000001 fromName="Sam Rivera" body="Are you there?"
```

[AGENTS.md](AGENTS.md) explains the code. [docs/adr](docs/adr) explains the decisions.
