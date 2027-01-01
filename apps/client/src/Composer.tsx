import { type Timestamp, timestampFromDate } from "@bufbuild/protobuf/wkt";
import {
  type ComponentRef,
  type ReactNode,
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { type TextInputKeyPressEvent, useWindowDimensions, View } from "react-native";
import { AddSheet } from "./AddSheet";
import { AddToChat, type Extra } from "./AddToChat";
import { AttachSheet, useExtras } from "./AttachSheet";
import { useActions } from "./actions";
import { api, errorText, useAction } from "./api";
import { summary } from "./change";
import { ignoreLift, onlyTouch } from "./device";
import { type Content, draftOf, isSame, keepDraft, newClientId, onOtherWindow, type Saved } from "./drafts";
import { EmojiMenu, EmojiPickerSheet } from "./Emoji";
import { withEmoji } from "./emoticons";
import {
  canPickFiles,
  canRecord,
  getFile,
  maxFiles,
  OwnRecording,
  type Pending,
  PendingFiles,
  PendingLine,
  percent,
  Recorder,
  type SendAs,
  SpeechOffer,
  uploadedId,
  useUploads,
} from "./files";
import type {
  Attachment,
  LiveWay,
  Message,
  Network,
  Place,
  Receiver,
  Card as RichMessage,
  Team,
} from "./gen/tutti/v1/tutti_pb";
import { HasGifs } from "./gifs";
import { useOffline } from "./hubState";
import {
  Again,
  Attach,
  Check,
  Clock,
  Close,
  Draft,
  Mic,
  Move,
  Next,
  Pencil,
  Plus,
  Send as SendIcon,
} from "./icons";
import {
  BubbleText,
  Button,
  Card,
  CheckLine,
  Chip,
  ChipRow,
  Count,
  Destination,
  ErrorText,
  Field,
  IconButton,
  type InputRef,
  ListRow,
  MediaCard,
  MenuLine,
  MenuRow,
  MomentField,
  Net,
  Popover,
  QuoteBox,
  Row,
  Segments,
  SendBox,
  SendField,
  Sheet,
  T,
  Tap,
  useAnchor,
  useTip,
} from "./kit";
import { giveMyPosition } from "./live";
import { Written } from "./look";
import { MailWarning, PeopleSheet, ReplyLine, useMailReply } from "./mail";
import { type Choice, MentionList, useMentions } from "./mentions";
import { senderOf } from "./names";
import { MissingLanguage } from "./onDevice";
import { onWayEnd, sendAfterUploads, stopWay, useOnWay } from "./onway";
import { PlaceSheet, type Spot } from "./PlaceSheet";
import { PrefsContext, usePrefs } from "./prefs";
import { Swipe } from "./Swipe";
import { useVoiceText, wordsOf } from "./speech";
import { fileNotesWithTime, findTarget, lostDiscussion, readMail, sendsLink } from "./targets";
import { useTheme } from "./theme";
import { sendLaterChoices, whenFull, whenLater } from "./time";
import type { Stopped } from "./Waiting";

export type Target = {
  id: string;
  label: string;
  /** Empty for a team on many networks. */
  network: string;
  /** The name of the group. */
  name?: string;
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
  /** All the networks that a message leaves on. */
  networks: Network[];
  /** The networks that do not keep the clear background of a PNG. */
  fillsClear?: Network[];
  /** True when a place goes as a link to a map. */
  placeLink?: boolean;
  /** How the other person sees a live location. */
  live?: LiveWay;
  /** True when the user never wrote to this person there. */
  first?: boolean;
  /** The subject of the discussion that an email to one person continues. Empty for a new one. */
  discussion?: string;
  /** Set for an email with many people. */
  mail?: Team;
  /** What happens to a message there, when the chat has a timer. */
  timer?: string;
  /** The members that a message can name. */
  names?: Choice[];
};
/** Tells before the message leaves that a picture gets a background. */
const FillsClear = (props: { network: Network }) => (
  <View style={{ paddingHorizontal: 14, paddingBottom: 8 }}>
    <Row gap={8} wrap={false}>
      <Net network={props.network.id} />
      <T size={14}>{props.network.label} fills the background with white.</T>
    </Row>
  </View>
);
/** What a new object puts in the composer. */
export type Put = {
  /** The message that the user answers, and its target. */
  reply?: { to: Message; target: string };
  /** Files that the user dropped on the chat in the list. */
  files?: File[];
  /** The network that the user selected before the chat opened. */
  target?: string;
  /** A message that the user stopped. */
  undo?: Stopped;
  /** A text that the user reads, changes, and sends. */
  text?: string;
  /** A name with its "@" that comes after the text of the field. */
  name?: string;
  /** Opens the live location on this target. */
  live?: string;
};
/** What a composer has already. A new composer of the same chat must not take it again. */
const taken = new WeakSet<Put>();
export type Outgoing = {
  target: string;
  body: string;
  clientId: string;
  sendAt?: Timestamp;
  attachmentIds: string[];
  files: Attachment[];
  replyTo: string;
  alsoInChat: boolean;
  /** The people of an email. Empty for each other message. */
  receivers: Receiver[];
  /** The person who gets an answer to the sender of an email only. */
  onlyAddress?: string;
  /** The subject of a new email to one person. */
  subject?: string;
  mentions: ReturnType<ReturnType<typeof useMentions>["mentions"]>;
  /** A place leaves alone, without a text. */
  place?: Place;
  liveMinutes?: number;
  /** A poll or an event leaves alone too. */
  card?: RichMessage;
};

/** What leaves without the text and the files of the field: a place, a GIF, a poll, or an event. */
export type Alone = {
  /** After an error, the same thing keeps its ID, so the hub does not send it a second time. */
  key: string;
  /** The subject of a new email. */
  subject: string;
  parts: () => Promise<Partial<Outgoing>>;
  /** Runs after the send, with the ID of the message. */
  after?: (id: string) => void;
};

const placeAlone = ({ place, minutes }: Spot): Alone => ({
  key: `${minutes || `${place.latitude},${place.longitude}`}`,
  subject: "Location",
  parts: async () => ({ place, liveMinutes: minutes }),
  after: minutes ? giveMyPosition : undefined,
});

/** What leaves after an answer of the user: the text of the field, or a thing that leaves alone. */
type Waiting = { date?: Date; alone?: Alone };

const noDraft: Saved = { text: "", files: [] };

const touchPlace = { minWidth: 44, minHeight: 44, alignItems: "center", justifyContent: "center" } as const;

export const sendLabel = (x: Target, verb = "Send") =>
  x.people ? `${verb} to ${x.people} people` : `${verb} by ${x.label}`;
const threadTitle = (x: Target) => (x.people ? sendLabel(x, "Reply") : x.label);
/** Where a message goes. Your own address comes first, because only you select it. */
export const route = (x: Target) => (x.from ? `From ${x.from}` : x.detail);
/** The address of a message, and the discussion of an email, for a screen reader. */
function whereOf(x: Target, to: string): string {
  if (x.discussion === undefined) return route(x);
  const from = x.from ? `, from ${x.from}` : "";
  return x.discussion ? `In ${x.discussion}, to ${to}${from}` : `New email to ${to}${from}`;
}

/** How a message reaches the people of a team with many networks. */
export const eachOnTheirs = (phone: boolean) =>
  phone ? "Each on their network" : "Each on their own network";

type Line = { title: string; whole?: boolean; note?: string; danger?: boolean };
/** What the icon of a network does not say. Undefined when the icon is enough. */
function lineOf(x: Target, all: Target[], to: string, phone: boolean): Line | undefined {
  const sameNetwork = all.filter((y) => y.network === x.network);
  const from = x.from ? `, from ${x.from}` : "";
  if (x.people) {
    const place = x.name && sameNetwork.length > 1 ? ` in ${x.name}` : "";
    return {
      title: `To ${x.people} people${place}`,
      note: eachOnTheirs(phone),
    };
  }
  if (x.discussion) return { title: x.discussion, note: `To ${to}${from}` };
  if (x.discussion === "") return { title: "New email", note: `To ${to}, with a new subject${from}` };
  if (x.first && x.network === "email") {
    return { title: `First email to ${to}`, note: route(x.from ? x : { ...x, detail: neverWrote(to) }) };
  }
  if (x.first) return { title: `First message by ${x.label}`, note: route(x) };
  if (x.from) {
    const name = x.from.replace(/^your /, "Your ");
    return { title: name, whole: true, note: [x.label, x.detail].filter(Boolean).join(", ") };
  }
  return x.name && sameNetwork.length > 1 ? { title: x.name, note: x.label } : undefined;
}
/** The time of a message comes after the rest of the note. */
const withTimer = (line: Line, timer: string): Line =>
  line.note
    ? { ...line, whole: true, note: `${line.note.replace(/\.$/, "")}. ${timer}` }
    : { ...line, note: timer };
const neverWrote = (to: string) => `You never sent ${to} an email from Tutti`;

/** For example "Goes to +33600000001." */
function goesTo(x: Target): string {
  const to = x.people
    ? `${x.people} people, each on their own network`
    : x.detail.replace(/^To /, "").replace(/^(The group|Only|All \d|Nobody)/, (s) => s.toLowerCase());
  return `Goes ${to ? `to ${to}` : `by ${x.label}`}${x.from ? `, from ${x.from}` : ""}.`;
}
const changes = ["Shorter", "Warmer", "More formal", "In French", "Add an emoji"];
const waysToSend: { label: string; value: SendAs; share: number }[] = [
  { label: "Voice", value: "voice", share: 1 },
  { label: "Voice and text", value: "both", share: 1.4 },
  { label: "Text", value: "text", share: 1 },
];
const sendVoice = { voice: "Send voice", both: "Send voice and text", text: "Send" };
const countFiles = (n: number) => (n === 1 ? "1 file" : `${n} files`);
export const targetMark = (x: Target, next: boolean) =>
  x.people ? <Count value={x.people} next={next} /> : <Net network={x.network} next={next} />;

export function Composer(props: {
  /** Keeps the text while something else is in its place. */
  hidden?: boolean;
  /** Fills the card around it, which gives the space at the sides and below. */
  inCard?: boolean;
  draftKey: string;
  /** The thread beside this chat has the black button, until this field has a message. */
  besideThread?: boolean;
  /** The first name of the person, "the team", or "the group". */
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
  /** The address of the person who started the discussion of an email, in a thread. */
  sender?: string;
  /** The user selects the network of each message. An answer has the one of its question. */
  asksNetwork?: boolean;
  /** Tells the network that the user writes. The hub looks at the options. */
  onTyping?: (target: string) => void;
  /** Asks the assistant for a text. Undefined when the user stopped the assistant. */
  onDraft?: (target: string, draft: { draft: string; change: string; messageId?: string }) => Promise<string>;
  /** What the assistant wrote by itself. It waits in the field until the user sends it. */
  waiting?: { id: string; text: string; target: string };
}) {
  const t = useTheme();
  const { enterIsSend, composerSwipe, textEmoji, askFirst, spelling, holdSend } = usePrefs();
  const { ready: voiceText, onDevice } = useVoiceText();
  // The first message on a network waits for an answer of the user.
  const [asks, setAsks] = useState<Waiting>();
  const [start] = useState(() => draftOf(props.draftKey) ?? noDraft);
  const [text, setText] = useState(start.text);
  const [picked, setPicked] = useState(start.picked);
  // The next message goes where the last one went. The hub tells the same after
  // it stores the message, and then its default wins again.
  const [sent, setSent] = useState<{ to: string; before?: string; id: string }>();
  const [reply, setReply] = useState(start.reply);
  const [receivers, setReceivers] = useState(start.receivers);
  const [names, setNames] = useState(start.names ?? []);
  const [subject, setSubject] = useState(start.subject ?? "");
  const { networkRules } = useContext(PrefsContext);
  const hasFullQuality = (id?: string) => {
    const network = props.targets.find((x) => x.id === id)?.network;
    return !network || !networkRules[network]?.smallPhotos;
  };
  // A photo of a draft keeps its quality. A draft without files has no choice.
  const uploads = useUploads(
    start.files,
    start.files.length > 0 && start.small !== undefined ? !start.small : undefined,
    hasFullQuality(start.picked ?? props.defaultTarget),
  );
  const [also, setAlso] = useState(false);
  const [records, setRecords] = useState(false);
  const [as, setAs] = useState<SendAs>(start.as ?? "both");
  // The text comes from the recording. The words are what the hub heard.
  const [spoken, setSpoken] = useState(start.spoken ?? false);
  const [words, setWords] = useState<{ key: string; text?: string; error?: string; missing?: string }>();
  const [adds, setAdds] = useState(false);
  const [emojis, setEmojis] = useState(false);
  const [attach, setAttach] = useState(false);
  const [locates, setLocates] = useState<"place" | "live">();
  const [extra, setExtra] = useState<{ start: Extra; card?: RichMessage }>();
  // The user pressed the button before the end of an upload.
  const onWay = useOnWay(props.draftKey);
  const [failed, setFailed] = useState(start.error ?? "");
  // The text that the assistant wrote, and the panel that changes it.
  const [written, setWritten] = useState(false);
  const [offered, setOffered] = useState<{ id: string; text: string }>();
  // The user selected where the next message goes, or opened the chat with something for the
  // field, so a draft of the assistant does not change it.
  const [chose, setChose] = useState(
    start.picked !== undefined || (props.put !== undefined && !taken.has(props.put)),
  );
  const [change, setChange] = useState<string>();
  const drafting = useAction();
  const offline = useOffline();
  const [later, setLater] = useState(false);
  const [focus, setFocus] = useState(false);
  const clientId = useRef(start.clientId ?? newClientId());
  const [cursor, setCursor] = useState(text.length);
  const lastTyping = useRef(0);
  const box = useRef<ComponentRef<typeof View>>(null);
  const menu = useAnchor(box);
  const { run, error, busy } = useAction();
  const chat = props.thread?.chat;
  // Set after the user stopped the message, or after a different window sent or
  // removed its draft. The same message keeps its ID, so the hub does not send
  // it a second time. A changed one is new, and the hub must not take it for the
  // one that left.
  const possiblySent = useRef(start.possiblySent);
  const shows: Content = {
    text,
    subject,
    target: picked,
    files: uploads.list.map((p) => p.file.id || p.key),
  };
  const latest = useRef(shows);
  latest.current = shows;
  useEffect(
    () =>
      onOtherWindow(() => {
        if (draftOf(props.draftKey)?.clientId !== clientId.current) possiblySent.current ??= latest.current;
      }),
    [props.draftKey],
  );
  useEffect(() => {
    if (!possiblySent.current || isSame(possiblySent.current, latest.current)) return;
    possiblySent.current = undefined;
    clientId.current = newClientId();
  }, [text, subject, picked, uploads.list]);
  // The subject counts only while the user writes a new email.
  const hasSubject = subject !== "" && Boolean(readMail(picked ?? "").newEmail);
  const isOffered = text !== "" && text === offered?.text;
  useEffect(() => {
    if ((text && !isOffered) || uploads.list.length > 0 || reply || hasSubject) {
      keepDraft(props.draftKey, {
        text,
        picked,
        files: uploads.list,
        reply,
        as,
        spoken,
        small: !uploads.full,
        clientId: clientId.current,
        possiblySent: possiblySent.current,
        receivers,
        subject: subject || undefined,
        names,
        chat,
      });
    } else keepDraft(props.draftKey);
  }, [
    props.draftKey,
    chat,
    text,
    isOffered,
    picked,
    uploads.list,
    uploads.full,
    reply,
    as,
    spoken,
    receivers,
    subject,
    hasSubject,
    names,
  ]);

  const voice = uploads.list.find((p) => p.file.voice);
  // When nothing writes the text, a recording has no words to choose from.
  const how = !voice || !voiceText ? "both" : as;
  const leaves = how === "text" ? uploads.list.filter((p) => p !== voice) : uploads.list;
  const wantsWords = voice && voiceText && how !== "voice" && text === "" && words?.key !== voice.key;
  const voiceKey = voice?.key ?? "";
  // The device has the sound before the hub, and also without a connection.
  const askWords = wantsWords && Boolean((onDevice && voice.data) || voice.file.id);
  const waitsForWords = wantsWords && (askWords || !voice.error);
  const recorded = useRef(voice);
  recorded.current = voice;
  useEffect(() => {
    const p = recorded.current;
    if (!askWords || !p) return;
    let current = true;
    const recording = {
      file: p.file,
      sound: async () => p.data ?? getFile(p.file.id),
      hubId: () => uploadedId(p),
    };
    wordsOf(recording, onDevice).then(
      (said) => {
        if (!current) return;
        setWords({ key: voiceKey, text: said });
        setText(said);
        setSpoken(said !== "");
      },
      (e) => {
        if (!current) return;
        const missing = e instanceof MissingLanguage ? e.language : undefined;
        setWords({ key: voiceKey, error: errorText(e), missing });
      },
    );
    return () => {
      current = false;
    };
  }, [askWords, onDevice, voiceKey]);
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
    setChose(false);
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
  const target = findTarget(props.targets, picked ?? defaultTarget);
  const fullQuality = hasFullQuality(target?.id);
  useEffect(() => {
    // Nothing changes in a message that waits for its files.
    if (!onWay) uploads.follow(fullQuality);
  }, [fullQuality, onWay]);
  const many = props.targets.length > 1;
  const isLost = !reply && defaultTarget !== undefined && lostDiscussion(props.targets, picked);
  const noNetwork = many && (isLost || (Boolean(props.asksNetwork) && picked === undefined));
  const selectPlace = isLost ? "Select a discussion" : "Select a network";
  // A draft fixes its target, with the discussion of an email. If a different
  // message arrives while you type, the text must not go to its place.
  const fixed = hasDraft && defaultTarget !== undefined && !noNetwork ? target?.id : undefined;
  useEffect(() => {
    if (fixed) setPicked(fixed);
  }, [fixed, picked]);
  const mail = useMailReply(
    noNetwork ? undefined : target?.mail,
    props.sender ?? reply?.senderAddress,
    receivers,
    setReceivers,
  );
  const mailTo = {
    receivers: mail?.list ?? [],
    onlyAddress: mail && (mail.only?.[0]?.address ?? ""),
  };
  const people = useAnchor();
  const [warns, setWarns] = useState<Waiting>();
  // The user writes the subject of a new email. An answer has the one of its question.
  const starts = target?.discussion === "" && !reply && !noNetwork;
  const noFiles =
    leaves.length > 0 && target !== undefined && !target.files && !target.networks.some(sendsLink);
  const canLeave =
    defaultTarget !== undefined && target !== undefined && (!mail || mail.ready) && !onWay && !busy;
  const ready =
    canLeave &&
    ((how !== "voice" && text.trim() !== "") || leaves.length > 0) &&
    !(wantsWords && !voice.error) &&
    leaves.every((p) => !p.error) &&
    leaves.length <= maxFiles &&
    !noFiles;
  // An answer stays on the network of its question.
  const pick = (id: string) => {
    setPicked(id);
    setChose(true);
    if (id !== target?.id) setReply(undefined);
  };

  const send = async (date?: Date, sure = false, alone?: Alone) => {
    if (!(alone ? canLeave : ready) || !target) return;
    if (noNetwork) {
      setLater(false);
      return void menu.open();
    }
    setAttach(false);
    setLocates(undefined);
    setExtra(undefined);
    if (askFirst && target.first && !sure) {
      setLater(false);
      setAsks({ date, alone });
      return;
    }
    setAsks(undefined);
    if (mail?.warning && !sure) {
      setLater(false);
      setWarns({ date, alone });
      return;
    }
    setWarns(undefined);
    setFailed("");
    if (alone) return sendAlone(target.id, alone);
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
      ...mailTo,
      subject: starts ? subject.trim() : undefined,
    };
    const { onSend } = props;
    const sendWith = (attachmentIds: string[]) =>
      onSend({ ...message, attachmentIds, files: leaves.map((p) => p.file) });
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

  const aloneId = useRef({ of: "", id: "" });
  /** The text and the files of the field stay there. */
  const sendAlone = async (to: string, alone: Alone) => {
    const of = `${to} ${alone.key}`;
    if (aloneId.current.of !== of) aloneId.current = { of, id: newClientId() };
    let id = "";
    const clientId = aloneId.current.id;
    const ok = await run(async () => {
      const message = { target: to, body: "", mentions: [], attachmentIds: [], files: [], alsoInChat: also };
      const answers = { replyTo: reply?.id ?? "", ...mailTo };
      const sent = {
        ...message,
        ...answers,
        clientId,
        subject: starts ? subject.trim() || alone.subject : undefined,
        ...(await alone.parts()),
      };
      id = (await props.onSend(sent)).messageId;
    });
    if (!ok) return;
    aloneId.current = { of: "", id: "" };
    alone.after?.(id || clientId); // The hub gives no ID to a message that waits here.
    setReply(undefined);
    if (!hasDraft) {
      setPicked(undefined);
      setSubject("");
    }
    if (to !== hubTarget) setSent({ to, before: hubTarget, id });
  };

  /** Makes the field ready for the next message. */
  const left = (to: string, id: string, rest: string, typed?: string) => {
    possiblySent.current = undefined;
    clientId.current = newClientId();
    keepDraft(props.draftKey);
    // The field stays open while the message leaves. What the user wrote after it stays.
    const after = (now: string) => {
      if (typed === undefined || now === typed) return rest;
      return !rest && now.startsWith(typed) ? now.slice(typed.length).trimStart() : now;
    };
    setText(after);
    setSubject("");
    setSpoken(false);
    setWords(undefined);
    setAs("both");
    uploads.clear();
    setReply(undefined);
    setWritten(false);
    setOffered(undefined);
    setChose(false);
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

  const input = useRef<InputRef>(null);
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
      const { message: m, target: from, clientId: id } = put.undo;
      if (id) {
        clientId.current = id;
        possiblySent.current = {
          text: m.body,
          subject: m.subject,
          target: from,
          files: m.attachments.map((f) => f.id),
        };
      }
      setSubject(m.subject);
      setText((old) => [m.body, old].filter(Boolean).join("\n"));
      setList((old) => [...m.attachments.map((file) => ({ key: file.id, file })), ...old]);
      if (m.attachments.some((a) => a.voice)) setAs(m.body ? "both" : "voice");
      setPicked(from);
      if (m.place) setLocates(m.live ? "live" : "place");
      if (m.card) setExtra({ start: m.card.event ? "event" : "poll", card: m.card });
    }
    if (put.live) {
      setPicked(put.live);
      setLocates("live");
    }
    if (put.name) setText((old) => `${old.trimEnd()} ${put.name} `.trimStart());
    if (put.text) setText((old) => [old, put.text].filter(Boolean).join("\n"));
    if (put.target) {
      setPicked(put.target);
      setChose(true);
    }
    if (put.files) paste.current(put.files);
    if (!put.live) input.current?.focus();
  }, [put, setList, props.draftKey]);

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
  // In a thread, each press writes another draft, and the field is enough to change it.
  const drafted = written && !props.thread;
  const draft = (what: string, messageId?: string) => {
    if (!onDraft || !target) return;
    void drafting.run(async () => {
      const body = await onDraft(target.id, { draft: what ? text : "", change: what, messageId });
      // The assistant never replaces a text that the user wrote in that time.
      if (latestText.current !== text) return;
      setText(body);
      setWritten(true);
      setChange(undefined);
    });
  };

  const onGif = useContext(HasGifs) ? () => setExtra({ start: "gif" }) : undefined;
  const addEmoji = (emoji: string) => {
    // A browser keeps the cursor in the field. A phone reports it.
    const field = input.current as { selectionEnd?: number } | null;
    const at = Math.min(field?.selectionEnd ?? cursor, text.length);
    putText(text.slice(0, at) + emoji + text.slice(at), at + emoji.length);
  };

  const { waiting } = props;
  const waitingId = waiting?.id;
  const offer = useRef(() => {});
  offer.current = () => {
    // What the user put in the field stays, and its text is no longer the one of the assistant.
    const free =
      (text === "" || isOffered) && !hasFiles && !reply && !records && !locates && !extra && !chose;
    setOffered(free ? waiting : undefined);
    if (!free || (!waiting && !isOffered)) return;
    setText(waiting?.text ?? "");
    setPicked(waiting?.target);
    setWritten(Boolean(waiting));
  };
  useEffect(() => offer.current(), [waitingId]);
  const removeDraft = () => {
    setText("");
    setWritten(false);
    if (offered) void drafting.run(() => api.dismissRun({ runId: offered.id }));
    setOffered(undefined);
  };

  const extras = useExtras();
  const nextTarget = (by: number) => {
    const at = props.targets.findIndex((x) => x.id === target?.id);
    const to = props.targets[(at + by + props.targets.length) % props.targets.length];
    if (to) pick(to.id);
  };
  useActions([
    { id: "write", run: () => input.current?.focus() },
    ...(many && !onWay ? [{ id: "next-target", run: () => nextTarget(1) }] : []),
    ...(ready && !onWay ? [{ id: "send", run: () => void send() }] : []),
    ...(target && !onWay ? [{ id: "send-later", run: () => setLater(true) }] : []),
    ...(target && canPickFiles && !voice && !onWay ? [{ id: "attach", run: () => setAttach(true) }] : []),
    ...(target && !onWay
      ? [
          { id: "location", run: () => setLocates("place") },
          ...extras.map((x) => ({ id: x.id, run: () => setExtra({ start: x.id }) })),
        ]
      : []),
    ...(target && onDraft && !voice && !onWay
      ? [
          { id: "draft", run: (messageId?: string) => draft("", messageId) },
          ...(written ? [{ id: "redraft", run: () => draft("") }] : []),
        ]
      : []),
    // A team can have two groups on one network. The first one wins.
    ...(onWay ? [] : props.targets)
      .filter((x, i, all) => x.network && all.findIndex((y) => y.network === x.network) === i)
      .map((x) => ({ id: `send:${x.network}`, run: () => pick(x.id) })),
  ]);
  const swipe = (by: number) =>
    composerSwipe && many ? { label: "Network", icon: Move, run: () => nextTarget(by) } : undefined;

  const phone = useWindowDimensions().width < 600;
  // A person who wrote to you there is no surprise, also before your first answer.
  const first = Boolean(target?.first) && !props.messages?.some((m) => m.network === target?.network);
  const { to } = props;
  // An answer shows its question, and not the discussion that a new email continues.
  const shownTarget = target && { ...target, first, discussion: reply ? undefined : target.discussion };
  // It tells before the send that a link leaves, and its button also when it ends.
  const filesText =
    leaves.length === 0 || !target || noNetwork
      ? ""
      : noFiles
        ? `${target.label} cannot carry files`
        : fileNotesWithTime(target.networks);
  const linkDays = target?.networks.find(sendsLink)?.fileLinkDays;
  const usualLine = (x: Target): Line | undefined => {
    if (noNetwork) return { title: selectPlace };
    // The icon tells the discussion of an email, and its menu changes it. With many accounts, the
    // user must see the one that the email leaves from.
    const iconIsEnough = Boolean(x.discussion) && !x.from;
    const usual = iconIsEnough ? undefined : lineOf(x, props.targets, to, phone);
    const known = props.thread ? { title: threadTitle(x), note: route(x) } : usual;
    const shown = known && filesText ? { ...known, note: filesText, danger: noFiles } : known;
    return x.timer ? withTimer(shown ?? { title: x.label, note: filesText }, x.timer) : shown;
  };
  const line = shownTarget && !mail ? usualLine(shownTarget) : undefined;
  const placeLabel = !shownTarget
    ? ""
    : noNetwork
      ? `${selectPlace}. Change`
      : [
          sendLabel(shownTarget, props.thread && "Reply"),
          filesText.replace(/\.$/, "") || whereOf(shownTarget, to),
          shownTarget.timer,
          "Change",
        ]
          .filter(Boolean)
          .join(". ");
  // A pointer on the icon tells the address or the discussion, which the menu also shows.
  const tip =
    shownTarget && !noNetwork ? [shownTarget.label, whereOf(shownTarget, to)].filter(Boolean).join(". ") : "";
  useTip(menu.ref, tip);
  /** The icon of the place where the message goes. It opens the list of the networks. */
  const targetButton = () =>
    target &&
    (many || !mail) && (
      <Swipe touchOnly right={swipe(-1)} left={swipe(1)} style={{ maxWidth: "100%" }}>
        <Tap
          ref={menu.ref}
          corner="control"
          aria-haspopup="menu"
          label={placeLabel}
          onPress={menu.open}
          style={{
            maxWidth: "100%",
            minWidth: 44,
            minHeight: 44,
            flexDirection: "row",
            alignItems: "center",
            justifyContent: "center",
            gap: 10,
            paddingHorizontal: filesText ? 8 : 0,
            paddingVertical: 2,
          }}
        >
          {/* The people of an email are above the text, with the icon of the next message. */}
          {targetMark(target, !mail && !noNetwork)}
          {filesText !== "" && (
            <T size={14} weight="medium" danger={noFiles} lines={noFiles ? 2 : 1} style={{ flexShrink: 1 }}>
              {linkDays ? "Sends a link" : filesText}
            </T>
          )}
        </Tap>
      </Swipe>
    );
  /** The same icon, for a thing that leaves alone. */
  const networkMark = (x: Target) => (
    <Tap
      ref={menu.ref}
      corner="control"
      aria-haspopup="menu"
      label={noNetwork ? selectPlace : `Goes by ${x.label}. Change`}
      onPress={menu.open}
      style={touchPlace}
    >
      {targetMark(x, !noNetwork)}
    </Tap>
  );
  /** The same icon, for a place. Each press takes the next target, when there is one. */
  const nextMark = (x: Target) =>
    many ? (
      <Tap
        corner="control"
        label={`Goes by ${x.label}. Change`}
        onPress={() => nextTarget(1)}
        style={touchPlace}
      >
        {targetMark(x, true)}
      </Tap>
    ) : (
      <View style={touchPlace}>{targetMark(x, true)}</View>
    );
  /** The place where the message goes, above the text. It opens the same list. */
  const targetLine = (shown: Line, behind = false) =>
    target && (
      <Swipe touchOnly right={swipe(-1)} left={swipe(1)}>
        <Tap
          ref={behind ? undefined : menu.ref}
          corner="bar"
          aria-haspopup="menu"
          label={placeLabel}
          onPress={menu.open}
          style={{
            flexDirection: "row",
            alignItems: "center",
            gap: 10,
            minHeight: 50,
            paddingHorizontal: 14,
            paddingVertical: 4,
          }}
        >
          <Destination mark={targetMark(target, !behind && !noNetwork)} {...shown} />
        </Tap>
      </Swipe>
    );
  /** The people who get an email. */
  const replyLine = (place: { above?: boolean; behind?: boolean }) =>
    mail &&
    target && (
      <ReplyLine
        reply={mail}
        anchor={place.behind ? undefined : people.ref}
        open={people.open}
        expanded={people.anchor !== undefined}
        {...place}
      />
    );
  const sendText = noNetwork
    ? selectPlace
    : mail?.ready
      ? `Send by email to ${mail.who}`
      : target && !mail
        ? sendLabel(target, props.thread ? "Reply" : voice && voiceText ? sendVoice[how] : undefined)
        : "Send";
  const sendButton = (label: string, strong: boolean) => (
    <IconButton
      solid
      strong={strong}
      round
      label={label}
      icon={SendIcon}
      disabled={!ready}
      second={props.besideThread}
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

  // Something beside the chat, or above it, sends the next message.
  const aside = attach || Boolean(extra ?? locates);
  const pad = phone ? 10 : 14;
  const side = phone ? 12 : props.thread || target?.mail || target?.timer ? 16 : 28;
  // The buttons of the row are higher than wide, so that all of them fit on a phone.
  const width = phone ? 44 : 38;
  // The buttons of a draft are nearer to each other, so that all of them fit on a phone.
  const draftWidth = phone ? 40 : width;
  const lineHeight = Math.round(15 * t.scale * 1.45);
  const speaks = Boolean(voice && !records && voiceText);
  // On a phone, a chat with many people keeps the space for its messages.
  const isLow = phone && Boolean(mail || props.thread || target?.name || target?.people);

  return (
    <View
      {...(!props.hidden && !props.inCard && { dataSet: { composer: "" } })}
      style={{
        display: props.hidden ? "none" : "flex",
        paddingHorizontal: props.inCard ? 0 : side,
        paddingBottom: props.inCard ? 0 : phone ? 28 : 20,
        gap: 6,
      }}
    >
      <ErrorText text={error || failed || drafting.error} />
      {change !== undefined && (
        <View
          role="region"
          aria-label="Change the draft"
          style={{
            gap: 10,
            padding: pad,
            marginBottom: 4,
            borderRadius: 18,
            borderWidth: 1,
            borderColor: t.line,
            backgroundColor: t.panel,
          }}
        >
          <View style={{ flexDirection: "row", alignItems: "center" }}>
            <View style={{ flex: 1 }}>
              <T bold>What should change?</T>
            </View>
            <IconButton label="Close the changes" icon={Close} onPress={() => setChange(undefined)} />
          </View>
          <View style={{ flexDirection: "row", gap: 8 }}>
            <Field
              autoFocus
              hideLabel
              low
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
          <ChipRow side={pad}>
            {changes.map((c) => (
              <Chip key={c} label={c} selected={false} onPress={() => draft(c)} />
            ))}
          </ChipRow>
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
      <SendBox ref={box} hidden={Boolean(onWay)}>
        {replyLine({ above: true, behind: aside })}
        {line && (
          <View aria-hidden={aside} style={{ borderBottomWidth: 1, borderColor: t.line }}>
            {targetLine(line, aside)}
          </View>
        )}
        {starts && (
          <SendField
            multiline={false}
            label="Subject"
            placeholder="Subject"
            value={subject}
            onChangeText={(v) => {
              setSubject(v);
              if (target) pick(target.id);
            }}
            style={{ paddingBottom: 12, borderBottomWidth: 1, borderColor: t.line }}
          />
        )}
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
              <QuoteBox name={senderOf(reply)} body={summary(reply)} color={t.ink} />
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
          list={attach ? [] : uploads.list.filter((p) => p !== voice)}
          onRemove={uploads.remove}
          onRetry={uploads.retry}
        />
        {leaves.some((p) => p.file.clear && p.file.mediaType === "image/png") &&
          target?.fillsClear?.map((n) => <FillsClear key={n.id} network={n} />)}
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
          <View style={{ gap: 12, paddingHorizontal: 12 }}>
            <View role="group" aria-label="Send as">
              <Segments fill high options={waysToSend} value={how} onChange={setAs} />
            </View>
            {how !== "voice" && words?.missing && (
              <SpeechOffer language={words.missing} onDone={() => setWords(undefined)} />
            )}
            {how !== "voice" && !words?.missing && (
              <View style={{ paddingHorizontal: 4 }} aria-busy={waitsForWords}>
                {words?.error ? (
                  <ErrorText text={words.error} />
                ) : (
                  <T size={13} muted>
                    {waitsForWords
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
        <Written email={Boolean(mail)}>
          <SendField
            ref={input}
            label={props.thread ? "Reply in this thread" : "Message"}
            {...naming.field}
            spellCheck={spelling}
            rows={1}
            value={attach ? "" : text} // The panel has it.
            onChangeText={(v) => {
              setText(v);
              // The browser moves the cursor before it tells the new text.
              setCursor((input.current as { selectionEnd?: number } | null)?.selectionEnd ?? v.length);
              if (!v) setWritten(false);
              if (v && target && !noNetwork && Date.now() - lastTyping.current > 4000) {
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
                    : `Message to ${to}`
            }
            style={{
              lineHeight,
              paddingTop: speaks ? 4 : 12,
              // It has two lines, also before the first letter.
              minHeight: (isLow ? 1 : 2) * lineHeight + (speaks ? 6 : 14),
              display: voice && (records || how === "voice") ? "none" : "flex",
            }}
          />
        </Written>
        {target?.signature && text !== "" && (
          <View role="note" aria-label="Your signature">
            <T size={14} muted lines={3} style={{ paddingHorizontal: 16 }}>
              {target.signature}
            </T>
          </View>
        )}
        {props.thread?.alsoIn && (
          <View style={{ paddingHorizontal: 16 }}>
            <CheckLine label={`Also show in ${props.thread.alsoIn}`} on={also} onChange={setAlso} />
          </View>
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
              paddingTop: 4,
            }}
          >
            {!line && (
              <View style={{ flex: 1, minWidth: mail && !many ? 0 : 44, alignItems: "flex-start" }}>
                {aside ? target && !mail && <Behind>{targetMark(target, false)}</Behind> : targetButton()}
              </View>
            )}
            <View
              style={{
                flexShrink: 1,
                flexDirection: "row",
                flexWrap: "wrap",
                justifyContent: "flex-end",
                alignItems: "center",
                marginLeft: "auto",
              }}
            >
              {(onDraft || drafted) && target && !voice && (
                <View
                  role="group"
                  aria-label={written ? "Draft by the assistant" : "The assistant"}
                  style={{ flexDirection: "row", alignItems: "center" }}
                >
                  {onDraft && (
                    <IconButton
                      label={
                        offline
                          ? "Draft a reply. Needs your Tutti server"
                          : drafted
                            ? "Another draft"
                            : "Draft a reply"
                      }
                      tip={drafted ? "Draft by the assistant. Write another" : undefined}
                      icon={drafted ? Again : Draft}
                      width={draftWidth}
                      disabled={drafting.busy || offline}
                      onPress={() => draft("")}
                    />
                  )}
                  {onDraft && drafted && (
                    <IconButton
                      label="Change the draft"
                      tip="Change the draft"
                      icon={Pencil}
                      width={draftWidth}
                      active={change !== undefined}
                      disabled={drafting.busy}
                      onPress={() => setChange(change === undefined ? "" : undefined)}
                    />
                  )}
                  {drafted && (
                    <IconButton
                      label="Clear the draft"
                      tip="Clear the draft"
                      icon={Close}
                      width={draftWidth}
                      onPress={removeDraft}
                    />
                  )}
                  <View style={{ width: 1, height: 20, marginHorizontal: 4, backgroundColor: t.line }} />
                </View>
              )}
              {phone && !voice && (
                <IconButton label="Add" icon={Plus} width={width} onPress={() => setAdds(true)} />
              )}
              {!phone && canPickFiles && !voice && (
                <IconButton label="Attach" icon={Attach} width={width} onPress={() => setAttach(true)} />
              )}
              {!phone && !voice && (
                <EmojiMenu stays action="emoji" width={width} around={box} onPick={addEmoji} onGif={onGif} />
              )}
              {canRecord() && !voice && !(phone && drafted) && target && (target.files || voiceText) && (
                <IconButton
                  label="Record a voice message"
                  tip="Record a voice message"
                  icon={Mic}
                  width={width}
                  onPress={() => setRecords(true)}
                />
              )}
              <View style={{ paddingLeft: 4 }}>
                {aside ? (
                  <Behind round>
                    <SendIcon color={t.ink} />
                  </Behind>
                ) : (
                  sendButton(sendText, !props.besideThread && (!mail || mail.ready))
                )}
              </View>
            </View>
          </View>
        )}
      </SendBox>
      {adds && (
        <AddSheet
          onFiles={
            canPickFiles
              ? (files) => {
                  uploads.addFiles(files);
                  setAttach(true);
                }
              : undefined
          }
          onEmoji={() => setEmojis(true)}
          onExtra={(start) => setExtra({ start })}
          onLocation={() => setLocates("place")}
          onLater={() => setLater(true)}
          onDraft={onDraft && !offline ? () => draft("") : undefined}
          onClose={() => setAdds(false)}
        />
      )}
      {emojis && (
        <EmojiPickerSheet
          onPick={(emoji) => {
            setEmojis(false);
            addEmoji(emoji);
          }}
          onGif={
            onGif &&
            (() => {
              setEmojis(false);
              onGif();
            })
          }
          onClose={() => setEmojis(false)}
        />
      )}
      {attach && (
        <AttachSheet
          to={to}
          uploads={uploads}
          text={text}
          onText={setText}
          onLocation={() => {
            setAttach(false);
            setLocates("place");
          }}
          onExtra={(start) => {
            setAttach(false);
            setExtra({ start });
          }}
          onClose={() => setAttach(false)}
          footer={
            <View
              style={{
                flexDirection: "row",
                flexWrap: "wrap",
                justifyContent: "flex-end",
                alignItems: "center",
                gap: 8,
              }}
            >
              {mail && (
                // The people and their buttons need this width. Without it, they have their own row.
                <View
                  style={{ flexGrow: 1, flexShrink: 1, flexBasis: many ? "100%" : mail.list ? 260 : 340 }}
                >
                  {replyLine({})}
                </View>
              )}
              {(many || !mail) && (
                <View
                  style={line ? { flexBasis: "100%" } : { flex: 1, minWidth: 0, alignItems: "flex-start" }}
                >
                  {line ? targetLine(line) : targetButton()}
                </View>
              )}
              {sendButton(
                target && !mail && !noNetwork && hasFiles
                  ? sendLabel(target, `${props.thread ? "Reply with" : "Send"} ${countFiles(leaves.length)}`)
                  : sendText,
                false,
              )}
            </View>
          }
        />
      )}
      {locates && shownTarget && (
        <PlaceSheet
          to={to}
          target={shownTarget}
          live={locates === "live"}
          network={noNetwork ? networkMark(shownTarget) : nextMark(shownTarget)}
          onSend={(spot) => void send(undefined, false, placeAlone(spot))}
          onClose={() => setLocates(undefined)}
        />
      )}
      {extra && target && (
        <AddToChat
          {...extra}
          to={to}
          target={target}
          answers={reply !== undefined || props.thread !== undefined}
          needsNetwork={noNetwork ? selectPlace : undefined}
          network={networkMark(target)}
          onSend={(x) => void send(undefined, false, x)}
          onClose={() => setExtra(undefined)}
        />
      )}
      {menu.anchor && target && (
        <Popover
          anchor={menu.anchor}
          label="Send with"
          width={300}
          gap={8}
          padding={10}
          radius={18}
          onClose={menu.close}
        >
          {props.targets.map((x) => {
            const discussion = x.discussion === undefined ? undefined : lineOf(x, props.targets, to, phone);
            return (
              <MenuRow
                key={x.id}
                label={discussion?.title ?? x.label}
                hint={discussion ? whereOf(x, to) : `Send with ${x.label}${x.from ? ` from ${x.from}` : ""}`}
                detail={discussion?.note ?? route(x)}
                height={48}
                size={14}
                left={targetMark(x, x.id === target.id && !noNetwork)}
                selected={x.id === target.id && !noNetwork}
                onPress={() => {
                  menu.close();
                  pick(x.id);
                }}
              />
            );
          })}
          <MenuLine />
          <MenuRow
            label="Send later"
            height={44}
            size={14}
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
          onSend={() => void send(warns.date, true, warns.alone)}
          onClose={() => setWarns(undefined)}
        />
      )}
      {asks && target && (
        <Sheet title={`Your first message by ${target.label}`} onClose={() => setAsks(undefined)}>
          <T>
            You never wrote to {to} by {target.label} from Tutti. The message goes to{" "}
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
              onPress={() => void send(asks.date, true, asks.alone)}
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
          to={to}
          target={mail ? { ...target, detail: mail.list ? `To ${mail.who}` : "" } : target}
          disabled={!ready}
          error={error}
          onClose={() => setLater(false)}
          onSend={(date) => void send(date)}
        />
      )}
    </View>
  );
}

/** A button of the bar while the message leaves from the files. It does nothing. */
function Behind(props: { children: ReactNode; round?: boolean }) {
  const t = useTheme();
  return (
    <View
      aria-hidden
      style={{
        width: 44,
        height: 44,
        borderRadius: 22,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: props.round ? t.soft : "transparent",
      }}
    >
      {props.children}
    </View>
  );
}

/** A message that waits for the end of its uploads. */
function OnItsWay(props: { body: string; list: Pending[]; onStop?: () => void }) {
  return (
    <View role="group" aria-label="On its way" style={{ alignItems: "flex-end", gap: 6 }}>
      {props.list.map((p) => (
        <MediaCard key={p.key}>
          <PendingLine noProgress pending={p} />
        </MediaCard>
      ))}
      {props.body !== "" && (
        <View style={{ maxWidth: "90%" }}>
          <BubbleText kind="waits" lines={6}>
            {props.body}
          </BubbleText>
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
  /** The first name of the person, "the team", or "the group". */
  to: string;
  target: Target;
  disabled: boolean;
  error: string;
  onClose: () => void;
  onSend: (date: Date) => void;
}) {
  const t = useTheme();
  const [choices] = useState(sendLaterChoices);
  const [at, setAt] = useState(choices.length - 1); // Tomorrow morning.
  const [custom, setCustom] = useState("");
  const own = at === choices.length;
  const chosen = own ? new Date(custom) : choices[at]?.date;
  // The hub refuses a past time. Say it before the user presses the button.
  const date = chosen && chosen.getTime() > Date.now() ? chosen : undefined;
  const tick = (i: number) => (i === at ? <Check color={t.ink} /> : <Next color={t.ink} />);
  return (
    <Sheet title="Send later" onClose={props.onClose}>
      {props.text ? (
        <BubbleText kind="later" lines={6}>
          {props.text}
        </BubbleText>
      ) : (
        <T muted>Write the message first.</T>
      )}
      <Card>
        {choices.map((c, i) => (
          <ListRow
            key={c.label}
            title={c.label}
            subtitle={whenFull(c.date)}
            selected={i === at}
            right={tick(i)}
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
      {own && <MomentField label="Date and time" value={custom} onChange={setCustom} />}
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
        <T size={13} muted>
          {goesTo(props.target)} If you write to {props.to} before then, Tutti asks again.
        </T>
      </View>
      <ErrorText text={props.error} />
    </Sheet>
  );
}
