# 5. LLM and workflows

The user enters an endpoint with the OpenAI chat format. The key is encrypted with a key file that is outside the database. The API returns only its last four characters, and a new endpoint never receives the old key.

The LLM has no tools, except in the step "Run an agent". It reads messages and returns text. Other people write those messages, so they can contain false instructions. The worst result is a bad text in the same chat, because the LLM sees only that network of that chat.

A workflow plans its next run before it does the current one. Thus a crash can lose a run, but cannot send two messages. A new workflow asks the user before each message. The user can select "Send alone".

A workflow keeps its original person after a merge, and the hub follows the merge at each run. After an undo, the messages go to the original person again.

A workflow has steps in a tree: a question with two branches, a repeat with a maximum number of times, and a time to wait for an answer. `internal/core/flow.go` changes the tree into a flat list, so the place of a run is one number. The database keeps this place and the text that the run found. A run that waits needs no memory and no open process. If the hub stops while a run works, the run fails, because nobody knows what it did.

A run belongs to one chat. While it waits there, a new message continues it and does not start a second run. While a run works, a new message waits until the end of its work, because it is not known if the run will wait. The hub stores a run before the model writes, and it looks for an open run under a lock on the workflow.

A change of the workflow, its switch, or a stop also stops the runs that work or wait for an answer. A message that waits for the user stays, but the old steps after it do not run.

A workflow can start for each person of a kind, such as an estate agent. It then reads only the chats that the assistant can read, and never a hidden chat. The answer goes to the person who wrote, on the network that this person used. When it sends alone, the rules of the assistant are also true: it asks before a message about a code, a password, or money, and before the first message to a person. It looks at the text and at each message of the person since the start of the run. If the model has a problem before it knows that the message starts the workflow, the log of the hub has the problem and the user sees no run. This is also true after the three tries of "Try again".

Each workflow has the limit of messages in one day that the assistant has. After it, each message waits for the user.

A workflow for many chats has no person to write to, so its text goes to the user only. This text is in the conversation with the assistant. The assistant does not read it again, because the workflow can have more chats than the question.

A draft of a workflow stays in the hub until a message field takes it. The hub gives it to one device only, so the user cannot send it two times.

When an answer waits for the user, the conversation with the assistant tells the name of the person. The database keeps the line without the name, and the hub adds it when the user reads the line. So the name is not there while the chat is hidden or its space is closed.

A step can send a picture, a video, or a voice message. The user selects the file one time, and the same file leaves each time. The LLM does not see it. It asks the user first when the workflow asks first, and it follows the same rules as a text. The hub keeps the file while a workflow or a run needs it.

A step can start a call, but only the user starts it. The run always waits, also in a workflow that sends alone. The device starts the call, and then it tells the hub to continue the run.

An agent works on one task, with eight moves at most. It can run code and read a page. Other people write the messages, so an agent sends nothing. It reads only the web addresses that the user wrote in the task, because a different address can carry a message away.

The code of a step or of an agent is JavaScript. It runs in QuickJS, a small JavaScript engine, inside WebAssembly (`internal/sandbox/`). Many people can use one hub, so the code gets no network, no files, no variables of the hub, and no clock of the hub. It has the text of the message and what the steps before it found. It stops after 2 seconds, or when it needs more than 32 MB. Two programs run at a time on one hub, and each result has 8 KB at most. An error of the code can contain a message, so only the run log has it, and never the log of the hub.

The user can give the assistant a picture with a question. The model sees only the picture of the last question. For an older one, it gets the word "Picture".

The log of a run tells each problem in plain words. The technical text goes to the log of the hub.
