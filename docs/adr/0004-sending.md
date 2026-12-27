# 4. Sending

A message has one delivery for each conversation that receives it. A River job sends each delivery. Each network has its own queue with one worker, so messages keep their order and a slow network does not block the others.

A delivery leaves one time at most. If the hub stops during a send, the delivery fails with an "unknown" text. Only the user can send it again, on the same network.

A scheduled message waits in the database. The job holds the planned time. If the time in the database is different, the job is old and does nothing. A message that is more than one hour late does not leave.
