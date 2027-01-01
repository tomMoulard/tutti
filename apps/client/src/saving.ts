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

/** Where the photos go, or what an old app needs before it can put them there. */
export function rollNote(phone: boolean) {
  const app = shell();
  if (app && !app.photoStart) return "Install the new phone app first. Each chat can differ.";
  return phone ? "Each chat can differ" : "On the phone. Each chat can differ.";
}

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

const day = 24 * 3600_000;
/** The hub lists the photos of 37 days. A longer memory has no use. */
const memory = 38 * day;
/** A version before this one forgot each photo, and its first start, after this time. */
const oldMemory = 8 * day;
/** The time of the last try of each photo that failed. */
const failed = new Map<string, number>();
/** A photo that failed waits this time, because the network can be the cause. */
const pause = 10 * 60_000;
/** One list after the other, so no photo arrives two times. */
let last = Promise.resolve();

/** The time of the first start, and of each photo that this phone knows, by the ID of its file. */
type Known = { start: number; [id: string]: number };
function known(): Known {
  const text = localStorage.getItem(keptName("camera-roll"));
  // At the first start, all the photos are old. The list has no photo of a
  // locked chat, so the time tells it later.
  return text ? { start: Date.now() - oldMemory, ...JSON.parse(text) } : { start: Date.now() };
}
function keep(all: Known) {
  const from = Date.now() - memory;
  const now = Object.fromEntries(Object.entries(all).filter(([id, at]) => id === "start" || at > from));
  localStorage.setItem(keptName("camera-roll"), JSON.stringify(now));
}

/** Saves each new photo one time. A photo that must stay in Tutti is not new later. */
async function saveNew(photos: CameraRollPhoto[]) {
  const app = shell();
  if (!app) return;
  const all = known();
  for (const p of photos) {
    const id = p.attachmentId;
    if (all[id] || Date.now() - (failed.get(id) ?? 0) < pause) continue;
    const at = p.receivedAt ? timestampMs(p.receivedAt) : Date.now();
    const isNew = p.save && at > all.start;
    try {
      if (isNew) await savePhoto(app, await getFile(id), p);
      all[id] = at;
      if (isNew) keep(all);
    } catch (e) {
      // Without a connection, all the photos wait. The next list brings them.
      if (isUnreachable(e)) break;
      failed.set(id, Date.now());
    }
  }
  keep(all);
}

/** Puts the new photos of other people in the photos of the phone, in the Android app. */
export function useCameraRoll() {
  const can = Boolean(shell()?.photoStart);
  const { data } = useLive("camera-roll", [ChangeKind.CHAT, ChangeKind.DIRECTORY], async (hub) =>
    can ? hub.listCameraRoll({ longMemory: true }) : undefined,
  );
  useEffect(() => {
    if (data) last = last.then(() => saveNew(data.photos));
  }, [data]);
}
