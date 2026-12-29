import { useSyncExternalStore } from "react";
import { errorText } from "./api";
import { draftOf, keepDraft } from "./drafts";
import { type Pending, stopJob, uploadedId } from "./files";

/**
 * A message that leaves after its last upload, also when the user looks at a
 * different chat. Nothing in it changes after the user pressed the button.
 */
export type OnWay = {
  target: string;
  body: string;
  /** The keys of its files. */
  files: string[];
  /** A text in the field that does not leave with the message. */
  rest: string;
  send: (fileIds: string[]) => Promise<{ messageId: string }>;
  /** The hub gets the message now. Nothing can stop it. */
  leaves: boolean;
};
type End = { way: OnWay; id?: string; error?: string };

const ways = new Map<string, OnWay>();
const watchers = new Set<() => void>();
/** The composers on the screen, by the name of their draft. */
const composers = new Map<string, (end: End) => void>();

function set(key: string, way?: OnWay) {
  if (way) ways.set(key, way);
  else ways.delete(key);
  for (const tell of watchers) tell();
}

export const useOnWay = (key: string) =>
  useSyncExternalStore(
    (tell) => {
      watchers.add(tell);
      return () => watchers.delete(tell);
    },
    () => ways.get(key),
  );

/** Tells a composer how the message ended. Without a composer, the draft changes. */
export function onWayEnd(key: string, tell: (end: End) => void) {
  composers.set(key, tell);
  return () => {
    if (composers.get(key) === tell) composers.delete(key);
  };
}

/** Keeps the message here, if it is not too late. */
export function stopWay(key: string) {
  if (ways.get(key)?.leaves === false) set(key);
}

export async function sendAfterUploads(
  key: string,
  files: Pending[],
  message: Omit<OnWay, "files" | "leaves">,
) {
  const way: OnWay = { ...message, files: files.map((p) => p.key), leaves: false };
  set(key, way);
  // A failed file shows its own error, and the message stays a draft.
  const ids = await Promise.all(files.map(uploadedId)).catch(() => undefined);
  if (ways.get(key) !== way) return;
  if (!ids) return set(key);
  set(key, { ...way, leaves: true });
  const end: End = await way.send(ids).then(
    ({ messageId }) => ({ way, id: messageId }),
    (e) => ({ way, error: errorText(e) }),
  );
  const tell = composers.get(key);
  const draft = draftOf(key);
  if (tell) tell(end);
  else if (end.error !== undefined) {
    if (draft) keepDraft(key, { ...draft, error: end.error });
  } else {
    for (const p of draft?.files ?? []) stopJob(p.key);
    keepDraft(key, way.rest ? { text: way.rest, files: [], chat: draft?.chat } : undefined);
  }
  set(key);
}
