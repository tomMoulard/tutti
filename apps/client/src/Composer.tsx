import { type Timestamp, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { type ComponentRef, useEffect, useLayoutEffect, useRef, useState } from "react";
import { Pressable, TextInput, type TextInputKeyPressEvent, View } from "react-native";
import { AttachSheet } from "./AttachSheet";
import { useActions } from "./actions";
import { api, errorText, useAction } from "./api";
import { ignoreLift, onlyTouch } from "./device";
import { draftOf, keepDraft, newClientId, onOtherWindow, type Saved } from "./drafts";
import { EmojiMenu } from "./Emoji";
import { withEmoji } from "./emoticons";
import {
  canPickFiles,
  canRecord,
  maxFiles,
  OwnRecording,
  type Pending,
  PendingFiles,
  PendingLine,
  percent,
  Recorder,
  type SendAs,
  useUploads,
} from "./files";
import { fontStyle } from "./fonts";
import type { Message, Receiver, Team } from "./gen/tutti/v1/tutti_pb";
import { Attach, Check, Clock, Close, Down, Draft, Mic, Move, Pencil, Redo, Send as SendIcon } from "./icons";
import { QuoteBox } from "./Messages";
import { MailWarning, PeopleSheet, ReplyLine, useMailReply } from "./mail";
import { type Choice, MentionList, useMentions } from "./mentions";
import { onWayEnd, sendAfterUploads, stopWay, useOnWay } from "./onway";
import { usePrefs } from "./prefs";
import { Swipe } from "./Swipe";
import { useTheme } from "./theme";
import { laterChoices, parseLocal, whenLater } from "./time";
import {
  Button,
  Card,
  CheckBox,
  Chip,
  Count,
  ErrorText,
  Field,
  IconButton,
  ListRow,
  MenuRow,
  Net,
  Popover,
  type Press,
  Row,
  Segments,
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
  /** Your own address, when you have many accounts on the network. */
  from?: string;
  /** The number of people who get a copy. */
  people?: number;
  /** The text that Tutti adds below each message. */
  signature?: string;
  /** True when the network carries files. */
  files?: boolean;
  /** True when the user never wrote to this person there. */
  first?: boolean;
  /** Set for an email with many people. */
  mail?: Team;
  /** The members that a message can name. */
  names?: Choice[];
};
/** What a new object puts in the composer. */
export type Put = {
  /** The message that the user answers, and its target. */
  reply?: { to: Message; target: string };
  /** Files that the user dropped on the chat in the list. */
  files?: File[];
  /** The network that the user selected before the chat opened. */
  target?: string;
  /** A message that the user stopped. */
  undo?: { message: Message; target: string };
  /** A text that the user reads, changes, and sends. */
  text?: string;
};
/** What a composer has already. A new composer of the same chat must not take it again. */
const taken = new WeakSet<Put>();
export type Outgoing = {
  target: string;
  body: string;
  clientId: string;
  sendAt?: Timestamp;
  attachmentIds: string[];
  replyTo: string;
  alsoInChat: boolean;
  /** The people of an email. Empty for each other message. */
  receivers: Receiver[];
  mentions: ReturnType<ReturnType<typeof useMentions>["mentions"]>;
};

const noDraft: Saved = { text: "", files: [] };

const sendLabel = (x: Target, verb = "Send") =>
  x.people ? `${verb} to ${x.people} people` : `${verb} by ${x.label}`;
/** Where a message goes. Your own address comes first, because only you select it. */
const route = (x: Target) => (x.from ? `From ${x.from}` : x.detail);
const changes = ["Shorter", "Warmer", "More formal", "In French", "Add an emoji"];
const waysToSend: { label: string; value: SendAs }[] = [
  { label: "Voice", value: "voice" },
  { label: "Voice and text", value: "both" },
  { label: "Text", value: "text" },
];
const sendVoice = { voice: "Send voice", both: "Send voice and text", text: "Send" };
const countFiles = (n: number) => (n === 1 ? "1 file" : `${n} files`);
const mark = (x: Target, next: boolean) =>
  x.people ? <Count value={x.people} next={next} /> : <Net network={x.network} next={next} />;

export function Composer(props: {
  /** Keeps the text while something else is in its place. */
  hidden?: boolean;
  draftKey: string;
  /** The name of the person, or "the team". */
  to: string;
  targets: Target[];
  /** Undefined while the chat loads. Nothing can leave during that time. */
  defaultTarget: string | undefined;
  /** A new value (a new filter) moves the selector to the new default. */
  filterKey: string;
  put?: Put;
  onSend: (m: Outgoing) => Promise<{ messageId: string }>;
  /** The messages on the screen, to know when the hub shows the one that left. */
  messages?: Message[];
  /** Set for the composer of a thread. */
  thread?: {
    /** The name of the chat, when the reply can also show there. */
    alsoIn?: string;
    /** The ID of the chat. A draft in a hidden chat stays in memory. */
    chat?: string;
  };
  /** The address of the person that this answers, in an email. */
  sender?: string;
  /** Tells the network that the user writes. The hub looks at the options. */
  onTyping?: (target: string) => void;
  /** Asks the assistant for a text. Undefined when the assistant is off. */
  onDraft?: (target: string, draft: string, change: string) => Promise<string>;
}) {
  const t = useTheme();
  const { enterIsSend, composerSwipe, textEmoji, askFirst, spelling, holdSend, voiceText } = usePrefs();
  // The first message on a network waits for an answer of the user.
  const [asks, setAsks] = useState<{ date?: Date }>();
  const [start] = useState(() => draftOf(props.draftKey) ?? noDraft);
  const [text, setText] = useState(start.text);
  const [picked, setPicked] = useState(start.picked);
  // The next message goes where the last one went. The hub tells the same after
  // it stores the message, and then its default wins again.
  const [sent, setSent] = useState<{ to: string; before?: string; id: string }>();
  const [reply, setReply] = useState(start.reply);
  const [receivers, setReceivers] = useState(start.receivers);
  const [names, setNames] = useState(start.names ?? []);
  const uploads = useUploads(start.files, !start.small);
  const [also, setAlso] = useState(false);
  const [records, setRecords] = useState(false);
  const [as, setAs] = useState<SendAs>(start.as ?? "both");
  // The text comes from the recording. The words are what the hub heard.
  const [spoken, setSpoken] = useState(start.spoken ?? false);
  const [words, setWords] = useState<{ key: string; text?: string; error?: string }>();
  const [attach, setAttach] = useState(false);
  // The user pressed the button before the end of an upload.
  const onWay = useOnWay(props.draftKey);
  const [failed, setFailed] = useState(start.error ?? "");
  // The text that the assistant wrote, and the panel that changes it.
  const [written, setWritten] = useState(false);
  const [change, setChange] = useState<string>();
  const drafting = useAction();
  const [later, setLater] = useState(false);
  const [focus, setFocus] = useState(false);
  const clientId = useRef(start.clientId ?? newClientId());
  const [cursor, setCursor] = useState(text.length);
  const lastTyping = useRef(0);
  const menu = useAnchor();
  const { run, error, busy } = useAction();
  const chat = props.thread?.chat;
  // The text of the field when a different window sent or removed its draft.
  // The same text keeps its ID, so the hub does not send it a second time. A
  // changed text is a new message, and the hub must not take it for the one
  // that left.
  const gone = useRef<string>(undefined);
  const shows = useRef(text);
  shows.current = text;
  useEffect(
    () =>
      onOtherWindow(() => {
        if (draftOf(props.draftKey)?.clientId !== clientId.current) gone.current ??= shows.current;
      }),
    [props.draftKey],
  );
  useEffect(() => {
    if (gone.current === undefined || gone.current === text) return;
    gone.current = undefined;
    clientId.current = newClientId();
  }, [text]);
  useEffect(() => {
    if (text || uploads.list.length > 0 || reply) {
      keepDraft(props.draftKey, {
        text,
        picked,
        files: uploads.list,
        reply,
        as,
        spoken,
        small: !uploads.full,
        clientId: clientId.current,
        receivers,
        names,
        chat,
      });
    } else keepDraft(props.draftKey);
  }, [props.draftKey, chat, text, picked, uploads.list, uploads.full, reply, as, spoken, receivers, names]);

  const voice = uploads.list.find((p) => p.file.voice);
  // Without the programs of the hub, a recording has no words to choose from.
  const how = !voice || !voiceText ? "both" : as;
  const leaves = how === "text" ? uploads.list.filter((p) => p !== voice) : uploads.list;
  const wantsWords = voice && voiceText && how !== "voice" && text === "" && words?.key !== voice.key;
  const voiceKey = voice?.key ?? "";
  const askWords = wantsWords ? voice.file.id : "";
  useEffect(() => {
    if (!askWords) return;
    let current = true;
    api.transcribeFile({ fileId: askWords }).then(
      (r) => {
        if (!current) return;
        setWords({ key: voiceKey, text: r.text });
        setText(r.text);
        setSpoken(r.text !== "");
      },
      (e) => current && setWords({ key: voiceKey, error: errorText(e) }),
    );
    return () => {
      current = false;
    };
  }, [askWords, voiceKey]);
  /** The words of a recording go away together with it. */
  const dropVoice = () => {
    if (voice) uploads.remove(voice.key);
    if (spoken) setText("");
    setSpoken(false);
    setWords(undefined);
  };

  // Only a new filter resets the choice.
  const filter = useRef(props.filterKey);
  useEffect(() => {
    if (filter.current === props.filterKey) return;
    filter.current = props.filterKey;
    setPicked(undefined);
    setSent(undefined);
    setReply(undefined);
    stopWay(props.draftKey);
  }, [props.filterKey, props.draftKey]);

  const hubTarget = props.defaultTarget;
  // An answer can arrive together with the message. Then the default of the hub
  // is the same as before, but it is new.
  const shown = sent && props.messages?.some((m) => m.id === sent.id);
  if (sent && hubTarget !== undefined && (shown || hubTarget !== sent.before)) setSent(undefined);
  const defaultTarget = hubTarget === undefined ? undefined : (sent?.to ?? hubTarget);
  const hasFiles = uploads.list.length > 0;
  const hasDraft = text !== "" || hasFiles;
  // A draft fixes its target. If a message from another network arrives while
  // you type, the text must not go to that network.
  useEffect(() => {
    if (hasDraft && defaultTarget) setPicked((p) => p ?? defaultTarget);
  }, [hasDraft, defaultTarget]);

  const target = props.targets.find((x) => x.id === (picked ?? defaultTarget));
  const mail = useMailReply(target?.mail, props.sender, receivers, setReceivers);
  const people = useAnchor();
  const [warns, setWarns] = useState<{ date?: Date }>();
  const noFiles = leaves.length > 0 && target !== undefined && !target.files;
  const ready =
    defaultTarget !== undefined &&
    target !== undefined &&
    ((how !== "voice" && text.trim() !== "") || leaves.length > 0) &&
    !(wantsWords && !voice.error) &&
    leaves.every((p) => !p.error) &&
    leaves.length <= maxFiles &&
    !noFiles &&
    (!mail || mail.ready) &&
    !onWay &&
    !busy;
  // An answer stays on the network of its question.
  const pick = (id: string) => {
    setPicked(id);
    if (id !== target?.id) setReply(undefined);
  };

  const send = async (date?: Date, sure = false) => {
    if (!ready || !target) return;
    setAttach(false);
    if (askFirst && target.first && !sure) {
      setLater(false);
      setAsks({ date });
      return;
    }
    setAsks(undefined);
    if (mail?.warning && !sure) {
      setLater(false);
      setWarns({ date });
      return;
    }
    setWarns(undefined);
    setFailed("");
    const said = how === "voice" ? "" : text.trim();
    const body = textEmoji ? withEmoji(said) : said;
    // The places and the people are the ones that the user sees now.
    const message = {
      target: target.id,
      body,
      mentions: naming.mentions(body),
      clientId: clientId.current,
      sendAt: date && timestampFromDate(date),
      replyTo: reply?.id ?? "",
      alsoInChat: also,
      receivers: mail?.list ?? [],
    };
    const { onSend } = props;
    const sendWith = (attachmentIds: string[]) => onSend({ ...message, attachmentIds });
    // A text that the user wrote before the recording does not leave.
    const rest = how === "voice" && !spoken ? text : "";
    if (leaves.some((p) => !p.file.id)) {
      setLater(false);
      void sendAfterUploads(props.draftKey, leaves, { target: target.id, body, rest, send: sendWith });
      return;
    }
    let id = "";
    const ok = await run(async () => {
      id = (await sendWith(leaves.map((p) => p.file.id))).messageId;
    });
    if (ok) left(target.id, id, rest, text);
  };

  /** Makes the field ready for the next message. */
  const left = (to: string, id: string, rest: string, typed?: string) => {
    gone.current = undefined;
    clientId.current = newClientId();
    keepDraft(props.draftKey);
    // The field stays open while the message leaves. What the user wrote after it stays.
    const after = (now: string) => {
      if (typed === undefined || now === typed) return rest;
      return !rest && now.startsWith(typed) ? now.slice(typed.length).trimStart() : now;
    };
    setText(after);
    setSpoken(false);
    setWords(undefined);
    setAs("both");
    uploads.clear();
    setReply(undefined);
    setWritten(false);
    setChange(undefined);
    // A text that stays is a draft, so it keeps the network of the message before it.
    setPicked(after(latestText.current) === "" ? undefined : to);
    mail?.reset();
    if (to !== hubTarget) setSent({ to, before: hubTarget, id });
    setLater(false);
  };

  const latestLeft = useRef(left);
  latestLeft.current = left;
  useLayoutEffect(
    () =>
      onWayEnd(props.draftKey, ({ way, id, error: why }) => {
        if (id === undefined) setFailed(why ?? "");
        else latestLeft.current(way.target, id, way.rest);
      }),
    [props.draftKey],
  );

  const input = useRef<ComponentRef<typeof TextInput>>(null);
  // The field comes back after the uploads, and the user can write again.
  const waited = useRef(false);
  useEffect(() => {
    if (waited.current && !onWay && !onlyTouch()) input.current?.focus();
    waited.current = Boolean(onWay);
  }, [onWay]);
  const putText = (value: string, at: number) => {
    setText(value);
    setCursor(at);
    move.current = at;
    input.current?.focus();
  };
  // The cursor moves together with the new text, before the next key.
  const move = useRef<number>(undefined);
  useLayoutEffect(() => {
    const field = input.current as { setSelectionRange?: (from: number, to: number) => void } | null;
    if (move.current !== undefined) field?.setSelectionRange?.(move.current, move.current);
    move.current = undefined;
  });
  const naming = useMentions({
    choices: target?.names ?? [],
    text,
    cursor,
    onText: putText,
    picks: names,
    onPicks: setNames,
  });

  const onKeyPress = (e: TextInputKeyPressEvent) => {
    const key = e.nativeEvent as typeof e.nativeEvent &
      Partial<Record<"shiftKey" | "metaKey" | "ctrlKey" | "isComposing", boolean>>;
    if (key.isComposing || naming.onKey(e) || key.key !== "Enter") return;
    // Command and Enter always sends.
    if (key.metaKey || key.ctrlKey || (enterIsSend && !key.shiftKey)) {
      e.preventDefault();
      void send();
    }
  };

  const { put } = props;
  const { setList, addFiles } = uploads;
  const paste = useRef(addFiles);
  paste.current = addFiles;
  useEffect(() => {
    if (!put || taken.has(put)) return;
    taken.add(put);
    stopWay(props.draftKey);
    if (put.reply) {
      setReply(put.reply.to);
      setPicked(put.reply.target);
    }
    if (put.undo) {
      const { message: m, target: from } = put.undo;
      setText((old) => [m.body, old].filter(Boolean).join("\n"));
      setList((old) => [...m.attachments.map((file) => ({ key: file.id, file })), ...old]);
      if (m.attachments.some((a) => a.voice)) setAs(m.body ? "both" : "voice");
      setPicked(from);
    }
    if (put.text) setText((old) => [old, put.text].filter(Boolean).join("\n"));
    if (put.target) setPicked(put.target);
    if (put.files) paste.current(put.files);
    input.current?.focus();
  }, [put, setList, props.draftKey]);

  const box = useRef<ComponentRef<typeof View>>(null);
  // Files can also come from the clipboard, and from a drag onto the field.
  useEffect(() => {
    const el = box.current as unknown as HTMLElement | null;
    if (!canPickFiles || !el) return;
    const take = (e: Event, files?: FileList | null) => {
      if (!files || files.length === 0) return;
      e.preventDefault();
      paste.current(files);
    };
    const onPaste = (e: ClipboardEvent) => take(e, e.clipboardData?.files);
    const onDrop = (e: DragEvent) => take(e, e.dataTransfer?.files);
    const onOver = (e: DragEvent) => e.preventDefault();
    el.addEventListener("paste", onPaste);
    el.addEventListener("drop", onDrop);
    el.addEventListener("dragover", onOver);
    return () => {
      el.removeEventListener("paste", onPaste);
      el.removeEventListener("drop", onDrop);
      el.removeEventListener("dragover", onOver);
    };
  }, []);

  const { onDraft } = props;
  const latestText = useRef(text);
  latestText.current = text;
  const draft = (what: string) => {
    if (!onDraft || !target) return;
    void drafting.run(async () => {
      const body = await onDraft(target.id, what ? text : "", what);
      // The assistant never replaces a text that the user wrote in that time.
      if (latestText.current !== text) return;
      setText(body);
      setWritten(true);
      setChange(undefined);
    });
  };

  const nextTarget = (by: number) => {
    const at = props.targets.findIndex((x) => x.id === target?.id);
    const to = props.targets[(at + by + props.targets.length) % props.targets.length];
    if (to) pick(to.id);
  };
  const many = props.targets.length > 1;
  useActions([
    { id: "write", run: () => input.current?.focus() },
    ...(many && !onWay ? [{ id: "next-target", run: () => nextTarget(1) }] : []),
    ...(target && !onWay ? [{ id: "send-later", run: () => setLater(true) }] : []),
    ...(target && canPickFiles && !voice && !onWay ? [{ id: "attach", run: () => setAttach(true) }] : []),
    ...(target && onDraft && !voice && !onWay ? [{ id: "draft", run: () => draft("") }] : []),
    // A team can have two groups on one network. The first one wins.
    ...(onWay ? [] : props.targets)
      .filter((x, i, all) => x.network && all.findIndex((y) => y.network === x.network) === i)
      .map((x) => ({ id: `send:${x.network}`, run: () => pick(x.id) })),
  ]);
  const swipe = (by: number) =>
    composerSwipe && many ? { label: "Network", icon: Move, run: () => nextTarget(by) } : undefined;

  /** The place where the message goes. It opens the list of the networks. */
  const targetButton = target && (many || !mail) && (
    <Swipe touchOnly right={swipe(-1)} left={swipe(1)} style={{ maxWidth: "100%" }}>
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
              {sendLabel(target, props.thread && "Reply")}
            </T>
            <Down size={16} color={t.ink} />
          </View>
          <T size={13} muted={!noFiles} danger={noFiles} lines={1}>
            {noFiles
              ? `${target.label} cannot carry files`
              : route(target) + (attach && hasFiles ? `, with ${countFiles(leaves.length)}` : "")}
          </T>
        </View>
      </Pressable>
    </Swipe>
  );
  /** The people who get an email. */
  const replyLine = mail && target && <ReplyLine reply={mail} anchor={people.ref} open={people.open} />;
  const sendText = mail?.ready
    ? `Send by email to ${mail.who}`
    : target && !mail
      ? sendLabel(target, props.thread ? "Reply" : voice && voiceText ? sendVoice[how] : undefined)
      : "Send";
  const sendButton = (label: string) => (
    <IconButton
      solid
      round
      label={label}
      icon={SendIcon}
      disabled={!ready}
      onPress={() => void send()}
      onHold={
        holdSend && target
          ? () => {
              ignoreLift();
              setLater(true);
            }
          : undefined
      }
    />
  );

  return (
    <View
      style={{
        display: props.hidden ? "none" : "flex",
        paddingHorizontal: 12,
        paddingBottom: 14,
        paddingTop: 4,
        gap: 6,
      }}
    >
      <ErrorText text={error || failed || drafting.error} />
      {change !== undefined && (
        <View
          role="region"
          aria-label="Change the draft"
          style={{ gap: 10, padding: 14, borderRadius: 18, backgroundColor: t.soft }}
        >
          <View style={{ flexDirection: "row", alignItems: "center" }}>
            <View style={{ flex: 1 }}>
              <T weight="medium">What should change?</T>
            </View>
            <IconButton
              label="Close the changes"
              icon={Close}
              size={36}
              onPress={() => setChange(undefined)}
            />
          </View>
          <View style={{ flexDirection: "row", gap: 8 }}>
            <Field
              autoFocus
              hideLabel
              label="What should change?"
              placeholder="For example: say that I can also call"
              value={change}
              onChangeText={setChange}
              onSubmitEditing={() => change.trim() && draft(change.trim())}
            />
            <Button
              label="Rewrite"
              disabled={drafting.busy || !change.trim()}
              onPress={() => draft(change.trim())}
            />
          </View>
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 6 }}>
            {changes.map((c) => (
              <Chip key={c} label={c} selected={false} onPress={() => draft(c)} />
            ))}
          </View>
        </View>
      )}
      {onWay && (
        <OnItsWay
          body={onWay.body}
          list={uploads.list.filter((p) => onWay.files.includes(p.key))}
          onStop={
            onWay.leaves
              ? undefined
              : () => {
                  stopWay(props.draftKey);
                  uploads.stop();
                }
          }
        />
      )}
      <View
        ref={box}
        style={{
          display: onWay ? "none" : "flex",
          backgroundColor: t.surface,
          borderRadius: 18,
          borderWidth: 1,
          borderColor: focus ? t.ink : t.edge,
        }}
      >
        {!attach && replyLine}
        {focus && <MentionList {...naming} />}
        {reply && (
          <View
            style={{
              flexDirection: "row",
              alignItems: "center",
              paddingLeft: 14,
              paddingRight: 6,
              paddingTop: 6,
            }}
          >
            <View role="group" aria-label="Answers" style={{ flex: 1, minWidth: 0 }}>
              <QuoteBox name={reply.fromMe ? "You" : reply.senderName} body={reply.body} color={t.ink} />
            </View>
            <IconButton
              label="Do not answer this message"
              icon={Close}
              size={36}
              onPress={() => setReply(undefined)}
            />
          </View>
        )}
        <PendingFiles
          list={uploads.list.filter((p) => p !== voice)}
          onRemove={uploads.remove}
          onRetry={uploads.retry}
        />
        {voice && !records && (
          <OwnRecording
            key={voice.key}
            pending={voice}
            onAgain={() => setRecords(true)}
            onDelete={dropVoice}
            onRetry={() => uploads.retry(voice)}
          />
        )}
        {voice && !records && voiceText && (
          <View style={{ gap: 10, paddingHorizontal: 12 }}>
            <View role="group" aria-label="Send as">
              <Segments options={waysToSend} value={how} onChange={setAs} />
            </View>
            {how !== "voice" && (
              <View style={{ paddingHorizontal: 4 }} aria-busy={wantsWords && !voice.error}>
                {words?.error ? (
                  <ErrorText text={words.error} />
                ) : (
                  <T size={13} muted>
                    {wantsWords && !voice.error
                      ? "Writing it as text"
                      : spoken
                        ? "Text by the assistant. You can change it."
                        : words?.text === ""
                          ? "No words in this recording"
                          : "Your text"}
                  </T>
                )}
              </View>
            )}
          </View>
        )}
        <TextInput
          ref={input}
          aria-label={props.thread ? "Reply in this thread" : "Message"}
          multiline
          {...naming.field}
          spellCheck={spelling}
          rows={1}
          value={text}
          onChangeText={(v) => {
            setText(v);
            // The browser moves the cursor before it tells the new text.
            setCursor((input.current as { selectionEnd?: number } | null)?.selectionEnd ?? v.length);
            if (!v) setWritten(false);
            if (v && target && Date.now() - lastTyping.current > 4000) {
              lastTyping.current = Date.now();
              props.onTyping?.(target.id);
            }
          }}
          onKeyPress={onKeyPress}
          onFocus={() => setFocus(true)}
          onBlur={() => setFocus(false)}
          onSelectionChange={(e) => {
            setCursor(e.nativeEvent.selection.end);
          }}
          placeholder={
            !target
              ? "Loading"
              : mail
                ? "Reply"
                : props.thread
                  ? "Reply in this thread"
                  : `Message to ${props.to}`
          }
          placeholderTextColor={t.muted}
          style={{
            color: t.ink,
            ...fontStyle(t.font),
            fontSize: 15 * t.scale,
            lineHeight: 22 * t.scale,
            paddingHorizontal: 14,
            paddingTop: 12,
            paddingBottom: 6,
            minHeight: 44 * t.scale,
            maxHeight: 180,
            display: voice && (records || how === "voice") ? "none" : "flex",
          }}
        />
        {target?.signature && text !== "" && (
          <View role="note" aria-label="Your signature">
            <T size={14} muted lines={3} style={{ paddingHorizontal: 12 }}>
              {target.signature}
            </T>
          </View>
        )}
        {props.thread?.alsoIn && (
          <Pressable
            role="checkbox"
            aria-label={`Also show in ${props.thread.alsoIn}`}
            aria-checked={also}
            onPress={() => setAlso(!also)}
            style={{
              flexDirection: "row",
              alignItems: "center",
              gap: 10,
              minHeight: 40,
              paddingHorizontal: 14,
            }}
          >
            <CheckBox on={also} />
            <T size={14}>Also show in {props.thread.alsoIn}</T>
          </Pressable>
        )}
        {records ? (
          <Recorder
            onDone={(data, ms) => {
              setRecords(false);
              if (!data || !ms) return;
              dropVoice();
              if (!voice) setAs(target?.files ? "both" : "text");
              uploads.addVoice(data, ms);
            }}
          />
        ) : (
          <View
            style={{
              flexDirection: "row",
              flexWrap: "wrap",
              alignItems: "center",
              padding: 6,
              paddingTop: 0,
            }}
          >
            <View
              style={{ flexGrow: 1, flexShrink: 1, flexBasis: 150, minWidth: 0, alignItems: "flex-start" }}
            >
              {!attach && targetButton}
            </View>
            <View style={{ flexDirection: "row", alignItems: "center", marginLeft: "auto" }}>
              {mail && <IconButton label="Send later" icon={Clock} onPress={() => setLater(true)} />}
              {onDraft && target && !voice && (
                <>
                  <IconButton
                    label={written ? "Write a different draft" : "Draft a reply"}
                    icon={written ? Redo : Draft}
                    disabled={drafting.busy}
                    onPress={() => draft("")}
                  />
                  {text.trim() !== "" && (
                    <IconButton
                      label="Change the draft"
                      icon={Pencil}
                      active={change !== undefined}
                      disabled={drafting.busy}
                      onPress={() => setChange(change === undefined ? "" : undefined)}
                    />
                  )}
                  {written && (
                    <IconButton
                      label="Remove the draft"
                      icon={Close}
                      onPress={() => {
                        setText("");
                        setWritten(false);
                      }}
                    />
                  )}
                  <View style={{ width: 1, height: 20, marginHorizontal: 4, backgroundColor: t.line }} />
                </>
              )}
              {canPickFiles && !voice && (
                <IconButton label="Attach" icon={Attach} onPress={() => setAttach(true)} />
              )}
              {canRecord() && !voice && target && (target.files || voiceText) && (
                <IconButton label="Record a voice message" icon={Mic} onPress={() => setRecords(true)} />
              )}
              {!voice && (
                <EmojiMenu
                  onPick={(emoji) => {
                    // A browser keeps the cursor in the field. A phone reports it.
                    const field = input.current as { selectionEnd?: number } | null;
                    const at = Math.min(field?.selectionEnd ?? cursor, text.length);
                    putText(text.slice(0, at) + emoji + text.slice(at), at + emoji.length);
                  }}
                />
              )}
              <View style={{ width: 4 }} />
              {sendButton(sendText)}
            </View>
          </View>
        )}
      </View>
      {attach && (
        <AttachSheet
          to={props.to}
          uploads={uploads}
          text={text}
          onText={setText}
          onClose={() => setAttach(false)}
          footer={
            <>
              {replyLine}
              <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
                <View style={{ flex: 1, minWidth: 0, alignItems: "flex-start" }}>{targetButton}</View>
                {sendButton(
                  target && !mail && hasFiles
                    ? sendLabel(
                        target,
                        `${props.thread ? "Reply with" : "Send"} ${countFiles(leaves.length)}`,
                      )
                    : sendText,
                )}
              </View>
            </>
          }
        />
      )}
      {menu.anchor && target && (
        <Popover anchor={menu.anchor} label="Send with" width={320} onClose={menu.close}>
          {props.targets.map((x) => (
            <MenuRow
              key={x.id}
              label={x.label}
              hint={x.from ? `Send with ${x.label} from ${x.from}` : `Send with ${x.label}`}
              detail={route(x)}
              left={mark(x, x.id === target.id)}
              selected={x.id === target.id}
              onPress={() => {
                menu.close();
                pick(x.id);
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
      {people.anchor && mail && <PeopleSheet reply={mail} anchor={people.anchor} onClose={people.close} />}
      {warns && mail && (
        <MailWarning
          reply={mail}
          onSend={() => void send(warns.date, true)}
          onClose={() => setWarns(undefined)}
        />
      )}
      {asks && target && (
        <Sheet title={`Your first message by ${target.label}`} onClose={() => setAsks(undefined)}>
          <T>
            You never wrote to {props.to} by {target.label} from Tutti. The message goes to{" "}
            {target.detail || target.label}
            {target.from ? `, from ${target.from}` : ""}.
          </T>
          <Row end>
            <Button kind="quiet" label="Cancel" onPress={() => setAsks(undefined)} />
            <Button
              kind="solid"
              network={target.network}
              label={`Send by ${target.label}`}
              hint="Send the first message"
              onPress={() => void send(asks.date, true)}
            />
          </Row>
        </Sheet>
      )}
      {later && target && (
        <LaterSheet
          text={
            (how === "voice" ? "" : text.trim()) ||
            leaves.map((p) => (p.file.voice ? "Voice message" : p.file.name)).join(", ")
          }
          target={mail ? { ...target, detail: `To ${mail.who}` } : target}
          disabled={!ready}
          error={error}
          onClose={() => setLater(false)}
          onSend={(date) => void send(date)}
        />
      )}
    </View>
  );
}

/** A message that waits for the end of its uploads. */
function OnItsWay(props: { body: string; list: Pending[]; onStop?: () => void }) {
  const t = useTheme();
  const outline = { borderWidth: 1, borderColor: t.strong, backgroundColor: t.surface };
  return (
    <View role="group" aria-label="On its way" style={{ alignItems: "flex-end", gap: 6 }}>
      {props.list.map((p) => (
        <View
          key={p.key}
          style={{
            ...outline,
            width: 300,
            maxWidth: "90%",
            flexDirection: "row",
            alignItems: "center",
            gap: 12,
            padding: 8,
            borderRadius: 16,
          }}
        >
          <PendingLine noProgress pending={p} />
        </View>
      ))}
      {props.body !== "" && (
        <View
          style={{
            ...outline,
            maxWidth: "90%",
            paddingHorizontal: 14,
            paddingVertical: 10,
            borderRadius: t.radius,
          }}
        >
          <T lines={6}>{props.body}</T>
        </View>
      )}
      <T size={13} muted>
        Sending, {percent(props.list)}%
      </T>
      {props.onStop && <Button label="Stop" onPress={props.onStop} />}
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
            borderRadius: t.radius,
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
          {route(props.target)}
        </T>
      </View>
      <ErrorText text={props.error} />
    </Sheet>
  );
}
