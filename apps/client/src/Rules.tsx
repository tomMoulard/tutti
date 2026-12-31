import { create } from "@bufbuild/protobuf";
import { type ReactNode, useState } from "react";
import { Pressable, ScrollView, useWindowDimensions, View } from "react-native";
import { everywhere, levels } from "./ChatOptions";
import {
  AssistantLevel,
  type AssistantSettings,
  AssistantSettingsSchema,
  type Chat,
  type Network,
  type NetworkRules,
  NetworkRulesSchema,
  type NotificationSettings,
  NotificationSettingsSchema,
  type QuietHours,
  QuietHoursSchema,
  SaveFiles,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import { Globe } from "./icons";
import { KeepSelect, keepText } from "./Keep";
import { languages, noTranslation, ownName } from "./languages";
import { chatKey } from "./prefs";
import type { SetOptions } from "./Settings";
import { canRoll, fileChoices } from "./saving";
import { useTheme } from "./theme";
import { clock, minutesOfDay } from "./time";
import {
  Avatar,
  Button,
  Card,
  type Cell,
  ListRow,
  Net,
  OptionRow,
  type Press,
  Row,
  Section,
  Select,
  T,
} from "./ui";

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
  cell?: Cell;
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
      cell={props.cell}
      value={props.value ? quietText(props.value) : ""}
      onChange={(v) => props.onChange(all.find((q) => quietText(q) === v))}
      options={[
        { label: props.none, value: "" },
        ...all.map((q) => ({ label: isNever(q) ? "Never" : quietText(q), value: quietText(q) })),
      ]}
    />
  );
}

const filesText = (v: SaveFiles) => fileChoices.find((f) => f.value === v)?.label ?? "";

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
    rule.keepDays === undefined &&
    !rule.quiet &&
    !rule.assistant &&
    rule.replyLanguage === "" &&
    !isSaved(rule) &&
    !hasPageRule(rule);
  return { networkRules: empty ? others : { ...others, [network]: rule } };
}

const hasPageRule = (r: NetworkRules) =>
  r.hideInComposer || r.signature !== "" || r.importDays !== 0 || r.smallPhotos;
const isSaved = (r: NetworkRules) => r.saveFiles !== SaveFiles.UNSPECIFIED || r.cameraRoll !== undefined;
const isSignal = (r: NetworkRules) => r.readReceipts !== undefined || r.typingSignal !== undefined;

/** True when an option on the page of a network is not at its start. */
export const hasNetworkPage = (s: Settings) =>
  Object.values(s.networkRules).some((r) => hasPageRule(r) || isSignal(r) || isSaved(r));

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
    smallPhotos: false,
    saveFiles: SaveFiles.UNSPECIFIED,
    cameraRoll: undefined,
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
    keepDays: undefined,
    quiet: undefined,
    assistant: AssistantLevel.UNSPECIFIED,
    replyLanguage: "",
    saveFiles: SaveFiles.UNSPECIFIED,
    cameraRoll: undefined,
  }),
});

/** True when a network has a rule of the page "Rules by network". */
export const hasRules = (s: Settings) =>
  Object.keys(change(s, { hideInComposer: false, signature: "", importDays: 0, smallPhotos: false })).length >
  0;

const onOff = [
  { label: "Off", value: false },
  { label: "On", value: true },
];

const yesNo = [
  { label: "No", value: false },
  { label: "Yes", value: true },
];

/** One value of the table: for all the networks, and for one of them. */
type RuleRow = {
  title: string;
  /** The value for all, for the text of "Same". */
  now: string;
  all: ReactNode;
  /** Undefined when the network does not have it. */
  one: (n: Network, same: string) => ReactNode | undefined;
};

/** The values of each network. A phone shows one network at a time. */
export function NetworkTable(
  props: Common & { networks: Network[]; chats: Chat[]; onChat: (c: Chat) => void },
) {
  const { settings: s, set, networks } = props;
  const phone = useWindowDimensions().width < 600;
  const rule = (n: Network) => s.networkRules[n.id];
  // The rules of the other networks can be newer than the screen.
  const change = (n: Network, c: Partial<NetworkRules>) => set((now) => withRule(now, n.id, c));
  const look = (changed: unknown) => (changed ? ("changed" as const) : ("same" as const));
  const quiet = s.notifications?.quiet;
  const level = everywhere.find((l) => l.value === (s.assistant?.level ?? AssistantLevel.UNSPECIFIED));
  const signal = (
    title: string,
    key: "readReceipts" | "typingSignal",
    has: "hasReceipts" | "hasTyping",
  ): RuleRow => ({
    title,
    now: s[key] ? "On" : "Off",
    all: (
      <Select
        cell="all"
        label={`${title} everywhere`}
        value={s[key]}
        onChange={(on) => set({ [key]: on })}
        options={onOff}
      />
    ),
    one: (n, same) =>
      n[has] && (
        <Select
          cell={look(rule(n)?.[key] !== undefined)}
          label={`${title} for ${n.label}`}
          value={rule(n)?.[key]}
          onChange={(on) => change(n, { [key]: on })}
          options={[{ label: same, value: undefined as boolean | undefined }, ...onOff]}
        />
      ),
  });
  const rows: RuleRow[] = [
    signal("Read receipts", "readReceipts", "hasReceipts"),
    signal("Typing signal", "typingSignal", "hasTyping"),
    {
      title: "Undo send",
      now: undoText(s.undoSendSeconds),
      all: (
        <Select
          cell="all"
          label="Undo send everywhere"
          value={s.undoSendSeconds}
          onChange={(undoSendSeconds) => set({ undoSendSeconds })}
          options={undoOptions(s.undoSendSeconds)}
        />
      ),
      one: (n, same) => (
        <Select
          cell={look(rule(n)?.undoSendSeconds !== undefined)}
          label={`Undo send for ${n.label}`}
          value={rule(n)?.undoSendSeconds}
          onChange={(undoSendSeconds) => change(n, { undoSendSeconds })}
          options={[
            { label: same, value: undefined as number | undefined },
            ...undoOptions(rule(n)?.undoSendSeconds ?? 0),
          ]}
        />
      ),
    },
    {
      title: "Quiet hours",
      now: quiet ? quietText(quiet) : "Never",
      all: (
        <QuietSelect
          cell="all"
          label="Quiet hours everywhere"
          none="Never"
          value={quiet}
          onChange={(quiet) => set({ notifications: { ...notifications(s), quiet } as NotificationSettings })}
        />
      ),
      one: (n, same) => (
        <QuietSelect
          cell={look(rule(n)?.quiet)}
          label={`Quiet hours for ${n.label}`}
          none={same}
          never
          value={rule(n)?.quiet}
          onChange={(quiet) => change(n, { quiet })}
        />
      ),
    },
    {
      title: "Keep messages",
      now: keepText(s.keepDays),
      all: (
        <KeepSelect
          cell="all"
          label="Keep messages everywhere"
          value={s.keepDays}
          onChange={(keepDays = 0) => set({ keepDays })}
        />
      ),
      one: (n, same) => (
        <KeepSelect
          cell={look(rule(n)?.keepDays !== undefined)}
          label={`Keep messages for ${n.label}`}
          scope={{ network: n.id }}
          same={same}
          value={rule(n)?.keepDays}
          onChange={(keepDays) => change(n, { keepDays })}
        />
      ),
    },
    {
      title: "Save files",
      now: filesText(s.saveFiles || SaveFiles.NEVER),
      all: (
        <Select
          cell="all"
          label="Save files everywhere"
          value={s.saveFiles || SaveFiles.NEVER}
          onChange={(saveFiles) => set({ saveFiles })}
          options={fileChoices}
        />
      ),
      one: (n, same) =>
        n.canSendFiles && (
          <Select
            cell={look(rule(n)?.saveFiles)}
            label={`Save files for ${n.label}`}
            value={rule(n)?.saveFiles ?? SaveFiles.UNSPECIFIED}
            onChange={(saveFiles) => change(n, { saveFiles })}
            options={[{ label: same, value: SaveFiles.UNSPECIFIED }, ...fileChoices]}
          />
        ),
    },
    {
      title: "Camera roll",
      now: s.cameraRoll ? "Yes" : "No",
      all: (
        <Select
          cell="all"
          label="Camera roll everywhere"
          value={s.cameraRoll}
          onChange={(cameraRoll) => set({ cameraRoll })}
          options={yesNo}
        />
      ),
      one: (n, same) =>
        canRoll(n) && (
          <Select
            cell={look(rule(n)?.cameraRoll !== undefined)}
            label={`Camera roll for ${n.label}`}
            value={rule(n)?.cameraRoll}
            onChange={(cameraRoll) => change(n, { cameraRoll })}
            options={[{ label: same, value: undefined as boolean | undefined }, ...yesNo]}
          />
        ),
    },
    {
      title: "Assistant",
      now: level?.label ?? "Stopped",
      // Only the page of the assistant starts it again after a stop.
      all: level ? (
        <Select
          cell="all"
          label="Assistant everywhere"
          value={level.value}
          onChange={(level) =>
            set((now) => ({
              assistant: {
                ...(now.assistant ?? create(AssistantSettingsSchema)),
                level,
              } as AssistantSettings,
            }))
          }
          options={everywhere}
        />
      ) : (
        <Plain text="Stopped" />
      ),
      one: (n, same) => (
        <Select
          cell={look(rule(n)?.assistant)}
          label={`Assistant for ${n.label}`}
          value={rule(n)?.assistant ?? AssistantLevel.UNSPECIFIED}
          onChange={(assistant) => change(n, { assistant })}
          options={[{ label: same, value: AssistantLevel.UNSPECIFIED }, ...levels]}
        />
      ),
    },
    {
      title: "Reply language",
      now: "Theirs",
      all: <Plain text="Theirs" />,
      one: (n, same) => {
        const now = rule(n)?.replyLanguage ?? "";
        return (
          <Select
            cell={look(now)}
            label={`Reply language for ${n.label}`}
            value={now}
            onChange={(replyLanguage) => change(n, { replyLanguage })}
            options={[
              { label: same, value: "" },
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
  const people = props.chats.filter((c) => personText(c, networks) !== "");
  return (
    <>
      <Section
        title="Values by network"
        note={
          phone
            ? "“Same” follows Everywhere. A dark outline marks a value you changed."
            : "“Same” follows the Everywhere column. An outline marks a value you changed. “None” means the network does not have it."
        }
      >
        {phone ? <OneNetwork rows={rows} networks={networks} /> : <Table rows={rows} networks={networks} />}
      </Section>
      <Section title="Values by person" note="A person wins over a network. A network wins over Everywhere.">
        {people.length > 0 && (
          <Card>
            {people.map((c) => (
              <ListRow
                key={chatKey(c)}
                left={<Avatar name={c.title} of={c.target} group={c.target.case === "teamId"} size={36} />}
                title={c.people.length > 1 ? `${c.title}, ${c.people.length} people` : c.title}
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

const Plain = (props: { text: string }) => (
  <T size={14} muted style={{ paddingHorizontal: 14 }}>
    {props.text}
  </T>
);

/** One column for each network. */
function Table(props: { rows: RuleRow[]; networks: Network[] }) {
  const t = useTheme();
  const { rows, networks } = props;
  const cell = { width: 150, paddingHorizontal: 6, justifyContent: "center" } as const;
  return (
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
              <T size={13} muted style={{ paddingHorizontal: 14 }}>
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
              aria-label={r.title}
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
                  {r.one(n, "Same") || <Plain text="None" />}
                </View>
              ))}
            </View>
          ))}
        </View>
      </ScrollView>
    </Card>
  );
}

/** The values of one network below each other, for a narrow screen. */
function OneNetwork(props: { rows: RuleRow[]; networks: Network[] }) {
  const t = useTheme();
  const [id, setId] = useState("");
  const now = props.networks.find((n) => n.id === id);
  const tile = (value: string, label: string, hint: string) => {
    const on = value === (now?.id ?? "");
    return (
      <Pressable
        key={value}
        role="button"
        aria-label={hint}
        aria-pressed={on}
        onPress={() => setId(value)}
        style={({ pressed }: Press) => ({
          flexGrow: 1,
          flexBasis: 78,
          minHeight: 64,
          alignItems: "center",
          justifyContent: "center",
          gap: 5,
          borderRadius: 14,
          borderWidth: 1,
          borderColor: on ? t.ink : t.line,
          backgroundColor: pressed ? t.pressed : on ? t.soft : t.surface,
        })}
      >
        {value ? <Net network={value} /> : <Globe size={21} color={t.ink} />}
        <T size={12} weight="medium" lines={1}>
          {label}
        </T>
      </Pressable>
    );
  };
  return (
    <>
      <View role="group" aria-label="Network" style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
        {tile("", "All", "Everywhere")}
        {props.networks.map((n) => tile(n.id, n.label, n.label))}
      </View>
      <Card>
        {props.rows.map((r) => (
          <OptionRow key={r.title} title={r.title}>
            {now ? r.one(now, `Same, ${r.now}`) || <T muted>{now.label} has none</T> : r.all}
          </OptionRow>
        ))}
      </Card>
    </>
  );
}

/** For example "VIP. Text 18 px. Reply by SMS." */
function personText(c: Chat, networks: Network[]): string {
  const o = c.options;
  const level = levels.find((l) => l.value === o?.assistant);
  const all = [
    o?.vip && "VIP",
    level && (level.value === AssistantLevel.OFF ? "No assistant" : `Assistant: ${level.label}`),
    o?.alwaysNotify && "Always rings",
    c.flags?.muted && "Muted",
    o?.textPx && `Text ${o.textPx} px`,
    o?.undoSendSeconds !== undefined &&
      (o.undoSendSeconds ? `Undo send ${undoText(o.undoSendSeconds)}` : "No undo send"),
    o?.replyLanguages.join(" or "),
    o?.translateInto &&
      (o.translateInto === noTranslation ? "No translation" : `Translated into ${ownName(o.translateInto)}`),
    o?.keepDays !== undefined && (o.keepDays ? `Delete after ${keepText(o.keepDays)}` : "Keep all messages"),
    o?.saveFiles && `Save files: ${filesText(o.saveFiles).toLowerCase()}`,
    o?.cameraRoll !== undefined && (o.cameraRoll ? "Saves photos" : "Does not save photos"),
    o?.replyBy && `Reply by ${networks.find((n) => n.id === o.replyBy)?.label ?? o.replyBy}`,
  ].filter(Boolean);
  return all.length > 0 ? `${all.join(". ")}.` : "";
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
