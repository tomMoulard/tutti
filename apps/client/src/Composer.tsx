import { type Timestamp, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { type ComponentRef, useEffect, useRef, useState } from "react";
import { Pressable, TextInput, type TextInputKeyPressEvent, View } from "react-native";
import { useActions } from "./actions";
import { useAction } from "./api";
import { EmojiMenu } from "./Emoji";
import { Check, Clock, Down, Move, Send as SendIcon } from "./icons";
import { usePrefs } from "./prefs";
import { Swipe } from "./Swipe";
import { fonts, useTheme } from "./theme";
import { laterChoices, parseLocal, whenLater } from "./time";
import {
  Button,
  Card,
  Count,
  ErrorText,
  Field,
  IconButton,
  ListRow,
  MenuRow,
  Net,
  Popover,
  type Press,
  Sheet,
  T,
  useAnchor,
} from "./ui";

export type Target = {
  id: string;
  label: string;
  /** Empty for a team on many networks. */
  network: string;
  /** The address, or the name of the group. */
  detail: string;
  /** The number of people who get a copy. */
  people?: number;
};
/** The text of a message that the user answers. */
export type Quoted = { text: string };
export type Outgoing = { target: string; body: string; clientId: string; sendAt?: Timestamp };

const newClientId = () => `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;

// A draft stays when the user opens a different page. It is in memory only.
const drafts = new Map<string, { text: string; picked?: string }>();

const sendLabel = (x: Target) => (x.people ? `Send to ${x.people} people` : `Send by ${x.label}`);
const mark = (x: Target, next: boolean) =>
  x.people ? <Count value={x.people} next={next} /> : <Net network={x.network} next={next} />;

export function Composer(props: {
  draftKey: string;
  /** The name of the person, or "the team". */
  to: string;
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
  const [text, setText] = useState(drafts.get(props.draftKey)?.text ?? "");
  const [picked, setPicked] = useState(drafts.get(props.draftKey)?.picked);
  const [later, setLater] = useState(false);
  const [focus, setFocus] = useState(false);
  const clientId = useRef(newClientId());
  const cursor = useRef(text.length);
  const menu = useAnchor();
  const { run, error, busy } = useAction();
  useEffect(() => {
    if (text) drafts.set(props.draftKey, { text, picked });
    else drafts.delete(props.draftKey);
  }, [props.draftKey, text, picked]);

  // Only a new filter resets the choice.
  const filter = useRef(props.filterKey);
  useEffect(() => {
    if (filter.current === props.filterKey) return;
    filter.current = props.filterKey;
    setPicked(undefined);
  }, [props.filterKey]);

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
    drafts.delete(props.draftKey);
    setText("");
    setPicked(undefined);
    setLater(false);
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
    ...(target ? [{ id: "send-later", run: () => setLater(true) }] : []),
    // A team can have two groups on one network. The first one wins.
    ...[...props.targets]
      .filter((x, i, all) => x.network && all.findIndex((y) => y.network === x.network) === i)
      .map((x) => ({ id: `send:${x.network}`, run: () => setPicked(x.id) })),
  ]);
  const swipe = (by: number) =>
    composerSwipe && many ? { label: "Network", icon: Move, run: () => nextTarget(by) } : undefined;

  return (
    <View style={{ paddingHorizontal: 12, paddingBottom: 14, paddingTop: 4, gap: 6 }}>
      <ErrorText text={error} />
      <Swipe touchOnly right={swipe(-1)} left={swipe(1)}>
        <View
          style={{
            backgroundColor: t.surface,
            borderRadius: 18,
            borderWidth: 1,
            borderColor: focus ? t.ink : t.edge,
          }}
        >
          <TextInput
            ref={input}
            aria-label="Message"
            multiline
            rows={1}
            value={text}
            onChangeText={setText}
            onKeyPress={onKeyPress}
            onFocus={() => setFocus(true)}
            onBlur={() => setFocus(false)}
            onSelectionChange={(e) => {
              cursor.current = e.nativeEvent.selection.end;
            }}
            placeholder={target ? `Message to ${props.to}` : "Loading"}
            placeholderTextColor={t.muted}
            style={{
              color: t.ink,
              fontFamily: fonts.regular,
              fontSize: 15 * t.scale,
              lineHeight: 22 * t.scale,
              paddingHorizontal: 14,
              paddingTop: 12,
              paddingBottom: 6,
              minHeight: 44 * t.scale,
              maxHeight: 180,
            }}
          />
          <View style={{ flexDirection: "row", alignItems: "center", padding: 6, paddingTop: 0 }}>
            <View style={{ flex: 1, minWidth: 0, alignItems: "flex-start" }}>
              {target && (
                <Pressable
                  ref={menu.ref}
                  role="button"
                  aria-haspopup="menu"
                  aria-label={`Next message: ${target.label}`}
                  onPress={menu.open}
                  style={({ pressed, hovered }: Press) => ({
                    maxWidth: "100%",
                    minHeight: 44,
                    flexDirection: "row",
                    alignItems: "center",
                    gap: 10,
                    paddingHorizontal: 8,
                    paddingVertical: 2,
                    borderRadius: 12,
                    backgroundColor: pressed ? t.pressed : hovered ? t.soft : "transparent",
                  })}
                >
                  {mark(target, true)}
                  <View style={{ flexShrink: 1, minWidth: 0 }}>
                    <View style={{ flexDirection: "row", alignItems: "center", gap: 4 }}>
                      <T size={14} weight="medium" lines={1} style={{ flexShrink: 1 }}>
                        {sendLabel(target)}
                      </T>
                      <Down size={16} color={t.ink} />
                    </View>
                    <T size={13} muted lines={1}>
                      {target.detail}
                    </T>
                  </View>
                </Pressable>
              )}
            </View>
            <EmojiMenu
              onPick={(emoji) => {
                // A browser keeps the cursor in the field. A phone reports it.
                const field = input.current as {
                  focus: () => void;
                  selectionEnd?: number;
                  setSelectionRange?: (from: number, to: number) => void;
                } | null;
                const at = Math.min(field?.selectionEnd ?? cursor.current, text.length);
                setText(text.slice(0, at) + emoji + text.slice(at));
                cursor.current = at + emoji.length;
                field?.focus();
                setTimeout(() => field?.setSelectionRange?.(cursor.current, cursor.current), 0);
              }}
            />
            <View style={{ width: 4 }} />
            <IconButton
              solid
              round
              label={target ? sendLabel(target) : "Send"}
              icon={SendIcon}
              disabled={!ready}
              onPress={() => void send()}
            />
          </View>
        </View>
      </Swipe>
      {menu.anchor && target && (
        <Popover anchor={menu.anchor} label="Send with" width={320} onClose={menu.close}>
          {props.targets.map((x) => (
            <MenuRow
              key={x.id}
              label={x.label}
              hint={`Send with ${x.label}`}
              detail={x.detail}
              left={mark(x, x.id === target.id)}
              selected={x.id === target.id}
              onPress={() => {
                menu.close();
                setPicked(x.id);
              }}
            />
          ))}
          <View style={{ height: 1, marginVertical: 6, marginHorizontal: 10, backgroundColor: t.line }} />
          <MenuRow
            label="Send later"
            left={<Clock color={t.ink} />}
            onPress={() => {
              menu.close();
              setLater(true);
            }}
          />
        </Popover>
      )}
      {later && target && (
        <LaterSheet
          text={text.trim()}
          target={target}
          disabled={!ready}
          error={error}
          onClose={() => setLater(false)}
          onSend={(date) => void send(date)}
        />
      )}
    </View>
  );
}

function LaterSheet(props: {
  text: string;
  target: Target;
  disabled: boolean;
  error: string;
  onClose: () => void;
  onSend: (date: Date) => void;
}) {
  const t = useTheme();
  const [choices] = useState(laterChoices);
  const [at, setAt] = useState(choices.length > 2 ? 1 : 0);
  const [custom, setCustom] = useState("");
  const own = at === choices.length;
  const parsed = own ? parseLocal(custom) : choices[at]?.date;
  // The hub refuses a past time. Say it before the user presses the button.
  const date = parsed && parsed.getTime() > Date.now() ? parsed : undefined;
  const tick = (i: number) => (i === at ? <Check color={t.ink} /> : null);
  return (
    <Sheet title="Send later" onClose={props.onClose}>
      {props.text ? (
        <View
          style={{
            alignSelf: "flex-end",
            maxWidth: "90%",
            paddingHorizontal: 14,
            paddingVertical: 10,
            borderRadius: 16,
            borderWidth: 1.5,
            borderStyle: "dashed",
            borderColor: t.strong,
          }}
        >
          <T lines={6}>{props.text}</T>
        </View>
      ) : (
        <T muted>Write the message first.</T>
      )}
      <Card>
        {choices.map((c, i) => (
          <ListRow
            key={c.label}
            title={c.label}
            selected={i === at}
            right={
              <>
                <T size={14} muted>
                  {whenLater(c.date)}
                </T>
                {tick(i)}
              </>
            }
            onPress={() => setAt(i)}
          />
        ))}
        <ListRow
          title="Pick a date and time"
          selected={own}
          right={tick(choices.length)}
          onPress={() => setAt(choices.length)}
        />
      </Card>
      {own && (
        <Field
          autoFocus
          label="Date and time"
          placeholder="2027-01-31 09:30"
          value={custom}
          onChangeText={setCustom}
        />
      )}
      <View style={{ gap: 8 }}>
        <Button
          wide
          kind="solid"
          network={props.target.network || undefined}
          next
          label={date ? `${sendLabel(props.target)}, ${whenLater(date)}` : "Select a future time"}
          disabled={props.disabled || !date}
          onPress={() => date && props.onSend(date)}
        />
        <T size={13} muted style={{ textAlign: "center" }}>
          {props.target.detail}
        </T>
      </View>
      <ErrorText text={props.error} />
    </Sheet>
  );
}
