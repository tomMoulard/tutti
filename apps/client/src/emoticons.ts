const faces: [string, string][] = [
  [":)", "🙂"],
  [":-)", "🙂"],
  [":D", "😄"],
  [":-D", "😄"],
  [";)", "😉"],
  [";-)", "😉"],
  [":(", "🙁"],
  [":-(", "🙁"],
  [":P", "😛"],
  [":-P", "😛"],
  [":'(", "😢"],
  ["<3", "❤️"],
];
const byText = new Map(faces);

/** Changes ":)" into an emoji. The text must be a word of its own, so an address stays the same. */
export const withEmoji = (text: string) =>
  text.replace(/(^|\s)(\S{2,3})(?=$|\s)/g, (all, space: string, word: string) => {
    const emoji = byText.get(word);
    return emoji ? space + emoji : all;
  });
