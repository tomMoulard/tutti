import type { MessageInitShape } from "@bufbuild/protobuf";
import { api, makeQueue } from "./api";
import { onlyTouch } from "./device";
import type { SavePushRequestSchema } from "./gen/tutti/v1/tutti_pb";
import { keptName } from "./kept";
import { type PhonePush, phonePushes, shell } from "./shell";

// The notifications of this device while Tutti is closed. The hub sends them to
// the push service of the browser, to Firebase or the own connection of the
// Android app, or to Apple for the iPhone app. The services cannot read them.

const choice = () => keptName("push");
let on = false;
let way: PhonePush["by"] | undefined;

/** True when this device gets the notifications while Tutti is closed. */
export const hasPush = () => on;
/** What brings them to the app of a phone. Undefined in a browser, and while they are off. */
export const pushWay = () => way;

/** A browser has it only at a safe address. An Android app from before Firebase does not have it. */
export const canPush = () =>
  phonePushes().length > 0 || (!shell() && typeof PushManager !== "undefined" && !!navigator.serviceWorker);

/**
 * The ways to the app of a phone that this server can use, the best one first.
 * Firebase and Apple need an account of the server, and Firebase also the
 * project of the app. An older app opens only the server with its project.
 */
export async function usablePushes(): Promise<PhonePush[]> {
  const { firebase, firebaseProject, apple } = await api.getPushKey({});
  const appProject = shell()?.pushProject?.() ?? firebaseProject;
  const works = { Firebase: firebase && appProject === firebaseProject, Apple: apple, connection: true };
  return phonePushes().filter((p) => works[p.by]);
}

/** The user can turn it off for one device. */
const wantsPush = () => localStorage.getItem(choice()) !== "off";

const same = (a: ArrayBuffer | null | undefined, b: Uint8Array) =>
  !!a && a.byteLength === b.length && new Uint8Array(a).every((x, i) => x === b[i]);

/** A new number when the user turns it off. A start with an older number ends. */
let turn = 0;
const limit = { timeoutMs: 10_000 };

/**
 * One change on the hub after the other, so that an address never arrives after
 * its removal. Only calls with a time limit wait here: the browser can need for
 * ever to give the address, and the user can turn the push off at any time.
 */
const inTurn = makeQueue();

/** Ends it on this device, until the user asks for it again. */
function stop() {
  for (const phone of phonePushes()) phone.stop();
  on = false;
  way = undefined;
  localStorage.setItem(choice(), "off");
}

/** Returns false when the user turned the push off before the end, here or on another device. */
const save = (device: MessageInitShape<typeof SavePushRequestSchema>, mine: number, phone?: PhonePush) =>
  inTurn(async () => {
    if (mine !== turn) return false;
    const { removed } = await api.savePush(device, limit);
    if (removed) {
      stop();
      return false;
    }
    phone?.saved?.();
    way = phone?.by;
    on = true;
    return true;
  });

const fields = { Firebase: "firebaseId", Apple: "appleToken", connection: "directAddress" };
const names = (phones: PhonePush[]) => phones.map((p) => p.by).join();
/** What the server and the app had when the hub took the address. */
let tried = "";

/** Firebase can stay silent for ever on a phone without the services of Google. */
const inTime = <T>(work: Promise<T>) =>
  Promise.race([
    work,
    new Promise<never>((_, fail) =>
      setTimeout(() => fail(new Error("The phone does not answer.")), limit.timeoutMs),
    ),
  ]);

/** Takes the first way that works: a phone can have no services of Google. */
async function subscribePhone(phones: PhonePush[], asked = false): Promise<boolean> {
  const mine = turn;
  let problem: unknown = new Error("This server cannot send to this app.");
  for (const phone of phones) {
    try {
      const { id, ...keys } = await inTime(phone.start());
      const saved = await save({ ...keys, asked, phone: true, [fields[phone.by]]: id }, mine, phone);
      if (saved) tried = names(phones);
      return saved;
    } catch (e) {
      problem = e;
    }
  }
  throw problem;
}

/** The server can get Firebase later, or lose it. Then the phone takes the other way. */
async function followServer() {
  const phones = await usablePushes();
  if (names(phones) !== tried) await subscribePhone(phones);
}

/** Returns false when the user turned the push off before the end. */
async function subscribe(asked = false): Promise<boolean> {
  if (phonePushes().length > 0) return subscribePhone(await usablePushes(), asked);
  const mine = turn;
  await navigator.serviceWorker.register("/notify.js");
  const { pushManager } = await navigator.serviceWorker.ready;
  const { key } = await api.getPushKey({});
  let old = await pushManager.getSubscription();
  // The hub has a new key, so the old address does not work.
  if (old && !same(old.options.applicationServerKey, key)) {
    await old.unsubscribe();
    old = null;
  }
  const s =
    old ??
    (await pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: new Uint8Array(key) }));
  const bytes = (name: PushEncryptionKeyName) => new Uint8Array(s.getKey(name) ?? []);
  const keys = { key: bytes("p256dh"), auth: bytes("auth") };
  const device = { ...keys, asked, endpoint: s.endpoint, phone: onlyTouch() };
  return save(device, mine);
}

let starting: Promise<void> | undefined;

/**
 * Starts it when the user permits notifications. The page calls it at each
 * start and after each new connection, and one start is sufficient.
 */
export function startPush(): Promise<void> {
  if (!canPush() || !wantsPush() || (on && !way)) return Promise.resolve();
  if ((shell()?.notifyState() ?? Notification.permission) !== "granted") return Promise.resolve();
  // Without a connection, the hub still has the values of the last time.
  starting ??= (on ? followServer() : subscribe())
    .then(
      () => undefined,
      () => undefined,
    )
    .finally(() => {
      starting = undefined;
    });
  return starting;
}

/** Changes the choice of the user for this device. */
export async function setPush(wanted: boolean) {
  if (wanted) {
    if (await subscribe(true)) localStorage.removeItem(choice());
    return;
  }
  turn++;
  await inTurn(async () => {
    await api.removePush({}, limit);
    stop();
  });
}
