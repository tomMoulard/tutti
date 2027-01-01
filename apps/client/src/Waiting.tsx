import { create } from "@bufbuild/protobuf";
import { View } from "react-native";
import { cardWords } from "./cards";
import { waitsText } from "./delivery";
import { textSelect } from "./device";
import { type Message, MessageSchema } from "./gen/tutti/v1/tutti_pb";
import { useOffline } from "./hubState";
import {
  Beside,
  Button,
  Card,
  ErrorText,
  fullSentence,
  MenuRow,
  MessageBox,
  Net,
  Popover,
  Row,
  T,
  useAnchor,
  useBubbleColors,
} from "./kit";
import { cardOf, filesOf, type Kept, remove, sendKept, subjectOf, useLeaving, waitedLong } from "./outbox";
import { plural } from "./Topics";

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
export type Stopped = { message: Message; target: string; clientId?: string };

const wordsOf = (x: Kept) =>
  [x.body, cardWords(cardOf(x)), ...filesOf(x).map((f) => f.name)].filter(Boolean).join(", ");

function OnDevice(props: { message: Kept; onStop: (x: Stopped) => void }) {
  const { message: x } = props;
  const offline = useOffline();
  const menu = useAnchor();
  const { color } = useBubbleColors(x.error ? "failed" : "later");
  const leaves = useLeaving() === x.clientId;
  const stop = () => {
    remove(x);
    const message = create(MessageSchema, {
      body: x.body,
      subject: subjectOf(x),
      attachments: filesOf(x),
      card: cardOf(x),
    });
    props.onStop({ message, target: x.target, clientId: x.clientId });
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
  return (
    <View role="article" aria-label={`You, waiting, ${x.way}`}>
      <Beside right icon={<Net network={x.network} />}>
        <View ref={menu.ref}>
          <MessageBox
            tabIndex={0}
            kind={x.error ? "failed" : "later"}
            onPress={leaves || x.error ? undefined : menu.open}
          >
            <T exact color={color} style={{ userSelect: textSelect() }}>
              {wordsOf(x)}
            </T>
          </MessageBox>
        </View>
        {menu.anchor && (
          <Popover
            end
            gap={4}
            anchor={menu.anchor}
            label="This message"
            width={250}
            radius={16}
            onClose={menu.close}
          >
            <MenuRow
              label="Do not send"
              detail={x.tried ? "Your server possibly has it" : undefined}
              height={44}
              size={14}
              onPress={() => {
                menu.close();
                stop();
              }}
            />
          </Popover>
        )}
        {x.error ? (
          <ErrorText text={`Not sent. ${fullSentence(x.error)}`} />
        ) : (
          <T size={13} muted style={{ paddingHorizontal: 4 }}>
            {leaves ? "Sending" : waitsText}
          </T>
        )}
        {x.error && !leaves && (
          <Row end>
            <Button
              kind="solid"
              space="roomy"
              network={x.network}
              label="Retry"
              onPress={() => sendKept(x)}
            />
            <StopButton onPress={stop} />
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
