import { create } from "@bufbuild/protobuf";
import { View } from "react-native";
import { thisDevice } from "./device";
import { type Message, MessageSchema } from "./gen/tutti/v1/tutti_pb";
import { useOffline } from "./hubState";
import { Beside, BubbleText, Button, Card, ErrorText, Net, Row, T } from "./kit";
import { filesOf, type Kept, remove, sendKept, subjectOf, useLeaving, waitedLong } from "./outbox";
import { plural } from "./Topics";

/** For example "3 hours". */
function longTime(since: number): string {
  const hours = Math.max(1, Math.floor((Date.now() - since) / 3600_000));
  return hours < 48 ? plural(hours, "hour") : plural(Math.floor(hours / 24), "day");
}

/** Asks if a message still leaves after a long wait. */
export function LateCard(props: {
  text: string;
  /** Why it asks, when the wait is not the reason. */
  why?: string;
  /** When the wait started. */
  since: number;
  /** Where it goes, for example "to Sam by SMS". */
  goes: string;
  busy?: boolean;
  onSend: () => void;
  onStop: () => void;
}) {
  return (
    <Card style={{ width: "100%" }}>
      <View
        role="group"
        aria-label="A message that waited"
        style={{
          minHeight: 60,
          flexDirection: "row",
          flexWrap: "wrap",
          alignItems: "center",
          gap: 8,
          paddingVertical: 8,
          paddingHorizontal: 16,
        }}
      >
        <View style={{ flexGrow: 1, flexShrink: 1, flexBasis: 220, minWidth: 0 }}>
          <T weight="medium" lines={2}>
            Send “{props.text}”?
          </T>
          <T size={14} muted>
            {props.why ?? `It waited ${longTime(props.since)}.`} It goes {props.goes}.
          </T>
        </View>
        <Row end>
          <Button label="Do not send" disabled={props.busy} onPress={props.onStop} />
          <Button kind="solid" label="Send" hint="Send it now" disabled={props.busy} onPress={props.onSend} />
        </Row>
      </View>
    </Card>
  );
}

/** What the message field gets back. */
export type Stopped = { message: Message; target: string; clientId?: string };

const withFiles = (x: Kept) => [x.body, ...filesOf(x).map((f) => f.name)].filter(Boolean).join(", ");

function OnDevice(props: { message: Kept; onStop: (x: Stopped) => void }) {
  const { message: x } = props;
  const offline = useOffline();
  const leaves = useLeaving() === x.clientId;
  const stop = () => {
    remove(x);
    const message = create(MessageSchema, {
      body: x.body,
      subject: subjectOf(x),
      attachments: filesOf(x),
    });
    props.onStop({ message, target: x.target, clientId: x.clientId });
  };
  const late = waitedLong(x) && !offline;
  if (late && !x.error)
    return (
      <LateCard
        text={withFiles(x)}
        since={x.since}
        goes={[x.to && `to ${x.to}`, x.way].filter(Boolean).join(" ")}
        onSend={() => sendKept(x)}
        onStop={stop}
      />
    );
  const waits = `Waits on this ${thisDevice()}. Goes ${x.way}.${x.tried ? " Your server possibly has it." : ""}`;
  return (
    <View role="article" aria-label={`You, waiting, ${x.way}`}>
      <Beside right icon={<Net network={x.network} />}>
        <BubbleText kind={x.error ? "failed" : "later"} selectable>
          {withFiles(x)}
        </BubbleText>
        {x.error ? (
          <ErrorText text={`Not sent ${x.way}: ${x.error}`} />
        ) : (
          <T size={13} muted style={{ paddingHorizontal: 4 }}>
            {leaves ? "Sending" : waits}
          </T>
        )}
        {!leaves && (
          <Row end>
            {x.error && <Button kind="solid" network={x.network} label="Retry" onPress={() => sendKept(x)} />}
            <Button kind="quiet" label="Do not send" onPress={stop} />
          </Row>
        )}
      </Beside>
    </View>
  );
}

/** The messages of a chat or of a thread that wait on this device. */
export function Outbox(props: { list: Kept[]; onStop: (x: Stopped) => void }) {
  if (props.list.length === 0) return null;
  return (
    <View style={{ gap: 14, paddingTop: 14 }}>
      {props.list.map((x) => (
        <OnDevice key={x.clientId} message={x} onStop={props.onStop} />
      ))}
    </View>
  );
}
