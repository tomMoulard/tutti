# Tutti for your scripts

You find all of this in the settings, on the page "Advanced".

## The commands

`tutti search invoice` finds messages. `tutti send personId=ID network=sms "See you soon"` sends one. `tutti help` lists the other methods.

The switch "Command line" stops the `tutti` program. It is not a lock, because a different program with the same token can still use the API. The switch "API" stops all the programs. The apps and the browser continue to work.

## Webhooks

Tutti sends a `POST` request to your address, with this JSON:

```json
{
  "id": "0193a1b2-0000-7000-8000-000000000000",
  "event": "message.received",
  "at": "2027-01-05T08:00:00Z",
  "network": "sms",
  "message_id": "0193a1b2-0000-7000-8000-000000000001",
  "person_id": "0193a1b2-0000-7000-8000-000000000002"
}
```

The event is `message.received` or `message.not_sent`. A message in a team also has `team_id`. The request has no text and no name. Your program can read the message with the API.

The address starts with `https://`, and it is never in a private network. Tutti tries five times, and it follows no redirect.

Tutti shows the secret of a webhook one time. Make sure that each request comes from your Tutti:

1. Read the header `Tutti-Signature: t=TIME,v1=SIGNATURE`.
2. Calculate the HMAC-SHA256 of `TIME.BODY` with the secret, in hexadecimal.
3. Refuse the request when the result is not the signature.
4. Refuse the request when the time is more than five minutes ago.

## The MCP server

1. Turn on "MCP server".
2. Open "Agents", and add a name.
3. Give the address and the token to the agent. It sends the token in the header `Authorization: Bearer TOKEN`.

An agent can list the chats, read a chat, search in messages, and write a message. It reads only the chats that your assistant can read, and never a hidden chat. It sends nothing: the message waits in Workflows until you approve it. Remove the agent to end its token.
