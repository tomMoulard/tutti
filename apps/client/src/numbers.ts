/** A number with a space after each three digits, for example "18 200". It stays on one line. */
export const numberText = (n: number) => n.toLocaleString("en-US").replaceAll(",", "\u00a0");
