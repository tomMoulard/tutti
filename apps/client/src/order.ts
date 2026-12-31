import { type Chat, ChatOrder } from "./gen/tutti/v1/tutti_pb";
import { changeSettings } from "./prefs";

export const orders = [
  { label: "Newest first", value: ChatOrder.UNSPECIFIED },
  { label: "Unread first", value: ChatOrder.UNREAD },
  { label: "By name", value: ChatOrder.NAME },
];

/** The orders of one section. Without its own, it follows the settings. */
export const ownOrders: { label: string; value: ChatOrder | undefined }[] = [
  { label: "As in settings", value: undefined },
  ...orders,
];

export const setSectionOrder = (id: string, order?: ChatOrder) =>
  changeSettings((s) => {
    const { [id]: _, ...others } = s.sectionOrders;
    return { sectionOrders: order === undefined ? others : { ...others, [id]: order } };
  });

/** The chats in the order of the user. The hub gives the newest one first. */
export function arrange(chats: Chat[], order: ChatOrder, isUnread: (c: Chat) => boolean): Chat[] {
  if (order === ChatOrder.UNREAD) return firstOnes(chats, isUnread);
  if (order === ChatOrder.NAME) return chats.toSorted((a, b) => a.title.localeCompare(b.title));
  return chats;
}

/** Puts some chats before the other ones, and keeps the order in each part. */
export const firstOnes = (chats: Chat[], test: (c: Chat) => boolean) => [
  ...chats.filter(test),
  ...chats.filter((c) => !test(c)),
];
