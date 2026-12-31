import { useSyncExternalStore } from "react";
import { keptName } from "./kept";

/** What this device knows about the hub. "back" shows for a moment after a silence. */
export type Reach = "answers" | "silent" | "calling" | "back";

/** A shorter silence is not a problem that the user must know. */
const pause = 1500;
/** A call shows at least this long, so that the user sees that the button did something. */
const shortCall = 1000;
const longCall = 10_000;
const showsBack = 5000;

let reach: Reach = "answers";
let since = 0;
let change: ReturnType<typeof setTimeout> | undefined;
const watchers = new Set<() => void>();
const watch = (tell: () => void) => {
  watchers.add(tell);
  return () => watchers.delete(tell);
};

function set(to: Reach) {
  clearTimeout(change);
  change = undefined;
  if (reach === to) return;
  reach = to;
  since = Date.now();
  for (const tell of watchers) tell();
}
function setAfter(to: Reach, wait: number) {
  clearTimeout(change);
  change = setTimeout(() => set(to), wait);
}

export const isOffline = () => reach === "silent" || reach === "calling";
/** True while the hub does not answer. */
export const useOffline = () => useSyncExternalStore(watch, isOffline);
export const useReach = () => useSyncExternalStore(watch, () => reach);

const contactName = () => keptName("contact");
/** When the hub answered last, also before this start of the page. */
export function lastContact(): Date | undefined {
  const at = typeof localStorage === "undefined" ? 0 : Number(localStorage.getItem(contactName()));
  return at > 0 ? new Date(at) : undefined;
}
function noteContact() {
  if (typeof localStorage !== "undefined") localStorage.setItem(contactName(), String(Date.now()));
}

let open = false;
const openings = new Set<() => void>();
/** True while the hub sends its events to this page. */
export const isOpen = () => open;
/** Runs each time that the hub starts to answer. */
export const onOpen = (run: () => void) => void openings.add(run);

/** The hub answered. */
export function answered() {
  if (open) return;
  open = true;
  noteContact();
  if (isOffline()) {
    set("back");
    setAfter("answers", showsBack);
  } else if (reach === "answers") set("answers"); // Ends the wait before "silent".
  for (const run of openings) run();
}

/** The hub does not answer. */
export function silent() {
  const starts = open || !change;
  if (open) noteContact();
  open = false;
  if (reach === "calling") setAfter("silent", Math.max(0, since + shortCall - Date.now()));
  else if (reach !== "silent" && starts) setAfter("silent", pause);
}

let wake = () => {};
/** The time before the next call. The user can end it. */
export const nextCall = () =>
  new Promise<void>((done) => {
    const timer = setTimeout(done, 1000);
    wake = () => {
      clearTimeout(timer);
      done();
    };
  });

let endCall = () => {};
/** Sets how a call that has no answer yet ends. */
export const onCallAgain = (end: () => void) => {
  endCall = end;
};

/** Calls the hub now, because the user asks for it. */
export function callNow() {
  set("calling");
  setAfter("silent", longCall);
  endCall();
  wake();
}
