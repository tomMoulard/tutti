# 0022: A device can translate messages, and no server gets them

## Decision

A device can translate a message itself. It uses Bergamot, the program that translates pages in Firefox, and the small models that Mozilla makes for it. The user selects this with "Where Tutti translates". The start value is the server, as before: LibreTranslate, or the model of the assistant.

There is one model from each language into English, and one from English into each language. Two other languages thus use two models, and the text goes through English. A pack has 15 to 38 MB. The first message in a language offers its download and tells the size. Only one message for each language offers it.

All the parts that ADR 0020 made for voice messages also do this work: the files at the hub (`internal/ondevice/`), the download, the worker (`onDevice.ts`), and the sheet. Thus the names of these parts no longer say "speech". Bergamot and its models have the Mozilla Public License 2.0. The hub does not build or import them. It gives the files to its users, with the license.

**No message leaves the device for a translation, also after a failure.** The hub refuses `TranslateMessage` while this option is on, so an old page cannot send a message to a model by mistake. A device that is too old, or has less than 2 GB of memory, shows this and translates nothing.

**The device does not store a translation.** It makes one again in some milliseconds. So nothing stays of a message that is deleted, deletes itself, or becomes hidden, and a lock forgets all of them. A hidden chat has no automatic translation, as before.

The device finds the language with `eld`, a small library with the Apache License 2.0. A very short text such as "Merci" is often not clear, and then there is no automatic translation. The menu of the message then uses the best guess, which can be wrong: it reads "Merci" as Italian. When the language is clear but has no pack, the menu tells that the device does not know it.

## The quality

We compared 20 made-up short messages between French, English, German, and Spanish with LibreTranslate 1.11.

| | This device | LibreTranslate |
|---|---|---|
| Mean time for one message on a Mac, in Node.js | 25 ms | 255 ms, with one thread |
| Memory | 200 to 400 MB while it works | 1.2 GB on the computer of Tutti |
| Emoji | Stay | One was lost |

Many answers are equal. LibreTranslate is more natural in several of them. The device was wrong in some: "On pourrait se voir vers 20h" became "We could see each eve around 8pm", and "Le plombier passe demain matin" lost the word "tomorrow". Both read "halb acht" as 8:30. So "Show original" stays one click away.

In Chromium, Firefox, and WebKit, the first message after a new start needed about one second, because the program and a model must load. All the messages of the screen were ready after one to two seconds.

## Consequences

- The program runs on one thread, so it needs no special headers.
- The worker keeps two or three models at most, and stops after one minute without work.
- The program can change a link. The worker puts the original link back.
- The file of the worker has 1.6 MB, or 460 KB on the network, because it holds the lists of `eld`. The first page does not grow.
- A private window of Safari cannot store a pack.
- Mozilla can remove an old model from its address. A hub that has the file continues to give it. A new hub then needs a new version in `translation.go`.
- The tests use a very small program in place of the real one. A new version thus needs a trial by hand.
