import { create, equals } from "@bufbuild/protobuf";
import { type ReactNode, useState } from "react";
import { ScrollView, useWindowDimensions, View, type ViewStyle } from "react-native";
import {
  AssistantLevel,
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
import {
  Avatar,
  Button,
  Card,
  ListRow,
  Net,
  OptionRow,
  type PickerLook,
  Row,
  Section,
  Select,
  T,
  Tap,
} from "./kit";
import { languages, noTranslation, ownName } from "./languages";
import {
  everywhere,
  isStopped,
  levelEverywhere,
  levels,
  shownLevel,
  withAssistant,
  withLevel,
} from "./levels";
import { chatKey, isMuted } from "./prefs";
import type { SetOptions } from "./Settings";
import { canRoll, fileChoices } from "./saving";
import { useTheme } from "./theme";
import { clock, minutesOfDay } from "./time";

export type Common = { settings: Settings; set: SetOptions };

export const notifications = (s: Settings) => s.notifications ?? create(NotificationSettingsSchema);

const nights: [string, string][] = [
  ["20:00", "08:00"],
  ["22:00", "07:00"],
  ["22:00", "08:00"],
  ["18:00", "09:00"],
];
export const quietText = (q: QuietHours) => `${clock(q.startMinute)} to ${clock(q.endMinute)}`;

/** For a cell of the table, for example "18-09". */
const shortQuiet = (q: QuietHours) =>
  isNever(q) ? "Never" : [q.startMinute, q.endMinute].map((m) => clock(m).replace(/:00$/, "")).join("-");
const isNever = (q: QuietHours) => q.startMinute === q.endMinute;

/** Selects the start and the end of the quiet hours. */
export function QuietSelect(props: {
  label: string;
  value?: QuietHours;
  /** The text for "no value". */
  none: string;
  /** For a network: no quiet hours, also when the settings have some. */
  never?: boolean;
  /** How the button looks. */
  look?: PickerLook;
  onChange: (q?: QuietHours) => void;
}) {
  const known = nights.map(([from, to]) =>
    create(QuietHoursSchema, { startMinute: minutesOfDay(from), endMinute: minutesOfDay(to) }),
  );
  const never = create(QuietHoursSchema);
  const all = [...known, ...(props.never ? [never] : [])];
  // The text configuration permits all the times.
  if (props.value && !all.some((q) => quietText(q) === quietText(props.value as QuietHours)))
    all.push(props.value);
  return (
    <Select
      {...inCell(props.look, props.value && shortQuiet(props.value))}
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

const shortFiles = (v: SaveFiles) => (v === SaveFiles.PHOTOS ? "Photos" : undefined);
const filesText = (v: SaveFiles) => fileChoices.find((f) => f.value === v)?.label ?? "";

const undoTimes = [0, 5, 10, 30];
const undoText = (n: number) => (n === 0 ? "Off" : `${n} s`);
export const undoOptions = (now: number) =>
  [...new Set([...undoTimes, now])].toSorted((a, b) => a - b).map((n) => ({ label: undoText(n), value: n }));

/** What happens after a failure. Tutti tries again only when it is certain that nothing left. */
export const failNote = "Only when it is certain that the message did not leave";
export const failOptions = (now: number) =>
  [...new Set([0, 1, 3, 5, now])]
    .toSorted((a, b) => a - b)
    .map((n) => ({
      label:
        n === 0 ? "Keep it here and ask me" : `Try again by itself, ${n === 1 ? "1 time" : `${n} times`}`,
      value: n,
    }));

/** The languages that Tutti knows, and the one that the user wrote as text. */
const replyLanguages = (now: string) =>
  [...new Set([...languages.map((l) => l.name), ...(now ? [now] : [])])].map((l) => ({ label: l, value: l }));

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
    rule.keepTimed === undefined &&
    !rule.quiet &&
    !rule.assistant &&
    rule.replyLanguage === "" &&
    !isSaved(rule) &&
    !hasPageRule(rule);
  return { networkRules: empty ? others : { ...others, [network]: rule } };
}

const hasPageRule = (r: NetworkRules) =>
  r.sendTries !== undefined || r.hideInComposer || r.signature !== "" || r.importDays !== 0 || r.smallPhotos;
const isSaved = (r: NetworkRules) => r.saveFiles !== SaveFiles.UNSPECIFIED || r.cameraRoll !== undefined;
const isSignal = (r: NetworkRules) => r.readReceipts !== undefined || r.typingSignal !== undefined;

/** True when an option on the page of a network is not at its start. */
export const hasNetworkPage = (s: Settings) =>
  s.pauseImport || Object.values(s.networkRules).some((r) => hasPageRule(r) || isSignal(r) || isSaved(r));

/** Gives each network these values. */
function change(s: Settings, value: Partial<NetworkRules>) {
  let now = s;
  for (const id of Object.keys(s.networkRules)) now = { ...now, ...withRule(now, id, value) };
  return now.networkRules;
}

/** Resets the page Networks. The other rules stay. */
export const clearNetworkPage = (s: Settings) => ({
  networkOrder: [],
  pauseImport: false,
  networkRules: change(s, {
    hideInComposer: false,
    signature: "",
    importDays: 0,
    smallPhotos: false,
    sendTries: undefined,
    saveFiles: SaveFiles.UNSPECIFIED,
    cameraRoll: undefined,
    readReceipts: undefined,
    typingSignal: undefined,
  }),
});

/** Resets the page "Rules by network". What only the page Networks shows stays. */
export const clearRules = (s: Settings) => ({
  replyLanguage: "",
  networkRules: change(s, {
    undoSendSeconds: undefined,
    readReceipts: undefined,
    typingSignal: undefined,
    keepDays: undefined,
    keepTimed: undefined,
    quiet: undefined,
    assistant: AssistantLevel.UNSPECIFIED,
    replyLanguage: "",
    saveFiles: SaveFiles.UNSPECIFIED,
    cameraRoll: undefined,
  }),
});

/** Resets the page of the assistant. A stop stays, and so do the exceptions for people and the options of the page "Advanced". */
export const clearAssistant = (s: Settings) => ({
  assistant: create(AssistantSettingsSchema, {
    level: isStopped(s) ? AssistantLevel.OFF : undefined,
    readCalendar: s.assistant?.readCalendar,
    noTopicSort: s.assistant?.noTopicSort,
    maxMessagesADay: s.assistant?.maxMessagesADay,
  }),
  networkRules: change(s, { assistant: AssistantLevel.UNSPECIFIED }),
});

/** Resets what the page "Advanced" has about the assistant. */
export const clearDetails = (s: Settings) =>
  withAssistant(s, { noTopicSort: false, maxMessagesADay: 0, readCalendar: false });

export const hasDetails = ({ assistant: a }: Settings) =>
  Boolean(a?.noTopicSort || a?.maxMessagesADay || a?.readCalendar);

export const hasAssistant = (s: Settings) =>
  !equals(
    AssistantSettingsSchema,
    s.assistant ?? create(AssistantSettingsSchema),
    clearAssistant(s).assistant,
  ) || Object.values(s.networkRules).some((r) => r.assistant);

/** True when a network has a rule of the page "Rules by network". */
export const hasRules = (s: Settings) =>
  s.replyLanguage !== "" ||
  Object.keys(change(s, { hideInComposer: false, signature: "", importDays: 0, smallPhotos: false })).length >
    0;

const onOff = [
  { label: "Off", value: false },
  { label: "On", value: true },
];

const copies = [
  { label: "Delete", value: false },
  { label: "Keep", value: true },
];
const yesNo = [
  { label: "No", value: false },
  { label: "Yes", value: true },
];

/** The look of a value in the table, and in the card of one network. "same" is not a value of its own. */
type LookOf = (same: boolean) => PickerLook;
/** A cell of the table has no space for a long text. */
const inCell = (look: PickerLook | undefined, shown?: string) => (look?.cell ? { ...look, shown } : look);
const inTable: LookOf = (same) => ({ cell: true, steps: true, look: same ? "same" : "changed" });
const inCard: LookOf = (same) => ({ steps: true, look: same ? "same" : "changed" });
/** For a long list, and for a choice that can send a message: no press passes over it. */
const inMenu = (look?: PickerLook): PickerLook => ({ ...look, steps: false });

type Rule = {
  title: string;
  /** The value of all the networks, as text. */
  now: string;
  /** Without this, the value changes on a different page. */
  all?: (look?: PickerLook) => ReactNode;
  has?: (n: Network) => boolean;
  /** `same` is the text of the choice that follows the value of all the networks. */
  one: (n: Network, same: string, look: LookOf) => ReactNode;
};

const shortLevels: Partial<Record<AssistantLevel, string>> = {
  [AssistantLevel.OFF]: "Nothing",
  [AssistantLevel.ASK]: "Draft",
  [AssistantLevel.ALONE]: "Reply",
};

/** The options that a network can have for itself. */
function rulesOf({ settings: s, set }: Common): Rule[] {
  const rule = (n: Network) => s.networkRules[n.id];
  // The newest settings, because the last change can still wait for the hub.
  const change = (n: Network, c: Partial<NetworkRules>) => set((now) => withRule(now, n.id, c));
  const signal = (
    title: string,
    key: "readReceipts" | "typingSignal",
    has: "hasReceipts" | "hasTyping",
  ): Rule => ({
    title,
    now: s[key] ? "On" : "Off",
    has: (n) => n[has],
    all: (look) => (
      <Select
        {...look}
        label={`${title} everywhere`}
        value={s[key]}
        onChange={(on) => set({ [key]: on })}
        options={onOff}
      />
    ),
    one: (n, same, look) => (
      <Select
        {...look(rule(n)?.[key] === undefined)}
        label={`${title} for ${n.label}`}
        value={rule(n)?.[key]}
        onChange={(on) => change(n, { [key]: on })}
        options={[{ label: same, value: undefined as boolean | undefined }, ...onOff]}
      />
    ),
  });
  const quiet = s.notifications?.quiet;
  // Without own hours, the quiet hours of the device count.
  const noQuiet = s.notifications?.ignoreDeviceQuiet ? "Never" : "Device";
  // Only the page of the assistant starts it again after a stop.
  const level = everywhere.find((l) => l.value === levelEverywhere(s));
  return [
    signal("Read receipts", "readReceipts", "hasReceipts"),
    signal("Typing signal", "typingSignal", "hasTyping"),
    {
      title: "Undo send",
      now: undoText(s.undoSendSeconds),
      all: (look) => (
        <Select
          {...look}
          label="Undo send everywhere"
          value={s.undoSendSeconds}
          onChange={(undoSendSeconds) => set({ undoSendSeconds })}
          options={undoOptions(s.undoSendSeconds)}
        />
      ),
      one: (n, same, look) => (
        <Select
          {...look(rule(n)?.undoSendSeconds === undefined)}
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
      now: quiet ? quietText(quiet) : noQuiet,
      all: (look) => (
        <QuietSelect
          look={look}
          label="Quiet hours everywhere"
          none={noQuiet}
          value={quiet}
          onChange={(quiet) =>
            set((now) => ({ notifications: { ...notifications(now), quiet } as NotificationSettings }))
          }
        />
      ),
      one: (n, same, look) => (
        <QuietSelect
          look={look(!rule(n)?.quiet)}
          label={`Quiet hours for ${n.label}`}
          none={same}
          never
          value={rule(n)?.quiet}
          onChange={(quiet) => change(n, { quiet })}
        />
      ),
    },
    {
      title: "Save files",
      now: filesText(s.saveFiles || SaveFiles.NEVER),
      has: (n) => n.canSendFiles,
      all: (look) => (
        <Select
          {...inCell(look, shortFiles(s.saveFiles))}
          label="Save files everywhere"
          value={s.saveFiles || SaveFiles.NEVER}
          onChange={(saveFiles) => set({ saveFiles })}
          options={fileChoices}
        />
      ),
      one: (n, same, look) => (
        <Select
          {...inCell(look(!rule(n)?.saveFiles), shortFiles(rule(n)?.saveFiles ?? SaveFiles.UNSPECIFIED))}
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
      has: canRoll,
      all: (look) => (
        <Select
          {...look}
          label="Camera roll everywhere"
          value={s.cameraRoll}
          onChange={(cameraRoll) => set({ cameraRoll })}
          options={yesNo}
        />
      ),
      one: (n, same, look) => (
        <Select
          {...look(rule(n)?.cameraRoll === undefined)}
          label={`Camera roll for ${n.label}`}
          value={rule(n)?.cameraRoll}
          onChange={(cameraRoll) => change(n, { cameraRoll })}
          options={[{ label: same, value: undefined as boolean | undefined }, ...yesNo]}
        />
      ),
    },
    {
      title: "Keep messages",
      now: keepText(s.keepDays),
      all: (look) => (
        <KeepSelect
          look={look}
          label="Keep messages everywhere"
          value={s.keepDays}
          onChange={(keepDays = 0) => set({ keepDays })}
        />
      ),
      one: (n, same, look) => (
        <KeepSelect
          look={look(rule(n)?.keepDays === undefined)}
          label={`Keep messages for ${n.label}`}
          scope={{ network: n.id }}
          same={same}
          value={rule(n)?.keepDays}
          onChange={(keepDays) => change(n, { keepDays })}
        />
      ),
    },
    {
      title: "Timed messages",
      now: s.keepTimed ? "Keep" : "Delete",
      has: (n) => n.hasTimers,
      all: (look) => (
        <Select
          {...look}
          label="Timed messages everywhere"
          value={s.keepTimed}
          onChange={(keepTimed) => set({ keepTimed })}
          options={copies}
        />
      ),
      one: (n, same, look) => (
        <Select
          {...look(rule(n)?.keepTimed === undefined)}
          label={`Timed messages for ${n.label}`}
          value={rule(n)?.keepTimed}
          onChange={(keepTimed) => change(n, { keepTimed })}
          options={[{ label: same, value: undefined as boolean | undefined }, ...copies]}
        />
      ),
    },
    {
      title: "On a new message",
      now: level?.label ?? "Stopped",
      all:
        level &&
        ((look) => (
          <Select
            {...inMenu(inCell(look, shortLevels[level.value || AssistantLevel.OFF]))}
            label="Assistant everywhere"
            value={level.value}
            onChange={(level) => set(withLevel(level))}
            options={everywhere}
          />
        )),
      one: (n, same, look) => (
        <Select
          {...inMenu(
            inCell(
              look(!rule(n)?.assistant),
              shortLevels[shownLevel(rule(n)?.assistant ?? AssistantLevel.UNSPECIFIED)],
            ),
          )}
          label={`Assistant for ${n.label}`}
          value={shownLevel(rule(n)?.assistant ?? AssistantLevel.UNSPECIFIED)}
          onChange={(assistant) => change(n, { assistant })}
          options={[{ label: same, value: AssistantLevel.UNSPECIFIED }, ...levels]}
        />
      ),
    },
    {
      title: "Reply language",
      now: s.replyLanguage || "Theirs",
      all: (look) => (
        <Select
          {...inMenu(look)}
          label="Reply language everywhere"
          value={s.replyLanguage}
          onChange={(replyLanguage) => set({ replyLanguage })}
          options={[{ label: "Theirs", value: "" }, ...replyLanguages(s.replyLanguage)]}
        />
      ),
      one: (n, same, look) => {
        const now = rule(n)?.replyLanguage ?? "";
        return (
          <Select
            {...inMenu(look(now === ""))}
            label={`Reply language for ${n.label}`}
            value={now}
            onChange={(replyLanguage) => change(n, { replyLanguage })}
            options={[{ label: same, value: "" }, ...replyLanguages(now)]}
          />
        );
      },
    },
  ];
}

/** The smallest columns that keep each name and each value complete. */
const columns = { names: 148, everywhere: 72, network: 68 };
const allColumns = (networks: number) => columns.names + columns.everywhere + columns.network * networks;
/** The width that shows all the networks without a scroll. */
const tableWidth = (networks: number, scale: number) => Math.round(allColumns(networks) * Math.max(1, scale));
/** The largest width of the page. The table takes more than the other pages when it needs it. */
export const rulesWidth = (networks: number, scale: number) => Math.max(960, tableWidth(networks, scale) + 2);

/** A table with one column for each network. */
function Table(props: { rules: Rule[]; networks: Network[] }) {
  const t = useTheme();
  const { rules, networks } = props;
  const [room, setRoom] = useState(0);
  const needs = tableWidth(networks.length, t.scale);
  const scrolls = room > 0 && room < needs;
  // The columns share the width that is free.
  const width = (column: number) => `${(column / allColumns(networks.length)) * 100}%` as const;
  const wide = { width: width(columns.everywhere), paddingHorizontal: 3 } as const;
  const cell = { width: width(columns.network), paddingHorizontal: 3 } as const;
  // The names of the options stay when the table scrolls.
  const first = {
    position: "sticky",
    left: 0,
    zIndex: 1,
    width: width(columns.names),
    paddingRight: 12,
  } as unknown as ViewStyle;
  const middle = { alignItems: "center", justifyContent: "center" } as const;
  return (
    <>
      {scrolls && <T size={14} muted>{`Scroll sideways for all the ${networks.length} networks.`}</T>}
      <Card>
        <ScrollView
          horizontal
          onLayout={(e) => setRoom(e.nativeEvent.layout.width)}
          contentContainerStyle={{ flexGrow: 1 }}
        >
          <View role="table" aria-label="Values by network" style={{ flexGrow: 1, minWidth: needs }}>
            <View role="row" style={{ flexDirection: "row", backgroundColor: t.panel }}>
              <View
                role="columnheader"
                style={[first, { paddingLeft: 12, paddingVertical: 10, backgroundColor: t.panel }]}
              >
                <T size={13} weight="medium" muted>
                  Setting
                </T>
              </View>
              <View role="columnheader" style={[wide, { paddingHorizontal: 0, paddingVertical: 10 }]}>
                <T size={13} weight="medium" muted style={{ textAlign: "center" }}>
                  Everywhere
                </T>
              </View>
              {networks.map((n) => (
                <View
                  key={n.id}
                  role="columnheader"
                  style={[cell, { alignItems: "center", gap: 4, paddingHorizontal: 0, paddingVertical: 10 }]}
                >
                  <Net network={n.id} />
                  <T size={13} weight="medium" muted style={{ textAlign: "center" }}>
                    {n.label}
                  </T>
                </View>
              ))}
            </View>
            {rules.map((r) => (
              <View
                key={r.title}
                role="row"
                aria-label={r.title}
                style={{ flexDirection: "row", minHeight: 49, borderTopWidth: 1, borderColor: t.line }}
              >
                <View
                  role="rowheader"
                  style={[first, { paddingLeft: 16, justifyContent: "center", backgroundColor: t.surface }]}
                >
                  <T size={14} weight="medium">
                    {r.title}
                  </T>
                </View>
                <View role="cell" style={[wide, { justifyContent: "center", paddingVertical: 4 }]}>
                  {r.all?.({ cell: true, steps: true }) ?? (
                    <View style={{ minHeight: 40, borderRadius: 10, backgroundColor: t.soft, ...middle }}>
                      <T size={14} weight="medium" style={{ textAlign: "center" }}>
                        {r.now}
                      </T>
                    </View>
                  )}
                </View>
                {networks.map((n) => (
                  <View
                    key={n.id}
                    role="cell"
                    style={[cell, { justifyContent: "center", paddingVertical: 4 }]}
                  >
                    {r.has?.(n) === false ? (
                      <T size={13} muted style={{ textAlign: "center" }}>
                        None
                      </T>
                    ) : (
                      r.one(n, "Same", inTable)
                    )}
                  </View>
                ))}
              </View>
            ))}
          </View>
        </ScrollView>
      </Card>
    </>
  );
}

/** The same values on a phone: one network at a time. */
function OneByOne(props: { rules: Rule[]; networks: Network[] }) {
  const t = useTheme();
  const [open, setOpen] = useState("");
  const n = props.networks.find((x) => x.id === open);
  const places = [undefined, ...props.networks];
  const lines = Array.from({ length: Math.ceil(places.length / 4) }, (_, i) =>
    places.slice(i * 4, i * 4 + 4),
  );
  return (
    <>
      <View
        role="group"
        aria-label="Network"
        style={{ gap: 2, padding: 3, borderRadius: 13, backgroundColor: t.soft }}
      >
        {lines.map((line) => (
          <View key={line[0]?.id ?? ""} style={{ flexDirection: "row", gap: 2 }}>
            {[0, 1, 2, 3].map((i) => {
              if (i >= line.length) return <View key={i} style={{ flex: 1 }} />;
              const x = line[i];
              return (
                <Tap
                  key={x?.id ?? ""}
                  kind="segment"
                  corner="inner"
                  label={x?.label ?? "Everywhere"}
                  selected={x === n}
                  onPress={() => setOpen(x?.id ?? "")}
                  style={{
                    flex: 1,
                    minWidth: 0,
                    minHeight: 58,
                    alignItems: "center",
                    justifyContent: "center",
                    gap: 4,
                  }}
                >
                  {x ? (
                    <Net network={x.id} />
                  ) : (
                    <View style={{ height: 21, justifyContent: "center" }}>
                      <Globe color={t.ink} />
                    </View>
                  )}
                  <T
                    size={12}
                    weight="medium"
                    lines={2}
                    style={{ textAlign: "center", lineHeight: Math.round(14 * t.scale) }}
                  >
                    {x ? (x.id === "imessage" ? "Apple" : x.label) : "All"}
                  </T>
                </Tap>
              );
            })}
          </View>
        ))}
      </View>
      <Card>
        <View style={{ paddingHorizontal: 16, paddingVertical: 10, backgroundColor: t.panel }}>
          <T size={14} bold>
            {n?.label ?? "Everywhere"}
          </T>
        </View>
        {props.rules.map((r) => {
          const text = n && r.has?.(n) === false ? `${n.label} has none` : !n && !r.all ? r.now : undefined;
          return (
            <OptionRow key={r.title} title={r.title}>
              {text !== undefined ? (
                <T size={14} muted>
                  {text}
                </T>
              ) : n ? (
                r.one(n, `Same, ${r.now}`, inCard)
              ) : (
                r.all?.({ steps: true })
              )}
            </OptionRow>
          );
        })}
      </Card>
    </>
  );
}

/** The page "Rules by network". */
export function NetworkTable(
  props: Common & { networks: Network[]; chats: Chat[]; onChat: (c: Chat) => void },
) {
  const { networks } = props;
  const phone = useWindowDimensions().width < 600;
  const rules = rulesOf(props);
  const people = props.chats.filter((c) => personText(c, networks) !== "");
  return (
    <>
      <Section
        title="Values by network"
        note={
          phone
            ? "“Same” follows Everywhere. A dark outline marks a value you changed. Timed messages delete themselves."
            : "“Same” follows the Everywhere column. An outline marks a value you changed. “None” means the network does not have it. “Timed messages” are the ones that delete themselves."
        }
      >
        {phone ? <OneByOne rules={rules} networks={networks} /> : <Table rules={rules} networks={networks} />}
      </Section>
      <Section title="Values by person" note="A person wins over a network. A network wins over Everywhere.">
        {people.length > 0 && (
          <Card>
            {people.map((c) => (
              <ListRow
                key={chatKey(c)}
                left={<Avatar name={c.title} of={c.target} group={c.target.case === "teamId"} size={40} />}
                title={c.people.length > 1 ? `${c.title}, ${c.people.length} people` : c.title}
                subtitle={personText(c, networks)}
                right={
                  <Button
                    space="roomy"
                    label="Edit"
                    hint={`Edit ${c.title}`}
                    onPress={() => props.onChat(c)}
                  />
                }
              />
            ))}
          </Card>
        )}
        <AddChat chats={props.chats.filter((c) => !people.includes(c))} onChat={props.onChat} />
      </Section>
    </>
  );
}

/** For example "VIP. Text 18 px. Reply by SMS." */
function personText(c: Chat, networks: Network[]): string {
  const o = c.options;
  const level = levels.find((l) => l.value === (o && shownLevel(o.assistant)));
  const all = [
    o?.vip && "VIP",
    level && `Assistant: ${level.label.toLowerCase()}`,
    o?.alwaysNotify && "Always rings",
    isMuted(c) && "Muted",
    o?.textPx && `Text ${o.textPx} px`,
    o?.undoSendSeconds !== undefined &&
      (o.undoSendSeconds ? `Undo send ${undoText(o.undoSendSeconds)}` : "No undo send"),
    o?.replyLanguages.join(" or "),
    o?.translateInto &&
      (o.translateInto === noTranslation ? "No translation" : `Translated into ${ownName(o.translateInto)}`),
    o?.keepDays !== undefined && (o.keepDays ? `Delete after ${keepText(o.keepDays)}` : "Keep all messages"),
    o?.saveFiles && `Save files: ${filesText(o.saveFiles).toLowerCase()}`,
    o?.cameraRoll !== undefined && (o.cameraRoll ? "Saves photos" : "Does not save photos"),
    o?.keepTimed !== undefined && `${o.keepTimed ? "Keeps" : "Deletes"} timed messages`,
    o?.keepDeleted !== undefined && `${o.keepDeleted ? "Keeps" : "Does not keep"} deleted messages`,
    o?.replyBy && `Reply by ${networks.find((n) => n.id === o.replyBy)?.label ?? o.replyBy}`,
  ].filter(Boolean);
  return all.length > 1 ? `${all.join(". ")}.` : all.join();
}

/** A menu with all the other chats. */
export function AddChat(props: { chats: Chat[]; onChat: (c: Chat) => void }) {
  return (
    <Row>
      <Select
        look="add"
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
