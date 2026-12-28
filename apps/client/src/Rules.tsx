import { create } from "@bufbuild/protobuf";
import { timestampDate, timestampFromMs } from "@bufbuild/protobuf/wkt";
import { useState } from "react";
import { Pressable, ScrollView, View } from "react-native";
import { levels } from "./ChatOptions";
import {
  AssistantLevel,
  type Chat,
  type Network,
  type NetworkRules,
  NetworkRulesSchema,
  type NotificationSettings,
  NotificationSettingsSchema,
  NotifyWaySchema,
  type QuietHours,
  QuietHoursSchema,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import { Close, Mute } from "./icons";
import { askToNotify, notifyState } from "./notify";
import { chatKey } from "./prefs";
import { shell } from "./shell";
import { useTheme } from "./theme";
import { clock, minutesOfDay, time } from "./time";
import {
  Avatar,
  Button,
  Card,
  CheckBox,
  Field,
  IconButton,
  ListRow,
  Net,
  OptionRow,
  Row,
  Section,
  Select,
  SwitchRow,
  T,
} from "./ui";

type Set = (change: Partial<Omit<Settings, "$typeName" | "$unknown">>) => void;
type Common = { settings: Settings; set: Set };

/** The events in the order of the page. The hub has the same defaults. */
const events = [
  { id: "person", title: "A person writes", banner: true, sound: true },
  { id: "team", title: "A team writes", banner: false, sound: false },
  { id: "mention", title: "Someone writes your name, or answers you in a team", banner: true, sound: true },
  { id: "reaction", title: "Someone reacts", banner: false, sound: false },
  { id: "failed", title: "A message was not sent", banner: true, sound: true },
  { id: "assistant", title: "The assistant needs you", banner: true, sound: false },
  { id: "call", title: "You missed a call", banner: true, sound: true },
  { id: "reminder", title: "A reminder", banner: true, sound: true },
];

const notifications = (s: Settings) => s.notifications ?? create(NotificationSettingsSchema);

/** Stops all the notifications for one hour, or starts them again. */
export function PauseButton(props: Common) {
  const n = notifications(props.settings);
  const until = n.pausedUntil;
  const paused = until && timestampDate(until).getTime() > Date.now();
  const set = (pausedUntil: NotificationSettings["pausedUntil"]) =>
    props.set({ notifications: { ...n, pausedUntil } });
  return paused ? (
    <Button label={`Paused until ${time(until)}. Start again`} onPress={() => set(undefined)} />
  ) : (
    <Button
      icon={Mute}
      label="Pause for 1 hour"
      onPress={() => set(timestampFromMs(Date.now() + 3600_000))}
    />
  );
}

export function Notifications(props: Common) {
  const t = useTheme();
  const n = notifications(props.settings);
  const [permission, setPermission] = useState(notifyState());
  const [word, setWord] = useState("");
  const set = (change: Partial<NotificationSettings>) =>
    props.set({ notifications: { ...n, ...change } as NotificationSettings });
  const way = (e: (typeof events)[number]) => n.ways[e.id] ?? e;
  const box = (e: (typeof events)[number], part: "banner" | "sound") => {
    const { banner, sound } = way(e);
    const on = way(e)[part];
    return (
      <Pressable
        role="checkbox"
        aria-label={`${e.title}: ${part}`}
        aria-checked={on}
        onPress={() =>
          set({ ways: { ...n.ways, [e.id]: create(NotifyWaySchema, { banner, sound, [part]: !on }) } })
        }
        style={{ width: 70, minHeight: 44, alignItems: "center", justifyContent: "center" }}
      >
        <CheckBox on={on} />
      </Pressable>
    );
  };
  const addWord = () => {
    const w = word.trim();
    if (w && !n.words.includes(w)) set({ words: [...n.words, w] });
    setWord("");
  };
  return (
    <>
      {permission !== "granted" && permission !== "none" && (
        <Card padded>
          <T>
            {permission === "denied"
              ? "Your browser blocks the notifications of Tutti. Permit them in the options of the browser."
              : "Your browser shows no notification until you permit it."}
          </T>
          {permission === "default" && (
            <Row>
              <Button
                kind="solid"
                label="Permit notifications"
                onPress={() => void askToNotify().then(setPermission)}
              />
            </Row>
          )}
        </Card>
      )}
      <Section
        title="What tells you, and how"
        note={
          shell()
            ? "A banner shows only while you use a different app. Android stops Tutti after some time in the background, and then no banner arrives."
            : "A banner shows only while you use a different window. Tutti must be open in a tab."
        }
      >
        <Card>
          <View
            style={{
              flexDirection: "row",
              paddingHorizontal: 16,
              paddingVertical: 8,
              backgroundColor: t.panel,
            }}
          >
            <T size={13} muted style={{ flex: 1 }}>
              When
            </T>
            {["Banner", "Sound"].map((x) => (
              <T key={x} size={13} muted style={{ width: 70, textAlign: "center" }}>
                {x}
              </T>
            ))}
          </View>
          {events.map((e) => (
            <View key={e.id} style={{ flexDirection: "row", alignItems: "center", paddingHorizontal: 16 }}>
              <T style={{ flex: 1, paddingVertical: 10 }}>{e.title}</T>
              {box(e, "banner")}
              {box(e, "sound")}
            </View>
          ))}
        </Card>
      </Section>
      <Section title="Quiet hours" note="A message that you could not send always tells you.">
        <Card>
          <OptionRow title="Every night">
            <QuietSelect
              label="Every night"
              value={n.quiet}
              none="Never"
              onChange={(quiet) => set({ quiet })}
            />
          </OptionRow>
          <SwitchRow
            title="Weekend, for the networks of a company"
            subtitle="Slack and Teams, on Saturday and Sunday"
            on={n.quietWorkWeekend}
            onChange={(quietWorkWeekend) => set({ quietWorkWeekend })}
          />
          <SwitchRow
            title="While your calendar says busy"
            subtitle="Add a calendar in the settings of the assistant"
            on={n.quietWhenBusy}
            onChange={(quietWhenBusy) => set({ quietWhenBusy })}
          />
        </Card>
      </Section>
      <Section title="Words that always tell you" note="Also in the quiet hours, and in a muted chat.">
        <Card>
          {n.words.map((w) => (
            <ListRow
              key={w}
              title={w}
              right={
                <IconButton
                  label={`Remove the word ${w}`}
                  icon={Close}
                  size={38}
                  onPress={() => set({ words: n.words.filter((x) => x !== w) })}
                />
              }
            />
          ))}
          <View style={{ flexDirection: "row", gap: 8, padding: 12 }}>
            <Field
              label="Add a word"
              hideLabel
              placeholder="Add a word, for example urgent"
              value={word}
              onChangeText={setWord}
              onSubmitEditing={addWord}
            />
            <Button label="Add" hint="Add the word" disabled={!word.trim()} onPress={addWord} />
          </View>
        </Card>
      </Section>
      <Card>
        <SwitchRow
          title="Hide the text"
          subtitle='The banner shows "New message" in place of the text'
          on={n.hideText}
          onChange={(hideText) => set({ hideText })}
        />
      </Card>
    </>
  );
}

const nights: [string, string][] = [
  ["20:00", "08:00"],
  ["22:00", "07:00"],
  ["22:00", "08:00"],
  ["18:00", "09:00"],
];
const quietText = (q: QuietHours) => `${clock(q.startMinute)} to ${clock(q.endMinute)}`;

/** Selects the start and the end of the quiet hours. */
function QuietSelect(props: {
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

export const languages = ["English", "French", "German", "Spanish", "Italian", "Portuguese", "Dutch"];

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
    rule.replyLanguage === "";
  return { networkRules: empty ? others : { ...others, [network]: rule } };
}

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
              ...[...new Set([...languages, ...(now ? [now] : [])])].map((l) => ({ label: l, value: l })),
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
                left={<Avatar name={c.title} group={c.target.case === "teamId"} size={36} />}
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
