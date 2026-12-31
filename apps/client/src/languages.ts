import type { Settings } from "./gen/tutti/v1/tutti_pb";

/**
 * The languages that the user can select. The hub has the same list in
 * internal/translate and internal/ondevice. own is the name that its speakers use.
 */
export const languages = [
  { name: "English", own: "English", code: "en" },
  { name: "French", own: "Français", code: "fr" },
  { name: "German", own: "Deutsch", code: "de" },
  { name: "Spanish", own: "Español", code: "es" },
  { name: "Italian", own: "Italiano", code: "it" },
  { name: "Portuguese", own: "Português", code: "pt" },
  { name: "Dutch", own: "Nederlands", code: "nl" },
  { name: "Arabic", own: "العربية", code: "ar" },
  { name: "Chinese", own: "中文", code: "zh" },
  { name: "Japanese", own: "日本語", code: "ja" },
  { name: "Korean", own: "한국어", code: "ko" },
  { name: "Polish", own: "Polski", code: "pl" },
  { name: "Russian", own: "Русский", code: "ru" },
  { name: "Turkish", own: "Türkçe", code: "tr" },
  { name: "Ukrainian", own: "Українська", code: "uk" },
];

export const ownName = (name: string) => languages.find((l) => l.name === name)?.own ?? name;

export const codeOf = (name: string) => languages.find((l) => l.name === name)?.code ?? "";

/** The packs for a translation on the device, for example "fr-en". All go through English. */
export const pairsBetween = (from: string, into: string) =>
  from === "en" || into === "en" ? [`${from}-${into}`] : [`${from}-en`, `en-${into}`];

const names = new Intl.DisplayNames("en", { type: "language" });
/** For example "Norwegian" for the code "no-Bokmål". */
export const languageName = (code: string) => names.of(code.split("-")[0] ?? code) ?? code;
export const languageNames = (codes: string[]) => [...new Set(codes.map(languageName))].join(", ");

/** These values take the place of a language. */
export const ofDevice = "device";
export const noTranslation = "none";

/** The languages that the user reads. The first one is the most important. */
export function readLanguages(s: Settings): string[] {
  return s.languages.length > 0 ? s.languages : [s.language || "English"];
}

/** Adds a language that the user reads, or removes it. One of them always stays. */
export const flipLanguage = (name: string) => (now: Settings) => {
  const saved = readLanguages(now);
  const next = saved.includes(name) ? saved.filter((x) => x !== name) : [...saved, name];
  return next.length > 0 ? { languages: next, language: "" } : {};
};

/** The language of the device. For an unknown one, the hub uses the first language of the user. */
export function deviceLanguage(s: Settings): string {
  const code = typeof navigator === "undefined" ? "" : navigator.language?.toLowerCase().split("-")[0];
  return languages.find((l) => l.code === code)?.name ?? readLanguages(s)[0] ?? "";
}

/** The language of the translations, as the hub finds it. */
export function translateInto(s: Settings): string {
  if (s.translateInto === ofDevice) return deviceLanguage(s);
  return s.translateInto || (readLanguages(s)[0] ?? "");
}
