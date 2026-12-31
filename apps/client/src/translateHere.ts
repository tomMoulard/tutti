import { onLock } from "./api";
import { codeOf, languageName } from "./languages";
import { canRun, type Kept, MissingLanguage, packs, program } from "./onDevice";
import type { Translated } from "./translate";

// This device translates a message itself, with Bergamot, the program of
// Firefox, and one pack for each pair of languages. No server and no model gets
// the message, also after a failure. translate.worker.ts does the work.

export type Job = {
  files: Kept[];
  text: string;
  into: string;
  /** The languages that need no translation. Undefined when the user asks for this message. */
  read?: string[];
};
/** The body is empty when no translation is necessary, and from when the language is not clear. */
export type Answer = { body: string; from: string } | { missing: string };

export const translationPacks = packs("tutti-translation");
const bergamot = program<Job, Answer>(() => new Worker(new URL("./translate.worker", import.meta.url)));

/** Tells why this device cannot translate into a language, or nothing when it can. */
export function whyNotHere(into: string): string | undefined {
  if (!canRun()) return "This device is too old to translate, or has too little memory.";
  if (!codeOf(into)) return `This device cannot translate into ${into}.`;
}

export async function removeTranslation() {
  await bergamot.stop();
  await translationPacks.clear();
}

// A message can be in a hidden chat, so a lock forgets them. The device never
// stores them: it makes them again in a moment, and nothing stays of a message
// that is deleted.
let made = new Map<string, Translated>();
onLock(() => {
  made = new Map();
});
const keyOf = (text: string, into: string, read?: string[]) => JSON.stringify([into, read, text]);

/** The translation that this page has already. */
export const madeHere = (text: string, into: string, read?: string[]) => made.get(keyOf(text, into, read));

export async function translateHere(text: string, into: string, read?: string[]): Promise<Translated> {
  const before = madeHere(text, into, read);
  if (before) return before;
  const problem = whyNotHere(into);
  if (problem) throw new Error(problem);
  const kept = made; // A lock during the work forgets this answer too.
  const files = await translationPacks.all();
  const answer = await bergamot.ask({ files, text, into: codeOf(into), read: read?.map(codeOf) });
  if ("missing" in answer) throw new MissingLanguage(answer.missing);
  if ("problem" in answer) {
    console.warn("A message has no translation:", answer.problem);
    throw new Error("This device cannot translate this message.");
  }
  if (!read && !answer.from) throw new Error("This device does not know the language of this message.");
  const translated = { body: answer.body, language: into, from: answer.from && languageName(answer.from) };
  kept.set(keyOf(text, into, read), translated);
  return translated;
}
