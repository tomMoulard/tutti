# 0013: Other devices need an access key

## Decision

The hub listens only on this computer at the start. With a different address, for example `make run-wifi`, each request from a different device needs an access key.

The hub creates the key one time and keeps it in a file that only the user can read. The browser of the device sends the key one time, then keeps it in a cookie that scripts cannot read. This computer needs no key, but the hub looks at the real address of the request and at the name in it.

To refuse all the devices again, delete the file and start the hub again.

## Consequences

- One key gives the full access to all the chats, because Tutti has one user.
- The connection uses HTTP. A person who controls the network can read the messages and the key. A certificate needs a domain name, or a step on each device.
- Without HTTPS, a browser gives no passkey, no notification, and no microphone on the device.
