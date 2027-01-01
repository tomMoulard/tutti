import { Text, type TextStyle } from "react-native";
import { fontStyle } from "./fonts";
import { useTheme } from "./theme";

/** The text without its accents, in small letters. The hub does the same to find a message. */
export const folded = (text: string) =>
  text
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase();

/** The words of a search. */
export const wordsOf = (text: string) => text.split(/\s+/).filter(Boolean);

export const hasWords = (text: string, words: string[]) =>
  words.every((w) => folded(text).includes(folded(w)));

/** True when each of the words starts a word of the text. */
export const startsWords = (text: string, words: string[]) =>
  words.every((w) => wordsOf(folded(text)).some((start) => start.startsWith(folded(w))));

type Part = { text: string; found: boolean };

/** Cuts the text at each place that has one of the words. */
export function partsOf(text: string, words: string[]): Part[] {
  const letters = [...text];
  // One letter can become two or none, so each place also has its letter.
  let plain = "";
  const from: number[] = [];
  letters.forEach((letter, i) => {
    const f = folded(letter);
    plain += f;
    for (let n = 0; n < f.length; n++) from.push(i);
  });
  const marked = new Set<number>();
  for (const word of words.map(folded).filter(Boolean)) {
    for (let at = plain.indexOf(word); at >= 0; at = plain.indexOf(word, at + word.length)) {
      const last = from[at + word.length - 1] ?? 0;
      for (let i = from[at] ?? 0; i <= last; i++) marked.add(i);
    }
  }
  const parts: Part[] = [];
  letters.forEach((letter, i) => {
    const found = marked.has(i);
    const part = parts.at(-1);
    if (part && part.found === found) part.text += letter;
    else parts.push({ text: letter, found });
  });
  return parts;
}

/** The text near its first match, because a row shows only two lines. */
export function nearMatch(text: string, words: string[]): string {
  const [first, second] = partsOf(text, words);
  if (!first || first.found || !second || first.text.length < 80) return text;
  const start = first.text.slice(-40);
  return `...${start.slice(start.indexOf(" ") + 1)}${text.slice(first.text.length)}`;
}

// React Native does not know this role of the web.
const mark: object = { role: "mark" };

/** Marks the words that the user looks for. */
export function Marked(props: { text: string; words: string[] }) {
  const t = useTheme();
  const look = {
    ...fontStyle(t.font, "semibold"),
    color: t.ink,
    textDecorationLine: "underline",
    textDecorationThickness: 2,
    textUnderlineOffset: 3,
  } as TextStyle;
  return partsOf(props.text, props.words).map((p, i) =>
    p.found ? (
      <Text key={i} {...mark} style={look}>
        {p.text}
      </Text>
    ) : (
      p.text
    ),
  );
}
