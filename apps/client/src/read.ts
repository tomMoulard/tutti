import { useEffect, useRef } from "react";
import { api } from "./api";
import type { Message } from "./gen/tutti/v1/tutti_pb";

type Target = { case: "personId" | "teamId" | "threadId"; value: string };

/** Marks the messages as read while the user really looks at them. */
export function useMarkRead(target: Target, messages: Message[] | undefined) {
  const last = messages?.at(-1)?.id;
  const unread = messages?.some((m) => m.unread) ?? false;
  const now = useRef(target);
  now.current = target;
  const { value } = target;
  useEffect(() => {
    if (!unread || !last || !value) return;
    const mark = () => {
      if (typeof document !== "undefined" && !document.hasFocus()) return;
      // A failure has no effect for the user. The messages stay unread.
      void api
        .markRead({ target: now.current as { case: "personId"; value: string }, lastMessageId: last })
        .catch(() => undefined);
    };
    mark();
    if (typeof window === "undefined" || !window.addEventListener) return;
    window.addEventListener("focus", mark);
    return () => window.removeEventListener("focus", mark);
  }, [unread, last, value]);
}
