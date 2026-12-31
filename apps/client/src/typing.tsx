import type { ReactNode } from "react";
import { View } from "react-native";
import { useWriters } from "./api";
import type { TeamMember } from "./gen/tutti/v1/tutti_pb";
import { Net, T } from "./kit";
import { firstName } from "./names";
import { SenderMark } from "./Sender";
import { useTheme } from "./theme";

/** Three points that move. The styles of theme.ts move them. */
function Dots(props: { color: string }) {
  return (
    <View {...{ dataSet: { typing: "" } }} style={{ flexDirection: "row", alignItems: "center", gap: 4 }}>
      {[0, 1, 2].map((i) => (
        <View key={i} style={{ width: 6, height: 6, borderRadius: 3, backgroundColor: props.color }} />
      ))}
    </View>
  );
}

function whoTypes(all: string[]): string {
  // One person can write on two networks.
  const names = [...new Set(all)];
  if (names.length > 2) return "Several people are typing";
  const short = names.map(firstName);
  return `${short.join(" and ")} ${short.length > 1 ? "are" : "is"} typing`;
}

/** The people who write in this chat now, below its messages. */
export function TypingBubble(props: {
  chats: string[];
  /** The person of a direct chat. */
  person?: { id: string; name: string };
  /** The people of a team. */
  members?: TeamMember[];
}) {
  const t = useTheme();
  const { person, members } = props;
  const writers = useWriters(props.chats);
  const [first] = writers;
  const personId = person?.id ?? members?.find((m) => m.identityId === first?.identityId)?.personId ?? "";
  return (
    <View aria-live="polite">
      {first && (
        <View style={{ flexDirection: "row", gap: 8, paddingTop: 14 }}>
          <SenderMark
            first
            networks={[]}
            message={{
              network: first.network,
              fromMe: false,
              senderName: person?.name ?? first.name,
              senderPersonId: personId,
              teamId: person ? "" : "team",
              deliveries: [],
            }}
          />
          <View style={{ alignItems: "flex-start", gap: 5 }}>
            <View
              style={{
                height: 44,
                justifyContent: "center",
                paddingHorizontal: 16,
                borderRadius: t.radius,
                backgroundColor: t.theirs,
              }}
            >
              <Dots color={t.onTheirs} />
            </View>
            <T size={13} muted style={{ paddingHorizontal: 4 }}>
              {whoTypes(person ? [person.name] : writers.map((w) => w.name))}
            </T>
          </View>
        </View>
      )}
    </View>
  );
}

/** The last message of a chat in the list, or "Typing" while a person writes there. */
export function LastOrTyping(props: { chat: string; withNetwork?: boolean; children: ReactNode }) {
  const t = useTheme();
  const [writer] = useWriters([props.chat]);
  if (!writer) return props.children;
  return (
    <>
      {props.withNetwork && <Net network={writer.network} />}
      <View style={{ flex: 1, flexDirection: "row", alignItems: "center", gap: 8 }}>
        <T size={14}>Typing</T>
        <Dots color={t.ink} />
      </View>
    </>
  );
}
