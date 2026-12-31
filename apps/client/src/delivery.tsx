import type { Timestamp } from "@bufbuild/protobuf/wkt";
import { type ReactNode, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { useLive } from "./api";
import {
  ChangeKind,
  DeliveryStatus,
  type Message,
  type Network,
  type Receipt,
} from "./gen/tutti/v1/tutti_pb";
import { Check, type Icon, More, ReadMark, Ticks } from "./icons";
import { useTheme } from "./theme";
import { dayTime } from "./time";
import { Button, Card, IconButton, Popover, Sheet, T, useAnchor } from "./ui";

/** How far a message is that left. */
type Step = "sent" | "received" | "read";

/** True when no person got the message. */
export const nobody = (m: Message) =>
  m.deliveries.length > 0 && m.deliveries.every((d) => d.status === DeliveryStatus.FAILED);

/** True while the message is still in Tutti. */
export const moves = (m: Message) =>
  m.held ||
  m.deliveries.some((d) => d.status === DeliveryStatus.QUEUED || d.status === DeliveryStatus.SENDING);

/** The step that each person reached. A message of a different app has no delivery, and its own times. */
export function stepOf(m: Message): Step | undefined {
  if (!m.fromMe || m.deleted || moves(m) || nobody(m)) return undefined;
  const sent = m.deliveries.filter((d) => d.status === DeliveryStatus.SENT);
  const copies = sent.length > 0 ? sent : [m];
  if (copies.every((c) => c.readAt)) return "read";
  return copies.every((c) => c.readAt || c.receivedAt) ? "received" : "sent";
}

/** What the step does not tell: the message did not leave yet, or not to each person. */
export function progress(m: Message): string {
  const { deliveries } = m;
  if (m.held || deliveries.some((d) => d.status === DeliveryStatus.SENDING)) return "sending";
  if (moves(m)) return "waiting";
  const sent = deliveries.filter((d) => d.status === DeliveryStatus.SENT).length;
  return sent > 0 && sent < deliveries.length ? `${sent} of ${deliveries.length} people` : "";
}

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

const marks: Record<Step, { label: string; icon: Icon }> = {
  sent: { label: "Sent", icon: Check },
  received: { label: "Received", icon: Ticks },
  read: { label: "Read", icon: FullMark },
};

/**
 * The line below a message. Its marks open the times of each step. With `many`
 * things, they are behind the dots.
 */
export function StatusLine(props: {
  message: Message;
  networks: Network[];
  things: Thing[];
  many: boolean;
  right: boolean;
  children: ReactNode;
}) {
  const { message: m, many, right } = props;
  const phone = useWindowDimensions().width < 600;
  const place = useAnchor();
  const [open, setOpen] = useState(false);
  const step = stepOf(m);
  const flip = () => {
    if (!open) place.open();
    setOpen(!open);
  };
  const close = () => setOpen(false);
  const steps = step && <Steps message={m} networks={props.networks} large={phone && many} />;
  const things = many && props.things.map((x) => <Line key={x.title} {...x} large={phone} onUndo={close} />);
  const width = 310;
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
        {step && (
          <View style={{ marginVertical: -6, marginHorizontal: -8 }}>
            <IconButton
              quiet
              size={32}
              icon={marks[step].icon}
              label={`${marks[step].label}. Show when`}
              expanded={open}
              onPress={flip}
            />
          </View>
        )}
        {many && (
          <View style={{ marginVertical: -6, marginHorizontal: -8 }}>
            <IconButton
              quiet
              size={32}
              icon={More}
              label="More about this message"
              expanded={open}
              onPress={flip}
            />
          </View>
        )}
      </View>
      {open && phone && !many && (
        <Card padded style={{ minWidth: 210, gap: 0, paddingVertical: 8, paddingHorizontal: 14 }}>
          {steps}
        </Card>
      )}
      {open && phone && many && (
        <Sheet title="This message" onClose={close}>
          <View>
            {steps}
            {steps && <Rule />}
            {things}
          </View>
        </Sheet>
      )}
      {open && !phone && place.anchor && (
        <Popover
          dialog
          label="This message"
          radius={16}
          width={width}
          anchor={right ? { ...place.anchor, x: place.anchor.x + place.anchor.width - width } : place.anchor}
          onClose={close}
        >
          <View style={{ paddingVertical: 2, paddingHorizontal: 8 }}>
            {steps}
            {things}
          </View>
        </Popover>
      )}
    </View>
  );
}

function Rule() {
  const t = useTheme();
  return <View style={{ height: 1, marginVertical: 4, marginHorizontal: 4, backgroundColor: t.line }} />;
}

/** One line of the details, for example "Read 10:04". A phone shows it large in a sheet. */
function Line(props: {
  title: string;
  value?: string;
  undo?: Thing["undo"];
  large?: boolean;
  onUndo?: () => void;
}) {
  const { large, undo } = props;
  return (
    <View
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 12,
        minHeight: large ? 48 : undo ? 36 : 28,
        paddingHorizontal: large ? 4 : 0,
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
        <View style={{ marginVertical: -6, marginRight: -12 }}>
          <Button
            kind="quiet"
            label={undo.label}
            onPress={() => {
              undo.run();
              props.onUndo?.();
            }}
          />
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
  const { data } = useLive(`receipts/${m.id}`, [ChangeKind.CHAT], (hub) =>
    hub.listReceipts({ messageId: m.id }),
  );
  // The network can tell that the group read the message, but not who.
  if (!data || data.receipts.length === 0) return <StepsOfOne {...props} />;
  const label = (id: string) => networks.find((n) => n.id === id)?.label ?? id;
  return data.receipts.map((r) => (
    <Line
      key={`${r.network}/${r.name}`}
      title={`${r.name}, ${label(r.network)}`}
      value={last(r)}
      large={large}
    />
  ));
}

function last(r: Receipt): string {
  if (r.status === DeliveryStatus.FAILED) return "Not sent";
  if (r.readAt) return `Read ${dayTime(r.readAt)}`;
  if (r.receivedAt) return `Received ${dayTime(r.receivedAt)}`;
  return r.status === DeliveryStatus.SENT ? `Sent ${dayTime(r.sentAt)}` : "Sending";
}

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
        network && <Line title={`${network.label} does not say when it is read`} large={large} />
      )}
    </>
  );
}
