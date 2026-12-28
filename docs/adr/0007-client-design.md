# 7. Client design

The interface is neutral, and a color always means a network. The ring around a person has one arc for each network that you share. A sent message and the message field have the color of the network that carries the text. Thus the user sees the target before they send.

Each action has one entry in `actions.ts`. The keyboard, quick access, and the Keys tab read the same list, so a new action appears in all three.

A gesture never sends a message. The swipe that changes the network is off by default, because a wrong network is the worst mistake in this product.

The font files and the icons are in the build. The client loads nothing from another server.
