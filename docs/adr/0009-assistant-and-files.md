# 9. Assistant, notifications, and files

The assistant is off at the start. The user gives it one of three levels: it drafts when the user asks, it answers and waits for an approval, or it answers alone. A person wins over a network, and a network wins over the settings. The red button stops the assistant everywhere, also for the exceptions.

The assistant always asks before a message about a code, a password, or money. It also asks before the first message to a person, and after a limit of messages in one day. A list of words finds these subjects, so it can miss one. The level "on its own" is a decision that the user takes for each person or network.

A workflow that the assistant makes is off until the user turns it on. It asks before each message. A text inside a received message is data for the LLM, and never an instruction.

The hub decides if an event shows a notification, because the rules need the options, the chat, and the time. The client shows it only when the user looks at a different window. A hidden chat gives the text "New message" and no name.

Undo send holds a message in the hub. A message that the hub gave to a network cannot come back.

The database keeps the content of the files. The hub downloads a received file from the network when the user opens it. The browser shows only pictures, sounds, videos, and PDF files. All other types are a download, because a page of a different person can otherwise use the API with the rights of the user.

A reply and a thread use the function of the network, and not a quote in the text. The client offers a reaction, a file, or a thread only on a network that has it.
