# 7. Client design

The interface is black, white, and gray, with two colors. Yellow marks the place where the next message goes. Red marks an error or a deletion. A network is an icon and never a color, because a person cannot remember twelve colors. The message field also shows the address, so the user sees the exact target before they send.

The state of a message is its shape. A sent message is solid, a message on its way has an outline, a scheduled message has a dashed outline, and a failed message has a red outline.

The chat list, the workflows, the analysis, and the settings are pages with one navigation. On a large screen, the list stays beside the page, and the user can fold it. On a phone, each page uses the complete screen. A dialog is only for one short decision.

The client shows no control for a function that the server does not have. The design also shows a calendar, read receipts, link previews, and different AI models. The server has none of them, so the client does not show them.

Each action has one entry in `actions.ts`. The keyboard, quick access, and the Shortcuts page read the same list, so a new action appears in all three.

A thread opens beside the chat on a wide screen, and in the place of the chat on a small one. A reply on a network with threads goes to the thread. On other networks, the reply shows its question.

A gesture never sends a message. The swipe that changes the network is off by default, because a wrong network is the worst mistake in this product.

The font files and the icons are in the build. The client loads nothing from another server.
