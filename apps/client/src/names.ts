/** The first name of a person. A telephone number has spaces, but no first name. */
export const firstName = (name: string) => (/\p{L}/u.test(name) ? name.trim().split(/\s+/)[0] || name : name);

/** For example "Noor, Theo and you". */
export function names(all: string[]): string {
  return all.length > 1 ? `${all.slice(0, -1).join(", ")} and ${all.at(-1)}` : (all[0] ?? "");
}
