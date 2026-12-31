import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import { api, isUnreachable } from "./api";
import { BannerButton, type Chat } from "./gen/tutti/v1/tutti_pb";
import { keptName } from "./kept";
import { buttons, readTarget } from "./notify";
import { inOneHour, isLater, restoreFlags, toggleFlag } from "./prefs";
import { markChatsRead } from "./read";
import { changedChat, type Undo } from "./undo";

// The buttons of a notification that do not open Tutti, such as "Archive". A
// press can be hours old, and the hub can be away. So the device keeps it until
// the hub did it, and it never uses the old chat list of the device.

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
  const { button, at, pressedAt } = readTarget(text);
  if (!buttons.some((b) => b.value === button && !b.opens)) return false;
  const press = pressedAt ? text : `${text}${at ? "" : "@"}@${Date.now()}`;
  const list = kept();
  if (!list.includes(press)) keep([...list, press]);
  return true;
}

export const hasPresses = () => kept().length > 0;

/** Does what the button wants. It returns what the user can undo. */
async function doPress(text: string, chats: Chat[]): Promise<Undo | undefined> {
  const { kind, value, button, at, pressedAt } = readTarget(text);
  // A hidden chat, or a chat of a different user of this phone, is not here.
  const chat = chats.find((c) => c.target.case === kind && c.target.value === value);
  if (!chat) return undefined;
  if (button === BannerButton.READ) {
    // The time of the notification has no parts of a millisecond, and the message has them.
    await markChatsRead([chat], at ? timestampFromMs(at + 1) : undefined);
    return undefined;
  }
  if (button === BannerButton.MUTE_HOUR) {
    const mutedUntil = inOneHour(pressedAt);
    if (!isLater(mutedUntil)) return undefined;
    return changedChat(`${chat.title} is muted for 1 hour`, chat, { mutedUntil });
  }
  const run = () => restoreFlags(chat);
  if (button === BannerButton.ONLY_NAMED) {
    if (chat.flags?.muted) return undefined;
    await toggleFlag(chat, "muted");
    return { text: `${chat.title} tells you only when someone names you`, run };
  }
  if (chat.flags?.archived) return undefined;
  await toggleFlag(chat, "archived");
  return { text: "Archived", run };
}

let working: Promise<Undo | undefined> | undefined;

async function work() {
  let done: Undo | undefined;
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

/** Does all the presses that wait. It returns what the user can undo of the last one. */
export function doPresses(): Promise<Undo | undefined> {
  // A press that comes now is in the next turn of the work.
  working ??= work().finally(() => {
    working = undefined;
  });
  return working;
}
