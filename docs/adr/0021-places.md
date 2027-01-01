# 0021: Places and live locations

## Decision

The hub gets each picture of the map and each address from OpenStreetMap, and it keeps them in its memory for 7 days. The map site sees the hub, and not the device of the user. The operator can change the three services, see `deploy/README.md`. The places near a point need a third service, so they are off at the start. Each map shows the credit of OpenStreetMap. The search starts with the Enter key, because the rules of the public service do not permit a search after each letter.

A place leaves alone, without a text. A network without places gets the name, the address, and a link to a map.

A live location starts only after a press of the user, and it has an end: 15 minutes, 1 hour, or 8 hours. Only Telegram can also share it until the user stops it, because only there the network itself moves it and shows it. A bar on each screen tells who sees the user, and stops it with one press. In a chat, it is below the header. The chat list has a line that shows all the live locations. It also shows on the locked screen, without a name. The hub keeps only the last position, and deletes it at the end. No device keeps it.

A network without live locations gets a link to `/live/` on the hub. The link has a random secret of 32 bytes. The page shows the position, its age, and the end, but not the name of the user. A hub without a public address has no such link, and the sheet says it. WhatsApp also gets a link. Its message `LiveLocationMessage` has only the first position. The next ones have their own encryption, with the key of `fastRatchetKeySenderKeyDistributionMessage`. The library whatsmeow has the name of this key and no code for it, so a linked device cannot move a live location.

The device that starts a live location sends the positions while Tutti is open. There is no service in the background of the Android app.

A model never gets a position: `core.HidePlaces` removes it from each text. The assistant and the workflows have no tool that sends a place.

## Consequences

- A browser stops the positions when the page is closed or the phone is locked. The other person then sees the age of the last position.
- When a network does not tell if it has the message, the bar stays. The link then still works, and a live location of the network can only end there.
- The bar stays for a hidden chat and for a chat of a closed space, without its name.
- The map in the sheet has no buttons. The wheel of a mouse and two fingers change its scale. The large map of a message has them.
- Tutti shows a live location of WhatsApp only with its first position.
