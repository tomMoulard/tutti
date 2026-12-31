import { type Chat, ChatOrder, type Settings } from "./gen/tutti/v1/tutti_pb";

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

export const withSectionOrder = (id: string, order?: ChatOrder) => (s: Settings) => {
  const { [id]: _, ...others } = s.sectionOrders;
  return { sectionOrders: order === undefined ? others : { ...others, [id]: order } };
};

/** The chats in the order of the user. The hub gives the newest one first. */
export function arrange(chats: Chat[], order: ChatOrder, isUnread: (c: Chat) => boolean): Chat[] {
  if (order === ChatOrder.UNREAD) return firstOnes(chats, isUnread);
  if (order === ChatOrder.NAME) return chats.toSorted((a, b) => a.title.localeCompare(b.title));
  return chats;
}

/** Puts some items before the other ones, and keeps the order in each part. */
export const firstOnes = <V>(list: V[], test: (v: V) => boolean) => [
  ...list.filter(test),
  ...list.filter((v) => !test(v)),
];
