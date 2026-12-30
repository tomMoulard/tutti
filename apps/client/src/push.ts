import { api } from "./api";
import { onlyTouch } from "./device";
import { keptName } from "./kept";
import { shell } from "./shell";

// The notifications of this browser while Tutti is closed. The hub sends them
// to the push service of the browser, which cannot read them.

const choice = () => keptName("push");
let on = false;

/** True when this browser gets the notifications from its push service. */
export const hasPush = () => on;

/** A browser has it only at a safe address, and the window of an app does not. */
export const canPush = () => !shell() && typeof PushManager !== "undefined" && !!navigator.serviceWorker;

/** The user can turn it off for one browser. */
export const wantsPush = () => localStorage.getItem(choice()) !== "off";

const same = (a: ArrayBuffer | null | undefined, b: Uint8Array) =>
  !!a && a.byteLength === b.length && new Uint8Array(a).every((x, i) => x === b[i]);

let last: Promise<unknown> = Promise.resolve();

/**
 * One change after the other. The start of the page and the page of the
 * notifications each start the push. Without this, a start that is still in
 * progress saves the address again after the user turned the push off.
 */
function inTurn<T>(work: () => Promise<T>): Promise<T> {
  const next = last.then(work, work);
  last = next.catch(() => undefined);
  return next;
}

async function subscribe() {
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
  await api.savePush({ endpoint: s.endpoint, key: bytes("p256dh"), auth: bytes("auth"), phone: onlyTouch() });
  on = true;
}

let starting: Promise<void> | undefined;

/**
 * Starts it when the user permits notifications. The page calls it at each
 * start and after each new connection, and one start is sufficient.
 */
export function startPush(): Promise<void> {
  if (on || !canPush() || !wantsPush() || Notification.permission !== "granted") return Promise.resolve();
  // Without a connection, the hub still has the values of the last time.
  // The user can turn it off while this start waits for its turn.
  starting ??= inTurn(async () => {
    if (wantsPush()) await subscribe();
  })
    .catch(() => undefined)
    .finally(() => {
      starting = undefined;
    });
  return starting;
}

/** Changes the choice of the user for this browser. */
export function setPush(wanted: boolean) {
  return inTurn(async () => {
    if (wanted) await subscribe();
    else {
      await api.removePush({});
      on = false;
    }
    if (wanted) localStorage.removeItem(choice());
    else localStorage.setItem(choice(), "off");
  });
}
