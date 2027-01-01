# 7. Client design

The interface is black, white, and gray, with two colors. Yellow marks the place where the next message goes. Red marks an error or a deletion. A network is an icon and never a color, because a person cannot remember twelve colors. The message field also shows the address, so the user sees the exact target before they send.

The state of a message is its shape. A sent message is solid, a message on its way has an outline, a scheduled message has a dashed outline, and a failed message has a red outline.

The chat list, the workflows, the analysis, and the settings are pages with one navigation. On a large screen, the list stays beside the page, and the user can fold it. On a phone, each page uses the complete screen. A dialog is only for one short decision.

The client shows no control for a function that the server does not have. For example, a network without read receipts shows "None" in the table of rules.

Each action has one entry in `actions.ts`. The keyboard, quick access, and the Shortcuts page read the same list, so a new action appears in all three.

A thread opens beside the chat on a wide screen, and in the place of the chat on a small one. A reply on a network with threads goes to the thread. On other networks, the reply shows its question. `0024-threads-from-quotes.md` changes this for the other networks.

A gesture never sends a message. The swipe that changes the network is on for a new user, as in the mockups, and the page "Gestures" turns it off. The composer always shows the network that it selects, because a wrong network is the worst mistake in this product.

The font files and the icons are in the build. The client loads nothing from another server.

## Change: the colors and the fonts of the user

The user can select the colors of six parts of the app. The meaning stays: one color marks the place where the next message goes, and red marks an error or a deletion. The user cannot change red. The app calculates all its grays from the background and the text, and it warns when the text is hard to read. Each chat can have its own font and its own picture. The picture stays in the storage of the browser, and the hub knows only its ID. When a device does not have the picture, it asks the hub, and a different online device gives it. The hub passes the picture through its memory and never stores it. If you delete the data of the browser on all your devices, the picture is lost. All the fonts are files of the app, so the app never asks a different server for them.

## Change: the color of each network

A network icon was a simple drawing in the color of the text, and the user did not know at first glance which network it was. Each icon now has the mark of its network and the color of its network. Email, SMS, IRC, and the phone belong to no company, so they keep the color of the text. The user does not need to remember the colors, because the shape also names the network.

The two colors keep their meaning. The icon of the network that gets the next message is on a tile in the highlight color, and the icon has the color of the text on that tile. So the color of a network only names the network. The theme holds the colors of the networks. It moves a color to the color of the text until the icon is clear on its tile: 3 to 1, and 4.5 to 1 with high contrast. The option "Network icons" gives all the icons the color of the text again.

## Change: the sets of colors and the signs of the networks

A set of colors was one list of colors, so it replaced the light and the dark theme. Each of the eight sets now has a light and a dark version, and the theme selects the version. Black is the dark version on a black page. `colorSets.ts` holds the values of the mockups, and the theme calculates the other grays, for example of a button below the mouse. `themes.spec.ts` measures the contrast of each text in each set, and names the few values of the mockups that are below 4.5 to 1.

A network icon is now a white sign on a tile in the color of its network. The network that gets the next message has a line in the highlight color around its tile. With this line, the icon keeps its color, and the highlight color still has one meaning. The option "Network icons" makes all the tiles gray.

A name in a message opens a card about the person, the group, or everyone. The card never sends by itself, and a new chat starts with its first message. When the network does not tell who is in a group, the card says so. The pinned messages are on the page about the chat, and not above the messages.
