import { Code, ConnectError } from "@connectrpc/connect";
import { type ComponentRef, type RefObject, useEffect, useRef, useState } from "react";
import type { View } from "react-native";
import { api, errorText } from "./api";
import { MissingLanguage } from "./onDevice";
import { usePrefs } from "./prefs";
import { madeHere, translateHere, translationPacks } from "./translateHere";

export type Translated = { body: string; language: string; from: string };
type Visible = ComponentRef<typeof View>;

// A chat can show many messages at the same time. The model gets a few of them
// at a time, and the other requests of the app do not wait.
const atOneTime = 3;
const waiting = new Set<() => Promise<void>>();
let active = 0;
// After a failure, the app does not ask the hub for the other messages of the screen.
let pausedUntil = 0;

function next() {
  for (const job of waiting) {
    if (active >= atOneTime) return;
    waiting.delete(job);
    active++;
    void job().finally(() => {
      active--;
      next();
    });
  }
}

/** Does a slow request after the others of the screen. The result cancels it. */
export function later(job: () => Promise<void>): () => void {
  waiting.add(job);
  next();
  return () => void waiting.delete(job);
}

/**
 * Calls seen when the user looks at the view. With `left`, it continues to
 * look: it calls left when the view goes away, and seen when it comes back.
 */
export function whenVisible(view: Visible | null, seen: () => void, left?: () => void): () => void {
  if (typeof IntersectionObserver === "undefined" || !(view instanceof Element)) {
    seen();
    return () => undefined;
  }
  const observer = new IntersectionObserver((entries) => {
    if (left) return entries.at(-1)?.isIntersecting ? seen() : left();
    if (!entries.some((e) => e.isIntersecting)) return;
    observer.disconnect();
    seen();
  });
  observer.observe(view);
  return () => observer.disconnect();
}

/** The languages that a message on the screen offers now. Only one message offers each. */
const offered = new Set<string>();

type Asked = {
  /** The ID of the message, or of its recording. */
  id: string;
  /** The language that the hub wants for this message, or nothing. */
  into: string;
  /** The text of the message, or the words of its recording. */
  text: string;
};
type Result = {
  key: string;
  value?: Translated;
  error?: string;
  /** The language that this device has no pack for. */
  missing?: string;
  /** The packs of the device at the start of the work, see `packs` below. */
  packs: number;
};

/** The translation of a received text, when the user looks at it. The hub or this device makes it. */
export function useTranslation({ id, into, text }: Asked, view: RefObject<Visible | null>) {
  const { translateOnDevice, languages: read } = usePrefs();
  const [result, setResult] = useState<Result>();
  const [busy, setBusy] = useState(false);
  const [offers, setOffers] = useState(false);
  // Counts the changes of the packs. A message without its pack tries again
  // after each one, also when it came during the work. The offer stays until the answer.
  const [packs, setPacks] = useState(0);
  const wanted = into !== "" && text !== "";
  const before = wanted && translateOnDevice ? madeHere(text, into, read) : undefined;
  const key = [id, into, translateOnDevice && read, text].join("/");
  const now = wanted && result?.key === key ? result : undefined;
  const missing = now?.missing;
  const ask = wanted && !before && (!now || (missing !== undefined && now.packs !== packs));
  const make = (): Promise<Translated> =>
    translateOnDevice
      ? translateHere(text, into, read)
      : api.translateMessage({ messageId: id, automatic: true });
  const latest = useRef(make);
  latest.current = make;
  useEffect(() => {
    if (!ask) return;
    let gone = false;
    const job = async () => {
      if (gone) return;
      if (!translateOnDevice && Date.now() < pausedUntil) return setBusy(false);
      const answer = await latest.current().then((value): Partial<Result> => ({ value }), problemOf);
      if (gone) return;
      setResult({ key, packs, ...answer });
      setBusy(false);
    };
    const stop = whenVisible(view.current, () => {
      setBusy(true);
      later(job);
    });
    return () => {
      gone = true;
      waiting.delete(job);
      stop();
      setBusy(false);
    };
  }, [ask, key, packs, translateOnDevice, view]);
  const needsPack = ask || missing !== undefined;
  useEffect(() => {
    if (needsPack) return translationPacks.whenChanged(() => setPacks((n) => n + 1));
  }, [needsPack]);
  useEffect(() => {
    if (!missing) return;
    const first = !offered.has(missing);
    offered.add(missing);
    setOffers(first);
    return () => {
      if (first) offered.delete(missing);
    };
  }, [missing]);
  const value = before ?? now?.value;
  return {
    translation: value?.body ? value : undefined,
    error: now?.error,
    busy,
    offer: offers ? missing : undefined,
  };
}

/** What a message shows in place of its translation. */
function problemOf(e: unknown): Partial<Result> {
  if (e instanceof MissingLanguage) return { missing: e.language };
  const hidden = ConnectError.from(e).code === Code.PermissionDenied;
  // One message shows the error, and not each message of the screen.
  if (hidden || Date.now() < pausedUntil) return {};
  pausedUntil = Date.now() + 60_000;
  return { error: errorText(e) };
}
