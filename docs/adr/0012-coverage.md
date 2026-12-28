# 0012: The tests run 95% of the code

## Decision

`make check` fails when the tests run less than 95% of the statements of the Go code, or less than 95% of the statements of the client. GitHub does the same check for each push.

Two sources count for Go: the unit tests, and the servers that the browser tests start. The browser tests are the only source for the client, because they use the app as a person does. Generated code does not count. The packages that only help the tests do not count.

## How the tests get there

- `hubtest.EachFault` makes each database query of a call fail, one after the other. The user must get an error each time, and no message can leave.
- The connectors run against servers that speak the real protocol, on this computer. No test speaks to a real network.
- `e2e/details.spec.ts` uses each option, each shortcut, and each error of the client.

## Consequences

- A new feature without a test makes the gate fail.
- The number shows only that the code ran. It does not show that a test looks at the result, so each test must also look at what the user sees or at what the network gets.
- The last 5% are mostly errors that cannot occur in a test, for example a failure of the random numbers of the system.
