import { View } from "react-native";
import { cardWords } from "./cards";
import { thisDevice } from "./device";
import type { Message } from "./gen/tutti/v1/tutti_pb";
import { useOffline } from "./hubState";
import { Beside, BubbleText, Button, Card, ErrorText, fullSentence, Net, Row, T } from "./kit";
import { cardOf, filesOf, type Kept, sendKept, stopKept, useLeaving, waitedLong } from "./outbox";
import { plural } from "./Topics";
import { offerUndo } from "./undo";

/** For example "3 hours". */
function longTime(since: number): string {
  const hours = Math.max(1, Math.floor((Date.now() - since) / 3600_000));
  return hours < 48 ? plural(hours, "hour") : plural(Math.floor(hours / 24), "day");
}

/** Asks if a message still leaves after a long wait. */
export function LateCard(props: {
  text: string;
  /** Why it asks. */
  why: string;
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
          gap: 12,
          paddingVertical: 8,
          paddingHorizontal: 16,
        }}
      >
        <View style={{ flexGrow: 1, flexShrink: 1, flexBasis: 220, minWidth: 0 }}>
          <T weight="medium" lines={2}>
            Send “{props.text}”?
          </T>
          <T size={14} muted>
            {props.why} It goes {props.goes}.
          </T>
        </View>
        <Row end gap={12}>
          <Button label="Do not send" disabled={props.busy} onPress={props.onStop} />
          <Button kind="solid" label="Send" hint="Send it now" disabled={props.busy} onPress={props.onSend} />
        </Row>
      </View>
    </Card>
  );
}

/** Takes a message back that did not leave yet. */
const StopButton = (props: { onPress: () => void }) => (
  <Button kind="quiet" small space="tight" label="Do not send" onPress={props.onPress} />
);

/** What the message field gets back. */
export type Stopped = { message: Message; target: string };

const wordsOf = (x: Kept) =>
  [x.body, cardWords(cardOf(x)), ...filesOf(x).map((f) => f.name)].filter(Boolean).join(", ");

function OnDevice(props: { message: Kept }) {
  const { message: x } = props;
  const offline = useOffline();
  const leaves = useLeaving() === x.clientId;
  const stop = () => {
    const waitAgain = stopKept(x);
    offerUndo({
      text: "Not sent",
      label: `Undo, the message ${x.error ? "comes back" : "waits again"}`,
      always: true,
      run: async () => waitAgain(),
    });
  };
  const late = waitedLong(x) && !offline;
  if (late && !x.error)
    return (
      <LateCard
        text={wordsOf(x)}
        why={`It waited ${longTime(x.since)}.`}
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
          {wordsOf(x)}
        </BubbleText>
        {x.error ? (
          <ErrorText text={`Not sent. ${fullSentence(x.error)}`} />
        ) : (
          <T size={13} muted style={{ paddingHorizontal: 4 }}>
            {leaves ? "Sending" : waits}
          </T>
        )}
        {!leaves && (
          <Row end>
            {x.error && (
              <Button
                kind="solid"
                space="roomy"
                network={x.network}
                label="Retry"
                onPress={() => sendKept(x)}
              />
            )}
            <StopButton onPress={stop} />
          </Row>
        )}
      </Beside>
    </View>
  );
}

/** The messages of a chat or of a thread that wait on this device. */
export function Outbox(props: { list: Kept[] }) {
  if (props.list.length === 0) return null;
  return (
    <View style={{ gap: 14, paddingTop: 14 }}>
      {props.list.map((x) => (
        <OnDevice key={x.clientId} message={x} />
      ))}
    </View>
  );
}
