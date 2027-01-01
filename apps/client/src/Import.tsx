import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useState } from "react";
import { type DimensionValue, ScrollView, useWindowDimensions, View } from "react-native";
import { useAction, useLive } from "./api";
import { sizeText } from "./files";
import { ChangeKind, ImportState, type NetworkImport, type Settings } from "./gen/tutti/v1/tutti_pb";
import { Next } from "./icons";
import { Button, Card, ErrorText, Header, Net, Progress, Row, Section, Segments, T, Tap } from "./kit";
import { numberText } from "./numbers";
import { changeSettings } from "./prefs";
import { withRule } from "./Rules";
import { sizes, spaces, useTheme } from "./theme";

const aMonth = { label: "1 month", value: 30 };
const threeMonths = { label: "3 months", value: 90 };
/** The period of a user who selects nothing. */
const aYear = { label: "1 year", value: 0 };
const everything = { label: "Everything", value: 100 * 365 };
/** How far back the old messages of a network go. The page of a network shows an old value only while it is selected. */
export const periods = [
  aMonth,
  { ...threeMonths, old: true },
  aYear,
  { label: "5 years", value: 5 * 365, old: true },
  everything,
];

/** The selected period of a network. An older version of Tutti saved a year as its days. */
export const periodOf = (s: Settings, network: string) => {
  const days = s.networkRules[network]?.importDays ?? aYear.value;
  return days === 365 ? aYear.value : days;
};

const isRunning = (n: NetworkImport) => n.state === ImportState.RUNNING;
const isPaused = (n: NetworkImport) => n.state === ImportState.PAUSED;
const isDone = (n: NetworkImport) => n.state === ImportState.DONE;
export const isComing = (imports: NetworkImport[]) => imports.some(isRunning);

/** The old messages of each network. While they arrive, each new message changes the numbers. */
export function useImports() {
  const [moves, setMoves] = useState(false);
  const { data } = useLive(
    "imports",
    moves ? [ChangeKind.ACCOUNT, ChangeKind.CHAT] : [ChangeKind.ACCOUNT],
    (hub) => hub.listImports({}),
  );
  const imports = data?.imports ?? [];
  if (moves !== isComing(imports)) setMoves(!moves);
  return { imports, bytes: data?.bytesAbout ?? 0n };
}

/** The bar is full only when the network is done, because it can still find more chats. */
const almost = 0.95;

/** From 0 to 1. A network does not tell how many first messages it has. */
const partOf = (n: NetworkImport) =>
  isDone(n) ? 1 : n.chats > 0 ? Math.min(n.chatsDone / n.chats, almost) : 0;

/** For example "8 minutes left", or "About 2 hours". */
function timeLeft(minutes: number): string {
  if (minutes < 60) return minutes === 1 ? "1 minute left" : `${minutes} minutes left`;
  const hours = Math.round(minutes / 60);
  if (hours < 48) return hours === 1 ? "About 1 hour" : `About ${hours} hours`;
  return `About ${Math.round(hours / 24)} days`;
}

function stateText(n: NetworkImport): string {
  if (isDone(n)) return "All here";
  if (isPaused(n)) return "Paused";
  if (!isRunning(n)) return "Waits";
  if (n.minutesLeft > 0) return timeLeft(n.minutesLeft);
  return n.chats > 0 ? `${n.chatsDone} of ${n.chats} chats` : "Coming in";
}

/** Why the old messages of a network need time. */
const reasons: Record<string, string> = {
  whatsapp: "Your phone sends them. Keep it online.",
  sms: "Your phone sends them. Keep it online.",
  slack: "Slack allows a few messages a minute.",
};

function detailOf(n: NetworkImport): string {
  if (n.state === ImportState.WAITING) return `Starts when ${n.label} is connected.`;
  const reason = isRunning(n) && reasons[n.network];
  if (reason) return reason;
  if (!n.oldest) return "No messages yet";
  if (n.messagesAbout > n.messages)
    return `${numberText(n.messages)} of about ${numberText(n.messagesAbout)}`;
  const count = n.messages === 1 ? "1 message" : `${numberText(n.messages)} messages`;
  return `${count}, back to ${timestampDate(n.oldest).getFullYear()}`;
}

/** The page "Old messages": what each network gave, how far back Tutti reads, and the pause. */
export function ImportPage(props: {
  imports: NetworkImport[];
  /** About how much space all of them need on the server. 0 while nobody knows it. */
  bytes: bigint;
  settings: Settings;
  onBack?: () => void;
}) {
  const { imports, settings } = props;
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const size = phone ? 22 : 28;
  const { run, error } = useAction();
  const set = (change: Parameters<typeof changeSettings>[0]) => void run(() => changeSettings(change));
  const chosen = new Set(imports.map((n) => periodOf(settings, n.network)));
  const setPeriod = (importDays: number) =>
    set((now) => {
      let next = now;
      for (const n of imports) next = { ...next, ...withRule(next, n.network, { importDays }) };
      return { networkRules: next.networkRules };
    });
  const canPause = imports.some((n) => !isDone(n)) && [...chosen].some((days) => days !== aMonth.value);
  return (
    <View style={{ flex: 1 }}>
      {props.onBack && <Header title="Old messages" onBack={props.onBack} />}
      <ScrollView
        style={{ flex: 1 }}
        contentContainerStyle={
          phone ? { padding: spaces.side } : { paddingVertical: 64, paddingHorizontal: spaces.page }
        }
      >
        <View style={{ width: "100%", maxWidth: 620, alignSelf: "center", gap: phone ? 24 : 28 }}>
          <View style={{ gap: 6 }}>
            <T bold size={size} heading style={{ lineHeight: Math.round(size * t.scale * 1.45) }}>
              {titleOf(imports)}
            </T>
            <T size={16} muted>
              {imports.every(isDone)
                ? "Select a longer time to get more of them."
                : "The newest ones come first. You can read and write now, and close Tutti: your server goes on."}
            </T>
          </View>
          <Card>
            {imports.map((n) => (
              <ImportRow key={n.network} network={n} />
            ))}
          </Card>
          <Section title="How far back">
            <View role="group" aria-label="How far back">
              <Segments
                fill
                options={[threeMonths, aYear, everything]}
                value={chosen.size === 1 ? [...chosen][0] : undefined}
                onChange={setPeriod}
              />
            </View>
            <T size={sizes.text.second} muted>
              {props.bytes > 0n
                ? `About ${sizeText(props.bytes)} on your server.`
                : "Tutti gets a file when you open it, so old messages need little space on your server."}
            </T>
          </Section>
          {(canPause || settings.pauseImport) && (
            <Row>
              <Button
                label={settings.pauseImport ? "Go on" : "Pause"}
                onPress={() => set((now) => ({ pauseImport: !now.pauseImport }))}
              />
            </Row>
          )}
          <ErrorText text={error} />
        </View>
      </ScrollView>
    </View>
  );
}

function titleOf(imports: NetworkImport[]): string {
  if (imports.every(isDone)) return "Your old messages are here";
  if (imports.some(isPaused)) return "Your old messages are paused";
  return "Your old messages are coming in";
}

function ImportRow(props: { network: NetworkImport }) {
  const { network: n } = props;
  return (
    <View
      role="region"
      aria-label={n.label}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: spaces.near,
        paddingVertical: 12,
        paddingHorizontal: spaces.side,
      }}
    >
      <Net network={n.network} />
      <View style={{ flex: 1, minWidth: 0, gap: 6 }}>
        <View style={{ flexDirection: "row", justifyContent: "space-between", gap: 12 }}>
          <T weight="medium">{n.label}</T>
          <T size={sizes.text.second} muted>
            {stateText(n)}
          </T>
        </View>
        <Progress label={n.label} value={partOf(n)} />
        <T size={sizes.text.second} muted>
          {detailOf(n)}
        </T>
      </View>
    </View>
  );
}

/** On top of the chat list while old messages arrive. It opens their page. */
export function ImportCard(props: { imports: NetworkImport[]; onPress: () => void }) {
  const t = useTheme();
  const { imports } = props;
  const done = imports.filter(isDone).length;
  const title = isComing(imports) ? "Old messages are coming in" : "Old messages are paused";
  const all = imports.length;
  return (
    <View style={{ paddingHorizontal: 16, paddingBottom: 10 }}>
      <Tap
        kind="tile"
        corner="bar"
        label={title}
        onPress={props.onPress}
        style={{ gap: 8, paddingVertical: 10, paddingHorizontal: 14 }}
      >
        <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
          <T bold style={{ flex: 1 }}>
            {title}
          </T>
          <Next size={16} color={t.ink} />
        </View>
        <Progress onSoft label={title} value={imports.reduce((sum, n) => sum + partOf(n), 0) / all} />
        <T size={sizes.text.second} muted>
          {`${done} of ${all} ${all === 1 ? "network" : "networks"} ${all === 1 || done === 1 ? "is" : "are"} done. You can write now.`}
        </T>
      </Tap>
    </View>
  );
}

export const hasImportCard = (imports: NetworkImport[]) => imports.some((n) => isRunning(n) || isPaused(n));

/** The width of the name and of the message in each gray row. */
const grayRows: [DimensionValue, DimensionValue][] = [
  ["44%", "72%"],
  ["58%", "86%"],
  ["38%", "66%"],
  ["52%", "80%"],
  ["47%", "75%"],
];

/** The places of the chats that did not arrive yet. */
export function ComingChats() {
  const t = useTheme();
  const line = (width: DimensionValue, backgroundColor: string) => (
    <View style={{ width, height: 11, borderRadius: 6, backgroundColor }} />
  );
  return (
    <View>
      <View style={{ minHeight: 36, paddingHorizontal: 12, justifyContent: "center" }}>
        <T size={sizes.text.small} weight="medium" muted>
          More chats are coming in
        </T>
      </View>
      <View aria-hidden style={{ gap: 2 }}>
        {grayRows.map(([name, message]) => (
          <View
            key={name as string}
            style={{
              flexDirection: "row",
              alignItems: "center",
              gap: 12,
              minHeight: 66,
              paddingHorizontal: 12,
            }}
          >
            <View
              style={{
                width: sizes.avatar.chat,
                height: sizes.avatar.chat,
                borderRadius: sizes.avatar.chat / 2,
                backgroundColor: t.tile,
              }}
            />
            <View style={{ flex: 1, gap: 9 }}>
              {line(name, t.tile)}
              {line(message, t.soft)}
            </View>
          </View>
        ))}
      </View>
    </View>
  );
}
