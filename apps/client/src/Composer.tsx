import { type Timestamp, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useEffect, useRef, useState } from "react";
import { type TextInputKeyPressEvent, View } from "react-native";
import { useAction } from "./api";
import { networkColor, useTheme } from "./theme";
import { laterChoices, parseLocal } from "./time";
import { Button, ErrorText, Field, Row, T } from "./ui";

export type Target = { id: string; label: string; network: string };
export type Outgoing = { target: string; body: string; clientId: string; sendAt?: Timestamp };

const newClientId = () => `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;

export function Composer(props: {
  targets: Target[];
  /** Undefined while the chat loads. Nothing can leave during that time. */
  defaultTarget: string | undefined;
  /** A new value (a new filter) moves the selector to the new default. */
  filterKey: string;
  enterIsSend: boolean;
  onSend: (m: Outgoing) => Promise<unknown>;
}) {
  const t = useTheme();
  const [text, setText] = useState("");
  const [picked, setPicked] = useState<string>();
  const [later, setLater] = useState(false);
  const [custom, setCustom] = useState("");
  const clientId = useRef(newClientId());
  const { run, error, busy } = useAction();

  // only the filter resets the choice.
  useEffect(() => setPicked(undefined), [props.filterKey]);

  const { defaultTarget } = props;
  const hasDraft = text !== "";
  // A draft fixes its target. If a message from another network arrives while
  // you type, the text must not go to that network.
  useEffect(() => {
    if (hasDraft && defaultTarget) setPicked((p) => p ?? defaultTarget);
  }, [hasDraft, defaultTarget]);

  const target = props.targets.find((x) => x.id === (picked ?? defaultTarget));
  const ready = defaultTarget !== undefined && target !== undefined && text.trim() !== "" && !busy;
  const color = target ? networkColor(t, target.network) : t.muted;

  const send = async (date?: Date) => {
    if (!ready || !target) return;
    const sendAt = date && timestampFromDate(date);
    const ok = await run(() =>
      props.onSend({ target: target.id, body: text.trim(), clientId: clientId.current, sendAt }),
    );
    if (!ok) return;
    clientId.current = newClientId();
    setText("");
    setPicked(undefined);
    setLater(false);
    setCustom("");
  };

  const onKeyPress = (e: TextInputKeyPressEvent) => {
    const key = e.nativeEvent as typeof e.nativeEvent & { shiftKey?: boolean; isComposing?: boolean };
    if (props.enterIsSend && key.key === "Enter" && !key.shiftKey && !key.isComposing) {
      e.preventDefault();
      void send();
    }
  };

  const customDate = parseLocal(custom);
  return (
    <View style={{ borderTopWidth: 3, borderColor: color, backgroundColor: t.surface, padding: 12, gap: 8 }}>
      <View role="group" aria-label="Send with">
        <Row>
          <T size={13} muted>
            Send with
          </T>
          {props.targets.map((x) => (
            <Button
              key={x.id}
              label={x.label}
              hint={`Send with ${x.label}`}
              color={networkColor(t, x.network)}
              selected={x.id === target?.id}
              onPress={() => setPicked(x.id)}
            />
          ))}
        </Row>
      </View>
      <Field
        label="Message"
        hideLabel
        multiline
        value={text}
        onChangeText={setText}
        onKeyPress={onKeyPress}
        placeholder={target ? `Message by ${target.label}` : "Loading"}
        style={{ minHeight: 64 }}
      />
      <Row>
        <Button
          kind="solid"
          color={color}
          disabled={!ready}
          label={target ? `Send by ${target.label}` : "Send"}
          onPress={() => void send()}
        />
        <Button label="Send later" disabled={!ready} selected={later} onPress={() => setLater(!later)} />
      </Row>
      {later && (
        <View style={{ gap: 8 }}>
          <Row>
            {laterChoices().map((c) => (
              <Button key={c.label} label={c.label} disabled={!ready} onPress={() => void send(c.date)} />
            ))}
          </Row>
          <Row>
            <Field
              label="Date and time"
              hideLabel
              placeholder="2027-01-31 09:30"
              value={custom}
              onChangeText={setCustom}
            />
            <Button label="Schedule" disabled={!ready || !customDate} onPress={() => void send(customDate)} />
          </Row>
        </View>
      )}
      <ErrorText text={error} />
    </View>
  );
}
