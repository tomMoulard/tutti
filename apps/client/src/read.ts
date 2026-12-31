import { type Timestamp, timestampMs } from "@bufbuild/protobuf/wkt";
import { useEffect, useRef } from "react";
import { api } from "./api";
import type { Chat, Message } from "./gen/tutti/v1/tutti_pb";

type Target = { case: "personId" | "teamId" | "threadId"; value: string };

/** A failure has no effect for the user. The messages stay unread. */
const mark = (target: Target, lastMessageId: string) =>
  api.markRead({ target: target as { case: "personId"; value: string }, lastMessageId });

const newest = (chats: Chat[]) =>
  chats.flatMap((c) => c.lastAt ?? []).toSorted((a, b) => timestampMs(b) - timestampMs(a))[0];

/** Marks these chats and their threads as read. A message that arrives now stays unread. */
export function markChatsRead(chats: Chat[], until: Timestamp | undefined = newest(chats)) {
  const ids = (kind: "personId" | "teamId") =>
    chats.flatMap(({ target }) => (target.case === kind ? [target.value] : []));
  return api.markChatsRead({ personIds: ids("personId"), teamIds: ids("teamId"), until });
}

/** Does this now if the user looks at the page, and each time the user comes back to it. */
export function whenLooking(act: () => void): (() => void) | undefined {
  const look = () => {
    if (typeof document === "undefined" || document.hasFocus()) act();
  };
  look();
  if (typeof window === "undefined" || !window.addEventListener) return;
  window.addEventListener("focus", look);
  return () => window.removeEventListener("focus", look);
}

/**
 * Marks all these messages as read while the user looks at them. The result
 * stops it, after the user made a message unread again.
 */
export function useMarkRead(target: Target, messages: Message[] | undefined) {
  const last = messages?.at(-1)?.id;
  const unread = messages?.some((m) => m.unread) ?? false;
  const now = useRef(target);
  now.current = target;
  const stopped = useRef(false);
  const { value } = target;
  useEffect(() => {
    if (!unread || !last || !value) return;
    return whenLooking(() => {
      if (!stopped.current) void mark(now.current, last).catch(() => undefined);
    });
  }, [unread, last, value]);
  return () => {
    stopped.current = true;
  };
}

/** Marks a chat as read up to the message that the user sees. */
export function useReadUpTo(target: Target) {
  const now = useRef(target);
  now.current = target;
  // The message to report, and the last one that the hub got.
  const next = useRef<string>(undefined);
  const sent = useRef<string>(undefined);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const stopped = useRef(false);
  const report = useRef(() => {
    timer.current = undefined;
    const id = next.current;
    if (!id || stopped.current || id === sent.current) return;
    sent.current = id;
    void mark(now.current, id).catch(() => {
      sent.current = undefined;
    });
  });
  // The user can leave the chat before the report.
  useEffect(
    () => () => {
      clearTimeout(timer.current);
      report.current();
    },
    [],
  );
  return {
    seen: (id: string) => {
      next.current = id;
      // Each report loads the chat again, so a scroll does not send many.
      timer.current ??= setTimeout(report.current, 250);
    },
    /** The user made a message unread, so this look at the chat ends. */
    stop: () => {
      stopped.current = true;
    },
  };
}
