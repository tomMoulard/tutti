# Tutti

One chat per person, across every network.

Milestone 1 is complete on simulated networks. No real network is connected yet.

To try it, install Go, Node, pnpm, and Docker, then run:

```sh
make dev
```

Then open http://127.0.0.1:7800.

To simulate a message from another person, run this in a second terminal:

```sh
./bin/tutti Receive network=whatsapp fromAddress=+33600000001 fromName="Sam Rivera" body="Are you there?"
```

[AGENTS.md](AGENTS.md) explains the code. [docs/adr](docs/adr) explains the decisions.
