# Bridges

Each folder is one program that connects the hub to one network. The hub starts it. [docs/adr/0011-bridges.md](../docs/adr/0011-bridges.md) explains the reason.

These programs contain libraries with a copyleft license. If you give a program to another person, its license applies to the complete program:

| Program | Library | License |
|---|---|---|
| `whatsapp` | whatsmeow (MPL 2.0) with libsignal | GPL 3.0 |
| `signal` | signal-cli, a separate program | GPL 3.0 or later. It contains libsignal and libsignal-service-java, AGPL 3.0 |
| `sms` | libgm of mautrix-gmessages | AGPL 3.0 |
| `linkedin` | linkedingo of mautrix-linkedin | AGPL 3.0 |
| `instagram` | instameow of mautrix-meta | AGPL 3.0 |
| `messenger` | messagix of mautrix-meta (AGPL 3.0), and whatsmeow (MPL 2.0) with libsignal (GPL 3.0) | AGPL 3.0 |
| `gvoice` | libgv of mautrix-gvoice | AGPL 3.0 |
| `x` | twittermeow of mautrix-twitter | AGPL 3.0 |
| `googlechat` | gchatmeow of Deniel9204/mautrix-googlechat | AGPL 3.0 |
| `discord` | None with a copyleft license. The program speaks to Discord itself. | The license of Tutti |

Never import these libraries in the module of the hub. The linter refuses it.
