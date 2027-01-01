import { create, type DescMessage, fromJson, type JsonValue, toJson } from "@bufbuild/protobuf";
import { useEffect, useRef, useSyncExternalStore } from "react";
import { api, isUnlocked } from "./api";
import type { Pending, SendAs } from "./files";
import {
  AttachmentSchema,
  type Message,
  MessageSchema,
  type Receiver,
  ReceiverSchema,
} from "./gen/tutti/v1/tutti_pb";
import { keptName } from "./kept";

/** The hub never sends two messages with the same value. */
export const newClientId = () => `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;

/** A name in the text, and the member that the user selected for it. */
export type NamePick = { at: number; id: string };

/** What makes two messages the same one. A draft of an older version has no subject. */
export type Content = { text: string; subject?: string; target?: string; files: string[] };

/** Tells if a target is this place, or a discussion in it. */
const isIn = (target = "", place = "") => !place || target === place || target.startsWith(`${place}/`);

/** A target or a discussion that the user did not select yet is not a change. */
export const isSame = (a: Content, b: Content) =>
  a.text === b.text &&
  (a.subject ?? "") === (b.subject ?? "") &&
  a.files.join() === b.files.join() &&
  (isIn(a.target, b.target) || isIn(b.target, a.target));

/** A message that the user did not send. */
export type Saved = {
  text: string;
  picked?: string;
  files: Pending[];
  reply?: Message;
  /** How a recording leaves. */
  as?: SendAs;
  /** The text comes from the recording. */
  spoken?: boolean;
  /** The user turned the full quality of the photos off. */
  small?: boolean;
  /** Why the message did not leave while its chat was closed. */
  error?: string;
  clientId?: string;
  /** What the hub possibly has with this client ID. A changed message needs a new one. */
  possiblySent?: Content;
  /** The people that the user selected for an email, and the team of the email. */
  receivers?: { team: string; list: Receiver[] };
  /** The subject of a new email. */
  subject?: string;
  /** Two members can have one name. */
  names?: NamePick[];
  /** The chat of a thread. The draft of a chat has it as its key. */
  chat?: string;
  /** Stays in memory only, because its thread can be in a hidden chat. */
  secret?: boolean;
  /** The last space that had the chat in its list. */
  space?: string;
};

type Written = Pick<
  Saved,
  | "text"
  | "picked"
  | "clientId"
  | "possiblySent"
  | "subject"
  | "as"
  | "spoken"
  | "small"
  | "names"
  | "chat"
  | "space"
> & {
  reply?: JsonValue;
  files?: JsonValue[];
  receivers?: { team: string; list: JsonValue[] };
};

const drafts = new Map<string, Saved>();
const watchers = new Set<() => void>();
// They learn that a different window changed a draft.
const others = new Set<() => void>();
const name = () => keptName("drafts");
let hiddenChats = new Set<string>();
// The chats of the last list of each space, and the space of the newest list.
const lists = new Map<string, Set<string>>();
export let listedSpace = "";

const chatOf = (key: string, d: { chat?: string }) => (key.startsWith("thread/") ? d.chat : key);

/** A chat that is not in the list of its space any more can be hidden. */
export const isSecretChat = (chat: string, space = "") =>
  hiddenChats.has(chat) || lists.get(space)?.has(chat) === false;

/**
 * The last space that had a chat in its list. "Everything" has all the chats,
 * so there a missing chat is always one that left.
 */
export const spaceOf = (chat: string, before?: string) =>
  listedSpace === "" || lists.get(listedSpace)?.has(chat) ? listedSpace : before;

function isSecret(key: string, d: { secret?: boolean; chat?: string; space?: string }) {
  const chat = chatOf(key, d);
  if (d.secret || chat === undefined) return d.secret ?? false;
  return isSecretChat(chat, d.space);
}

/** Notes the space of the newest list in each draft whose chat it has. */
function noteSpace(all: Iterable<[string, Saved | Written]>) {
  for (const [key, d] of all) d.space = spaceOf(chatOf(key, d) ?? "", d.space);
}

const toDisk = (d: Saved): Written => ({
  text: d.text,
  picked: d.picked,
  clientId: d.clientId,
  possiblySent: d.possiblySent,
  subject: d.subject,
  as: d.as,
  spoken: d.spoken,
  small: d.small,
  reply: d.reply && toJson(MessageSchema, d.reply),
  files: d.files.filter((p) => p.file.id).map((p) => toJson(AttachmentSchema, p.file)),
  receivers: d.receivers && {
    team: d.receivers.team,
    // A person that the user typed is not a message of the hub yet.
    list: d.receivers.list.map(({ personId, name, address, copy }) =>
      toJson(ReceiverSchema, create(ReceiverSchema, { personId, name, address, copy })),
    ),
  },
  names: d.names,
  chat: d.chat,
  space: d.space,
});

/** A draft of an older version can have a field that is gone. */
const read = <T extends DescMessage>(schema: T, json: JsonValue) =>
  fromJson(schema, json, { ignoreUnknownFields: true });

const fromDisk = (d: Written): Saved => ({
  text: d.text,
  picked: d.picked,
  clientId: d.clientId,
  possiblySent: d.possiblySent,
  subject: d.subject,
  as: d.as,
  spoken: d.spoken,
  small: d.small,
  reply: d.reply ? read(MessageSchema, d.reply) : undefined,
  files: (d.files ?? []).map((f) => {
    const file = read(AttachmentSchema, f);
    return { key: file.id, file };
  }),
  receivers: d.receivers && {
    team: d.receivers.team,
    list: d.receivers.list.map((r) => read(ReceiverSchema, r)),
  },
  names: d.names,
  chat: d.chat,
  space: d.space,
});

/** The drafts on the disk. All the windows of the browser share them. */
function onDisk(): Record<string, Written> {
  try {
    return (JSON.parse(localStorage.getItem(name()) ?? "{}") ?? {}) as Record<string, Written>;
  } catch {
    return {}; // The device has no such storage.
  }
}

/** Reads the drafts of the user from this device, after the login. */
export function loadDrafts() {
  drafts.clear();
  held.clear();
  try {
    for (const [key, d] of Object.entries(onDisk())) drafts.set(key, fromDisk(d));
  } catch {
    // An older version wrote them.
  }
}

/**
 * Writes these drafts, and no other one: a different window can have a newer
 * value for the others. With `all`, each secret draft also leaves the disk.
 */
function write(keys: Iterable<string>, all = false) {
  if (typeof localStorage === "undefined") return;
  const disk = onDisk();
  const before = JSON.stringify(disk);
  for (const key of keys) {
    const d = drafts.get(key);
    if (d && !isSecret(key, d)) disk[key] = toDisk(d);
    else delete disk[key];
  }
  if (all) {
    noteSpace(Object.entries(disk));
    for (const [key, d] of Object.entries(disk)) if (isSecret(key, d)) delete disk[key];
  }
  const after = JSON.stringify(disk);
  if (after === before) return;
  if (after !== "{}") localStorage.setItem(name(), after);
  else localStorage.removeItem(name());
}

// A different window wrote, sent, or removed a draft. A draft that is in memory
// only is not on the disk, so it stays.
if (typeof window !== "undefined")
  window.addEventListener?.("storage", (e) => {
    if (e.key !== null && e.key !== name()) return;
    const disk = onDisk();
    for (const [key, d] of drafts) if (!(key in disk) && !isSecret(key, d)) drafts.delete(key);
    for (const [key, d] of Object.entries(disk)) {
      const old = drafts.get(key);
      if (old && JSON.stringify(toDisk(old)) === JSON.stringify(d)) continue;
      try {
        drafts.set(key, fromDisk(d));
      } catch {
        // A different version of the page wrote it.
      }
    }
    for (const tell of [...watchers, ...others]) tell();
  });

/** Runs when a different window changed the drafts. The result stops it. */
export function onOtherWindow(run: () => void) {
  others.add(run);
  return () => void others.delete(run);
}

export const draftOf = (key: string) => drafts.get(key);
// The chats with a draft of the assistant. The hub keeps it, and not the device.
let waiting = new Set<string>();
export function waitingDraftsAre(chats: string[]) {
  waiting = new Set(chats);
  for (const tell of watchers) tell();
}

export const hasDraft = (key: string) => drafts.has(key) || waiting.has(key);
/** True for a draft that a reload removes. */
export const hasUnkept = () =>
  held.size > 0 || [...drafts].some(([key, d]) => isSecret(key, d) || d.files.some((p) => !p.file.id));

export function keepDraft(key: string, value?: Saved) {
  const old = drafts.get(key);
  // Without its chat, a thread can be in a hidden chat.
  const secret = old?.secret || (key.startsWith("thread/") && !value?.chat && isUnlocked());
  if (value) drafts.set(key, { ...value, secret, space: old?.space ?? listedSpace });
  else if (!drafts.delete(key)) return;
  write([key]);
  if ((old !== undefined) !== drafts.has(key)) for (const tell of watchers) tell();
}

/** Puts a text in the message field of a chat. It comes after the text that is there. */
export function addToDraft(key: string, text: string, target: string) {
  const old = drafts.get(key);
  keepDraft(
    key,
    old ? { ...old, text: [old.text, text].filter(Boolean).join("\n") } : { text, files: [], picked: target },
  );
}

/**
 * Tells which chats the list of the hub has, and which of them are hidden when
 * the hidden chats are open. The draft of a hidden chat leaves the disk, and so
 * does the draft of a chat that left the list of its space, because the user can
 * hide a chat while the hidden chats are locked. The other drafts stay as they
 * are, because a different window can have changed or sent them.
 */
export function draftChatsAre(ids: string[], hidden?: string[], space = "") {
  const before = new Map([...drafts].map(([key, d]) => [key, isSecret(key, d)]));
  lists.set(space, new Set(ids));
  listedSpace = space;
  noteSpace(drafts);
  if (hidden) hiddenChats = new Set(hidden);
  const changed = [...drafts].filter(([key, d]) => isSecret(key, d) !== before.get(key));
  write(
    changed.map(([key]) => key),
    true,
  );
}

/** True for a chat that was hidden when the hidden chats were open last. */
export const isHiddenChat = (id: string) => hiddenChats.has(id);

const watch = (tell: () => void) => {
  watchers.add(tell);
  return () => watchers.delete(tell);
};

// The chats with a draft of a workflow that no message field took.
let written = new Set<string>();

export function workflowDraftsAre(ids: string[]) {
  written = new Set(ids);
  for (const tell of watchers) tell();
}

// The drafts that the hub gave while the field had a text of the user. They wait
// for an empty field, and are in memory only.
const held = new Map<string, { body: string; network: string }>();

/** Tells if a message waits in the field of a chat. */
export const useHasDraft = (key: string) =>
  useSyncExternalStore(watch, () => hasDraft(key) || written.has(key) || held.has(key));

/**
 * Puts the draft of a workflow in the empty message field of a chat. The hub
 * gives it to one device only, so the user cannot send it two times.
 */
export function useWorkflowDraft(
  to: { case: "personId" | "teamId"; value: string } | undefined,
  put: (text: string, network: string) => void,
) {
  const kind = to?.case;
  const key = to?.value ?? "";
  const ready = useSyncExternalStore(watch, () => (written.has(key) || held.has(key)) && !hasDraft(key));
  const latest = useRef(put);
  latest.current = put;
  const open = useRef("");
  useEffect(() => {
    open.current = key;
    return () => {
      open.current = "";
    };
  }, [key]);
  useEffect(() => {
    if (!ready || !kind || hasDraft(key)) return;
    const waits = held.get(key);
    if (waits) {
      held.delete(key);
      latest.current(waits.body, waits.network);
      return;
    }
    api.takeDraft({ target: { case: kind, value: key } }).then(
      ({ body, network }) => {
        if (!body) return;
        if (hasDraft(key)) {
          held.set(key, { body, network }); // The user started to type.
          for (const tell of watchers) tell();
        } else if (open.current === key) latest.current(body, network);
        else keepDraft(key, { text: body, files: [] }); // The user left the chat.
      },
      () => undefined, // The draft stays in the hub.
    );
  }, [ready, kind, key]);
}
