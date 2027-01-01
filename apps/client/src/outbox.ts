import { create, fromJson, type JsonValue, type MessageInitShape, toJson } from "@bufbuild/protobuf";
import { timestampMs } from "@bufbuild/protobuf/wkt";
import { useSyncExternalStore } from "react";
import { api, errorText, isUnreachable } from "./api";
import { isSecretChat, listedSpace, spaceOf } from "./drafts";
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
  /** The last space that had the chat in its list. */
  space?: string;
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

/** The user can hide a chat on a different device, so a chat that left the list is secret too. */
const isSecret = (x: Kept) => isSecretChat(x.chat, x.space);
const idsOf = (all: Kept[]) => new Set(all.map((x) => x.clientId));
/** What the disk had last. The other messages are in memory only. */
let written = new Set<string>();

/** Changes the list. The disk has what a different window wrote, and never a message of a secret chat. */
function change(edit: (all: Kept[]) => Kept[]) {
  const disk = onDisk();
  const shared = idsOf(disk);
  list = edit([...disk, ...list.filter((x) => !shared.has(x.clientId) && !written.has(x.clientId))]);
  const open = list.filter((x) => !isSecret(x));
  written = idsOf(open);
  if (open.length > 0) localStorage.setItem(name(), JSON.stringify(open));
  else localStorage.removeItem(name());
  tellAll();
}
const changeOne = (id: string, to: Partial<Kept>) =>
  change((all) => all.map((x) => (x.clientId === id ? { ...x, ...to } : x)));

/** Reads the messages of the user from this device, after the login. */
export function loadOutbox() {
  list = onDisk();
  written = idsOf(list);
  tellAll();
  void flush();
}

/** The chat list changed, and it tells which chats are secret. */
export function outboxChatsAre() {
  if (list.length > 0) change((all) => all.map((x) => ({ ...x, space: spaceOf(x.chat, x.space) })));
}

/** True for a message that a reload removes. */
export const hasUnkeptMessage = () => list.some(isSecret);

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
    key,
    chat,
    target,
    network,
    way,
    to,
    clientId,
    body,
    tried,
    files: m.files.map((f) => toJson(AttachmentSchema, f)),
    person: person && toJson(SendMessageRequestSchema, person),
    team: team && toJson(SendTeamMessageRequestSchema, team),
    since: Math.max(Date.now(), sendAt ? timestampMs(sendAt) : 0),
    space: listedSpace,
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

const remove = (x: Kept) => change((all) => all.filter((y) => y.clientId !== x.clientId));

/** The user stopped the message. Returns the way back: the message waits again, at its old place. */
export function stopKept(x: Kept): () => void {
  const at = list.findIndex((y) => y.clientId === x.clientId);
  remove(x);
  return () => {
    change((all) => all.toSpliced(at, 0, x));
    void flush();
  };
}

/** The poll or the event of a message. */
export const cardOf = (x: Kept) =>
  x.person
    ? fromJson(SendMessageRequestSchema, x.person).card
    : fromJson(SendTeamMessageRequestSchema, x.team ?? {}).card;
/** The files of a message. */
export const filesOf = (x: Kept) => x.files.map((f) => fromJson(AttachmentSchema, f));
