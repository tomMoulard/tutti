import { ScrollView, View } from "react-native";
import type { Chat } from "./gen/tutti/v1/tutti_pb";
import { ChatBox } from "./icons";
import { Avatar, Button, CheckBox, Net, T, Tap } from "./kit";
import { chatKey } from "./prefs";
import { useTheme } from "./theme";

/** What the assistant reads for the next question. It opens the list of the chats. */
export function WhichChatsButton(props: { count: number; all: boolean; open: boolean; onPress: () => void }) {
  const t = useTheme();
  const { count } = props;
  const label = props.all ? "All chats" : count === 1 ? "1 chat" : `${count} chats`;
  return (
    <Tap
      corner="control"
      label={label}
      aria-haspopup="dialog"
      aria-expanded={props.open}
      onPress={props.onPress}
      style={{ height: 44, paddingHorizontal: 10, flexDirection: "row", alignItems: "center", gap: 6 }}
    >
      <ChatBox size={18} color={t.ink} />
      <T size={14} weight="medium">
        {label}
      </T>
    </Tap>
  );
}

/** The chats that the assistant can read. The user removes the ones that it must not use now. */
export function WhichChats(props: {
  chats: Chat[];
  /** The chats that the assistant leaves out. */
  without: Set<string>;
  onChange: (without: Set<string>) => void;
  onClose: () => void;
}) {
  const t = useTheme();
  const { chats, without } = props;
  const all = without.size === 0;
  const flip = (id: string) => {
    const next = new Set(without);
    if (!next.delete(id)) next.add(id);
    props.onChange(next);
  };
  return (
    <View
      role="dialog"
      aria-label="Chats the assistant reads"
      style={{
        maxHeight: 344,
        borderWidth: 1,
        borderColor: t.edge,
        borderRadius: t.radius,
        backgroundColor: t.surface,
        overflow: "hidden",
      }}
    >
      <ScrollView contentContainerStyle={{ padding: 6 }} keyboardShouldPersistTaps="handled">
        <View style={{ flexDirection: "row", alignItems: "center", paddingLeft: 10 }}>
          <T bold heading style={{ flex: 1 }}>
            Which chats?
          </T>
          <Button
            kind="quiet"
            small
            flat
            space="narrow"
            label={all ? "Choose none" : "Choose all"}
            onPress={() => props.onChange(new Set(all ? chats.map(idOf) : []))}
          />
          <Button kind="quiet" small flat space="narrow" label="Done" onPress={props.onClose} />
        </View>
        {chats.map((c) => (
          <Tap
            key={chatKey(c)}
            role="checkbox"
            label={c.title}
            aria-checked={!without.has(idOf(c))}
            corner="inner"
            onPress={() => flip(idOf(c))}
            style={{
              minHeight: 48,
              paddingHorizontal: 10,
              flexDirection: "row",
              alignItems: "center",
              gap: 10,
            }}
          >
            <CheckBox look="card" on={!without.has(idOf(c))} />
            <Avatar name={c.title} of={c.target} group={c.target.case === "teamId"} size={32} />
            <T size={14} weight="medium" lines={1} style={{ flex: 1 }}>
              {c.title}
            </T>
            {c.lastNetwork !== "" && <Net network={c.lastNetwork} />}
          </Tap>
        ))}
      </ScrollView>
    </View>
  );
}

/** The ID of the person or of the team. */
export const idOf = (c: Chat) => c.target.value ?? "";
