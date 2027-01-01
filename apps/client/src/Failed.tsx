import { View } from "react-native";
import { api, useAction } from "./api";
import { cardNotes } from "./cards";
import { summary } from "./change";
import { type MissedMessage, nobody } from "./delivery";
import type { Delivery, Message, Network } from "./gen/tutti/v1/tutti_pb";
import { FailOptions, type Run } from "./InPlace";
import { Button, Card, ErrorText, fullSentence, ListRow, Net, Row, T } from "./kit";
import { giveMyPosition } from "./live";
import { firstName } from "./names";
import { networkLabel } from "./Sender";
import { fileNotesWithTime, sendsLink } from "./targets";

type FailedProps = {
  message: Message;
  networks: Network[];
  /** The networks that can send the message in place of its own, the best one first. */
  others: Network[];
  run: Run;
};

/** A way to send a failed message. */
type Way = {
  label: string;
  network: string;
  /** Read by a screen reader in place of the label. */
  hint: string;
  /** What this way changes in the message. */
  note?: string;
  send: () => void;
};

/** What a different network makes of the message. */
const changesOn = (network: Network, m: Message) =>
  [
    m.attachments.length > 0 && fileNotesWithTime([network]),
    m.card && cardNotes([network], [m.card], { author: m.forwardedFrom !== "" }),
  ]
    .filter(Boolean)
    .join(" ");

/** The network of a failed message, when its files can leave as links there. */
const linkInstead = (m: Message, networks: Network[], id: string) =>
  m.teamId || m.attachments.length === 0
    ? undefined
    : networks.find((n) => n.id === id && n.canSendFiles && n.fileLinkDays > 0);

/** A second try does not help a file that is too large for the network. */
const isTooLarge = (problem: string) => /too (large|big)|\d MB\b/i.test(problem);

/** All the ways to send a message after a failure, the best one first. */
function waysOf(d: Delivery, { message: m, networks, others, run }: FailedProps): Way[] {
  const by = networkLabel(networks, d.network);
  const person = m.teamId && d.recipient;
  const resend = (network: string, asLink = false) =>
    void run(async () => {
      const { messageId } = await api.resendDelivery({ deliveryId: d.id, network, asLink });
      if (m.live) giveMyPosition(messageId);
    });
  const retry = {
    label: person ? `Retry for ${firstName(person)}` : "Retry",
    network: d.network,
    hint: person ? `Retry for ${person} by ${by}` : `Retry by ${by}`,
    send: () => void run(() => api.retryDelivery({ deliveryId: d.id })),
  };
  const byOthers = others.map((n) => {
    const label = m.attachments.length > 0 && sendsLink(n) ? "Send as a link" : "Send";
    return {
      label,
      network: n.id,
      hint: `${label} by ${n.label} instead`,
      note: changesOn(n, m),
      send: () => resend(n.id),
    };
  });
  const link = linkInstead(m, networks, d.network);
  if (!link) return [retry, ...byOthers];
  const asLink = {
    label: "Send as a link",
    network: d.network,
    hint: `Send as a link by ${by}`,
    note: `The link works for ${link.fileLinkDays} days.`,
    send: () => resend(d.network, true),
  };
  return isTooLarge(d.error) ? [asLink, ...byOthers, retry] : [retry, ...byOthers, asLink];
}

/** The ways that have a button. They fit on one line of a phone, and the menu of the message has the other ones. */
const buttons = 2;

/** Why a message did not leave, and the best ways to send it. */
export function Failed(
  props: FailedProps & {
    delivery: Delivery;
    /** The message is on the right side. */
    right: boolean;
  },
) {
  const { message: m, delivery: d, right } = props;
  const ways = waysOf(d, props).slice(0, buttons);
  const notes = ways.flatMap((w) => w.note || []).join(" ");
  const textAlign = right ? "right" : "left";
  // The line below the message tells how many people have it, so one quiet button is enough.
  const others = !nobody(m);
  return (
    <View style={{ alignItems: right ? "flex-end" : "flex-start", gap: 5 }}>
      {!others && (
        <View role="alert" style={{ paddingHorizontal: 4 }}>
          <T size={13} danger style={{ textAlign }}>
            {reasonOf(m, d)}
          </T>
        </View>
      )}
      <Row end={right}>
        {ways.map((w, i) => (
          <Button
            key={w.hint}
            space="roomy"
            kind={i === 0 && !others ? "solid" : "soft"}
            network={w.network}
            label={w.label}
            hint={others ? `${w.hint}. ${reasonOf(m, d)}` : w.hint}
            onPress={w.send}
          />
        ))}
      </Row>
      {notes !== "" && (
        <T size={13} muted style={{ textAlign }}>
          {notes}
        </T>
      )}
    </View>
  );
}

const reasonOf = (m: Message, d: Delivery) =>
  `${m.teamId && d.recipient ? `${firstName(d.recipient)} did not get this.` : "Not sent."} ${fullSentence(d.error)}`;

/** The rest of the ways, and what Tutti does after a failure, in the menu of the message. */
export function MoreWays(props: FailedProps & { failed: Delivery[]; onDone: () => void }) {
  const { networks, failed, run, onDone } = props;
  return (
    <Card>
      {failed
        .flatMap((d) => waysOf(d, props).slice(buttons))
        .map((w) => (
          <ListRow
            key={w.hint}
            left={<Net network={w.network} />}
            title={`${w.label} by ${networkLabel(networks, w.network)}`}
            subtitle={w.note}
            hint={w.hint}
            onPress={() => {
              onDone();
              w.send();
            }}
          />
        ))}
      {[...new Set(failed.map((d) => d.network))].map((network) => (
        <FailOptions
          key={network}
          network={network}
          label={networkLabel(networks, network)}
          run={run}
          onDone={onDone}
        />
      ))}
    </Card>
  );
}

/** The people of a team who did not get a message that the other ones have, at the end of the chat. */
export function Missed(props: { missed: MissedMessage[]; networks: Network[] }) {
  const { run, error, busy } = useAction();
  return (
    <>
      {props.missed.map(({ message: m, delivery: d }) => (
        <View key={d.id} style={{ paddingTop: 14 }}>
          <Row>
            <Net network={d.network} />
            <View role="alert" style={{ flexShrink: 1 }}>
              <T size={13} danger>
                {reasonOf(m, d)}
              </T>
            </View>
            <Button
              space="narrow"
              label="Retry"
              hint={`Retry for ${d.recipient} by ${networkLabel(props.networks, d.network)}: ${summary(m)}`}
              disabled={busy}
              onPress={() => void run(() => api.retryDelivery({ deliveryId: d.id }))}
            />
          </Row>
        </View>
      ))}
      <ErrorText text={error} />
    </>
  );
}
