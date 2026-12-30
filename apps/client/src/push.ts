import type { MessageInitShape } from "@bufbuild/protobuf";
import { api } from "./api";
import { onlyTouch } from "./device";
import type { SavePushRequestSchema } from "./gen/tutti/v1/tutti_pb";
import { keptName } from "./kept";
import { pushOnPhone, type Shell, shell } from "./shell";

// The notifications of this device while Tutti is closed. The hub sends them to
// the push service of the browser, or to Firebase for the Android app. They
// cannot read them.

const choice = () => keptName("push");
let on = false;
let asked = false;

/** True when this device gets the notifications from its push service. */
export const hasPush = () => on;

/** A browser has it only at a safe address. An Android app from before Firebase does not have it. */
export const canPush = () => {
  const app = shell();
  return app ? !!app.pushStart : typeof PushManager !== "undefined" && !!navigator.serviceWorker;
};

/** Only a server with an account at Firebase sends to the Android app. */
export const serverCanPush = async () => !shell() || (await api.getPushKey({})).firebase;

// The hub does not send these two in a notification, so the app keeps them.
let look = { local: false, public: false };

/** Tells the app if the watch and the locked screen show the notifications of the closed app. */
export function setPushLook(local: boolean, isPublic: boolean) {
  const changed = look.local !== local || look.public !== isPublic;
  look = { local, public: isPublic };
  if (changed && asked) shell()?.pushStart?.(JSON.stringify(look));
}

/** The user can turn it off for one device. */
export const wantsPush = () => localStorage.getItem(choice()) !== "off";

const same = (a: ArrayBuffer | null | undefined, b: Uint8Array) =>
  !!a && a.byteLength === b.length && new Uint8Array(a).every((x, i) => x === b[i]);

/** A new number when the user turns it off. A start with an older number ends. */
let turn = 0;
const limit = { timeoutMs: 10_000 };
let last: Promise<unknown> = Promise.resolve();

/**
 * One change on the hub after the other, so that an address never arrives after
 * its removal. Only calls with a time limit wait here: the browser can need for
 * ever to give the address, and the user can turn the push off at any time.
 */
function inTurn<T>(work: () => Promise<T>): Promise<T> {
  const next = last.then(work, work);
  last = next.catch(() => undefined);
  return next;
}

/** Returns false when the user turned the push off before the end. */
const save = (device: MessageInitShape<typeof SavePushRequestSchema>, mine: number) =>
  inTurn(async () => {
    if (mine !== turn) return false;
    await api.savePush(device, limit);
    on = true;
    return true;
  });

async function subscribeApp(app: Shell): Promise<boolean> {
  const mine = turn;
  if (!(await serverCanPush())) throw new Error("This server has no Firebase.");
  asked = true;
  return save({ ...(await pushOnPhone(app, look)), phone: true }, mine);
}

/** Returns false when the user turned the push off before the end. */
async function subscribe(): Promise<boolean> {
  const app = shell();
  if (app) return subscribeApp(app);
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
  const device = { endpoint: s.endpoint, key: bytes("p256dh"), auth: bytes("auth"), phone: onlyTouch() };
  return save(device, mine);
}

let starting: Promise<void> | undefined;

/**
 * Starts it when the user permits notifications. The page calls it at each
 * start and after each new connection, and one start is sufficient.
 */
export function startPush(): Promise<void> {
  if (on || !canPush() || !wantsPush()) return Promise.resolve();
  if ((shell()?.notifyState() ?? Notification.permission) !== "granted") return Promise.resolve();
  // Without a connection, the hub still has the values of the last time.
  starting ??= subscribe()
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
    if (await subscribe()) localStorage.removeItem(choice());
    return;
  }
  turn++;
  await inTurn(async () => {
    await api.removePush({}, limit);
    shell()?.pushStop?.();
    on = asked = false;
    localStorage.setItem(choice(), "off");
  });
}
