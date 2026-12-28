import { hasDrafts } from "./Composer";

const scriptsOf = (page: Document) =>
  [...page.querySelectorAll("script[src]")].map((s) => s.getAttribute("src")).join();

/** True while a reload can lose something that the user wrote. */
function isBusy() {
  if (hasDrafts() || document.querySelector('[role="dialog"], [role="menu"], [aria-label="Recording"]'))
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
  try {
    const r = await fetch("/", { cache: "no-store" });
    const next = r.ok ? scriptsOf(new DOMParser().parseFromString(await r.text(), "text/html")) : "";
    // During a build, the page is absent or has no script for a moment.
    if (!next || next === scriptsOf(document) || waits) return;
  } catch {
    return; // The hub does not answer. The next connection looks again.
  }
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
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden) void update();
  });
}
