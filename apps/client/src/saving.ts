import { timestampMs } from "@bufbuild/protobuf/wkt";
import { useEffect } from "react";
import { isUnreachable, useLive } from "./api";
import { getFile } from "./files";
import {
  type CameraRollPhoto,
  ChangeKind,
  type Chat,
  type Network,
  SaveFiles,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import { keptName } from "./kept";
import { savePhoto, shell } from "./shell";

/** The files that Tutti gets by itself. */
export const fileChoices = [
  { label: "All", value: SaveFiles.ALL },
  { label: "Photos only", value: SaveFiles.PHOTOS },
  { label: "Never", value: SaveFiles.NEVER },
];

/** What this device needs before it can put a photo in the photos of a phone. A browser cannot do it. */
export const rollNote = () => {
  const app = shell();
  if (!app) return "In the Android app.";
  return app.photoStart ? "" : "Install the new phone app first.";
};

/** The pictures of an email are often logos, so they stay in Tutti. */
export const canRoll = (n: Network) => n.canSendFiles && n.id !== "email";

/** True when a chat has a choice for its photos. The option of the hidden chats comes first. */
export const hasRollChoice = (s: Settings, chat: Chat, networks: Network[]) =>
  networks.some((n) => chat.networks.includes(n.id) && canRoll(n)) &&
  (!chat.flags?.hidden || s.hiddenCameraRoll);

/** True when the new photos of a chat with a choice go to the phone. The hub decides for each photo. */
export const savesPhotos = (s: Settings, chat: Chat) =>
  chat.options?.cameraRoll ??
  (chat.flags?.hidden || (s.networkRules[chat.lastNetwork]?.cameraRoll ?? s.cameraRoll));

/** The hub lists the photos of 7 days, after a delay of up to 30 days. A longer memory has no use. */
const memory = 38 * 24 * 3600_000;
/** The time of the last try of each photo that failed. */
const failed = new Map<string, number>();
/** A photo that failed waits this time, because the network can be the cause. */
const pause = 10 * 60_000;
/** One list after the other, so no photo arrives two times. */
let last = Promise.resolve();

/**
 * The time of each photo that this phone knows, by the ID of its file. "start"
 * is the first start. After 38 days it goes away, and no older photo is in the list.
 */
function known(): Record<string, number> | undefined {
  const text = localStorage.getItem(keptName("camera-roll"));
  return text ? JSON.parse(text) : undefined;
}
function keep(all: Record<string, number>) {
  const from = Date.now() - memory;
  const now = Object.fromEntries(Object.entries(all).filter(([, at]) => at > from));
  localStorage.setItem(keptName("camera-roll"), JSON.stringify(now));
}

/** Saves each new photo one time. A photo that must stay in Tutti is not new later. */
async function saveNew(photos: CameraRollPhoto[]) {
  const app = shell();
  if (!app) return;
  // At the first start, all the photos are old. The list has no photo of a
  // locked chat, so the time tells it later.
  if (!known()) keep({ start: Date.now() });
  for (const p of photos) {
    const id = p.attachmentId;
    const before = known() ?? {};
    if (before[id] || Date.now() - (failed.get(id) ?? 0) < pause) continue;
    const at = p.receivedAt ? timestampMs(p.receivedAt) : Date.now();
    try {
      if (p.save && at > (before.start ?? 0)) await savePhoto(app, await getFile(id), p);
      keep({ ...before, [id]: at });
    } catch (e) {
      // Without a connection, all the photos wait. The next list brings them.
      if (isUnreachable(e)) return;
      failed.set(id, Date.now());
    }
  }
}

/** Puts the new photos of other people in the photos of the phone, in the Android app. */
export function useCameraRoll() {
  const can = Boolean(shell()?.photoStart);
  const { data } = useLive("camera-roll", [ChangeKind.CHAT, ChangeKind.DIRECTORY], async (hub) =>
    can ? hub.listCameraRoll({}) : undefined,
  );
  useEffect(() => {
    if (data) last = last.then(() => saveNew(data.photos));
  }, [data]);
}
