import type { Message } from "./gen/tutti/v1/tutti_pb";
import { spaced } from "./phone";

/** The first name of a person. A phone number, or a name without letters, stays complete. */
export const firstName = (name: string) =>
  /\p{L}/u.test(name) ? name.trim().split(/\s+/)[0] || name : spaced(name);

/** The complete name of the person who sent a message. */
export const senderOf = (m: Pick<Message, "fromMe" | "senderName">) =>
  m.fromMe ? "You" : spaced(m.senderName);

/** The same, with the first name only. */
export const writerOf = (m: Pick<Message, "fromMe" | "senderName">) =>
  m.fromMe ? "You" : firstName(m.senderName);

/** The first name of each person. A person can be in the list more than once. */
export const firstNames = (all: string[]) => [...new Set(all)].map(firstName);

/** For example "Noor, Theo and you". */
export function names(all: string[]): string {
  return all.length > 1 ? `${all.slice(0, -1).join(", ")} and ${all.at(-1)}` : (all[0] ?? "");
}
