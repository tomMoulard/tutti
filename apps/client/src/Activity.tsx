import { useState } from "react";
import { Pressable, ScrollView, View } from "react-native";
import { api, useAction, useLive } from "./api";
import { type Activity, ActivityKind, ChangeKind, type Chat, type Network } from "./gen/tutti/v1/tutti_pb";
import { At, Check, Clock, Close, type Icon, Phone, Sms, Thread } from "./icons";
import { useTheme } from "./theme";
import { whenShort } from "./time";
import { Avatar, Chip, ErrorText, Header, IconButton, Net, type Press, Select, T } from "./ui";

const tabs: { label: string; icon?: Icon; kinds: ActivityKind[] }[] = [
  { label: "All", kinds: [] },
  { label: "People", icon: Sms, kinds: [ActivityKind.MESSAGE, ActivityKind.CALL, ActivityKind.REACTION] },
  { label: "Mentions", icon: At, kinds: [ActivityKind.MENTION] },
  { label: "Threads", icon: Thread, kinds: [ActivityKind.THREAD] },
  { label: "Reminders", icon: Clock, kinds: [ActivityKind.REMINDER] },
  { label: "Not sent", icon: Close, kinds: [ActivityKind.FAILED] },
];

const icons: Partial<Record<ActivityKind, Icon>> = {
  [ActivityKind.MESSAGE]: Sms,
  [ActivityKind.MENTION]: At,
  [ActivityKind.THREAD]: Thread,
  [ActivityKind.FAILED]: Close,
  [ActivityKind.CALL]: Phone,
  [ActivityKind.REMINDER]: Clock,
};

function text(a: Activity): string {
  if (a.kind === ActivityKind.FAILED) return `Not sent: ${a.body}`;
  if (a.kind === ActivityKind.REACTION) return `Reacted to: ${a.body}`;
  if (a.kind === ActivityKind.REMINDER) return `Reminder: ${a.body || "a file"}`;
  if (a.kind === ActivityKind.CALL) return "Missed call";
  return a.body;
}

/** What happened since the last visit, for all the chats. */
export function ActivityPage(props: {
  networks: Network[];
  large?: boolean;
  onOpen: (chat: Chat["target"], threadId: string) => void;
}) {
  const t = useTheme();
  const [tab, setTab] = useState(0);
  const [onlyUnread, setOnlyUnread] = useState(false);
  const [network, setNetwork] = useState("");
  const { data, error } = useLive(
    `activity-page/${tab}/${onlyUnread}`,
    [ChangeKind.ACTIVITY, ChangeKind.CHAT, ChangeKind.DIRECTORY],
    () => api.listActivity({ kinds: tabs[tab]?.kinds, onlyUnread }),
  );
  const { run, error: readError } = useAction();
  const items = (data?.items ?? []).filter((a) => !network || a.network === network);
  return (
    <View style={{ flex: 1 }}>
      <Header
        large={props.large}
        title="Activity"
        subtitle={data?.unread ? `${data.unread} new` : "Nothing new"}
      >
        <IconButton
          label="Mark all as read"
          icon={Check}
          disabled={!data?.unread}
          onPress={() => void run(() => api.markActivityRead({}))}
        />
      </Header>
      <ScrollView
        horizontal
        showsHorizontalScrollIndicator={false}
        style={{ flexGrow: 0, flexShrink: 0, borderBottomWidth: 1, borderColor: t.line }}
        contentContainerStyle={{ paddingHorizontal: 20, paddingVertical: 8, gap: 6, alignItems: "center" }}
      >
        {tabs.map((x, i) => (
          <Chip key={x.label} label={x.label} icon={x.icon} selected={tab === i} onPress={() => setTab(i)} />
        ))}
        <View style={{ width: 1, height: 20, marginHorizontal: 6, backgroundColor: t.line }} />
        <Chip label="Unread" selected={onlyUnread} onPress={() => setOnlyUnread(!onlyUnread)} />
        <Select
          label="Network"
          value={network}
          onChange={setNetwork}
          options={[
            { label: "All networks", value: "" },
            ...props.networks.map((n) => ({ label: n.label, value: n.id, network: n.id })),
          ]}
        />
      </ScrollView>
      <ScrollView style={{ flex: 1 }}>
        <View style={{ padding: 16 }}>
          <ErrorText text={error ?? readError} />
        </View>
        <View role="list" aria-label="Activity">
          {items.map((a) => (
            <Item
              key={a.id}
              item={a}
              network={props.networks.find((n) => n.id === a.network)?.label ?? ""}
              onPress={() => {
                if (a.unread) void run(() => api.markActivityRead({ ids: [a.id] }));
                props.onOpen(a.chat as Chat["target"], a.threadId);
              }}
            />
          ))}
        </View>
        {data && items.length === 0 && (
          <T muted style={{ textAlign: "center", padding: 24 }}>
            Nothing here.
          </T>
        )}
      </ScrollView>
    </View>
  );
}

function Item(props: { item: Activity; network: string; onPress: () => void }) {
  const t = useTheme();
  const { item: a } = props;
  const failed = a.kind === ActivityKind.FAILED;
  // No other person did it, so the line has the name of the chat.
  const own = failed || a.kind === ActivityKind.REMINDER;
  const Kind = icons[a.kind];
  const name = a.name || "You";
  const place = a.title && a.title !== a.name ? a.title : "";
  return (
    <View role="listitem">
      <Pressable
        role="button"
        aria-label={`${name}, ${text(a)}${a.unread ? ", new" : ""}`}
        onPress={props.onPress}
        style={({ pressed, hovered }: Press) => ({
          flexDirection: "row",
          alignItems: "flex-start",
          gap: 12,
          minHeight: 68,
          paddingHorizontal: 20,
          paddingVertical: 10,
          borderBottomWidth: 1,
          borderColor: t.line,
          backgroundColor: pressed ? t.pressed : hovered ? t.soft : "transparent",
        })}
      >
        <Avatar name={own ? a.title : name} size={36} group={own && a.chat.case === "teamId"} />
        <View style={{ width: 24, alignItems: "center", paddingTop: 2 }}>
          {a.emoji ? <T size={16}>{a.emoji}</T> : Kind && <Kind color={failed ? t.danger : t.ink} />}
        </View>
        <View style={{ flex: 1, minWidth: 0, gap: 3 }}>
          <T size={14} muted lines={1}>
            {own ? a.title : name}
          </T>
          <T weight={a.unread ? "medium" : "regular"} danger={failed} lines={1}>
            {text(a)}
          </T>
          <View style={{ flexDirection: "row", alignItems: "center", gap: 7 }}>
            {a.network !== "" && <Net network={a.network} size={18} />}
            <T size={13} muted lines={1}>
              {[place, whenShort(a.at)].filter(Boolean).join(", ")}
            </T>
          </View>
        </View>
        {a.unread && (
          <View style={{ width: 9, height: 9, borderRadius: 5, marginTop: 8, backgroundColor: t.ink }} />
        )}
      </Pressable>
    </View>
  );
}
