import { hasUnkept } from "./drafts";

const scriptsOf = (page: Document) =>
  [...page.querySelectorAll("script[src]")].map((s) => s.getAttribute("src")).join();

export type Version = { name: string; code: string; date: string };

/** scripts/stamp-version.sh writes the version in the page. */
function versionOf(page: Document): Version {
  const meta = page.querySelector<HTMLMetaElement>('meta[name="tutti-version"]');
  return {
    name: meta?.content ?? "without a number",
    code: meta?.dataset.code ?? "unknown",
    date: meta?.dataset.date ?? "",
  };
}

/** The version that this device runs. */
export const thisVersion = () => versionOf(document);

/** Gets the version of the hub. Undefined when the hub gives no complete page. */
export async function look(): Promise<{ version: Version; isNew: boolean } | undefined> {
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
  if (hasUnkept() || document.querySelector('[role="dialog"], [role="menu"], [aria-label="Recording"]'))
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
  // The worker opens the page without a connection. A browser has it only at a
  // safe address, for example localhost and the Android app.
  void navigator.serviceWorker?.register("/notify.js").catch(() => undefined);
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden) void update();
  });
}
