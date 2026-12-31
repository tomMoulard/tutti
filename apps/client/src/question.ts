/** "Is there a date?" as a part of a sentence: "there is a date". A different form of question gives nothing. */
export function factOf(question: string): string | undefined {
  const [, verb = "", who = "", rest = ""] =
    /^(is|are|was|were|can|will) (there|it|this|that|he|she|they|we|you|i) (.+)\?$/i.exec(question.trim()) ??
    [];
  if (!rest) return;
  return `${who === "I" ? who : who.toLowerCase()} ${verb.toLowerCase()} ${rest}`;
}

/** What a repeat tells after its last time: "Still no date", or "Still no". */
export function stillNo(question: string): string {
  const thing = /^there (?:is|are|was|were) (?:an? |any )?(.+)$/.exec(factOf(question) ?? "")?.[1];
  return ["Still no", thing].filter(Boolean).join(" ");
}
