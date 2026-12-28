import { type Timestamp, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { type ComponentRef, useEffect, useRef, useState } from "react";
import { TextInput, type TextInputKeyPressEvent, View } from "react-native";
import { useActions } from "./actions";
import { useAction } from "./api";
import { Clock, Move, Send as SendIcon } from "./icons";
import { column } from "./Messages";
import { usePrefs } from "./prefs";
import { Swipe } from "./Swipe";
import { fonts, networkColor, networkFill, useTheme } from "./theme";
import { laterChoices, parseLocal } from "./time";
import { Button, Chip, ErrorText, Field, IconButton, Row, T } from "./ui";

export type Target = { id: string; label: string; network: string };
/** The text of a message that the user answers. */
export type Quoted = { text: string };
export type Outgoing = { target: string; body: string; clientId: string; sendAt?: Timestamp };

const newClientId = () => `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;

export function Composer(props: {
  targets: Target[];
  /** Undefined while the chat loads. Nothing can leave during that time. */
  defaultTarget: string | undefined;
  /** A new value (a new filter) moves the selector to the new default. */
  filterKey: string;
  /** A new object adds its text to the draft. */
  quote?: Quoted;
  onSend: (m: Outgoing) => Promise<unknown>;
}) {
  const t = useTheme();
  const { enterIsSend, composerSwipe } = usePrefs();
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
    if (enterIsSend && key.key === "Enter" && !key.shiftKey && !key.isComposing) {
      e.preventDefault();
      void send();
    }
  };

  const input = useRef<ComponentRef<typeof TextInput>>(null);
  const { quote } = props;
  useEffect(() => {
    if (!quote) return;
    const lines = quote.text.split("\n").map((line) => `> ${line}`);
    setText((old) => `${old ? `${old}\n` : ""}${lines.join("\n")}\n`);
    input.current?.focus();
  }, [quote]);

  const nextTarget = (by: number) => {
    const at = props.targets.findIndex((x) => x.id === target?.id);
    const to = props.targets[(at + by + props.targets.length) % props.targets.length];
    if (to) setPicked(to.id);
  };
  const many = props.targets.length > 1;
  useActions([
    { id: "write", run: () => input.current?.focus() },
    ...(many ? [{ id: "next-target", run: () => nextTarget(1) }] : []),
    ...(ready ? [{ id: "send-later", run: () => setLater(!later) }] : []),
    // A team can have two groups on one network. The first one wins.
    ...[...props.targets]
      .filter((x, i, all) => x.network && all.findIndex((y) => y.network === x.network) === i)
      .map((x) => ({ id: `send:${x.network}`, run: () => setPicked(x.id) })),
  ]);
  const swipe = (by: number) =>
    composerSwipe && many ? { label: "Network", icon: Move, run: () => nextTarget(by) } : undefined;

  const customDate = parseLocal(custom);
  return (
    <View style={{ paddingHorizontal: 16, paddingBottom: 16, paddingTop: 4 }}>
      <Swipe touchOnly style={column} right={swipe(-1)} left={swipe(1)}>
        <View
          style={{
            backgroundColor: t.surface,
            borderRadius: 24,
            borderWidth: 1.5,
            borderColor: target ? networkColor(t, target.network) : t.line,
            padding: 8,
            gap: 4,
          }}
        >
          {later && (
            <View style={{ padding: 8, gap: 10, borderBottomWidth: 1, borderColor: t.line }}>
              <T size={13} weight="semibold">
                Send later
              </T>
              <Row>
                {laterChoices().map((c) => (
                  <Button
                    small
                    key={c.label}
                    label={c.label}
                    disabled={!ready}
                    onPress={() => void send(c.date)}
                  />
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
                <Button
                  kind="solid"
                  label="Schedule"
                  disabled={!ready || !customDate}
                  onPress={() => void send(customDate)}
                />
              </Row>
            </View>
          )}
          <TextInput
            ref={input}
            aria-label="Message"
            multiline
            rows={1}
            value={text}
            onChangeText={setText}
            onKeyPress={onKeyPress}
            placeholder={target ? `Message by ${target.label}` : "Loading"}
            placeholderTextColor={t.muted}
            style={{
              color: t.ink,
              fontFamily: fonts.regular,
              fontSize: 15 * t.scale,
              lineHeight: 22 * t.scale,
              paddingHorizontal: 10,
              paddingVertical: 8,
              minHeight: 38 * t.scale,
              maxHeight: 180,
            }}
          />
          <View style={{ flexDirection: "row", alignItems: "flex-end", gap: 6 }}>
            <View role="group" aria-label="Send with" style={{ flex: 1 }}>
              <Row gap={6}>
                {props.targets.map((x) => (
                  <Chip
                    key={x.id}
                    label={x.label}
                    hint={`Send with ${x.label}`}
                    network={x.network}
                    selected={x.id === target?.id}
                    onPress={() => setPicked(x.id)}
                  />
                ))}
              </Row>
            </View>
            <IconButton
              label="Send later"
              icon={Clock}
              size={36}
              disabled={!ready}
              active={later}
              onPress={() => setLater(!later)}
            />
            <IconButton
              label={target ? `Send by ${target.label}` : "Send"}
              icon={SendIcon}
              size={36}
              fill={target ? networkFill(t, target.network) : t.neutralFill}
              disabled={!ready}
              onPress={() => void send()}
            />
          </View>
        </View>
      </Swipe>
      <View style={column}>
        <ErrorText text={error} />
      </View>
    </View>
  );
}
