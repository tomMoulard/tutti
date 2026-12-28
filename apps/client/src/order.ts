import { useRef } from "react";
import { type Chat, ChatOrder } from "./gen/tutti/v1/tutti_pb";
import { chatKey } from "./prefs";

/** The chats in the order of the user. The hub gives the newest one first. */
export function arrange(chats: Chat[], order: ChatOrder): Chat[] {
  if (order === ChatOrder.UNREAD)
    return [...chats.filter((c) => c.unread > 0), ...chats.filter((c) => c.unread === 0)];
  if (order === ChatOrder.NAME) return chats.toSorted((a, b) => a.title.localeCompare(b.title));
  return [...chats];
}

/** Keeps the present order while `still` is true. A new chat goes first. */
export function useOrder(chats: Chat[], order: ChatOrder, still: boolean): Chat[] {
  const last = useRef<string[]>([]);
  const next = arrange(chats, order);
  if (still && last.current.length > 0) {
    const at = new Map(last.current.map((key, i) => [key, i]));
    next.sort((a, b) => (at.get(chatKey(a)) ?? -1) - (at.get(chatKey(b)) ?? -1));
  }
  last.current = next.map(chatKey);
  return next;
}
