import { useSyncExternalStore } from "react";
import { hasUnkept } from "./drafts";
import { hasUnkeptMessage } from "./outbox";

const scriptsOf = (page: Document) =>
  [...page.querySelectorAll("script[src]")].map((s) => s.getAttribute("src")).join();

export type Version = {
  name: string;
  code: string;
  date: string;
  /** The new things of all the versions until this one, the newest first. */
  changes: { code: string; text: string }[];
};

/** Each line is a code, a space, and the text of a change. */
const changesOf = (lines = "") =>
  lines
    .split("\n")
    .filter(Boolean)
    .map((line) => ({ code: line.split(" ", 1)[0] ?? "", text: line.slice(line.indexOf(" ") + 1) }));

/** scripts/stamp-version.sh writes the version in the page. */
function versionOf(page: Document): Version {
  const meta = page.querySelector<HTMLMetaElement>('meta[name="tutti-version"]');
  return {
    name: meta?.content ?? "without a number",
    code: meta?.dataset.code ?? "unknown",
    date: meta?.dataset.date ?? "",
    changes: changesOf(page.querySelector<HTMLMetaElement>('meta[name="tutti-changes"]')?.content),
  };
}

/** The version that this device runs. */
export const thisVersion = () => versionOf(document);

export type Found = { version: Version; isNew: boolean };
/** The last answer of the hub, for all the screens. */
let last: { found?: Found; at?: number } = {};
const screens = new Set<() => void>();
export const useLastLook = () =>
  useSyncExternalStore(
    (tell) => {
      screens.add(tell);
      return () => void screens.delete(tell);
    },
    () => last,
  );

/** Gets the version of the hub. Undefined when the hub gives no complete page. */
export async function look(): Promise<Found | undefined> {
  const found = await ask();
  if (found) {
    last = { found, at: Date.now() };
    for (const tell of screens) tell();
  }
  return found;
}

const loadedName = "tutti-loaded";
/** When this device ran this version for the first time. */
export function loadedAt(): number {
  const now = thisVersion().code;
  try {
    const { code, at } = JSON.parse(localStorage.getItem(loadedName) ?? "");
    if (code === now) return at;
  } catch {} // The device has no such value yet.
  const at = Date.now();
  localStorage.setItem(loadedName, JSON.stringify({ code: now, at }));
  return at;
}

async function ask(): Promise<Found | undefined> {
  try {
    const r = await fetch("/", { cache: "no-store" });
    if (!r.ok) return;
    const page = new DOMParser().parseFromString(await r.text(), "text/html");
    const scripts = scriptsOf(page);
    // During a build, the page has no script for a moment.
    return scripts ? { version: versionOf(page), isNew: scripts !== scriptsOf(document) } : undefined;
  } catch {
    return; // The hub does not answer.
  }
}

/** True while a reload can lose something that the user wrote. */
function isBusy() {
  if (
    hasUnkept() ||
    hasUnkeptMessage() ||
    document.querySelector('[role="dialog"], [role="menu"], [aria-label="Recording"]')
  )
    return true;
  const fields = document.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>("input, textarea");
  return [...fields].some((f) => f.value !== "");
}

let waits = false;

/**
 * Loads the page again when the hub has a new version of it, so nobody has to
 * install or refresh. It waits while the user writes.
 */
export async function update() {
  if (typeof document === "undefined" || waits) return;
  // Without an answer, the next connection looks again.
  if (!(await look())?.isNew || waits) return;
  waits = true;
  const reload = () => {
    if (isBusy()) return;
    clearInterval(timer);
    location.reload();
  };
  const timer = setInterval(reload, 5000);
  reload();
}

/** Looks for a new version each time the user comes back to the page. */
export function startUpdates() {
  if (typeof document === "undefined") return;
  loadedAt();
  // The worker opens the page without a connection. A browser has it only at a
  // safe address, for example localhost and the Android app.
  void navigator.serviceWorker?.register("/notify.js").catch(() => undefined);
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden) void update();
  });
}
