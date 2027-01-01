# 9. Assistant, notifications, and files

When a message arrives, the assistant does nothing, writes a draft, or sends a reply. It does nothing at the start. A draft waits in the message field of its chat until the user sends it. When the user presses a button of the assistant, it reads that chat only, and this works in every chat. A person wins over a network, and a network wins over the settings. The red button stops the assistant everywhere, also for the exceptions.

The assistant always asks before a message about a code, a password, or money. It also asks before the first message to a person, and after a limit of messages in one day. A list of words finds these subjects, so it can miss one. "Send a reply" is a decision that the user takes for each person or network.

"What did I miss?" gives a card with one line for each chat, and "Tell Bob and Carol ..." gives one message for each chat. The LLM returns the number of a chat and a text. The hub finds the chat, the network, and the account of its last message, so a text of a different person cannot select who gets a message. Nothing leaves before the user presses "Send". The hub takes this decision one time, and then each message leaves one time as a normal message: it stays failed until the user presses "Retry". A card is in the conversation without the chats that are hidden or in a closed space. The private name of a contact does not go into a message: the hub puts the name that the person uses on the network in its place.

The user can select the chats that the assistant reads for one question. The LLM then gets no older part of the conversation, because that part can tell what the other chats say.

A workflow that the assistant makes is off until the user turns it on. It asks before each message. A text inside a received message is data for the LLM, and never an instruction.

The Analysis page asks the LLM for a digest when the user opens it, and when the user selects a different period. The LLM gets the last messages of the chats that the assistant can read, 40 for each chat and 400 in total at most. When there are more, the quiet chats give all their messages, the busy chats share the rest, and the page says that it is not complete. A new message starts no question, and the hub gives the last answer again while the messages are the same. The LLM returns a number for each question and each promise. The hub finds the message with this number, so the person, the network, and the time never come from the LLM. A question must be in a message of a different person, and a promise in a message of the user. "Today" limits only what changed: an open question does not end at midnight, so the two lists have the last 7 days or more.

The hub decides if an event shows a notification, because the rules need the options, the chat, and the time. The client shows it only when the user looks at a different window. A hidden chat gives the text "New message" and no name.

Undo send holds a message in the hub. A message that the hub gave to a network cannot come back.

The database keeps the content of the files. The hub downloads a received file from the network when the user opens it. The browser shows only pictures, sounds, videos, and PDF files. All other types are a download, because a page of a different person can otherwise use the API with the rights of the user.

A reply and a thread use the function of the network, and not a quote in the text. The client offers a file or a thread only on a network that has it. Where a network has no reactions, the emoji leaves as a reply. The client asks first, because this is a real message, and an SMS can cost money.

An edit, or a deletion for everyone, goes first to each network that has the message. Tutti changes its own copy only when all of them accept. If one network refuses, the error tells which networks have the change, and the user can try again. A message that is deleted only in Tutti stays in the database without its text, because the network can give it again with the old messages.
