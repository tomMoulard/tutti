import type { Model } from "./gen/tutti/v1/tutti_pb";

/** A company or a computer that runs models. */
export type Provider = { name: string; baseUrl: string };

export const claude: Provider = { name: "Claude", baseUrl: "https://api.anthropic.com/v1" };
export const openAI: Provider = { name: "OpenAI", baseUrl: "https://api.openai.com/v1" };
/** The usual address of Ollama, on the computer of the hub. */
export const local: Provider = { name: "Local model", baseUrl: "http://localhost:11434/v1" };

export const providers = [claude, openAI, local];

/** The provider of an address. Each address that no company has is a server of the user. */
export const providerOf = (baseUrl: string) => [claude, openAI].find((p) => p.baseUrl === baseUrl) ?? local;

/** For example "localhost:11434". */
export const hostOf = (baseUrl: string) => baseUrl.replace(/^https?:\/\//, "").split("/")[0] ?? "";

type Known = { family: string; version: number; dated: string };

const capital = (word: string) => word.charAt(0).toUpperCase() + word.slice(1);

/** Reads an ID such as "claude-sonnet-5-6", "claude-haiku-5-5-20260930", or "gpt-6.1-terra". */
function read(id: string): (Known & { name: string }) | undefined {
  const c = /^claude-([a-z]+)-(\d+)(?:-(\d{1,2}))?(?:-(\d{8}))?$/.exec(id);
  if (c) {
    const [, family = "", major, minor, dated = ""] = c;
    const version = [major, minor].filter(Boolean).join(".");
    return { family, version: Number(version), dated, name: `Claude ${capital(family)} ${version}` };
  }
  const g = /^gpt-(\d+(?:\.\d+)?)-([a-z]+)$/.exec(id);
  if (!g) return undefined;
  const [, version = "", family = ""] = g;
  return { family, version: Number(version), dated: "", name: `GPT-${version} ${capital(family)}` };
}

/** The name of a model for a reader. An unknown one keeps its ID. */
export function modelName(id: string): string {
  const known = read(id);
  if (!known) return id;
  return known.dated ? `${known.name} (${known.dated})` : known.name;
}

/** What each family of models is for, in the order of the list. */
const families: { names: string[]; about: string; usual?: boolean }[] = [
  { names: ["fable", "astra"], about: "Most capable, highest price" },
  { names: ["opus", "sol"], about: "For harder work, high price" },
  { names: ["sonnet", "terra"], about: "Good for messages, medium price", usual: true },
  { names: ["haiku", "luna"], about: "Short answers, lowest price" },
];

/** The newest model of a family. */
const newestOf = (ids: string[], names: string[]) =>
  ids
    .filter((id) => names.includes(read(id)?.family ?? ""))
    .toSorted((a, b) => (read(b)?.version ?? 0) - (read(a)?.version ?? 0))[0];

/** The models of an endpoint with a line of help. The newest one of each family is first. */
export function choices(ids: string[], baseUrl: string): { id: string; label: string; detail: string }[] {
  const provider = providerOf(baseUrl);
  const first = families.flatMap(({ names, about }) => {
    const id = provider === local ? undefined : newestOf(ids, names);
    return id ? [{ id, label: modelName(id), detail: about }] : [];
  });
  const rest = ids.filter((id) => !first.some((f) => f.id === id));
  const from = provider === local ? `At ${hostOf(baseUrl)}` : `From ${provider.name}`;
  return [...first, ...rest.map((id) => ({ id, label: modelName(id), detail: from }))];
}

/** The model that is good for messages, or the first one. */
export const usualModel = (ids: string[]) =>
  newestOf(ids, families.find((f) => f.usual)?.names ?? []) ?? ids[0] ?? "";

/** The line below the name of a provider. */
export function aboutModel(m: Model, name = modelName(m.model)): string {
  if (providerOf(m.baseUrl) === local) return `${name}, at ${hostOf(m.baseUrl)}`;
  if (m.keyEnd) return `${name}. Key ends in ${m.keyEnd}`;
  return `${name}. ${m.hasApiKey ? "It has a key" : "No key yet"}`;
}
