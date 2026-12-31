import type { Timestamp } from "@bufbuild/protobuf/wkt";
import type { Chat, Section } from "./gen/tutti/v1/tutti_pb";
import { isMuted } from "./prefs";

type Test = (c: Chat, sections: Section[]) => boolean;

/** The other person wrote the last message. */
const waits: Test = (c) => c.lastSender !== "You" && c.lastSender !== "Tutti";

const flags: Record<string, Test> = {
  unread: (c) => c.unread > 0,
  waiting: waits,
  pinned: (c) => Boolean(c.flags?.pinned),
  muted: (c) => Boolean(isMuted(c)),
  failed: (c) => c.failed,
  person: (c) => c.target.case === "personId",
  team: (c) => c.target.case === "teamId",
};

/** The start of the time that "7d" or "1st" (the first day of the month) means. */
function startOf(value: string): number | undefined {
  const now = new Date();
  if (value === "1st") return new Date(now.getFullYear(), now.getMonth(), 1).getTime();
  const days = /^(\d+)d$/.exec(value)?.[1];
  return days ? now.getTime() - Number(days) * 24 * 3600_000 : undefined;
}

const isAfter = (at: Timestamp | undefined, start: number) => Number(at?.seconds ?? 0n) * 1000 >= start;
const withFile = "has:file";

/** `group` is all the words that must be true together. */
const values: Record<string, (value: string, group: string[]) => Test | undefined> = {
  network: (v) => (c) => v.split(",").some((n) => c.networks.includes(n)),
  section: (v) => (c, sections) =>
    sections.some((s) => s.id === c.sectionId && s.name.toLowerCase().replaceAll(" ", "-") === v),
  asks: (v) => (v === "me" ? (c, s) => waits(c, s) && c.lastBody.includes("?") : undefined),
  has: (v) => (v === "file" ? (c) => c.lastFileAt !== undefined : undefined),
  since: (v, group) => {
    const start = startOf(v);
    if (start === undefined) return undefined;
    // With a file, the time is the one of the file.
    return (c) => isAfter(group.includes(withFile) ? c.lastFileAt : c.lastAt, start);
  },
};

/** The words that a filter knows, for the help text. */
export const viewHelp =
  "Words: unread, asks:me (the last message asks you something), waiting (you did not answer), failed, pinned, muted, person, team, network:slack,teams, section:work, has:file, since:7d, since:1st (this month). Put not: before a word for the opposite, and or between two rules. Any other word is a part of the name.";

/** True when a filter needs the files of the chats. */
export const needsFiles = (query: string) => query.toLowerCase().includes(withFile);

function readWord(word: string, group: string[]): Test | undefined {
  const not = word.startsWith("not:");
  const text = not ? word.slice(4) : word;
  const [key = "", value = ""] = text.split(/:(.*)/);
  const test = text.includes(":")
    ? values[key]?.(value, group)
    : (flags[text] ?? ((c: Chat) => c.title.toLowerCase().includes(text)));
  if (!test || !text) return undefined;
  return not ? (c, s) => !test(c, s) : test;
}

/**
 * Reads a filter such as "unread network:slack or asks:me". All the words of one
 * side of "or" must be true.
 */
export function readView(query: string): { test: Test; error?: string } {
  const groups: Test[][] = [];
  for (const side of query.toLowerCase().split(/(?:^|\s)or(?=\s|$)/)) {
    const words = side.split(/\s+/).filter(Boolean);
    if (words.length === 0) return { test: () => false, error: 'Write a rule on each side of "or".' };
    const tests: Test[] = [];
    for (const word of words) {
      const test = readWord(word, words);
      if (!test) return { test: () => false, error: `Tutti does not know "${word}".` };
      tests.push(test);
    }
    groups.push(tests);
  }
  return { test: (c, s) => groups.some((tests) => tests.every((x) => x(c, s))) };
}
