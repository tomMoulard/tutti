# 4. Sending

A message has one delivery for each conversation that receives it. A River job sends each delivery. Each network has its own queue with one worker, so messages keep their order and a slow network does not block the others.

A delivery leaves one time at most. If the hub stops during a send, the delivery fails with an "unknown" text. Only the user can send it again, on the same network.

When a network does not answer, its messages wait in the database, and the first new connection sends them in their order. A message that waited more than one hour does not leave: the user decides. "Do not send" in the menu of a message stops it while it waits.

A failed message stays failed until the user tries again. The option "If sending fails" lets the hub try again a small number of times, on the same network and account. It does so only when the connector is certain that the message did not leave (`connector.NotSent`, or no connection to the server at all). The waits are 30 seconds, then 1, 2, 4, and 8 minutes. The programs in `bridges/` give this certainty only while they have no connection, so their other failures always ask.

A scheduled message waits in the database. The job holds the planned time. If the time in the database is different, the job is old and does nothing. A message that is more than one hour late does not leave.
