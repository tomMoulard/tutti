# 0020: A device can write voice messages as text, and the text stays there

## Decision

A device can write a voice message as text itself. It uses TinyASR, a small program in WebAssembly, and one pack of about 35 MB for some languages. The user selects this with "Voice messages become text". The start value is the server, as before. The device asks before the download and tells its size.

The browser gets each file from the hub, and never from another address. The hub gets a file one time, from a version that `internal/ondevice/speech.go` names with its checksum. The program and the packs have the Apache License 2.0, and the voice detector has the MIT License. The hub does not build or import the program. It only gives the files to its users.

The program runs in a worker, on one thread. More threads need two headers that also change what a page can load, and one thread is fast enough. The worker is a separate file, so the first page does not grow. The worker stops after one minute without work and gives its memory back.

**The text stays on the device that wrote it.** It does not go to the hub. The search and the assistant of the hub do not read the text of voice messages today, so the user loses nothing. A copy at the hub needs a new method, a list of texts that wait for a connection, and a rule for each hidden chat. The device keeps the text with its other saved messages, so the same rules apply: a log out removes it, a chat that becomes hidden removes it, also while the program works on it, and nothing of a hidden chat is written while the hidden chats are open. A file that opens one time has no text.

A device without the necessary functions, or with less than 2 GB of memory, uses the hub. The hub also gets the question when the browser cannot read a recording, for example a type of sound that it does not know, a file of more than 20 MB, or a recording of more than 30 minutes. The hub has this recording already, or gets it with the upload.

## Consequences

- Each device writes its own text, and the texts of two devices can differ.
- The program finds the language by itself. When the language has no pack on the device, the message offers its download. A guess that is not sure uses the languages of the device and asks for nothing. The program needs the list of all the languages for this, so the device keeps the list too. Without the list and without a connection, the message gets no text, because the text can be in the wrong language.
- The files stay after a log out, because they hold no data of a user. "Remove" in "Privacy and data" deletes them.
- The hub keeps each file that a user asked for in the folder `device`, next to its key. All the packs together need about 1.3 GB. The backup does not hold them.
- A new version of a file needs a new name in `speech.go`, because the devices and the hub find a file by its name.
- The tests use a very small program in place of the real one. A new version thus needs a trial by hand with a real recording.
- The coverage does not count the lines of the worker.
