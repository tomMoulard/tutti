import { timestampMs } from "@bufbuild/protobuf/wkt";
import * as Clipboard from "expo-clipboard";
import { useEffect, useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { newClientId } from "./drafts";
import { ChangeKind, type FoundMessage, type Message, type Network } from "./gen/tutti/v1/tutti_pb";
import { Close, Copy } from "./icons";
import { names } from "./mail";
import { placeWords } from "./place";
import { day, time } from "./time";
import { Button, Card, ErrorText, Field, IconButton, ListRow, Row, Sheet, T } from "./ui";

/** A message without a text is a place, or it has the names of its files. */
export const summary = (m: Message) => m.body || placeWords(m) || m.attachments.map((a) => a.name).join(", ");

/** Changes the text of a message on its networks, and then in Tutti. */
export function EditSheet(props: { message: Message; onClose: () => void }) {
  const { message: m } = props;
  const [text, setText] = useState(m.body);
  const { run, error, busy } = useAction();
  return (
    <Sheet title="Edit the message" onClose={props.onClose}>
      <Field label="New text" hideLabel multiline autoFocus value={text} onChangeText={setText} />
      <T size={14} muted>
        The other people see the new text, and that you changed it.
      </T>
      <ErrorText text={error} />
      <Row>
        <Button
          kind="solid"
          label="Save"
          disabled={busy || text.trim() === ""}
          onPress={() =>
            void run(() => api.editMessage({ messageId: m.id, body: text.trim() })).then(
              (ok) => ok && props.onClose(),
            )
          }
        />
        <Button kind="quiet" label="Cancel" onPress={props.onClose} />
      </Row>
    </Sheet>
  );
}

/** Asks who loses the message. */
export function DeleteSheet(props: { message: Message; onClose: () => void }) {
  const { message: m } = props;
  const { run, error, busy } = useAction();
  const remove = (forEveryone: boolean) =>
    void run(() => api.deleteMessage({ messageId: m.id, forEveryone })).then((ok) => ok && props.onClose());
  return (
    <Sheet title="Delete this message?" onClose={props.onClose}>
      <T lines={4}>{summary(m)}</T>
      <T size={14} muted>
        {m.canDeleteForEveryone
          ? "Only in Tutti: the other people and your other apps keep it."
          : "It goes away only in Tutti. The other people and your other apps keep it."}
      </T>
      <ErrorText text={error} />
      <View style={{ gap: 8 }}>
        {m.canDeleteForEveryone && (
          <Button
            wide
            kind="danger"
            label="Delete for everyone"
            disabled={busy}
            onPress={() => remove(true)}
          />
        )}
        <Button wide danger label="Delete only in Tutti" disabled={busy} onPress={() => remove(false)} />
        <Button wide kind="quiet" label="Cancel" onPress={props.onClose} />
      </View>
    </Sheet>
  );
}

/** A reaction is a real message on a network that has no reactions, so this asks first. */
export function EmojiSheet(props: {
  emoji: string;
  /** All the networks that the message leaves on. */
  networks: Network[];
  /** The number of people of a relay team. */
  people?: number;
  onSend: (clientId: string) => Promise<unknown>;
  onClose: () => void;
}) {
  const { run, error, busy } = useAction();
  // After a lost answer, a second click must not send a second message.
  const [clientId] = useState(newClientId);
  const by = names(props.networks.map((n) => n.label));
  const to = props.people ? `to ${props.people} people` : `by ${by}`;
  return (
    <Sheet title={`Send ${props.emoji} as a reply?`} onClose={props.onClose}>
      <T>
        There are no reactions on {by}. Tutti sends the emoji as a message{props.people ? ` ${to}` : ""}.
      </T>
      <ErrorText text={error} />
      <Row>
        <Button
          kind="solid"
          next
          network={props.networks.length === 1 ? props.networks[0]?.id : undefined}
          label="Send"
          hint={`Send ${props.emoji} ${to}`}
          disabled={busy}
          onPress={() => void run(() => props.onSend(clientId)).then((ok) => ok && props.onClose())}
        />
        <Button kind="quiet" label="Cancel" onPress={props.onClose} />
      </Row>
    </Sheet>
  );
}

/** A code without a time stays easy to copy for one hour. */
const codeTime = 3_600_000;

/** Tells if the login code of a message is old, and draws again at that time. */
export function useOldCode(m: Message): boolean {
  const end = !m.loginCode
    ? 0
    : m.loginCode.validUntil
      ? timestampMs(m.loginCode.validUntil)
      : (m.sentAt ? timestampMs(m.sentAt) : 0) + codeTime;
  const [, draw] = useState(0);
  const left = end - Date.now();
  useEffect(() => {
    if (left <= 0) return;
    const timer = setTimeout(() => draw((n) => n + 1), left + 50);
    return () => clearTimeout(timer);
  }, [end]);
  return left <= 0;
}

/** Copies the code of a login with one click. */
export function CodeButton(props: { message: Message }) {
  const code = props.message.loginCode;
  const [copied, setCopied] = useState(false);
  const { run, error } = useAction();
  if (!code) return null;
  return (
    <View style={{ gap: 4 }}>
      <Row>
        <Button
          kind="solid"
          icon={Copy}
          label={copied ? "Copied" : `Copy ${code.text}`}
          hint={copied ? `Copied. Copy ${code.text} again` : undefined}
          onPress={() =>
            // A login page does not take the spaces.
            void run(() => Clipboard.setStringAsync(code.text.replace(/\D/g, ""))).then(setCopied)
          }
        />
        {code.validUntil && (
          <T size={13} muted>
            Valid until {time(code.validUntil)}
          </T>
        )}
      </Row>
      <ErrorText text={error} />
    </View>
  );
}

/** The messages with a star, from all the chats. */
export function StarredSheet(props: { onOpen: (m: FoundMessage) => void; onClose: () => void }) {
  const { data, error } = useLive("starred", [ChangeKind.CHAT, ChangeKind.DIRECTORY], (hub) =>
    hub.listStarredMessages({}),
  );
  const { run, error: starError } = useAction();
  return (
    <Sheet title="Starred messages" onClose={props.onClose}>
      <ErrorText text={error ?? starError} />
      {data?.messages.length === 0 && <T muted>Give a message a star, and find it here again.</T>}
      {data && data.messages.length > 0 && (
        <Card>
          {data.messages.map((f) => {
            const m = f.message;
            if (!m) return null;
            const who = m.fromMe ? "You" : m.senderName;
            return (
              <View key={m.id} style={{ flexDirection: "row", alignItems: "center", paddingRight: 8 }}>
                <View style={{ flex: 1, minWidth: 0 }}>
                  <ListRow
                    title={summary(m)}
                    subtitle={`${who === f.title ? who : `${who} in ${f.title}`}, ${day(m.sentAt)} ${time(m.sentAt)}`}
                    onPress={() => props.onOpen(f)}
                  />
                </View>
                <IconButton
                  label={`Remove the star of ${summary(m)}`}
                  icon={Close}
                  onPress={() => void run(() => api.starMessage({ messageId: m.id, starred: false }))}
                />
              </View>
            );
          })}
        </Card>
      )}
    </Sheet>
  );
}
