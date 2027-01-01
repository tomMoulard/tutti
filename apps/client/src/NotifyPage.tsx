import { create } from "@bufbuild/protobuf";
import { timestampDate, timestampFromDate, timestampFromMs } from "@bufbuild/protobuf/wkt";
import { useState } from "react";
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
import { hasHours, spacesWithHours } from "./Hours";
import { Bell, MicOff, Plus } from "./icons";
import {
  Button,
  Card,
  CheckBox,
  type Choice,
  Column,
  ErrorText,
  Field,
  IconButton,
  ListRow,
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
import { names } from "./names";
import {
  askToNotify,
  buttonsOf,
  events,
  notifyState,
  type Part,
  parts,
  play,
  summaryTimes,
  uses,
} from "./notify";
import { PushDevices } from "./PushDevices";
import { changeChat, chatKey } from "./prefs";
import { canPush } from "./push";
import { useReach } from "./Reach";
import { type Common, notifications, QuietSelect } from "./Rules";
import { useSpaces } from "./Spaces";
import { shell } from "./shell";
import { useTheme } from "./theme";
import { clock, endOfDay, lastDay, time } from "./time";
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
      <IconButton icon={MicOff} label="Pause for 1 hour" onPress={pause} />
    );
  return paused ? (
    <Button space="roomy" label={`Paused until ${time(until)}. Start again`} onPress={() => set(undefined)} />
  ) : (
    <Button space="roomy" icon={MicOff} label="Pause for 1 hour" onPress={pause} />
  );
}

const flip = <V,>(list: V[], v: V) => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v]);
const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/** A phone has its own banner, and the table of a computer has the watch. */
const phoneColumns: { part: Part; name: string }[] = [
  { part: "phone", name: "banner" },
  { part: "sound", name: "sound" },
  { part: "badge", name: "badge" },
];

/** The table "What tells you, and how". */
function Ways(props: {
  value: NotificationSettings;
  onChange: (ways: NotificationSettings["ways"]) => void;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const { value: n } = props;
  const columns = phone ? phoneColumns : parts.map((part) => ({ part, name: part }));
  const named = phone ? ({ flex: 1, minWidth: 0 } as const) : ({ width: "38%" } as const);
  const cell = {
    width: phone ? 44 : "12.4%",
    alignItems: "center",
    justifyContent: "center",
  } as const;
  const row = { flexDirection: "row", gap: phone ? 10 : 0, paddingRight: phone ? 16 : 0 } as const;
  const change = (id: string, part: Part) => {
    const now = Object.fromEntries(parts.map((p) => [p, uses(n, id, p)]));
    props.onChange({ ...n.ways, [id]: create(NotifyWaySchema, { ...now, [part]: !now[part] }) });
  };
  return (
    <Card>
      <View style={{ ...row, paddingVertical: 10, backgroundColor: t.panel }}>
        <T size={13} muted style={{ ...named, paddingLeft: phone ? 16 : 12 }}>
          When
        </T>
        {columns.map(({ name }) => (
          <View key={name} style={cell}>
            <T size={13} muted>
              {capital(name)}
            </T>
          </View>
        ))}
      </View>
      {events.map((e) => (
        <View key={e.id} style={{ ...row, alignItems: "center", minHeight: phone ? 64 : 52 }}>
          <View style={{ ...named, paddingLeft: 16, paddingVertical: 6 }}>
            <T weight="medium">{e.title}</T>
          </View>
          {columns.map(({ part, name }) => (
            <Tap
              key={name}
              role="checkbox"
              label={`${e.title}: ${name}`}
              kind="bare"
              aria-checked={uses(n, e.id, part)}
              onPress={() => change(e.id, part)}
              style={{ ...cell, minHeight: 44 }}
            >
              <CheckBox inTable on={uses(n, e.id, part)} />
            </Tap>
          ))}
        </View>
      ))}
    </Card>
  );
}

const wordTitle = (r: WordRule) => r.words.join(", ");

function wordText(r: WordRule, networks: Network[]) {
  const where = r.networks.map((id) => networks.find((n) => n.id === id)?.label ?? id).join(", ");
  const until = r.until && `until ${lastDay(r.until)}`;
  return [where ? `In ${where}` : until ? "From anyone" : "In every network", until]
    .filter(Boolean)
    .join(", ");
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
    setUntil(n > 0 ? timestampFromDate(endOfDay(n - 1)) : n < 0 ? rule?.until : undefined);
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
              space="roomy"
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
              ...(rule?.until ? [{ label: `Until ${lastDay(rule.until)}`, value: -1 }] : []),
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

/** The VIPs, and when they can tell the user. */
function Vips(props: { chats: Chat[]; inQuiet: boolean; onInQuiet: (on: boolean) => void }) {
  const { run, error } = useAction();
  const others = props.chats.filter((c) => c.target.case === "personId" && !isVip(c));
  const change = (c: Chat, vip: boolean) => void run(() => changeChat(c, { vip }));
  return (
    <Section title="VIPs" note="Tutti always tells you when they write, also in a team.">
      <ErrorText text={error} />
      <Card>
        {props.chats.filter(isVip).map((c) => (
          <OptionRow key={chatKey(c)} title={c.title} left={<VipMark size={16} />}>
            <Button kind="quiet" label="Remove" hint={`Remove ${c.title}`} onPress={() => change(c, false)} />
          </OptionRow>
        ))}
        <View style={{ paddingVertical: 8, paddingHorizontal: 16 }}>
          <Select
            wide
            label="Add a VIP"
            text="Add a person"
            value={undefined}
            options={others.map((c) => ({ key: chatKey(c), label: c.title, value: c }))}
            onChange={(c) => c && change(c, true)}
          />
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

const { DRAFT, REPLY, ARCHIVE, READ, MUTE_HOUR, ONLY_NAMED } = BannerButton;
const buttonSets: Choice<BannerButton[]>[] = [
  { label: "Draft, Archive", value: [DRAFT, ARCHIVE] },
  { label: "Reply, Archive", value: [REPLY, ARCHIVE] },
  { label: "Mute 1 hour, Only when named", value: [MUTE_HOUR, ONLY_NAMED] },
  { label: "None", value: [] },
  { label: "Draft, Read", value: [DRAFT, READ], old: true },
  { label: "Read, Archive", value: [READ, ARCHIVE], old: true },
  { label: "Draft", value: [DRAFT], old: true },
  { label: "Archive", value: [ARCHIVE], old: true },
  { label: "Read", value: [READ], old: true },
];

/** An iPhone gives notifications only to an app of the home screen. */
const isIPhonePage = () =>
  typeof navigator !== "undefined" && /iphone|ipad/i.test(navigator.userAgent) && notifyState() === "none";

const stopsNote =
  "Android stops Tutti after some time in the background, and then nothing arrives. To get the notifications at all times, open Tutti in Chrome and permit its notifications.";

/** In one line: "Messages, mentions, threads, and 4 more". */
function shortList(labels: string[]): string {
  const [first = "", ...rest] = labels;
  const all = [first, ...rest.map((x) => x.toLowerCase())];
  return all.length > 4 ? `${all.slice(0, 3).join(", ")}, and ${all.length - 3} more` : all.join(", ");
}

/** The page "Notifications". */
export function NotifyPage(
  props: Common & { chats: Chat[]; networks: Network[]; error: string; onSpaces: () => void },
) {
  const { settings: s, chats, networks } = props;
  const n = notifications(s);
  const [permission, setPermission] = useState(notifyState());
  const [sheet, setSheet] = useState<"activity" | { word: number }>();
  const set = (change: Partial<NotificationSettings>) =>
    props.set((now) => ({ notifications: { ...notifications(now), ...change } as NotificationSettings }));
  const reach = useReach();
  const { spaces } = useSpaces();
  const shown = shortList(kindNames.filter((k) => !s.activityHidden.includes(k.kind)).map((k) => k.label));
  const saveWord = (at: number, rule?: WordRule) =>
    set({
      wordRules: rule
        ? at < n.wordRules.length
          ? n.wordRules.map((r, i) => (i === at ? rule : r))
          : [...n.wordRules, rule]
        : n.wordRules.filter((_, i) => i !== at),
    });
  const close = () => setSheet(undefined);
  const now = summaryTimes(n);
  const times = summaries.some((x) => timesText(x) === timesText(now)) ? summaries : [...summaries, now];
  const buttons = buttonsOf(n);
  const work = networks.filter((x) => x.work).map((x) => x.label);
  const phone = useWindowDimensions().width < 600;
  const stops = shell() && !canPush();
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
                  space="roomy"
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
        <Section
          title={phone ? "What tells you" : "What tells you, and how"}
          note={stops ? stopsNote : undefined}
        >
          <Ways value={n} onChange={(ways) => set({ ways })} />
        </Section>
      </View>
      <Column width={400}>
        <Vips chats={chats} inQuiet={!n.noVipInQuiet} onInQuiet={(on) => set({ noVipInQuiet: !on })} />
        <PushDevices permitted={permission === "granted"} />
        <Section title="Quiet hours">
          <Card>
            {spacesWithHours(spaces).map((x) => (
              <ListRow
                key={x.id}
                title={`Hours of ${x.name}`}
                subtitle={hasHours(x) ? `Outside them, ${x.name} sends no notifications` : "No hours yet"}
                opens
                onPress={props.onSpaces}
              />
            ))}
            <SwitchRow
              title={phone ? "Follow Do Not Disturb" : "Follow Do Not Disturb and Focus"}
              subtitle={phone ? "From this phone" : "From this device"}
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
            {!phone && (
              <SwitchRow
                title="Weekend, work networks"
                subtitle={names(work) || "Slack and Teams"}
                on={n.quietWorkWeekend}
                onChange={(quietWorkWeekend) => set({ quietWorkWeekend })}
              />
            )}
            <SwitchRow
              title="While your calendar says busy"
              on={n.quietWhenBusy}
              onChange={(quietWhenBusy) => set({ quietWhenBusy })}
            />
            {phone ? (
              <ListRow title="Who can still reach you" subtitle={reach.names} opens onPress={reach.change} />
            ) : (
              <OptionRow title="Who can still reach you" subtitle={reach.names}>
                <Button
                  space="roomy"
                  space="roomy"
                  kind="quiet"
                  label="Change"
                  hint="Change who can still reach you"
                  onPress={reach.change}
                />
              </OptionRow>
            )}
          </Card>
        </Section>
        {!phone && (
          <>
            <Section title="Bundles">
              <Card>
                <OptionRow title="Put quiet chats in one summary">
                  <Select
                    label="Put quiet chats in one summary"
                    value={timesText(now)}
                    onChange={(v) => {
                      const summaryMinutes = times.find((x) => timesText(x) === v) ?? [];
                      set({ summaryMinutes, noSummary: summaryMinutes.length === 0 });
                    }}
                    options={times.map((x) => ({ label: timesText(x), value: timesText(x) }))}
                  />
                </OptionRow>
                <OptionRow title="Written by">
                  <Select
                    label="Written by"
                    value={n.summaryByNames}
                    onChange={(summaryByNames) => set({ summaryByNames })}
                    options={[
                      { label: "The assistant", value: false },
                      { label: "A list of names", value: true },
                    ]}
                  />
                </OptionRow>
              </Card>
            </Section>
            <Section title="Activity">
              <Card>
                <OptionRow title="What it shows" subtitle={shown || "Nothing"}>
                  <Button
                    space="roomy"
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
          </>
        )}
      </Column>
      {!phone && (
        <Column width={400}>
          <Section title="Words that always tell you">
            <Card>
              {n.wordRules.map((r, i) => (
                <OptionRow
                  // Two rows can have the same words.
                  key={`${i}/${wordTitle(r)}`}
                  title={wordTitle(r)}
                  subtitle={wordText(r, networks)}
                >
                  <Button
                    space="roomy"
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
                  value={buttons.join()}
                  onChange={(v) => {
                    const buttons = buttonSets.find((x) => x.value.join() === v)?.value ?? [];
                    set({ buttons, noButtons: buttons.length === 0 });
                  }}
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
      )}
      {reach.sheet}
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
