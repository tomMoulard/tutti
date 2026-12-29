# 11. Bridges and the new networks

WhatsApp, Google Messages, and LinkedIn have no official API for a personal account. The good libraries for them have the GPL or the AGPL license. A program that contains such a library gets the same license. For this reason, each of the three networks is a separate program in `bridges/`, which is a separate Go module. The hub starts the program and speaks to it with lines of JSON on its standard input and output. The hub contains no line of these libraries. This is a common approach, not legal advice. Get a legal opinion before you sell Tutti.

A bridge uses the contract of a connector, so the same contract tests apply. The hub gives the login to the bridge at each start. The bridge gets no variable of the hub, because the variables can hold the password of the database. The hub shows a network only when its program is in `bin/bridges/`.

The earlier plan used Synapse (a Matrix server) with the complete mautrix bridges. Tutti uses only the libraries of these bridges. Thus there is no second server and no second database.

The rules of the networks are different:

- WhatsApp: Tutti is a linked device. The library keeps its keys in a file without encryption, in the folder `bridges/whatsapp` next to the key file. Only your user account can read the file. Tutti sends no typing signal, because the phone then stops its own notifications. If you disconnect WhatsApp in Tutti, also remove the device on the phone.
- SMS: an Android phone connects with Google Messages. The answer of the phone to a request does not mean that the message left. Thus Tutti waits for the state of the message, one minute at most. Without an answer, the message fails, and the user looks at the phone.
- Messages on a Mac: Tutti reads the database of the Messages app and sends with AppleScript. This needs Full Disk Access.
- LinkedIn: Tutti uses the complete session of one browser window: all its cookies, the two headers of the LinkedIn page, and the name of the browser. With two cookies only, LinkedIn ended a real session after some requests. The user closes the window, because two programs cannot share one session. It reads one chat at a time and waits between two chats. LinkedIn creates a chat only together with a message. Tutti never writes a message that the user did not write, so the first message of a new chat starts on LinkedIn.
- Slack and Teams: Tutti uses the official API with an app that the user creates. Teams gives no events to a program on a personal computer, so Tutti asks each five seconds.

An unofficial network can block the account of the user. The form shows this before the login, and no network connects without the user.
