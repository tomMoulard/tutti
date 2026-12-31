# 0019: Messages that delete themselves

## Decision

When the time of a message is over, Tutti deletes its copy with its files. The user can keep these messages, for all the networks, for one network, or for one chat. The value of the chat comes first, then the one of the network. A pin, a star, and the option "Keep messages" do not change this.

- Only the network tells the timer of a message. Tutti never guesses one, so a message without a known timer stays. The messages from before this version have no known timer.
- A message that you send gets its time from the answer of the network, after it left. A message that waits or that failed has no time. A message that left in many conversations at once has no time either, because each one can have a different timer.
- On Signal, the time of a received message starts when you read it. On the other networks, it starts when the message is sent.
- When Tutti keeps a message at the end of its time, it keeps this message for good, also when the user turns the option off later.
- When two chats become one, the new chat keeps these messages if one of the two did. A part that leaves a chat keeps its value.
- A network can give an old message again. If its time is over and the user does not keep it, Tutti does not store it.
- The device hides a message at the end of its time, also without a connection, and removes it from its copy when it opens the chat. It keeps no copy of the files of these messages, or of the words of their recordings, so they do not open without a connection. The last line of a chat in the list stays on the device until the hub answers.
- The other people see a new timer. They do not see that you keep the messages, and Tutti says this in its options.

A block is for one address on one network. Tutti asks the network, and stores only what the network accepted. It sends nothing to a blocked address, and starts no call to it. This is also true for a person that Tutti meets after the block. With many accounts on one network, the block is for all of them. If only some of them accept it, Tutti stores the block and tells you that an account did not do it. An account that never met the person does not count.

Tutti does not store who is online. The page asks when a chat opens, and one time each minute.

## Consequences

- A message can stay up to one minute longer when the database does not answer.
- An export or a backup from before the end of the time still has the message.
