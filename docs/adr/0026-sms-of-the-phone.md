# 26. SMS from the Android phone itself

SMS now works in three ways: the Messages app of a Mac, Google Messages (see number 11), and the Android app of Tutti itself. The third way needs no Google session and no Mac.

## How it works

- `Texts.java` keeps a connection to the hub, as `Direct.java` does for the notifications. Both use `Link.java`. This connection carries no message. It only tells the phone that something waits.
- The phone then sends a report: the new messages of its list, and the results of the orders. The answer has the next orders. It has them also when the hub refuses the messages, because the hub takes no message of a chat while it sends there. The phone then gives the messages again. `internal/connector/phonesms/wire.go` has the form of both.
- The phone makes no copy of the messages. It reads the list that all the apps for SMS of Android share, and it keeps its place in this list.
- Tutti is not the app for SMS of the phone. Thus it cannot mark a message as read, delete it, or receive the pictures of an MMS.

## One send at most

- The hub gives an order to the phone one time, in the answer to a report. When the phone does not take the order, it is certain that the SMS did not leave. The message then waits for the phone as any message waits for its network, and it asks after one hour.
- When the phone took the order and tells no result, the SMS possibly left. The message fails, and the user decides. The message in the list of the phone carries the ID of the delivery, so a late one does not make a second message in the chat. `SmsOrders.java` remembers the ID before the send. It does so only while the app runs: if Android ends the app during a send, the chat can show the failed message and the SMS.
- A failed part of a long SMS also gives an unknown result. Only "no mobile network" for each part means that nothing left.

## One phone, one user

The page makes a new secret for each login, and gives it to the hub and to the app. The hub keeps only its hash. When the user disconnects the account, connects the phone again, or is deleted, the hub answers "gone", and the app stops. The app also stops when the user logs out or selects a different server.

## Consequences

- The app asks for `READ_SMS` and `SEND_SMS`. It does not ask for `RECEIVE_SMS`, because it reads the list. While the phone sleeps, an SMS can arrive in Tutti some minutes late.
- The connection shows the small permanent notification of Android, also on a phone with Firebase. Firebase cannot take its place, because the phone must report its own messages.
- A phone with two SIM cards sends with the one that Android uses for SMS. Tutti shows one account for the phone.
- Two phones of the same model are one account for a user, because Android does not tell the number. The second one takes the place of the first one.
- Google Play has rules for these permissions. `docs/human-steps.md` has them.
