# 5. LLM and workflows

The user enters an endpoint with the OpenAI chat format. The key is encrypted with a key file that is outside the database. The API returns only its last four characters, and a new endpoint never receives the old key.

The LLM has no tools. It reads messages and returns text. Other people write those messages, so they can contain false instructions. The worst result is a bad text in the same chat, because the LLM sees only that network of that chat.

A workflow plans its next run before it does the current one. Thus a crash can lose a run, but cannot send two messages. A new workflow asks the user before each message. The user can select "Send alone".

A workflow keeps its original person after a merge, and the hub follows the merge at each run. After an undo, the messages go to the original person again.
