# Tutti

One chat per person, across every network.

Tutti connects email, Telegram, WhatsApp, Signal, SMS, Slack, Teams, Zulip, IRC, LinkedIn, Instagram, Messenger, Bluesky, Google Voice, X, Google Chat, and Discord. Some of these connections are not official. The settings tell you which ones, before you connect. [docs/human-steps.md](docs/human-steps.md) lists what each network needs from you.

## Start it with Docker

```sh
curl -fsSLO https://github.com/tomMoulard/tutti/releases/latest/download/compose.yaml && docker compose up -d
```

Then open http://localhost:8080 and create your account. [deploy/README.md](deploy/README.md) explains the next steps, and how to use Tutti on a server with your domain.

To build it yourself, you need Go, Node, pnpm, and Docker.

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
