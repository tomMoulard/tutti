import { create } from "@bufbuild/protobuf";
import { timestampDate, timestampFromDate, timestampFromMs } from "@bufbuild/protobuf/wkt";
import { useEffect, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { kindNames } from "./Activity";
import { useAction } from "./api";
import {
  type ActivityKind,
  BannerButton,
  type Chat,
  type Network,
  type NotificationSettings,
  type NotifySound,
  NotifyWaySchema,
  type Settings,
  NotifySound as Sounds,
  type WordRule,
  WordRuleSchema,
} from "./gen/tutti/v1/tutti_pb";
import { Bell, Mute, Plus } from "./icons";
import {
  Avatar,
  Button,
  Card,
  CheckBox,
  type Choice,
  Column,
  ErrorText,
  Field,
  IconButton,
  MenuRow,
  Net,
  OptionRow,
  Row,
  Section,
  Select,
  Sheet,
  SwitchRow,
  T,
  Tap,
} from "./kit";
import { askToNotify, events, notifyState, type Part, parts, play, uses } from "./notify";
import { firstOnes } from "./order";
import { changeChat, chatKey } from "./prefs";
import { canPush, hasPush, pushWay, setPush, startPush, usablePushes, wantsPush } from "./push";
import { type Common, notifications, QuietSelect } from "./Rules";
import { askToStayAwake, type PhonePush, phonePushes, shell } from "./shell";
import { useTheme } from "./theme";
import { clock, time, whenLater } from "./time";
import { isVip, VipMark } from "./Vip";

/** The end of the pause, or nothing when the notifications are not paused. */
export function pausedUntil(s: Settings) {
  const until = s.notifications?.pausedUntil;
  return until && timestampDate(until).getTime() > Date.now() ? until : undefined;
}

/** Stops all the notifications for one hour, or starts them again. */
export function PauseButton(
  props: Common & {
    /** Shows only the icon. The time of the end is then below the title. */
    small?: boolean;
  },
) {
  const n = notifications(props.settings);
  const until = pausedUntil(props.settings);
  const paused = until !== undefined;
  const set = (pausedUntil: NotificationSettings["pausedUntil"]) =>
    props.set({ notifications: { ...n, pausedUntil } });
  const pause = () => set(timestampFromMs(Date.now() + 3600_000));
  if (props.small)
    return paused ? (
      <IconButton
        active
        icon={Bell}
        label={`Paused until ${time(until)}. Start again`}
        onPress={() => set(undefined)}
      />
    ) : (
      <IconButton icon={Mute} label="Pause for 1 hour" onPress={pause} />
    );
  return paused ? (
    <Button label={`Paused until ${time(until)}. Start again`} onPress={() => set(undefined)} />
  ) : (
    <Button icon={Mute} label="Pause for 1 hour" onPress={pause} />
  );
}

const flip = <V,>(list: V[], v: V) => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v]);
const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/** The table "What tells you, and how". */
function Ways(props: {
  value: NotificationSettings;
  onChange: (ways: NotificationSettings["ways"]) => void;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 700;
  const { value: n } = props;
  const cell = { width: phone ? 46 : 104, alignItems: "center", justifyContent: "center" } as const;
  const change = (id: string, part: Part) => {
    const now = Object.fromEntries(parts.map((p) => [p, uses(n, id, p)]));
    props.onChange({ ...n.ways, [id]: create(NotifyWaySchema, { ...now, [part]: !now[part] }) });
  };
  return (
    <Card>
      <View style={{ flexDirection: "row", paddingVertical: 10, backgroundColor: t.panel }}>
        <T size={13} muted style={{ flex: 1, paddingLeft: phone ? 12 : 14 }}>
          When
        </T>
        {parts.map((p) => (
          <View key={p} style={cell}>
            <T size={phone ? 11 : 13} muted>
              {capital(p)}
            </T>
          </View>
        ))}
      </View>
      {events.map((e) => (
        <View
          key={e.id}
          style={{
            flexDirection: "row",
            alignItems: "center",
            minHeight: 53,
          }}
        >
          <View style={{ flex: 1, paddingLeft: phone ? 12 : 16, paddingVertical: 6 }}>
            <T weight="medium">{e.title}</T>
            {e.note && (
              <T size={13} muted>
                {e.note}
              </T>
            )}
          </View>
          {parts.map((p) =>
            // Nothing tells when the user saw it, so its number would never go away.
            e.id === "workflow" && p === "badge" ? (
              <View key={p} style={cell} />
            ) : (
              <Tap
                key={p}
                role="checkbox"
                label={`${e.title}: ${p}`}
                kind="bare"
                aria-checked={uses(n, e.id, p)}
                onPress={() => change(e.id, p)}
                style={{ ...cell, minHeight: 44 }}
              >
                <CheckBox on={uses(n, e.id, p)} />
              </Tap>
            ),
          )}
        </View>
      ))}
    </Card>
  );
}

const wordTitle = (r: WordRule) => r.words.join(", ");

function wordText(r: WordRule, networks: Network[]) {
  const where = r.networks.map((id) => networks.find((n) => n.id === id)?.label ?? id).join(", ");
  const until = r.until && `until ${whenLater(timestampDate(r.until))}`;
  return [where ? `In ${where}` : "In every network", until].filter(Boolean).join(", ");
}

/** Changes one row of the words. onSave without a rule removes it. */
function WordSheet(props: {
  rule?: WordRule;
  networks: Network[];
  onSave: (r?: WordRule) => void;
  onClose: () => void;
}) {
  const { rule } = props;
  const [text, setText] = useState(rule ? wordTitle(rule) : "");
  const [networks, setNetworks] = useState(rule?.networks ?? []);
  const [until, setUntil] = useState(rule?.until);
  const [days, setDays] = useState(rule?.until ? -1 : 0);
  const words = [
    ...new Set(
      text
        .split(",")
        .map((w) => w.trim())
        .filter(Boolean),
    ),
  ];
  const save = () => {
    if (words.length === 0) return;
    props.onSave(create(WordRuleSchema, { words, networks, until }));
    props.onClose();
  };
  const last = (n: number) => {
    setDays(n);
    const end = new Date();
    end.setDate(end.getDate() + n - 1);
    end.setHours(23, 59, 0, 0);
    setUntil(n > 0 ? timestampFromDate(end) : n < 0 ? rule?.until : undefined);
  };
  return (
    <Sheet
      title={rule ? "Change a word" : "Add a word"}
      onClose={props.onClose}
      footer={
        <Row>
          <Button kind="solid" label="Save" disabled={words.length === 0} onPress={save} />
          {rule && (
            <Button
              kind="danger"
              label="Remove"
              hint={`Remove ${wordTitle(rule)}`}
              onPress={() => {
                props.onSave();
                props.onClose();
              }}
            />
          )}
        </Row>
      }
    >
      <Field
        label="Words"
        placeholder="urgent, asap"
        autoFocus
        value={text}
        onChangeText={setText}
        onSubmitEditing={save}
      />
      <Card>
        <OptionRow title="How long">
          <Select
            label="How long"
            value={days}
            onChange={last}
            options={[
              { label: "Always", value: 0 },
              ...(rule?.until ? [{ label: `Until ${whenLater(timestampDate(rule.until))}`, value: -1 }] : []),
              { label: "Today", value: 1 },
              { label: "3 days", value: 3 },
              { label: "7 days", value: 7 },
              { label: "30 days", value: 30 },
            ]}
          />
        </OptionRow>
      </Card>
      <Section title="Where">
        <Card>
          <MenuRow label="Every network" selected={networks.length === 0} onPress={() => setNetworks([])} />
          {props.networks.map((n) => (
            <MenuRow
              key={n.id}
              label={n.label}
              left={<Net network={n.id} />}
              selected={networks.includes(n.id)}
              onPress={() => setNetworks(flip(networks, n.id))}
            />
          ))}
        </Card>
      </Section>
    </Sheet>
  );
}

/** Selects some chats, for an option that each of them has. */
function ChatsSheet(props: {
  title: string;
  text: string;
  chats: Chat[];
  isOn: (c: Chat) => boolean;
  onChange: (c: Chat, on: boolean) => Promise<unknown>;
  onClose: () => void;
}) {
  const { isOn } = props;
  const { run, error } = useAction();
  const [search, setSearch] = useState("");
  // The rows keep their place while the user changes them.
  const [first] = useState(() => new Set(props.chats.filter(isOn).map(chatKey)));
  const found = firstOnes(
    props.chats.filter((c) => c.title.toLowerCase().includes(search.trim().toLowerCase())),
    (c) => first.has(chatKey(c)),
  );
  return (
    <Sheet title={props.title} onClose={props.onClose}>
      <T muted>{props.text}</T>
      <ErrorText text={error} />
      <Field label="Search" hideLabel placeholder="Search" value={search} onChangeText={setSearch} />
      <Card>
        {found.slice(0, 50).map((c) => (
          <MenuRow
            key={chatKey(c)}
            label={c.title}
            left={<Avatar name={c.title} of={c.target} group={c.target.case === "teamId"} size={30} />}
            selected={isOn(c)}
            onPress={() => void run(() => props.onChange(c, !isOn(c)))}
          />
        ))}
      </Card>
    </Sheet>
  );
}

const alwaysTells = (c: Chat) => c.options?.alwaysNotify ?? false;
const writtenByVip = "Tutti always tells you when they write, also in a team.";

/** The VIPs, and when they can tell the user. */
function Vips(props: {
  chats: Chat[];
  inQuiet: boolean;
  onInQuiet: (on: boolean) => void;
  onAdd: () => void;
}) {
  const { run, error } = useAction();
  return (
    <Section title="VIPs" note={writtenByVip}>
      <ErrorText text={error} />
      <Card>
        {props.chats.filter(isVip).map((c) => (
          <OptionRow key={chatKey(c)} title={c.title} left={<VipMark size={16} />}>
            <Button
              kind="quiet"
              label="Remove"
              hint={`Remove ${c.title}`}
              onPress={() => void run(() => changeChat(c, { vip: false }))}
            />
          </OptionRow>
        ))}
        <View style={{ paddingVertical: 8, paddingHorizontal: 16 }}>
          <Button kind="light" label="Add a person" hint="Add a VIP" onPress={props.onAdd} />
        </View>
        <SwitchRow
          title="Also in quiet hours"
          subtitle="Do Not Disturb on this device still wins"
          on={props.inQuiet}
          onChange={props.onInQuiet}
        />
      </Card>
    </Section>
  );
}

const summaries = [[], [8 * 60], [18 * 60], [8 * 60, 18 * 60], [9 * 60, 13 * 60, 18 * 60]];
const timesText = (minutes: number[]) =>
  minutes.length === 0
    ? "Never"
    : [minutes.slice(0, -1).map(clock).join(", "), clock(minutes.at(-1) ?? 0)].filter(Boolean).join(" and ");

const sounds: Choice<NotifySound>[] = [
  { label: "Same as device", value: Sounds.UNSPECIFIED },
  { label: "Short tone", value: Sounds.TONES },
  { label: "None", value: Sounds.NONE },
  { label: "Soft", value: Sounds.SOFT, old: true },
  { label: "Bell", value: Sounds.BELL, old: true },
  { label: "Knock", value: Sounds.KNOCK, old: true },
];

const { DRAFT, REPLY, ARCHIVE, READ } = BannerButton;
const buttonSets: Choice<BannerButton[]>[] = [
  { label: "Draft, Archive", value: [DRAFT, ARCHIVE] },
  { label: "Reply, Archive", value: [REPLY, ARCHIVE] },
  { label: "None", value: [] },
  { label: "Draft, Read", value: [DRAFT, READ], old: true },
  { label: "Read, Archive", value: [READ, ARCHIVE], old: true },
  { label: "Draft", value: [DRAFT], old: true },
  { label: "Archive", value: [ARCHIVE], old: true },
  { label: "Read", value: [READ], old: true },
];

const wayNotes: Record<PhonePush["by"], string> = {
  Apple: "The notifications go through Apple. It cannot read them.",
  Firebase: "The notifications go through Firebase, a service of Google. It cannot read them.",
  connection:
    "The app keeps a connection to your server. Android shows a small notification for it. No other service is in between.",
};

/** The choice of this device for the time when no page of Tutti is open. */
function WhenClosed() {
  const [{ on, by }, setNow] = useState({ on: wantsPush() && hasPush(), by: pushWay() });
  const look = () => setNow({ on: hasPush(), by: pushWay() });
  const isPhone = phonePushes().length > 0;
  const [usable, setUsable] = useState(phonePushes);
  const { run, error, busy } = useAction();
  useEffect(() => {
    void startPush().then(look);
    void usablePushes().then(setUsable, () => undefined);
  }, []);
  if (isPhone && usable.length === 0)
    return (
      <Section title="This device">
        <Card padded>
          <T>
            {phonePushes()[0]?.by === "Apple"
              ? "This server has no key of Apple, so nothing arrives after the iPhone stops Tutti. The person who operates the server can add it."
              : "This server has no Firebase, and this app is too old to keep its own connection. So nothing arrives after Android stops Tutti. Install the new version of the app, or open Tutti in Chrome and permit its notifications."}
          </T>
        </Card>
      </Section>
    );
  const way = by ?? usable[0]?.by;
  return (
    <Section
      title="This device"
      note={
        way
          ? wayNotes[way]
          : "The notifications go through the service of your browser, for example Google or Apple. It cannot read them."
      }
    >
      <ErrorText text={error} />
      <Card>
        <SwitchRow
          title="Also when Tutti is closed"
          subtitle="A log out ends it"
          on={on}
          onChange={(wanted) => !busy && void run(() => setPush(wanted)).then(look)}
        />
      </Card>
      {on && way === "connection" && <StayAwake />}
    </Section>
  );
}

/** Android gives a connection to an app only at times while the phone sleeps, if the user does not permit more. */
function StayAwake() {
  const [sleeps, setSleeps] = useState(() => shell()?.directSleeps?.() ?? false);
  if (!sleeps) return null;
  const ask = () => askToStayAwake().then(() => setSleeps(shell()?.directSleeps?.() ?? false));
  return (
    <Card padded>
      <T>
        To save the battery, Android can hold your messages back while the phone sleeps. Permit Tutti to run
        in the background, and they arrive at once.
      </T>
      <Row>
        <Button label="Permit it" onPress={() => void ask()} />
      </Row>
    </Card>
  );
}

/** An iPhone gives notifications only to an app of the home screen. */
const isIPhonePage = () =>
  typeof navigator !== "undefined" && /iphone|ipad/i.test(navigator.userAgent) && notifyState() === "none";

/** The page "Notifications". */
export function NotifyPage(props: Common & { chats: Chat[]; networks: Network[]; error: string }) {
  const { settings: s, chats, networks } = props;
  const n = notifications(s);
  const [permission, setPermission] = useState(notifyState());
  const [sheet, setSheet] = useState<"reach" | "vips" | "activity" | { word: number }>();
  const set = (change: Partial<NotificationSettings>) =>
    props.set((now) => ({ notifications: { ...notifications(now), ...change } as NotificationSettings }));
  const reach = chats.filter(alwaysTells).map((c) => c.title);
  const shown = kindNames.filter((k) => !s.activityHidden.includes(k.kind)).map((k) => k.label);
  const saveWord = (at: number, rule?: WordRule) =>
    set({
      wordRules: rule
        ? at < n.wordRules.length
          ? n.wordRules.map((r, i) => (i === at ? rule : r))
          : [...n.wordRules, rule]
        : n.wordRules.filter((_, i) => i !== at),
    });
  const close = () => setSheet(undefined);
  const times = summaries.some((x) => timesText(x) === timesText(n.summaryMinutes))
    ? summaries
    : [...summaries, n.summaryMinutes];
  const work = networks.filter((x) => x.work).map((x) => x.label);
  const blocker = shell() ? "Android" : "Your browser";
  return (
    <>
      <View style={{ width: "100%", gap: 24 }}>
        <ErrorText text={props.error} />
        {permission !== "granted" && permission !== "none" && (
          <Card padded>
            <T>
              {permission === "denied"
                ? `${blocker} blocks the notifications of Tutti. Permit them in the ${shell() ? "settings of the phone" : "options of the browser"}.`
                : `${blocker} shows no notification until you permit it.`}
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
        {isIPhonePage() && (
          <Card padded>
            <T>
              To get notifications on this iPhone, add Tutti to the home screen with the Share button of
              Safari. Then open it from there, and come back to this page.
            </T>
          </Card>
        )}
        {permission === "granted" && canPush() && <WhenClosed />}
        <Section
          title="What tells you, and how"
          note={
            shell() && !canPush()
              ? "A phone uses the column Phone in place of Banner. Android stops Tutti after some time in the background, and then nothing arrives. To get them at all times, open Tutti in Chrome and permit its notifications."
              : "A banner shows only while you use a different window. A phone uses the column Phone in place of Banner."
          }
        >
          <Ways value={n} onChange={(ways) => set({ ways })} />
        </Section>
      </View>
      <Column width={400}>
        <Vips
          chats={chats}
          inQuiet={!n.noVipInQuiet}
          onInQuiet={(on) => set({ noVipInQuiet: !on })}
          onAdd={() => setSheet("vips")}
        />
        <Section title="Quiet hours" note="A message that you could not send always tells you.">
          <Card>
            <SwitchRow
              title="Follow Do Not Disturb and Focus"
              subtitle="From this device"
              on={!n.ignoreDeviceQuiet}
              onChange={(on) => set({ ignoreDeviceQuiet: !on })}
            />
            <OptionRow title="Also every night">
              <QuietSelect
                label="Also every night"
                value={n.quiet}
                none="Never"
                onChange={(quiet) => set({ quiet })}
              />
            </OptionRow>
            <SwitchRow
              title="Weekend, work networks"
              subtitle={work.join(" and ") || "Slack and Teams"}
              on={n.quietWorkWeekend}
              onChange={(quietWorkWeekend) => set({ quietWorkWeekend })}
            />
            <SwitchRow
              title="While your calendar says busy"
              subtitle="Add a calendar in the settings of the assistant"
              on={n.quietWhenBusy}
              onChange={(quietWhenBusy) => set({ quietWhenBusy })}
            />
            <OptionRow title="Who can still reach you" subtitle={reach.join(", ") || "Nobody"}>
              <Button
                kind="quiet"
                label="Change"
                hint="Change who can still reach you"
                onPress={() => setSheet("reach")}
              />
            </OptionRow>
          </Card>
        </Section>
        <Section title="Bundles" note="A summary has the new messages that did not tell you.">
          <Card>
            <OptionRow title="Put quiet chats in one summary">
              <Select
                label="Put quiet chats in one summary"
                value={timesText(n.summaryMinutes)}
                onChange={(v) => set({ summaryMinutes: times.find((x) => timesText(x) === v) ?? [] })}
                options={times.map((x) => ({ label: timesText(x), value: timesText(x) }))}
              />
            </OptionRow>
            <OptionRow
              title="Written by"
              subtitle={n.summaryByAssistant ? "Only the chats that it can read" : undefined}
            >
              <Select
                label="Written by"
                value={n.summaryByAssistant}
                onChange={(summaryByAssistant) => set({ summaryByAssistant })}
                options={[
                  { label: "A list of names", value: false },
                  { label: "The assistant", value: true },
                ]}
              />
            </OptionRow>
          </Card>
        </Section>
        <Section title="Activity">
          <Card>
            <OptionRow title="What it shows" subtitle={shown.join(", ") || "Nothing"}>
              <Button
                kind="quiet"
                label="Change"
                hint="Change what the activity shows"
                onPress={() => setSheet("activity")}
              />
            </OptionRow>
            <OptionRow title="Clear the dot">
              <Select
                label="Clear the dot"
                value={s.activityDotByAnswer ? "answer" : s.activityDotByLine ? "line" : "open"}
                onChange={(v) =>
                  props.set({ activityDotByAnswer: v === "answer", activityDotByLine: v === "line" })
                }
                options={[
                  { label: "When I open it", value: "open" },
                  { label: "When I answer it", value: "answer" },
                  { label: "When I read each line", value: "line", old: true },
                ]}
              />
            </OptionRow>
          </Card>
        </Section>
      </Column>
      <Column width={400}>
        <Section title="Words that always tell you" note="Also in the quiet hours, and in a muted chat.">
          <Card>
            {n.wordRules.map((r, i) => (
              <OptionRow
                // Two rows can have the same words.
                key={`${i}/${wordTitle(r)}`}
                title={wordTitle(r)}
                subtitle={wordText(r, networks)}
              >
                <Button
                  kind="quiet"
                  label="Edit"
                  hint={`Edit ${wordTitle(r)}`}
                  onPress={() => setSheet({ word: i })}
                />
              </OptionRow>
            ))}
            <OptionRow title="Add a word">
              <IconButton
                label="Add a word"
                icon={Plus}
                onPress={() => setSheet({ word: n.wordRules.length })}
              />
            </OptionRow>
          </Card>
        </Section>
        <Section title="Look and sound">
          <Card>
            <OptionRow title="Sound">
              <Select
                label="Sound"
                value={n.sound}
                onChange={(sound) => {
                  play(sound);
                  set({ sound });
                }}
                options={sounds}
              />
            </OptionRow>
            <SwitchRow
              title="Different sound for each network"
              on={n.soundByNetwork}
              onChange={(soundByNetwork) => set({ soundByNetwork })}
            />
            <OptionRow
              title="Show the text"
              subtitle={
                n.hideText
                  ? 'The banner says "New message"'
                  : n.showWhenLocked
                    ? "Also on a locked phone"
                    : undefined
              }
            >
              <Select
                label="Show the text"
                value={n.hideText ? "never" : n.showWhenLocked ? "always" : "device"}
                onChange={(v) => set({ hideText: v === "never", showWhenLocked: v === "always" })}
                options={[
                  { label: "Same as device", value: "device" },
                  { label: "Always", value: "always" },
                  { label: "Never", value: "never" },
                ]}
              />
            </OptionRow>
            <OptionRow title="Buttons on the banner">
              <Select
                label="Buttons on the banner"
                value={n.buttons.join()}
                onChange={(v) => set({ buttons: buttonSets.find((x) => x.value.join() === v)?.value ?? [] })}
                options={buttonSets.map((x) => ({ ...x, value: x.value.join() }))}
              />
            </OptionRow>
            <OptionRow title="Badge counts">
              <Select
                label="Badge counts"
                value={n.noBadge ? "nothing" : n.badgeCountsMessages ? "messages" : "people"}
                onChange={(v) => set({ noBadge: v === "nothing", badgeCountsMessages: v === "messages" })}
                options={[
                  { label: "People, not messages", value: "people" },
                  { label: "Messages", value: "messages" },
                  { label: "Nothing", value: "nothing" },
                ]}
              />
            </OptionRow>
          </Card>
        </Section>
      </Column>
      {sheet === "reach" && (
        <ChatsSheet
          title="Who can still reach you"
          text="These chats tell you also in the quiet hours."
          chats={chats}
          isOn={alwaysTells}
          onChange={(c, alwaysNotify) => changeChat(c, { alwaysNotify })}
          onClose={close}
        />
      )}
      {sheet === "vips" && (
        <ChatsSheet
          title="VIPs"
          text={writtenByVip}
          chats={chats.filter((c) => c.target.case === "personId")}
          isOn={isVip}
          onChange={(c, vip) => changeChat(c, { vip })}
          onClose={close}
        />
      )}
      {sheet === "activity" && (
        <Sheet title="What the activity shows" onClose={close}>
          <Card>
            {kindNames.map((k) => (
              <MenuRow
                key={k.kind}
                label={k.label}
                selected={!s.activityHidden.includes(k.kind)}
                onPress={() =>
                  props.set((now) => ({ activityHidden: flip<ActivityKind>(now.activityHidden, k.kind) }))
                }
              />
            ))}
          </Card>
        </Sheet>
      )}
      {typeof sheet === "object" && (
        <WordSheet
          rule={n.wordRules[sheet.word]}
          networks={networks}
          onSave={(r) => saveWord(sheet.word, r)}
          onClose={close}
        />
      )}
    </>
  );
}
