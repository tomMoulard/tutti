import { create, fromJson, type JsonValue, type MessageInitShape, toJson } from "@bufbuild/protobuf";
import { timestampMs } from "@bufbuild/protobuf/wkt";
import { useSyncExternalStore } from "react";
import { api, errorText, isUnreachable } from "./api";
import { isHiddenChat } from "./drafts";
import {
  type Attachment,
  AttachmentSchema,
  SendMessageRequestSchema,
  SendTeamMessageRequestSchema,
} from "./gen/tutti/v1/tutti_pb";
import { isOffline, isOpen, onOpen } from "./hubState";
import { keptName } from "./kept";

// The messages that wait on this device, because the hub does not answer. Each
// one leaves with the ID of its first try, so the hub sends it one time at most.

/** Where a message goes, in words, and what the hub gets. */
export type Letter = {
  /** The name of the draft: the chat, or the thread. */
  key: string;
  /** The ID of the chat. */
  chat: string;
  /** The target in the message field. */
  target: string;
  /** The icon beside the message. Empty for a team with many networks. */
  network: string;
  /** For example "by WhatsApp". */
  way: string;
  /** The person who gets it, or nothing for a team. */
  to: string;
  /** The only account on the network. The message keeps it, also after the user adds a second one. */
  account?: string;
  files: Attachment[];
} & (
  | { person: MessageInitShape<typeof SendMessageRequestSchema>; team?: undefined }
  | { team: MessageInitShape<typeof SendTeamMessageRequestSchema>; person?: undefined }
);

/** A message on this device. */
export type Kept = Pick<Letter, "key" | "chat" | "target" | "network" | "way" | "to"> & {
  clientId: string;
  body: string;
  files: JsonValue[];
  person?: JsonValue;
  team?: JsonValue;
  /** When the wait started, or the time that the user selected for the message. */
  since: number;
  /** The hub possibly has it: it got the message, and its answer did not arrive. */
  tried?: boolean;
  /** Why the hub refused it. The user must try again. */
  error?: string;
};

/** A message that waited longer asks before it leaves, as on the hub. */
const longWait = 3600_000;
const again = 2000;

const name = () => keptName("outbox");
let list: Kept[] = [];
let leaving: string | undefined;
let went = 0;
const watchers = new Set<() => void>();
const watch = (tell: () => void) => {
  watchers.add(tell);
  return () => watchers.delete(tell);
};
const tellAll = () => {
  for (const tell of watchers) tell();
};

function onDisk(): Kept[] {
  try {
    return JSON.parse(localStorage.getItem(name()) ?? "[]") as Kept[];
  } catch {
    return []; // The device has no such storage.
  }
}

/** Changes the list. The disk has what a different window wrote, and never a message of a hidden chat. */
function change(edit: (all: Kept[]) => Kept[]) {
  const disk = onDisk();
  const secret = list.filter((x) => isHiddenChat(x.chat) && !disk.some((y) => y.clientId === x.clientId));
  list = edit([...disk, ...secret]);
  const open = list.filter((x) => !isHiddenChat(x.chat));
  if (open.length > 0) localStorage.setItem(name(), JSON.stringify(open));
  else localStorage.removeItem(name());
  tellAll();
}
const changeOne = (id: string, to: Partial<Kept>) =>
  change((all) => all.map((x) => (x.clientId === id ? { ...x, ...to } : x)));

/** Reads the messages of the user from this device, after the login. */
export function loadOutbox() {
  list = onDisk();
  tellAll();
  void flush();
}

/** The chat list changed, and it tells which chats are hidden. */
export function outboxChatsAre() {
  if (onDisk().some((x) => isHiddenChat(x.chat))) change((all) => all);
}

/** True for a message that a reload removes. */
export const hasUnkeptMessage = () => list.some((x) => isHiddenChat(x.chat));

if (typeof window !== "undefined")
  window.addEventListener?.("storage", (e) => {
    if (e.key === null || e.key === name()) change((all) => all);
  });

/** The messages of a chat, or of a thread, that wait on this device. */
export function useOutbox(key: string): Kept[] {
  const all = useSyncExternalStore(watch, () => list);
  return all.filter((x) => x.key === key);
}
export const useLeaving = () => useSyncExternalStore(watch, () => leaving);
/** The number of messages that left after the last silence of the hub. */
export const useWent = () => useSyncExternalStore(watch, () => went);

export const waitedLong = (x: Kept) => Date.now() - x.since > longWait;
const canLeave = (x: Kept) => !x.error && !waitedLong(x);

function deliver(m: Pick<Letter, "person" | "team">): Promise<{ messageId: string }> {
  if (m.person) return api.sendMessage(m.person);
  return api.sendTeamMessage(m.team ?? {});
}

/** The message for the hub. A time that passed while the message waited has no use. */
function letterOf(x: Kept): Pick<Letter, "person" | "team"> {
  const now = <T extends { sendAt?: Parameters<typeof timestampMs>[0] }>(m: T): T =>
    m.sendAt && timestampMs(m.sendAt) <= Date.now() ? { ...m, sendAt: undefined } : m;
  if (x.person) return { person: now(fromJson(SendMessageRequestSchema, x.person)) };
  return { team: now(fromJson(SendTeamMessageRequestSchema, x.team ?? {})) };
}

function toKept(m: Letter, tried: boolean): Kept {
  const { key, chat, target, network, way, to } = m;
  const person =
    m.person &&
    create(SendMessageRequestSchema, { ...m.person, accountId: m.person.accountId || m.account || "" });
  const team = m.team && create(SendTeamMessageRequestSchema, m.team);
  const { clientId = "", body = "", sendAt } = person ?? team ?? {};
  return {
    ...{ key, chat, target, network, way, to, clientId, body, tried },
    files: m.files.map((f) => toJson(AttachmentSchema, f)),
    person: person && toJson(SendMessageRequestSchema, person),
    team: team && toJson(SendTeamMessageRequestSchema, team),
    since: Math.max(Date.now(), sendAt ? timestampMs(sendAt) : 0),
  };
}

/**
 * Gives a message to the hub, or keeps it here until the hub answers. A place
 * is old after a wait, so it never waits.
 */
export async function sendOrWait(m: Letter): Promise<{ messageId: string }> {
  const place = m.person?.place ?? m.team?.place;
  // The messages of a chat leave in their order.
  const mustWait = isOffline() || list.some((x) => x.chat === m.chat && canLeave(x));
  let tried = false;
  if (place || !mustWait) {
    try {
      return await deliver(m);
    } catch (e) {
      if (place || !isUnreachable(e)) throw e;
      tried = navigator.onLine;
    }
  }
  const kept = toKept(m, tried);
  change((all) => [...all.filter((x) => x.clientId !== kept.clientId), kept]);
  void flush();
  return { messageId: "" };
}

let working = false;
/** Sends what waits, one message after the other. */
async function flush() {
  if (working) return;
  working = true;
  try {
    for (let next = list.find(canLeave); next && isOpen(); next = list.find(canLeave)) {
      leaving = next.clientId;
      changeOne(next.clientId, { tried: true });
      try {
        await deliver(letterOf(next));
        went++;
        remove(next);
      } catch (e) {
        if (isUnreachable(e)) return void setTimeout(flush, again);
        changeOne(next.clientId, { error: errorText(e) });
      } finally {
        leaving = undefined;
        tellAll();
      }
    }
  } finally {
    working = false;
  }
}
onOpen(() => {
  went = 0;
  void flush();
});

/** The user wants the message to leave, after a long wait or an error. */
export function sendKept(x: Kept) {
  changeOne(x.clientId, { since: Date.now(), error: undefined });
  void flush();
}

/** The user stopped the message. */
export const remove = (x: Kept) => change((all) => all.filter((y) => y.clientId !== x.clientId));

/** The files of a message, for the message field. */
export const filesOf = (x: Kept) => x.files.map((f) => fromJson(AttachmentSchema, f));
