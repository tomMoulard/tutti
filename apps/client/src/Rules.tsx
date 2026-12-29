import { create } from "@bufbuild/protobuf";
import { ScrollView, View } from "react-native";
import { levels } from "./ChatOptions";
import {
  AssistantLevel,
  type Chat,
  type Network,
  type NetworkRules,
  NetworkRulesSchema,
  type NotificationSettings,
  NotificationSettingsSchema,
  type QuietHours,
  QuietHoursSchema,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import { languages } from "./languages";
import { chatKey } from "./prefs";
import type { SetOptions } from "./Settings";
import { useTheme } from "./theme";
import { clock, minutesOfDay } from "./time";
import { Avatar, Button, Card, ListRow, Net, Row, Section, Select, T } from "./ui";

export type Common = { settings: Settings; set: SetOptions };

export const notifications = (s: Settings) => s.notifications ?? create(NotificationSettingsSchema);

const nights: [string, string][] = [
  ["20:00", "08:00"],
  ["22:00", "07:00"],
  ["22:00", "08:00"],
  ["18:00", "09:00"],
];
const quietText = (q: QuietHours) => `${clock(q.startMinute)} to ${clock(q.endMinute)}`;

/** Selects the start and the end of the quiet hours. */
export function QuietSelect(props: {
  label: string;
  value?: QuietHours;
  /** The text for "no value". */
  none: string;
  /** For a network: no quiet hours, also when the settings have some. */
  never?: boolean;
  outlined?: boolean;
  onChange: (q?: QuietHours) => void;
}) {
  const known = nights.map(([from, to]) =>
    create(QuietHoursSchema, { startMinute: minutesOfDay(from), endMinute: minutesOfDay(to) }),
  );
  const never = create(QuietHoursSchema);
  const isNever = (q: QuietHours) => q.startMinute === q.endMinute;
  const all = [...known, ...(props.never ? [never] : [])];
  // The text configuration permits all the times.
  if (props.value && !all.some((q) => quietText(q) === quietText(props.value as QuietHours)))
    all.push(props.value);
  return (
    <Select
      label={props.label}
      value={props.value ? quietText(props.value) : ""}
      onChange={(v) => props.onChange(all.find((q) => quietText(q) === v))}
      options={[
        { label: props.none, value: "" },
        ...all.map((q) => ({ label: isNever(q) ? "Never" : quietText(q), value: quietText(q) })),
      ]}
    />
  );
}

const undoTimes = [0, 5, 10, 30, 60];
const undoText = (n: number) => (n === 0 ? "Off" : `${n} s`);
export const undoOptions = (now: number) =>
  [...new Set([...undoTimes, now])].toSorted((a, b) => a - b).map((n) => ({ label: undoText(n), value: n }));

/** Changes the values of one network, and removes the entry when it is empty. */
export function withRule(s: Settings, network: string, change: Partial<NetworkRules>) {
  const rule = {
    ...(s.networkRules[network] ?? create(NetworkRulesSchema)),
    ...change,
  } as NetworkRules;
  const { [network]: _, ...others } = s.networkRules;
  const empty =
    rule.undoSendSeconds === undefined &&
    rule.readReceipts === undefined &&
    rule.typingSignal === undefined &&
    !rule.quiet &&
    !rule.assistant &&
    rule.replyLanguage === "" &&
    !hasPageRule(rule);
  return { networkRules: empty ? others : { ...others, [network]: rule } };
}

const hasPageRule = (r: NetworkRules) => r.hideInComposer || r.signature !== "" || r.importDays !== 0;
const isSignal = (r: NetworkRules) => r.readReceipts !== undefined || r.typingSignal !== undefined;

/** True when an option on the page of a network is not at its start. */
export const hasNetworkPage = (s: Settings) =>
  Object.values(s.networkRules).some((r) => hasPageRule(r) || isSignal(r));

/** Gives each network these values. */
function change(s: Settings, value: Partial<NetworkRules>) {
  let now = s;
  for (const id of Object.keys(s.networkRules)) now = { ...now, ...withRule(now, id, value) };
  return now.networkRules;
}

/** Resets the page Networks. The other rules stay. */
export const clearNetworkPage = (s: Settings) => ({
  networkOrder: [],
  networkRules: change(s, {
    hideInComposer: false,
    signature: "",
    importDays: 0,
    readReceipts: undefined,
    typingSignal: undefined,
  }),
});

/** Resets the page "Rules by network". What only the page Networks shows stays. */
export const clearRules = (s: Settings) => ({
  networkRules: change(s, {
    undoSendSeconds: undefined,
    readReceipts: undefined,
    typingSignal: undefined,
    quiet: undefined,
    assistant: AssistantLevel.UNSPECIFIED,
    replyLanguage: "",
  }),
});

/** True when a network has a rule of the page "Rules by network". */
export const hasRules = (s: Settings) =>
  Object.keys(change(s, { hideInComposer: false, signature: "", importDays: 0 })).length > 0;

const onOff = [
  { label: "Off", value: false },
  { label: "On", value: true },
];

/** A table with one column for each network. */
export function NetworkTable(
  props: Common & { networks: Network[]; chats: Chat[]; onChat: (c: Chat) => void },
) {
  const t = useTheme();
  const { settings: s, set, networks } = props;
  const rule = (n: Network) => s.networkRules[n.id];
  const change = (n: Network, c: Partial<NetworkRules>) => set(withRule(s, n.id, c));
  const signal = (title: string, key: "readReceipts" | "typingSignal", has: "hasReceipts" | "hasTyping") => ({
    title,
    all: (
      <Select
        label={`${title} everywhere`}
        value={s[key]}
        onChange={(on) => set({ [key]: on })}
        options={onOff}
      />
    ),
    one: (n: Network) =>
      n[has] ? (
        <Select
          label={`${title} for ${n.label}`}
          value={rule(n)?.[key]}
          onChange={(on) => change(n, { [key]: on })}
          options={[{ label: "Same", value: undefined as boolean | undefined }, ...onOff]}
        />
      ) : (
        <T size={14} muted style={{ paddingHorizontal: 12 }}>
          None
        </T>
      ),
  });
  const rows = [
    signal("Read receipts", "readReceipts", "hasReceipts"),
    signal("Typing signal", "typingSignal", "hasTyping"),
    {
      title: "Undo send",
      all: (
        <Select
          label="Undo send everywhere"
          value={s.undoSendSeconds}
          onChange={(undoSendSeconds) => set({ undoSendSeconds })}
          options={undoOptions(s.undoSendSeconds)}
        />
      ),
      one: (n: Network) => (
        <Select
          label={`Undo send for ${n.label}`}
          value={rule(n)?.undoSendSeconds}
          onChange={(undoSendSeconds) => change(n, { undoSendSeconds })}
          options={[
            { label: "Same", value: undefined as number | undefined },
            ...undoOptions(rule(n)?.undoSendSeconds ?? 0),
          ]}
        />
      ),
    },
    {
      title: "Quiet hours",
      all: (
        <QuietSelect
          label="Quiet hours everywhere"
          none="Never"
          value={s.notifications?.quiet}
          onChange={(quiet) => set({ notifications: { ...notifications(s), quiet } as NotificationSettings })}
        />
      ),
      one: (n: Network) => (
        <QuietSelect
          label={`Quiet hours for ${n.label}`}
          none="Same"
          never
          value={rule(n)?.quiet}
          onChange={(quiet) => change(n, { quiet })}
        />
      ),
    },
    {
      title: "Assistant",
      all: (
        <T size={14} style={{ paddingHorizontal: 12 }}>
          {levels.find((l) => l.value === s.assistant?.level)?.label ?? "Off"}
        </T>
      ),
      one: (n: Network) => (
        <Select
          label={`Assistant for ${n.label}`}
          value={rule(n)?.assistant ?? AssistantLevel.UNSPECIFIED}
          onChange={(assistant) => change(n, { assistant })}
          options={[{ label: "Same", value: AssistantLevel.UNSPECIFIED }, ...levels]}
        />
      ),
    },
    {
      title: "Reply language",
      all: (
        <T size={14} style={{ paddingHorizontal: 12 }}>
          Theirs
        </T>
      ),
      one: (n: Network) => {
        const now = rule(n)?.replyLanguage ?? "";
        return (
          <Select
            label={`Reply language for ${n.label}`}
            value={now}
            onChange={(replyLanguage) => change(n, { replyLanguage })}
            options={[
              { label: "Same", value: "" },
              ...[...new Set([...languages.map((l) => l.name), ...(now ? [now] : [])])].map((l) => ({
                label: l,
                value: l,
              })),
            ]}
          />
        );
      },
    },
  ];
  const cell = { width: 150, paddingHorizontal: 6, justifyContent: "center" } as const;
  const people = props.chats.filter((c) => personText(c, networks) !== "");
  return (
    <>
      <Section
        title="Values by network"
        note={
          '"Same" follows the value in the column Everywhere. "None" means that the network does not have it. The assistant uses the reply language.'
        }
      >
        <Card>
          <ScrollView horizontal>
            <View role="table" aria-label="Values by network">
              <View role="row" style={{ flexDirection: "row", backgroundColor: t.panel, minHeight: 60 }}>
                <View role="columnheader" style={{ ...cell, paddingLeft: 16 }}>
                  <T size={13} muted>
                    Setting
                  </T>
                </View>
                <View role="columnheader" style={cell}>
                  <T size={13} muted style={{ paddingHorizontal: 12 }}>
                    Everywhere
                  </T>
                </View>
                {networks.map((n) => (
                  <View
                    key={n.id}
                    role="columnheader"
                    style={{
                      ...cell,
                      justifyContent: "flex-start",
                      flexDirection: "row",
                      alignItems: "center",
                      gap: 7,
                    }}
                  >
                    <Net network={n.id} />
                    <T size={13} muted>
                      {n.label}
                    </T>
                  </View>
                ))}
              </View>
              {rows.map((r) => (
                <View
                  key={r.title}
                  role="row"
                  style={{ flexDirection: "row", minHeight: 58, borderTopWidth: 1, borderColor: t.line }}
                >
                  <View role="rowheader" style={{ ...cell, paddingLeft: 16 }}>
                    <T size={14} weight="medium">
                      {r.title}
                    </T>
                  </View>
                  <View role="cell" style={cell}>
                    {r.all}
                  </View>
                  {networks.map((n) => (
                    <View key={n.id} role="cell" style={cell}>
                      {r.one(n)}
                    </View>
                  ))}
                </View>
              ))}
            </View>
          </ScrollView>
        </Card>
      </Section>
      <Section title="Values by person" note="A person wins over a network. A network wins over Everywhere.">
        {people.length > 0 && (
          <Card>
            {people.map((c) => (
              <ListRow
                key={chatKey(c)}
                left={<Avatar name={c.title} of={c.target} group={c.target.case === "teamId"} size={36} />}
                title={c.title}
                subtitle={personText(c, networks)}
                right={<Button label="Edit" hint={`Edit ${c.title}`} onPress={() => props.onChat(c)} />}
              />
            ))}
          </Card>
        )}
        <AddChat chats={props.chats.filter((c) => !people.includes(c))} onChat={props.onChat} />
      </Section>
    </>
  );
}

function personText(c: Chat, networks: Network[]): string {
  const o = c.options;
  return [
    o?.assistant && `Assistant: ${levels.find((l) => l.value === o.assistant)?.label}`,
    o?.alwaysNotify && "Always tells you",
    c.flags?.muted && "Muted",
    o?.replyBy && `Reply by ${networks.find((n) => n.id === o.replyBy)?.label ?? o.replyBy}`,
  ]
    .filter(Boolean)
    .join(". ");
}

/** A menu with all the other chats. */
export function AddChat(props: { chats: Chat[]; onChat: (c: Chat) => void }) {
  return (
    <Row>
      <Select
        label="Add a person or a team"
        value=""
        onChange={(key) => {
          const c = props.chats.find((x) => chatKey(x) === key);
          if (c) props.onChat(c);
        }}
        options={[
          { label: "Add a person or a team", value: "" },
          ...props.chats.filter((c) => c.lastAt).map((c) => ({ label: c.title, value: chatKey(c) })),
        ]}
      />
    </Row>
  );
}
