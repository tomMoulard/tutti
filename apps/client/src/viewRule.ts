import type { Chat, Section } from "./gen/tutti/v1/tutti_pb";
import { isMuted } from "./prefs";

type Test = (c: Chat, sections: Section[]) => boolean;

const flags: Record<string, Test> = {
  unread: (c) => c.unread > 0,
  /** The other person wrote the last message. */
  waiting: (c) => c.lastSender !== "You" && c.lastSender !== "Tutti",
  pinned: (c) => Boolean(c.flags?.pinned),
  muted: (c) => Boolean(isMuted(c)),
  failed: (c) => c.failed,
  person: (c) => c.target.case === "personId",
  team: (c) => c.target.case === "teamId",
};

const values: Record<string, (value: string) => Test | undefined> = {
  network: (v) => (c) => v.split(",").some((n) => c.networks.includes(n)),
  section: (v) => (c, sections) =>
    sections.some((s) => s.id === c.sectionId && s.name.toLowerCase().replaceAll(" ", "-") === v),
  since: (v) => {
    const days = /^(\d+)d$/.exec(v)?.[1];
    if (!days) return undefined;
    return (c) => Number(c.lastAt?.seconds ?? 0n) * 1000 > Date.now() - Number(days) * 24 * 3600_000;
  },
};

/** The words that a filter knows, for the help text. */
export const viewHelp =
  "Words: unread, waiting (you did not answer), failed, pinned, muted, person, team, network:slack,teams, section:work, since:7d. Put not: before a word for the opposite. Any other word is a part of the name.";

/** Reads a filter such as "unread network:slack not:muted". All the words must be true. */
export function readView(query: string): { test: Test; error?: string } {
  const tests: Test[] = [];
  for (const word of query.toLowerCase().split(/\s+/).filter(Boolean)) {
    const not = word.startsWith("not:");
    const text = not ? word.slice(4) : word;
    const colon = text.indexOf(":");
    const test =
      colon > 0
        ? values[text.slice(0, colon)]?.(text.slice(colon + 1))
        : (flags[text] ?? ((c: Chat) => c.title.toLowerCase().includes(text)));
    if (!test || !text) return { test: () => false, error: `Tutti does not know "${word}".` };
    tests.push(not ? (c, s) => !test(c, s) : test);
  }
  return { test: (c, s) => tests.every((x) => x(c, s)) };
}
