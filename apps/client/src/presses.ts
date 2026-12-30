import { timestampMs } from "@bufbuild/protobuf/wkt";
import { api, isUnreachable } from "./api";
import { BannerButton, type Chat, type ChatFlags, type Message } from "./gen/tutti/v1/tutti_pb";
import { keptName } from "./kept";
import { readTarget } from "./notify";

// The buttons of a notification that do not open Tutti: "Archive" and "Mark as
// read". A press can be hours old, and the hub can be away. So the device keeps
// it until the hub did it, and it never uses the old chat list of the device.

const name = () => keptName("presses");
const most = 50;

function kept(): string[] {
  try {
    return JSON.parse(localStorage.getItem(name()) ?? "[]");
  } catch {
    return []; // The device has no such storage.
  }
}
const keep = (list: string[]) => localStorage.setItem(name(), JSON.stringify(list.slice(-most)));

/** Keeps a press for doPresses. It returns false for a target that opens something. */
export function keepPress(text: string): boolean {
  const { button } = readTarget(text);
  if (button !== BannerButton.ARCHIVE && button !== BannerButton.READ) return false;
  const list = kept();
  if (!list.includes(text)) keep([...list, text]);
  return true;
}

export const hasPresses = () => kept().length > 0;

type Target = { case: "personId"; value: string } | { case: "teamId"; value: string };
/** The flags of a chat from before the press, for the undo. */
export type Archived = {
  target: Target;
  before: Pick<ChatFlags, "pinned" | "archived" | "hidden" | "muted">;
};

/** The newest message that the notification could tell about. */
async function lastUntil(target: Target, at = Number.POSITIVE_INFINITY): Promise<Message | undefined> {
  for (let limit = at === Number.POSITIVE_INFINITY ? 1 : 50; ; limit *= 4) {
    const { messages, hasMore } =
      target.case === "teamId"
        ? await api.getTeamChat({ teamId: target.value, limit })
        : await api.getPersonChat({ personId: target.value, limit });
    const last = messages.findLast((m) => m.sentAt && timestampMs(m.sentAt) <= at);
    if (last || !hasMore || limit > 5000) return last;
  }
}

async function doPress(text: string, chats: Chat[]): Promise<Archived | undefined> {
  const { kind, value, button, at } = readTarget(text);
  // A hidden chat, or a chat of a different user of this phone, is not here.
  const chat = chats.find((c) => c.target.case === kind && c.target.value === value);
  if (!chat) return undefined;
  const target = chat.target as Target;
  if (button === BannerButton.READ) {
    const last = await lastUntil(target, at);
    if (last) await api.markRead({ target, lastMessageId: last.id });
    return undefined;
  }
  const { pinned = false, archived = false, hidden = false, muted = false } = chat.flags ?? {};
  if (archived) return undefined;
  const before = { pinned, archived, hidden, muted };
  await api.setChatFlags({ target, flags: { ...before, archived: true } });
  return { target, before };
}

let working: Promise<Archived | undefined> | undefined;

async function work() {
  let done: Archived | undefined;
  let failed: { error: unknown } | undefined;
  for (let list = kept(); list.length > 0; list = kept()) {
    try {
      const { chats } = await api.listChats({});
      for (const text of list) {
        try {
          done = (await doPress(text, chats)) ?? done;
        } catch (error) {
          if (isUnreachable(error)) throw error;
          failed = { error };
        }
        keep(kept().filter((x) => x !== text));
      }
    } catch (error) {
      // The presses stay on the device, for the next answer of the hub.
      if (isUnreachable(error)) break;
      throw error;
    }
  }
  if (failed) throw failed.error;
  return done;
}

/** Does all the presses that wait. It returns the last chat that it archived. */
export function doPresses(): Promise<Archived | undefined> {
  // A press that comes now is in the next turn of the work.
  working ??= work().finally(() => {
    working = undefined;
  });
  return working;
}
