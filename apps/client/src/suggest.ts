// The actions that Tutti suggests below a message. The device finds them in the
// text with these rules only. No server and no model reads the message for it.

import { dayKey, fromClock, onClock } from "./time";

export type Suggestion =
  | { kind: "event"; at: Date; allDay: boolean }
  | { kind: "alarm"; at: Date }
  | { kind: "place"; address: string };

/** A longer text is an article or a bill, and its dates are rarely for the user. */
const maxText = 500;
const hour = 3600_000;
const day = 24 * hour;
/** An address of an old message is not news. */
const newAddress = 7 * day;
const longestAlarm = 12 * hour;

// "\b" does not know the letters with an accent, for example in "août".
const word = (text: string) => new RegExp(`(?<![\\p{L}\\d])(?:${text})(?![\\p{L}\\d])`, "iu");

const weekdayNames = [
  "sunday|dimanche",
  "monday|lundi",
  "tuesday|mardi",
  "wednesday|mercredi",
  "thursday|jeudi",
  "friday|vendredi",
  "saturday|samedi",
];
const weekdays = weekdayNames.map(word);
const nextWeekdays = weekdayNames.map((d) => word(`next (?:${d})|(?:${d}) prochain`));
const past = word("yesterday|last|ago|hier|dernier|dernière");
/** These words move the day, and no rule here reads them. */
const farAway = word("next (?:week|month|year)|(?:semaine|année) prochaine|(?:mois|an) prochain");
const today = word("today|tonight|this evening|this afternoon|aujourd['’]hui|ce soir|cet après-midi");
const tomorrow = word("tomorrow|demain");
const months = [
  "january|janvier",
  "february|février",
  "march|mars",
  "april|avril",
  "may|mai",
  "june|juin",
  "july|juillet",
  "august|août",
  "september|septembre",
  "october|octobre",
  "november|novembre",
  "december|décembre",
];
const monthDays = months.map((m) => [
  word(`(\\d{1,2})(?:st|nd|rd|th|er)? (?:of )?(?:${m})(?:,? (\\d{4}))?`),
  word(`(?:${m}) (\\d{1,2})(?:st|nd|rd|th)?(?:,? (\\d{4}))?`),
]);

/** The minute of the day that a text names: "18:00", "18h30", "à 18h", or "6 pm". */
function clockTime(text: string): number | undefined {
  const half = word("(\\d{1,2})(?:[:.](\\d{2}))? ?([ap])\\.?m").exec(text);
  const full =
    word("(\\d{1,2})(?::| ?h ?)(\\d{2})").exec(text) ?? word("(?:à|vers|dès) (\\d{1,2}) ?h").exec(text);
  const [, h = "", m = "0", part] = half ?? full ?? [];
  if (h === "" || Number(m) > 59) return undefined;
  if (!part) return Number(h) < 24 ? Number(h) * 60 + Number(m) : undefined;
  if (Number(h) < 1 || Number(h) > 12) return undefined;
  return ((Number(h) % 12) + (part.toLowerCase() === "p" ? 12 : 0)) * 60 + Number(m);
}

function atMinute(d: Date, plus = 0, minute = 0): Date {
  const day = onClock(d);
  return fromClock(day.getUTCFullYear(), day.getUTCMonth(), day.getUTCDate() + plus, minute);
}

/** The date that a text names, for example "12 January" or "March 5, 2028". */
function dateIn(text: string): { month: number; date: number; year?: number } | undefined {
  for (const [month, forms] of monthDays.entries()) {
    const [, date, year] = forms.map((f) => f.exec(text)).find(Boolean) ?? [];
    if (date) return { month, date: Number(date), year: year ? Number(year) : undefined };
  }
  return undefined;
}

/** The next day with this date. Undefined for a day that is over, and for 31 June. */
function comingDay(x: { month: number; date: number; year?: number }, sent: Date): Date | undefined {
  const inYear = (year: number) => fromClock(year, x.month, x.date);
  const isOver = (d: Date) => d < atMinute(sent);
  const year = onClock(sent).getUTCFullYear();
  let at = inYear(x.year ?? year);
  if (isOver(at) && !x.year) at = inYear(year + 1);
  return !isOver(at) && onClock(at).getUTCDate() === x.date ? at : undefined;
}

/** How many days after the message the text names. */
function daysLater(text: string, sent: Date): number {
  if (tomorrow.test(text)) return 1;
  const weekday = today.test(text) ? -1 : weekdays.findIndex((x) => x.test(text));
  if (weekday < 0) return 0;
  const days = (weekday - onClock(sent).getUTCDay() + 7) % 7;
  return days === 0 && nextWeekdays[weekday]?.test(text) ? 7 : days;
}

function eventIn(text: string, sent: Date): Suggestion | undefined {
  if (past.test(text) || farAway.test(text)) return undefined;
  const named = dateIn(text);
  const day = named ? comingDay(named, sent) : atMinute(sent, daysLater(text, sent));
  if (!day) return undefined;
  const minutes = clockTime(text);
  // "See you tomorrow" is not an event, and "the 12 January" is one.
  if (minutes === undefined) return named ? { kind: "event", at: day, allDay: true } : undefined;
  const at = atMinute(day, 0, minutes);
  return at > sent ? { kind: "event", at, allDay: false } : undefined;
}

const wait = word("(?:in|dans) (\\d{1,3}|an?|une) ?(min|minutes?|hours?|heures?|h)");

function alarmIn(text: string, sent: Date): Suggestion | undefined {
  const [, number = "", unit = ""] = wait.exec(text) ?? [];
  if (number === "") return undefined;
  const length = (Number(number) || 1) * (unit.startsWith("m") ? 60_000 : hour);
  return length <= longestAlarm ? { kind: "alarm", at: new Date(sent.getTime() + length) } : undefined;
}

const name = "\\p{Lu}[\\p{L}\\d'’.-]*";
const small = "(?:de|du|des|la|le|les|et) |(?:d|l)['’]";
const streets = [
  `\\d{1,4}(?: ?bis| ?ter)?,? (?:rue|avenue|av\\.|boulevard|bd|place|quai|chemin|impasse|allée|cours|route) (?:${small})*${name}(?: (?:${small})*${name}){0,4}(?:,? \\d{5} ${name})?`,
  `\\d{1,5} (?:${name} ){1,4}(?:Street|St|Avenue|Ave|Road|Rd|Lane|Ln|Drive|Boulevard|Blvd|Square|Court|Way)(?:, ${name}(?: ${name})?)?`,
].map((x) => new RegExp(`(?<![\\p{L}\\d])${x}`, "u"));

function addressIn(text: string): string | undefined {
  return streets.map((x) => x.exec(text)?.[0]).find(Boolean);
}

/** What the user can do with a message that arrived at this time. */
export function suggestionsOf(text: string, sent: Date, now = new Date()): Suggestion[] {
  if (text.length > maxText) return [];
  const out: Suggestion[] = [];
  const plan = alarmIn(text, sent) ?? eventIn(text, sent);
  const last = plan?.kind === "event" && plan.allDay ? now.getTime() - day : now.getTime();
  if (plan && "at" in plan && plan.at.getTime() > last) out.push(plan);
  const address = now.getTime() - sent.getTime() < newAddress && addressIn(text);
  if (address) out.push({ kind: "place", address });
  return out;
}

const date = (d: Date) => dayKey(d).replaceAll("-", "");
const utc = (d: Date) => `${d.toISOString().replace(/[-:]/g, "").slice(0, 15)}Z`;
const escaped = (text: string) => text.replace(/[\\;,]/g, "\\$&").replace(/\r?\n/g, "\\n");
/** A line has 75 bytes at most, and the next one continues it after a space. */
const folded = (line: string) => line.replace(/.{18}(?=.)/gu, "$&\r\n ");

/** A file that each calendar can read. The event has one hour, or the complete day. */
export function calendarFile(id: string, text: string, at: Date, allDay: boolean, place = ""): string {
  const end = new Date(at.getTime() + (allDay ? day + hour : hour)); // A day can have 25 hours.
  const [title = ""] = text.trim().split("\n");
  return [
    "BEGIN:VCALENDAR",
    "VERSION:2.0",
    "PRODID:-//Tutti//Tutti//EN",
    "BEGIN:VEVENT",
    `UID:${id}@tutti`,
    `DTSTAMP:${utc(new Date())}`,
    ...(allDay
      ? [`DTSTART;VALUE=DATE:${date(at)}`, `DTEND;VALUE=DATE:${date(end)}`]
      : [`DTSTART:${utc(at)}`, `DTEND:${utc(end)}`]),
    `SUMMARY:${escaped(title.length > 80 ? `${title.slice(0, 79)}…` : title)}`,
    `DESCRIPTION:${escaped(text)}`,
    ...(place ? [`LOCATION:${escaped(place)}`] : []),
    "END:VEVENT",
    "END:VCALENDAR",
    "",
  ]
    .map(folded)
    .join("\r\n");
}
