import { useState } from "react";
import { Platform, View } from "react-native";
import { useBack } from "./back";
import type { Message } from "./gen/tutti/v1/tutti_pb";
import { Close, Forward } from "./icons";
import { Button, IconButton, T } from "./kit";
import { useTheme } from "./theme";

export type Selection = { has: (m: Message) => boolean; toggle: (m: Message) => void };

/** Holds the messages that the user selects in a chat, to forward all of them. */
export function useSelection(messages: Message[] | undefined) {
  const [ids, setIds] = useState<string[]>();
  useBack(ids && (() => setIds(undefined)));
  return {
    start: (m: Message) => setIds([m.id]),
    stop: () => setIds(undefined),
    // The order of the chat, and not the order of the clicks.
    chosen: messages?.filter((m) => ids?.includes(m.id)) ?? [],
    selection: ids && {
      has: (m: Message) => ids.includes(m.id),
      toggle: (m: Message) => setIds(ids.includes(m.id) ? ids.filter((x) => x !== m.id) : [...ids, m.id]),
    },
  };
}

/** Is in the place of the field for a new message. */
export function SelectionBar(props: { count: number; onForward: () => void; onClose: () => void }) {
  const t = useTheme();
  return (
    <View
      role="region"
      aria-label="Selection"
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 12,
        padding: 14,
        borderTopWidth: 1,
        borderColor: t.line,
        paddingBottom: Platform.OS === "web" ? 14 : 28,
      }}
    >
      <IconButton label="Stop the selection" icon={Close} onPress={props.onClose} />
      <T style={{ flex: 1 }}>{props.count} selected</T>
      <Button
        space="roomy"
        kind="solid"
        icon={Forward}
        label="Forward"
        hint="Forward the selected messages"
        disabled={props.count === 0}
        onPress={props.onForward}
      />
    </View>
  );
}
