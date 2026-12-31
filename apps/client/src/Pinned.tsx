import { useState } from "react";
import { View } from "react-native";
import { api, useAction } from "./api";
import { summary as text } from "./change";
import type { Message } from "./gen/tutti/v1/tutti_pb";
import { Close, Next, Pin } from "./icons";
import { Card, Count, ErrorText, IconButton, ListRow, Sheet, T, Tap } from "./kit";
import { senderOf } from "./names";
import { useTheme } from "./theme";
import { day, time } from "./time";

/** The pinned messages of a chat, below its name. A click shows one in its place. */
export function PinnedBar(props: { messages: Message[]; onOpen: (m: Message) => void }) {
  const t = useTheme();
  const [all, setAll] = useState(false);
  const { run, error } = useAction();
  const { messages } = props;
  const first = messages[0];
  if (!first) return null;
  const many = messages.length > 1;
  const show = (m: Message) => {
    setAll(false);
    props.onOpen(m);
  };
  return (
    <>
      <View style={{ borderBottomWidth: 1, borderColor: t.line, backgroundColor: t.surface }}>
        <Tap
          label={many ? `${messages.length} pinned messages` : "Pinned message"}
          onPress={() => (many ? setAll(true) : show(first))}
          style={{
            flexDirection: "row",
            alignItems: "center",
            gap: 10,
            minHeight: 44,
            paddingHorizontal: 20,
          }}
        >
          <Pin size={18} color={t.muted} />
          <T size={14} lines={1} style={{ flex: 1 }}>
            {text(first)}
          </T>
          {many && <Count value={messages.length} />}
          <Next size={16} color={t.ink} />
        </Tap>
      </View>
      {all && (
        <Sheet title="Pinned messages" onClose={() => setAll(false)}>
          <ErrorText text={error} />
          <Card>
            {messages.map((m) => (
              <ListRow
                key={m.id}
                title={text(m)}
                subtitle={`${senderOf(m)}, ${day(m.sentAt)} ${time(m.sentAt)}`}
                beside={
                  <IconButton
                    label={`Unpin ${text(m)}`}
                    icon={Close}
                    onPress={() => void run(() => api.pinMessage({ messageId: m.id, pinned: false }))}
                  />
                }
                onPress={() => show(m)}
              />
            ))}
          </Card>
        </Sheet>
      )}
    </>
  );
}
