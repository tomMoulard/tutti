import { api, useAction } from "./api";
import { summary } from "./change";
import type { Message } from "./gen/tutti/v1/tutti_pb";
import { Close } from "./icons";
import { Card, ErrorText, IconButton, ListRow, Section } from "./kit";
import { senderOf } from "./names";
import { day, time } from "./time";

/** The pinned messages of a chat, on the page about it. A click shows one in its place. */
export function PinnedMessages(props: { messages: Message[]; onOpen: (m: Message) => void }) {
  const { run, error } = useAction();
  if (props.messages.length === 0) return null;
  return (
    <Section title="Pinned messages">
      <ErrorText text={error} />
      <Card>
        {props.messages.map((m) => (
          <ListRow
            key={m.id}
            title={summary(m)}
            subtitle={`${senderOf(m)}, ${day(m.sentAt)} ${time(m.sentAt)}`}
            beside={
              <IconButton
                label={`Unpin ${summary(m)}`}
                icon={Close}
                onPress={() => void run(() => api.pinMessage({ messageId: m.id, pinned: false }))}
              />
            }
            onPress={() => props.onOpen(m)}
          />
        ))}
      </Card>
    </Section>
  );
}
