import { type Timestamp, timestampDate } from "@bufbuild/protobuf/wkt";
import { Clock, DateStyle } from "./gen/tutti/v1/tutti_pb";

let hourCycle: "h23" | "h12" | undefined;
let dates = DateStyle.UNSPECIFIED;
/** Sets the clock and the dates for the complete app, before it draws. */
export function setClock(c: Clock, style = DateStyle.UNSPECIFIED) {
  dates = style;
  hourCycle = c === Clock.CLOCK_24 ? "h23" : c === Clock.CLOCK_12 ? "h12" : undefined;
}
const hours = (d: Date) => d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hourCycle });

/** A date in the style of the user. "sv" writes 2026-12-28, and "en-GB" 28/12/2026. */
function dateText(d: Date, form: Intl.DateTimeFormatOptions): string {
  if (dates === DateStyle.ISO) return d.toLocaleDateString("sv");
  if (dates === DateStyle.NUMBERS) return d.toLocaleDateString("en-GB");
  const place = dates === DateStyle.DAY_FIRST ? "en-GB" : dates === DateStyle.MONTH_FIRST ? "en-US" : [];
  return d.toLocaleDateString(place, form);
}

export function time(ts: Timestamp | undefined): string {
  return ts ? hours(timestampDate(ts)) : "";
}

export function when(ts: Timestamp | undefined): string {
  if (!ts) return "";
  const d = timestampDate(ts);
  const time = hours(d);
  if (d.toDateString() === new Date().toDateString()) return time;
  return `${dateText(d, { day: "numeric", month: "short" })} ${time}`;
}

/** The short form for a list: a time for today, and a date for other days. */
export function whenShort(ts: Timestamp | undefined): string {
  if (!ts) return "";
  const d = timestampDate(ts);
  if (d.toDateString() === new Date().toDateString()) return when(ts);
  return dateText(d, { day: "numeric", month: "short" });
}

/** The year is necessary only when it is not the present one. */
function dateOf(d: Date): Intl.DateTimeFormatOptions {
  const year = d.getFullYear() === new Date().getFullYear() ? undefined : "numeric";
  return { day: "numeric", month: "short", year };
}

export function day(ts: Timestamp | undefined): string {
  if (!ts) return "";
  const d = timestampDate(ts);
  const yesterday = new Date();
  yesterday.setDate(yesterday.getDate() - 1);
  if (d.toDateString() === new Date().toDateString()) return "Today";
  if (d.toDateString() === yesterday.toDateString()) return "Yesterday";
  return dateText(d, { ...dateOf(d), weekday: "long", month: "long" });
}

/** The title of a group: "Today", "Sunday", or a date for a time before this week. */
export function dayTitle(ts: Timestamp): string {
  const name = day(ts);
  const d = timestampDate(ts);
  // The complete day has one title, so the hour has no effect.
  if (/^(Today|Yesterday)$/.test(name) || d < at(-6, 0)) return name;
  return d.toLocaleDateString([], { weekday: "long" });
}

/** The time between two events: "20 seconds", "4 min", or "1 h 5 min". */
export function howLong(seconds: number): string {
  if (seconds < 60) return seconds === 1 ? "1 second" : `${seconds} seconds`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes} min`;
  return `${Math.floor(minutes / 60)} h${minutes % 60 ? ` ${minutes % 60} min` : ""}`;
}

/** Inside a sentence: "today", "yesterday", or "on 3 November". */
export function onDay(ts: Timestamp | undefined): string {
  const name = day(ts);
  if (!ts || name === "Today" || name === "Yesterday") return name.toLowerCase();
  const d = timestampDate(ts);
  return `on ${dateText(d, { ...dateOf(d), month: "long" })}`;
}

/** After "Last message": "at 09:42", "yesterday", or "on Sunday". */
export function lastSaid(ts: Timestamp): string {
  const name = dayTitle(ts);
  if (name === "Today") return `at ${time(ts)}`;
  return name === "Yesterday" ? "yesterday" : `on ${name}`;
}

/** For example "30 September 2026". */
export const onDate = (d: Date) => dateText(d, { day: "numeric", month: "long", year: "numeric" });

/** For a list without the days: "09:41", "Yesterday, 16:20", or "Sunday, 17:05". */
export function dayTime(ts: Timestamp | undefined): string {
  if (!ts) return "";
  const d = timestampDate(ts);
  const name = day(ts);
  if (name === "Today") return hours(d);
  const age = Date.now() - d.getTime();
  if (name === "Yesterday" || age > 6 * 24 * 3600_000 || age < 0)
    return `${name === "Yesterday" ? name : dateText(d, dateOf(d))}, ${hours(d)}`;
  return `${d.toLocaleDateString([], { weekday: "long" })}, ${hours(d)}`;
}

/** After a word such as "since": "09:41", "yesterday, 16:20", or "Sunday, 17:05". */
export const pastTime = (ts: Timestamp | undefined) => dayTime(ts).replace("Yesterday", "yesterday");

/** For the middle of a sentence: "today at 08:15", or "Monday 3 May at 08:15". */
export function dayAt(ts: Timestamp | undefined): string {
  const name = day(ts);
  return `${/^(Today|Yesterday)$/.test(name) ? name.toLowerCase() : name} at ${time(ts)}`;
}

function at(days: number, hour: number): Date {
  const d = new Date();
  d.setDate(d.getDate() + days);
  d.setHours(hour, 0, 0, 0);
  return d;
}

export function laterChoices(): { label: string; date: Date }[] {
  const now = new Date();
  const toMonday = (8 - now.getDay()) % 7 || 7;
  return [
    { label: "In 1 hour", date: new Date(now.getTime() + 3600_000) },
    ...(now.getHours() < 17 ? [{ label: "Tonight", date: at(0, 18) }] : []),
    { label: "Tomorrow morning", date: at(1, 8) },
    // On a Sunday, tomorrow is Monday.
    ...(toMonday > 1 ? [{ label: "Monday morning", date: at(toMonday, 8) }] : []),
  ];
}

/** For example "Tue 08:00", or "31 Jan, 08:00" for a time after this week. */
export function whenLater(d: Date): string {
  const time = hours(d);
  if (d.toDateString() === new Date().toDateString()) return time;
  const soon = d.getTime() - Date.now() < 6 * 24 * 3600_000;
  const date = soon ? d.toLocaleDateString([], { weekday: "short" }) : dateText(d, dateOf(d));
  return `${date} ${time}`;
}

/** In a sentence about the next days: "today, 18:00", "tomorrow, 09:00", or "Monday, 09:00". */
export function soonTime(ts: Timestamp): string {
  const d = timestampDate(ts);
  const isOn = (days: number) => d.toDateString() === at(days, 0).toDateString();
  const name = isOn(0) ? "today" : isOn(1) ? "tomorrow" : d.toLocaleDateString([], { weekday: "long" });
  return `${name}, ${hours(d)}`;
}

/** The time of a minute of the day, for a text beside other times. */
export const minuteTime = (minute: number) => hours(new Date(2000, 0, 1, 0, minute));

/** For a list of times: "18:00" for today, and "Tue 29 Dec, 08:00" for each other day. */
export function whenFull(d: Date): string {
  const time = hours(d);
  if (d.toDateString() === new Date().toDateString()) return time;
  return `${dateText(d, { ...dateOf(d), weekday: "short" })}, ${time}`;
}

/** Reads "2027-01-31 09:30" in the time zone of the device. */
export function parseLocal(text: string): Date | undefined {
  const m = /^(\d{4})-(\d\d)-(\d\d)[ T](\d{1,2}):(\d\d)$/.exec(text.trim());
  if (!m) return undefined;
  const [y, mo, d, h, mi] = m.slice(1).map(Number) as [number, number, number, number, number];
  const date = new Date(y, mo - 1, d, h, mi);
  // Refuse a date such as February 31, which JavaScript moves to March.
  return date.getDate() === d && date.getHours() === h && date.getMinutes() === mi ? date : undefined;
}

export function minutesOfDay(text: string): number | undefined {
  const m = /^(\d{1,2}):(\d\d)$/.exec(text.trim());
  if (!m) return undefined;
  const minutes = Number(m[1]) * 60 + Number(m[2]);
  return Number(m[2]) < 60 && minutes <= 1440 ? minutes : undefined;
}

export function clock(minutes: number): string {
  return `${String(Math.floor(minutes / 60)).padStart(2, "0")}:${String(minutes % 60).padStart(2, "0")}`;
}
