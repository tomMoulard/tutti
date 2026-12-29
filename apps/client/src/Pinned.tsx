import { useState } from "react";
import { Pressable, View } from "react-native";
import { api, useAction } from "./api";
import type { Message } from "./gen/tutti/v1/tutti_pb";
import { Close, Next, Pin } from "./icons";
import { useTheme } from "./theme";
import { day, time } from "./time";
import { Card, Count, ErrorText, IconButton, ListRow, type Press, Sheet, T } from "./ui";

const text = (m: Message) => m.body || m.attachments.map((a) => a.name).join(", ");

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
      <Pressable
        role="button"
        aria-label={many ? `${messages.length} pinned messages` : "Pinned message"}
        onPress={() => (many ? setAll(true) : show(first))}
        style={({ pressed, hovered }: Press) => ({
          flexDirection: "row",
          alignItems: "center",
          gap: 10,
          minHeight: 44,
          paddingHorizontal: 20,
          borderBottomWidth: 1,
          borderColor: t.line,
          backgroundColor: pressed ? t.pressed : hovered ? t.soft : t.surface,
        })}
      >
        <Pin size={18} color={t.muted} />
        <T size={14} lines={1} style={{ flex: 1 }}>
          {text(first)}
        </T>
        {many && <Count value={messages.length} />}
        <Next size={16} color={t.ink} />
      </Pressable>
      {all && (
        <Sheet title="Pinned messages" onClose={() => setAll(false)}>
          <ErrorText text={error} />
          <Card>
            {messages.map((m) => (
              <View key={m.id} style={{ flexDirection: "row", alignItems: "center", paddingRight: 8 }}>
                <View style={{ flex: 1, minWidth: 0 }}>
                  <ListRow
                    title={text(m)}
                    subtitle={`${m.fromMe ? "You" : m.senderName}, ${day(m.sentAt)} ${time(m.sentAt)}`}
                    onPress={() => show(m)}
                  />
                </View>
                <IconButton
                  label={`Unpin ${text(m)}`}
                  icon={Close}
                  onPress={() => void run(() => api.pinMessage({ messageId: m.id, pinned: false }))}
                />
              </View>
            ))}
          </Card>
        </Sheet>
      )}
    </>
  );
}
