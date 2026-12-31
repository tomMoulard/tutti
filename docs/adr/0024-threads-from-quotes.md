# 0024: Tutti builds threads from quotes

This changes one rule of `0007-client-design.md`: on a network without threads, a reply showed its question and stayed in the chat.

## Context

Slack, Zulip, and email have threads. WhatsApp, Signal, Telegram, SMS, and the others have only a quote above a reply, or no reply at all. In a busy chat, the replies to different questions mix. The mockups show the quotes of these networks as a thread, with a switch that is on at the start.

## Decision

- A reply whose question is in Tutti goes under this question. A quote of a reply joins the same thread, so a long chain is one thread. The chat shows the first message, the number of its replies, and the time of the last one.
- A network tells the question of a reply by its ID. SMS, LinkedIn, Google Voice, and IRC have no replies, so a person or a program writes the question as lines that start with `>`. Tutti compares this text with the messages of the same conversation. The newest one before the reply counts. A text that the quote cuts ends with three dots, and then its start is enough.
- No message is lost. When Tutti does not have the question, the reply stays in the chat, with the quote of the network above it in one line. WhatsApp and Signal give this text. The other networks give only an ID, and then the reply has no quote. When the question is in a different chat of Tutti, the reply also has no quote, because this chat can be hidden.
- The network sees nothing new. A reply in such a thread leaves as a normal reply, with a quote of the last message of the thread that left. A quote of the first message would hide what the reply is about. A network with threads still gets the first message, because it needs it.
- A relay team never stores or shows the quote of a question that is not in the team. The question can come from a private chat.
- Each reply keeps that its thread comes from a quote (`message.from_quote`). The switch "Build threads from quotes" (`Settings.quotes_in_chat`) changes only what Tutti shows, so it works for old messages, and a second press gives everything back.
- The view of the threads has chips with counts. A thread from quotes counts in "From quotes" and not in its network, so no thread counts two times. A thread of a relay team with many networks counts only in "All" and "New".
- An email that the user writes in the chat of an email with many people continues the discussion of its last email. Before, it was not in the thread, so the thread did not show what the user wrote.

## Consequences

- After the update, the old replies of WhatsApp and the others move under their questions. The migration marks them.
- A new reply in a thread stays unread until the user opens the thread, as on Slack. A visit to the chat does not make it read. "Mark as read" on the chat, or in a notification, also reads its threads.
- Two equal texts on SMS can be confused. The reply then goes under the newer one.
- A person who starts an SMS with `>` for a different reason gets a quote in place of these lines. The text stays complete.
