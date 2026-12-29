# 10. Signals, previews, models, and the calendar

Read receipts and the typing signal are off at the start, because they tell other people what the user does. A network wins over the settings. The hub decides, and the client only reports that the user reads or writes. If a network refuses a signal, the user sees no error.

A link preview makes the hub open the page, so the owner of the page can see the visit. For this reason, the hub never opens a link of an email, because such a link can confirm an order. It also never opens a link of a person that the user never wrote to. The hub refuses private addresses, and it keeps the title, the description, and one picture in the database.

The user can have more than one model, and one of them is in use. A workflow can select its own model. If the user deletes that model, the workflow fails and does not select a different one, because each provider gets private messages.

A calendar is a private iCal address, and Tutti only reads it. This needs no login and no approval of a company. The address is encrypted, because it gives access to the calendar. The LLM gets the free and busy times, and never the name of an event.

A reminder is on one message, and only the user sees it. A translation sends the text of one message to the model. The client does not store the result.

The automatic translation is off at the start. When it is on, the client asks for a translation when a received message becomes visible. Thus the model never gets a chat that the user does not open. Each message is a separate request, so the text of one person cannot change the translation of another person. The hub keeps the result for each target language, so a message goes to the model one time only for each of them. The hub finds the language of the device in the header `Accept-Language`. The hub refuses a message of a hidden chat, also after an unlock. A text with more than 4000 characters stays as it is, because a newsletter costs too much.

A filter is a rule in one line of text. The client reads the rule, because it already has all the chats. A filter only shows chats, so a mistake in a rule cannot send or change a message.

The export is a ZIP file without protection. It contains no key and no password. It contains a hidden chat only when the user unlocked the hidden chats.
