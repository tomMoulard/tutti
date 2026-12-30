import { Code, ConnectError } from "@connectrpc/connect";
import { type ComponentRef, type RefObject, useEffect, useState } from "react";
import type { View } from "react-native";
import { api, errorText } from "./api";
import type { Message } from "./gen/tutti/v1/tutti_pb";
import { usePrefs } from "./prefs";

export type Translated = { body: string; language: string };
type Visible = ComponentRef<typeof View>;

// A chat can show many messages at the same time. The model gets a few of them
// at a time, and the other requests of the app do not wait.
const atOneTime = 3;
const waiting = new Set<() => Promise<void>>();
let active = 0;
// After a failure, the app does not ask for the other messages of the screen.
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

/** The translation of a received message, if the user wants it for all chats. */
export function useTranslation(m: Message, view: RefObject<Visible | null>) {
  const { autoTranslate, languages } = usePrefs();
  const [result, setResult] = useState<{ key: string; value?: Translated; error?: string }>();
  const [busy, setBusy] = useState(false);
  const { id, body } = m;
  const key = `${id}/${languages.join()}/${body}`;
  const wanted = autoTranslate && !m.fromMe && !m.deleted && !m.notice && body !== "";
  const ask = wanted && !m.translation && result?.key !== key;
  useEffect(() => {
    if (!ask) return;
    let gone = false;
    const job = async () => {
      if (gone) return;
      if (Date.now() < pausedUntil) return setBusy(false);
      try {
        const value = await api.translateMessage({ messageId: id, automatic: true });
        if (!gone) setResult({ key, value });
      } catch (e) {
        const hidden = ConnectError.from(e).code === Code.PermissionDenied;
        // One message shows the error, and not each message of the screen.
        const first = !hidden && Date.now() >= pausedUntil;
        if (first) pausedUntil = Date.now() + 60_000;
        if (!gone) setResult({ key, error: first ? errorText(e) : undefined });
      }
      if (!gone) setBusy(false);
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
  }, [ask, id, key, view]);
  if (!wanted) return {};
  const now = result?.key === key ? result : undefined;
  const value = m.translation ?? now?.value;
  return { translation: value?.body ? value : undefined, error: now?.error, busy };
}
