# 15. A free translation on the computer of Tutti

A LibreTranslate server translates the messages. It is free, it has no limit, and it runs next to the live database. Thus a message does not go to a company, and the user needs no key. The free services on the internet have a daily limit, and they receive private messages. A device can also translate by itself, see ADR 0022.

`make run` starts the server and gives its address in `TUTTI_TRANSLATE_URL`. Without this address, the model of the user translates, as before. With the address, a failure shows an error and never sends the message to the model.

- The server has the 15 languages that a user can select. It gives a confidence of 0 for a different language, and then its text is wrong. Tutti shows no automatic translation in this case, and asks again later.
- A model translates better, above all jokes and very short texts. The server also removes some emoji. So the message names the language of the original, and "Show original" brings it back.
- The first start downloads about 4 GB. The server uses 1.2 GB of memory at most, because Docker has 2 GB on a small Mac. Each language that it uses stays in the memory. If the memory is full, the server starts again, and one translation fails.
- The license is the AGPL, so the server is a separate process, as for the bridges.
