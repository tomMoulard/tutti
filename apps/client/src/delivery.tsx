import type { Timestamp } from "@bufbuild/protobuf/wkt";
import type { ReactNode } from "react";
import { useWindowDimensions, View } from "react-native";
import { useLive } from "./api";
import {
  ChangeKind,
  type Delivery,
  DeliveryStatus,
  type Message,
  type Network,
  type Receipt,
} from "./gen/tutti/v1/tutti_pb";
import { type Icon, LineDots, ReadMark, Tick, Ticks } from "./icons";
import { Button, Card, ErrorText, IconButton, Popover, Sheet, T, useAnchor } from "./kit";
import { useTheme } from "./theme";
import { dayTime, time } from "./time";

/** How far a message is that left. */
type Step = "sent" | "received" | "read";

/** True when no person got the message. */
export const nobody = (m: Message) =>
  m.deliveries.length > 0 && m.deliveries.every((d) => d.status === DeliveryStatus.FAILED);

/** What did not leave, without what still waits. */
export const failedOf = (m: Message) =>
  m.deleted ? [] : m.deliveries.filter((d) => d.status === DeliveryStatus.FAILED && !d.waitsSince);

/** A message that one person of a team did not get. */
export type MissedMessage = { message: Message; delivery: Delivery };

/**
 * The last message that each person of a team missed, while other people got it.
 * It is old news when a later message reached the person.
 */
export function missedOf(messages: Message[]): MissedMessage[] {
  const told = new Set<string>();
  return messages
    .filter((m) => m.teamId && !m.deleted && !moves(m))
    .toReversed()
    .flatMap((message) => {
      const news = message.deliveries.filter((d) => d.recipient && !told.has(`${d.network}/${d.recipient}`));
      for (const d of news) told.add(`${d.network}/${d.recipient}`);
      if (nobody(message)) return [];
      const failed = failedOf(message);
      return news.filter((d) => failed.includes(d)).map((delivery) => ({ message, delivery }));
    })
    .toReversed();
}

/** What waits: for its network, for the next try, or for the user after a long wait. */
export const waitsFor = (m: Message) =>
  m.deliveries.filter(
    (d) => d.waitsSince && (d.status === DeliveryStatus.QUEUED || d.status === DeliveryStatus.FAILED),
  );

export const waitsText = "Waits for a connection";

/** Why a message is still in Tutti. Empty when it leaves now. */
export function waitWords(m: Message): string {
  const next = waitsFor(m).find((d) => d.nextTryAt);
  if (next) return `Not sent yet. Tries again at ${time(next.nextTryAt)}`;
  return waitsFor(m).length > 0 ? waitsText : "";
}

/** True while the message is still in Tutti. */
export const moves = (m: Message) =>
  m.held ||
  m.deliveries.some((d) => d.status === DeliveryStatus.QUEUED || d.status === DeliveryStatus.SENDING);

/**
 * The step that each person reached. One that a person missed has none.
 * A message of a different app has no delivery, and its own times. A private answer to an email
 * tells who got it instead.
 */
export function stepOf(m: Message): Step | undefined {
  if (!m.fromMe || m.held || m.onlyPersonId) return undefined;
  if (m.deliveries.some((d) => d.status !== DeliveryStatus.SENT)) return undefined;
  const copies = m.deliveries.length > 0 ? m.deliveries : [m];
  if (copies.every((c) => c.readAt)) return "read";
  return copies.every((c) => c.readAt || c.receivedAt) ? "received" : "sent";
}

/** What the step does not tell: the message did not leave yet, or not to each person. */
export function progress(m: Message): string {
  const { deliveries } = m;
  if (m.held || deliveries.some((d) => d.status === DeliveryStatus.SENDING)) return "sending";
  if (moves(m)) return "waiting";
  const people = (some: Delivery[]) => some.reduce((n, d) => n + d.people, 0);
  const sent = people(deliveries.filter((d) => d.status === DeliveryStatus.SENT));
  const all = people(deliveries);
  return sent > 0 && sent < all ? `${sent} of ${all} people` : "";
}

/** What the user loses with the option for the read receipts. */
export const receiptsNote = "When this is off, some networks also hide what other people read.";

/** What happened to a message, and the way back. `word` tells it beside the time. */
export type Thing = {
  word?: string;
  title: string;
  value: string;
  undo?: { label: string; run: () => void };
};

const FullMark: Icon = (props) => {
  const t = useTheme();
  return <ReadMark {...props} color={t.ink} on={t.surface} />;
};

/** A mark is as small as the time beside it, and its line is stronger. */
const beside =
  (Mark: Icon): Icon =>
  (props) => <Mark {...props} size={16} strokeWidth={1.8} />;

const SmallDots = beside(LineDots);

const marks: Record<Step, { label: string; icon: Icon }> = {
  sent: { label: "Sent", icon: beside(Tick) },
  received: { label: "Received", icon: beside(Ticks) },
  read: { label: "Read", icon: beside(FullMark) },
};

/**
 * The line below a message. Its marks open the times of each step. With `many`
 * things, they are behind the dots.
 */
export function StatusLine(props: {
  message: Message;
  networks: Network[];
  /** Without this, no mark tells how far the message is. */
  step?: Step;
  things: Thing[];
  many: boolean;
  right: boolean;
  /** The details are on the screen. */
  open: boolean;
  /** Why the last change did not work. */
  error?: string;
  onOpen: (open: boolean) => void;
  children: ReactNode;
}) {
  const { message: m, step, many, right, open, onOpen } = props;
  const phone = useWindowDimensions().width < 600;
  const place = useAnchor();
  const flip = () => {
    if (!open) place.open();
    onOpen(!open);
  };
  const steps = step && <Steps message={m} networks={props.networks} large={phone && many} />;
  const things = many && props.things.map((x) => <Line key={x.title} {...x} large={phone} />);
  return (
    <View style={{ maxWidth: "100%", gap: 5, alignItems: right ? "flex-end" : "flex-start" }}>
      <View
        ref={place.ref}
        style={{
          flexDirection: "row",
          flexWrap: "wrap",
          columnGap: 8,
          justifyContent: right ? "flex-end" : "flex-start",
          paddingHorizontal: 4,
          maxWidth: "100%",
        }}
      >
        {props.children}
        {step && many && <StepMark step={step} />}
        {step && !many && (
          <LineButton
            icon={marks[step].icon}
            label={`${marks[step].label}. Show when`}
            open={open}
            onPress={flip}
          />
        )}
        {many && (
          <LineButton
            icon={SmallDots}
            after={Boolean(step)}
            label="More about this message"
            open={open}
            onPress={flip}
          />
        )}
      </View>
      {open && (
        <Details phone={phone} many={many} right={right} anchor={place.anchor} onClose={() => onOpen(false)}>
          {steps}
          {phone && steps && things && <Rule />}
          {things}
          <ErrorText text={props.error} />
        </Details>
      )}
    </View>
  );
}

/** The mark near the time. The dots beside it open the times. */
function StepMark(props: { step: Step }) {
  const { label, icon: Mark } = marks[props.step];
  return (
    <View role="img" aria-label={label} style={{ marginLeft: -3, justifyContent: "center" }}>
      <Mark color={useTheme().muted} />
    </View>
  );
}

/** A button that does not make the line higher. */
function LineButton(props: {
  icon: Icon;
  label: string;
  /** It is after the mark of a step. */
  after?: boolean;
  open: boolean;
  onPress: () => void;
}) {
  return (
    // The mark is 5 from the time, and it ends where the line ends.
    <View style={{ marginVertical: -6, marginLeft: props.after ? -6 : -11, marginRight: -8 }}>
      <IconButton
        quiet
        size={32}
        icon={props.icon}
        label={props.label}
        expanded={props.open}
        onPress={props.onPress}
      />
    </View>
  );
}

/** The place of the details: beside the line, or on a phone below it, and in a sheet when they are many. */
function Details(props: {
  phone: boolean;
  many: boolean;
  right: boolean;
  anchor: ReturnType<typeof useAnchor>["anchor"];
  onClose: () => void;
  children: ReactNode;
}) {
  const { anchor, onClose, children } = props;
  if (props.phone && props.many)
    return (
      <Sheet bare="list" title="This message" onClose={onClose}>
        <View>{children}</View>
      </Sheet>
    );
  if (props.phone)
    return (
      <Card padded style={{ minWidth: 210, gap: 0, paddingVertical: 8, paddingHorizontal: 14 }}>
        {children}
      </Card>
    );
  if (!anchor) return null;
  return (
    <Popover
      dialog
      label="This message"
      radius={16}
      minWidth={250}
      gap={4}
      end={props.right}
      anchor={anchor}
      onClose={onClose}
    >
      <View style={{ paddingVertical: 2, paddingHorizontal: 8 }}>{children}</View>
    </Popover>
  );
}

function Rule() {
  const t = useTheme();
  return <View style={{ height: 1, marginVertical: 4, marginHorizontal: 6, backgroundColor: t.line }} />;
}

/** One line of the details, for example "Read 10:04". A phone shows it large in a sheet. */
function Line(props: { title: string; value?: string; undo?: Thing["undo"]; large?: boolean }) {
  const { large, undo } = props;
  return (
    <View
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 12,
        minHeight: large ? 48 : undo ? 36 : 28,
        paddingHorizontal: large ? 6 : 0,
      }}
    >
      <T size={large ? 15 : 14} weight={large ? "medium" : undefined} style={{ flex: 1 }}>
        {props.title}
      </T>
      {props.value && (
        <T size={large ? 15 : 14} muted>
          {props.value}
        </T>
      )}
      {undo && (
        <View style={{ marginVertical: -6, marginRight: -8 }}>
          <Button kind="quiet" space="tight" label={undo.label} onPress={undo.run} />
        </View>
      )}
    </View>
  );
}

type StepsProps = { message: Message; networks: Network[]; large: boolean };

const Steps = (props: StepsProps) =>
  props.message.teamId ? <StepOfEach {...props} /> : <StepsOfOne {...props} />;

/** The last step of each person in a team. */
function StepOfEach(props: StepsProps) {
  const { message: m, networks, large } = props;
  const { data, error } = useLive(`receipts/${m.id}`, [ChangeKind.CHAT], (hub) =>
    hub.listReceipts({ messageId: m.id }),
  );
  if (!data) return <ErrorText text={error} />;
  // The network can tell that the group read the message, but not who.
  if (data.receipts.length === 0) return <StepsOfOne {...props} />;
  const label = (id: string) => networks.find((n) => n.id === id)?.label ?? id;
  const silent = networks.filter(
    (n) => !n.tellsRead && data.receipts.some((r) => r.network === n.id && !r.readAt),
  );
  return (
    <>
      {data.receipts.map((r) => (
        <Line key={r.identityId} title={`${r.name}, ${label(r.network)}`} value={last(r)} large={large} />
      ))}
      {silent.map((n) => (
        <Silent key={n.id} network={n} large={large} />
      ))}
    </>
  );
}

function last(r: Receipt): string {
  if (r.readAt) return `Read ${dayTime(r.readAt)}`;
  if (r.receivedAt) return `Received ${dayTime(r.receivedAt)}`;
  return `Sent ${dayTime(r.sentAt)}`;
}

/** Why the mark stops before "read". */
const Silent = (props: { network: Network; large: boolean }) => (
  <Line title={`${props.network.label} does not say when it is read`} large={props.large} />
);

/** The time of each step for one person. Tutti tells what the network does not say. */
function StepsOfOne(props: StepsProps) {
  const { message: m, large } = props;
  const delivery = m.deliveries.find((d) => d.status === DeliveryStatus.SENT);
  const { receivedAt, readAt } = delivery ?? m;
  const network = props.networks.find((n) => n.id === (delivery?.network ?? m.network));
  const when = (at?: Timestamp) => (at ? dayTime(at) : "Not yet");
  return (
    <>
      <Line title="Sent" value={dayTime(delivery?.sentAt ?? m.sentAt)} large={large} />
      {(receivedAt || (network?.tellsReceived && !readAt)) && (
        <Line title="Received" value={when(receivedAt)} large={large} />
      )}
      {readAt || network?.tellsRead ? (
        <Line title="Read" value={when(readAt)} large={large} />
      ) : (
        network && <Silent network={network} large={large} />
      )}
    </>
  );
}
