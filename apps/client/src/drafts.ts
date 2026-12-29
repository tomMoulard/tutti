import { fromJson, type JsonValue, toJson } from "@bufbuild/protobuf";
import { useSyncExternalStore } from "react";
import { isUnlocked } from "./api";
import type { Pending, SendAs } from "./files";
import { AttachmentSchema, type Message, MessageSchema } from "./gen/tutti/v1/tutti_pb";
import { keptName } from "./kept";

/** The hub never sends two messages with the same value. */
export const newClientId = () => `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;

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
  /** Stays in memory only, because its thread can be in a hidden chat. */
  secret?: boolean;
};

type Written = Pick<Saved, "text" | "picked" | "clientId" | "as" | "spoken" | "small"> & {
  reply?: JsonValue;
  files?: JsonValue[];
};

const drafts = new Map<string, Saved>();
const watchers = new Set<() => void>();
const name = () => keptName("drafts");
const isSecret = (key: string, d: Saved) => d.secret || hiddenChats.has(key);

/** Reads the drafts of the user from this device, after the login. */
export function loadDrafts() {
  drafts.clear();
  try {
    const all = JSON.parse(localStorage.getItem(name()) ?? "{}") as Record<string, Written>;
    for (const [key, d] of Object.entries(all)) {
      drafts.set(key, {
        text: d.text,
        picked: d.picked,
        clientId: d.clientId,
        as: d.as,
        spoken: d.spoken,
        small: d.small,
        reply: d.reply ? fromJson(MessageSchema, d.reply) : undefined,
        files: (d.files ?? []).map((f) => {
          const file = fromJson(AttachmentSchema, f);
          return { key: file.id, file };
        }),
      });
    }
  } catch {
    // An older version wrote them, or the device has no such storage.
  }
}

function write() {
  if (typeof localStorage === "undefined") return;
  const all: Record<string, Written> = {};
  for (const [key, d] of drafts) {
    if (isSecret(key, d)) continue;
    all[key] = {
      text: d.text,
      picked: d.picked,
      clientId: d.clientId,
      as: d.as,
      spoken: d.spoken,
      small: d.small,
      reply: d.reply && toJson(MessageSchema, d.reply),
      files: d.files.filter((p) => p.file.id).map((p) => toJson(AttachmentSchema, p.file)),
    };
  }
  if (Object.keys(all).length > 0) localStorage.setItem(name(), JSON.stringify(all));
  else localStorage.removeItem(name());
}

export const draftOf = (key: string) => drafts.get(key);
export const hasDraft = (key: string) => drafts.has(key);
/** True for a draft that a reload removes. */
export const hasUnkept = () =>
  [...drafts].some(([key, d]) => isSecret(key, d) || d.files.some((p) => !p.file.id));

export function keepDraft(key: string, value?: Saved) {
  const before = drafts.has(key);
  const secret = drafts.get(key)?.secret || (key.startsWith("thread/") && isUnlocked());
  if (value) drafts.set(key, { ...value, secret });
  else if (!drafts.delete(key)) return;
  write();
  if (before !== drafts.has(key)) for (const tell of watchers) tell();
}

let hiddenChats = new Set<string>();
/** Tells which chats are hidden. Their drafts leave the disk. */
export function hiddenChatsAre(ids: string[]) {
  hiddenChats = new Set(ids);
  if (ids.some((id) => drafts.has(id))) write();
}

/** True for a chat that was hidden when the hidden chats were open last. */
export const isHiddenChat = (id: string) => hiddenChats.has(id);

/** Tells if a message waits in the field of a chat. */
export const useHasDraft = (key: string) =>
  useSyncExternalStore(
    (tell) => {
      watchers.add(tell);
      return () => watchers.delete(tell);
    },
    () => drafts.has(key),
  );
