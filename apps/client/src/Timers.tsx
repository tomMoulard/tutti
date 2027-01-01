import { create } from "@bufbuild/protobuf";
import { timestampMs } from "@bufbuild/protobuf/wkt";
import { useEffect, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { api, inOrder, useAction } from "./api";
import {
  type Chat,
  ChatOptionsSchema,
  type ChatTimer,
  type Message,
  type Network,
} from "./gen/tutti/v1/tutti_pb";
import { Clock } from "./icons";
import { Button, ChoiceRows, ErrorText, InfoBox, Net, Row, Section, Segments, Sheet, T, Tap } from "./kit";
import { accountName, readTarget } from "./targets";
import { spaces, useTheme } from "./theme";

// The messages that delete themselves: the network gives the time, and Tutti
// deletes its copy at the end, or keeps it when the user wants that.

const day = 86400;
const units: [number, string][] = [
  [7 * day, "week"],
  [day, "day"],
  [3600, "hour"],
  [60, "minute"],
  [1, "second"],
];

/** "1 day", "90 days", "4 weeks", or "2 days and 12 hours". */
export function timerText(seconds: number): string {
  const rest = seconds % day;
  if (seconds > day && rest > 0) return `${timerText(seconds - rest)} and ${timerText(rest)}`;
  const [size, name] = units.find(([n]) => seconds >= n && seconds % n === 0) ?? [1, "second"];
  const count = seconds / size;
  return `${count} ${name}${count === 1 ? "" : "s"}`;
}

/** The part of the time that is left: "6 d", "23 h", "5 min", or "40 s". */
export function leftText(ms: number): string {
  const s = Math.max(1, Math.ceil(ms / 1000));
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.floor(s / 60)} min`;
  return s < 48 * 3600 ? `${Math.floor(s / 3600)} h` : `${Math.floor(s / 86400)} d`;
}

const endOf = (m: Message) => (m.expiresAt ? timestampMs(m.expiresAt) : undefined);
/** True when the time of a message is over. The hub deletes it a moment later. */
export const isOver = (m: Message, now = Date.now()) => (endOf(m) ?? Number.POSITIVE_INFINITY) <= now;

// A longer wait does not fit in a timer of the browser.
const longest = 2 ** 31 - 1;

/** Tells if the time of a message is over, and draws again at that moment. */
export function useOver(m: Message): boolean {
  const [, draw] = useState(0);
  const end = endOf(m);
  useEffect(() => {
    const left = end === undefined ? 0 : end - Date.now();
    if (left <= 0) return;
    const timer = setTimeout(() => draw((n) => n + 1), Math.min(left + 20, longest));
    return () => clearTimeout(timer);
  }, [end]);
  return isOver(m);
}

/** The clock below a message, with the time that is left. */
export function TimeLeft(props: { message: Message; networks: Network[] }) {
  const t = useTheme();
  const { message: m } = props;
  const [, draw] = useState(0);
  const left = (endOf(m) ?? 0) - Date.now();
  const last = left < 60_000;
  const fresh = m.timerSeconds * 1000 - left < 60_000;
  useEffect(() => {
    const timer = setInterval(() => draw((n) => n + 1), last ? 1000 : 20_000);
    return () => clearInterval(timer);
  }, [last]);
  const network = m.network || m.deliveries[0]?.network;
  const label = props.networks.find((n) => n.id === network)?.label;
  return (
    <View style={{ flexDirection: "row", alignItems: "center", gap: 4 }}>
      <Clock size={14} color={t.muted} />
      <T size={13} bold={last} muted={!last}>
        {fresh && !last ? timerText(m.timerSeconds) : leftText(left)} left
        {m.keepsCopy && label ? ` on ${label}` : ""}
      </T>
    </View>
  );
}

type Place = { timers: ChatTimer[]; networks: Network[]; chat?: Chat };

/** True when Tutti keeps its copy of the timed messages of a network of this chat. */
const keeps = (x: ChatTimer, chat?: Chat) => chat?.options?.keepTimed ?? x.keepsBySettings;

/** Two conversations can be on one network, so then the account has its name too. */
function nameOf(x: ChatTimer, { timers, networks }: Place): string {
  const n = networks.find((y) => y.id === x.network);
  const label = n?.label ?? x.network;
  const twice = timers.filter((y) => y.network === x.network).length > 1;
  return [label, twice && accountName(n, x.accountId)].filter(Boolean).join(", ");
}

const list = (names: string[]) =>
  names.length < 2 ? names.join("") : `${names.slice(0, -1).join(", ")} and ${names.at(-1)}`;

/** "Signal and Telegram: 1 day", or "Signal: 1 hour. Telegram: 1 day". */
function summary(place: Place): string {
  const timed = place.timers.filter((x) => x.seconds > 0);
  return [...new Set(timed.map((x) => x.seconds))]
    .map((s) => {
      const names = new Set(timed.filter((x) => x.seconds === s).map((x) => nameOf(x, place)));
      return `${list([...names])}: ${timerText(s)}`;
    })
    .join(". ");
}

/** What the composer tells about the timer of a target. */
export function timerOf(place: Place, target: string, to: string): string | undefined {
  if (!place.timers.some((x) => x.seconds > 0)) return undefined;
  const { network, accountId } = readTarget(target);
  if (!network) return undefined;
  const x = place.timers.find((y) => y.network === network && (!accountId || y.accountId === accountId));
  if (!x?.seconds) return "Does not delete itself";
  return `Deletes ${keeps(x, place.chat) ? `for ${to} ` : ""}after ${timerText(x.seconds)}`;
}

/** Below the name of a chat with a timer. It opens the options. */
export function TimerBar(props: Place & { to: string; onOpen: () => void }) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const timed = props.timers.filter((x) => x.seconds > 0);
  if (timed.length === 0) return null;
  const kept = timed.every((x) => keeps(x, props.chat));
  const title = kept ? "Tutti keeps the messages that delete themselves" : "Some messages delete themselves";
  const text = summary(props) + (kept ? `. ${props.to} is not told` : "");
  return (
    // It covers the line below the name of the chat.
    <View style={{ marginTop: -1, borderBottomWidth: 1, borderColor: t.line, backgroundColor: t.panel }}>
      <Tap
        kind="list"
        label={`${title}. ${text}. Options`}
        onPress={props.onOpen}
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: 12,
          minHeight: 52,
          paddingHorizontal: phone ? spaces.side : spaces.page,
          paddingVertical: 6,
        }}
      >
        <Clock size={20} color={t.ink} />
        <View style={{ flex: 1, minWidth: 0 }}>
          <T size={14} weight="medium" lines={2}>
            {title}
          </T>
          <T size={13} muted lines={1}>
            {text}
          </T>
        </View>
        <T size={14} weight="medium" style={{ textDecorationLine: "underline" }}>
          Options
        </T>
      </Tap>
    </View>
  );
}

/** The timers of a chat, and what Tutti does with its own copy. */
export function TimerSheet(
  props: Place & {
    /** The name of the person, or "The group". */
    to: string;
    personId?: string;
    teamId?: string;
    onDone: () => void;
    onClose: () => void;
  },
) {
  const { chat, timers } = props;
  const { run, error, busy } = useAction();
  // The timers do not wait for this one.
  const copy = useAction();
  // Show the choice immediately. The chat loads again a moment later.
  const [keep, setKeep] = useState(chat?.options?.keepTimed);
  const bySettings = timers.length > 0 && timers.every((x) => x.keepsBySettings);
  const change = (keepTimed?: boolean) => {
    if (!chat) return;
    const before = keep;
    setKeep(keepTimed);
    const target = chat.target as { case: "personId"; value: string };
    void copy
      .run(() =>
        inOrder(() =>
          api.setChatOptions({
            target,
            options: { ...(chat.options ?? create(ChatOptionsSchema)), keepTimed },
          }),
        ),
      )
      .then((ok) => !ok && setKeep(before));
  };
  const timed = timers.filter((x) => x.seconds > 0);
  const names = list([...new Set((timed.length > 0 ? timed : timers).map((x) => nameOf(x, props)))]);
  const many = new Set((timed.length > 0 ? timed : timers).map((x) => x.network)).size > 1;
  const choices = [
    {
      title: "Does as in settings",
      text: `Now: ${bySettings ? "keeps" : "deletes"} its copy`,
      value: undefined,
    },
    { title: "Deletes its copy", text: "The message goes everywhere", value: false },
    { title: "Keeps its copy", text: "The message stays here, and only here", value: true },
  ];
  return (
    <Sheet title="Messages that delete themselves" width={480} onClose={props.onClose}>
      {timers.map((x) => {
        const name = nameOf(x, props);
        if (x.choices.length === 0)
          return (
            <Row key={x.network + x.accountId + x.teamId}>
              <Net network={x.network} />
              <T bold style={{ flex: 1 }}>
                {name}
              </T>
              <T size={14} muted>
                {x.seconds > 0 ? timerText(x.seconds) : "Off"}, set in {name}
              </T>
            </Row>
          );
        const all = [...new Set([0, ...x.choices, x.seconds])].toSorted((a, b) => a - b);
        return (
          <Section
            near
            key={x.network + x.accountId + x.teamId}
            title={`Timer on ${name}`}
            network={x.network}
          >
            <View role="group" aria-label={`Timer on ${name}`} aria-busy={busy}>
              <Segments
                fill
                value={x.seconds}
                options={all.map((s) => ({ value: s, label: s === 0 ? "Off" : timerText(s) }))}
                onChange={(seconds) => {
                  if (busy || seconds === x.seconds) return;
                  const of = x.teamId ? { teamId: x.teamId } : { personId: props.personId };
                  void run(() =>
                    api.setTimer({ ...of, network: x.network, accountId: x.accountId, seconds }),
                  ).then((ok) => ok && props.onDone());
                }}
              />
            </View>
            <T size={14} muted>
              For new messages. {props.to} sees this change.
            </T>
          </Section>
        );
      })}
      <ErrorText text={error || copy.error} />
      <Section near title="When the time is over, Tutti">
        <ChoiceRows label="When the time is over, Tutti" value={keep} options={choices} onChange={change} />
      </Section>
      {(keep ?? bySettings) && (
        <InfoBox
          text={`${props.to} expects these messages to go. ${names} ${many ? "do" : "does"} not tell ${props.personId ? props.to : "the group"} that you keep them. Messages that are already gone do not come back.`}
        />
      )}
      <Button wide kind="solid" label="Done" onPress={props.onClose} />
    </Sheet>
  );
}
