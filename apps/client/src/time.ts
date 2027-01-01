import { type Timestamp, timestampDate } from "@bufbuild/protobuf/wkt";
import { Clock, DateStyle, type Settings, WeekStart } from "./gen/tutti/v1/tutti_pb";

let hourCycle: "h23" | "h12" | undefined;
let dates = DateStyle.UNSPECIFIED;
let weekStart = WeekStart.UNSPECIFIED;
/** Undefined is the time zone of the device. */
let timeZone: string | undefined;
/** Sets the clock, the dates, and the time zone for the complete app, before it draws. */
export function setClock(s: Settings) {
  dates = s.dates;
  weekStart = s.weekStart;
  hourCycle = s.clock === Clock.CLOCK_24 ? "h23" : s.clock === Clock.CLOCK_12 ? "h12" : undefined;
  const zone = s.ownTimeZone ? s.timeZone : undefined;
  if (zone === timeZone) return;
  timeZone = zone;
  clockText = clockTextIn(zone);
}

/** The time zone of the device, for example "Europe/Paris". */
export const deviceZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone;
/** The time zone that the app shows. */
export const shownZone = () => timeZone ?? deviceZone();

const clockTextIn = (zone?: string) =>
  new Intl.DateTimeFormat("sv", { dateStyle: "short", timeStyle: "medium", timeZone: zone });
let clockText = clockTextIn();

/**
 * What the clock of the user shows at a moment. The methods of a `Date` for UTC
 * read it, because the other ones only know the time zone of the device.
 */
export const onClock = (d: Date) => new Date(`${clockText.format(d).replace(" ", "T")}Z`);

/** The moment when the clock of the user shows this day and this minute. */
export function fromClock(year: number, month: number, date: number, minute = 0): Date {
  const shown = Date.UTC(year, month, date, 0, minute);
  const moment = (at: number) => new Date(shown - (onClock(new Date(at)).getTime() - at));
  // The first answer can be on the other side of a change to summer time.
  return moment(moment(shown).getTime());
}

/** The day of a moment, for example "2026-12-28". */
export const dayKey = (d = new Date()) => onClock(d).toISOString().slice(0, 10);
const isOn = (d: Date, days: number) => dayKey(d) === dayKey(at(days, 0));

/** The first day of the week. The value of Sunday is 0. */
export function firstWeekday(): number {
  if (weekStart === WeekStart.MONDAY) return 1;
  if (weekStart === WeekStart.SATURDAY) return 6;
  if (weekStart === WeekStart.SUNDAY) return 0;
  // TypeScript and older browsers do not know getWeekInfo.
  const place = new Intl.Locale(navigator.language) as { getWeekInfo?: () => { firstDay: number } };
  return (place.getWeekInfo?.().firstDay ?? 1) % 7;
}

const halfDays = () =>
  hourCycle ? hourCycle === "h12" : new Intl.DateTimeFormat([], { hour: "numeric" }).resolvedOptions().hour12;
/** "09:42", or "9:42 am" on a clock with 12 hours. */
const hours = (d: Date, zone = timeZone) =>
  d
    .toLocaleTimeString([], {
      hour: halfDays() ? "numeric" : "2-digit",
      minute: "2-digit",
      hourCycle,
      timeZone: zone,
    })
    .toLowerCase();
const weekday = (d: Date, form: "long" | "short" = "long") =>
  d.toLocaleDateString([], { weekday: form, timeZone });

/** A date in the style of the user. "sv" writes 2026-12-28, and "en-GB" 28/12/2026. */
function dateText(d: Date, form: Intl.DateTimeFormatOptions): string {
  if (dates === DateStyle.ISO) return dayKey(d);
  if (dates === DateStyle.NUMBERS) return d.toLocaleDateString("en-GB", { timeZone });
  const place = dates === DateStyle.DAY_FIRST ? "en-GB" : dates === DateStyle.MONTH_FIRST ? "en-US" : [];
  return d.toLocaleDateString(place, { ...form, timeZone });
}

export function time(ts: Timestamp | undefined): string {
  return ts ? hours(timestampDate(ts)) : "";
}

export function when(ts: Timestamp | undefined): string {
  if (!ts) return "";
  const d = timestampDate(ts);
  const time = hours(d);
  if (isOn(d, 0)) return time;
  return `${dateText(d, { day: "numeric", month: "short" })} ${time}`;
}

/** Today and the six days before it. The name of a day is clear only there. */
const isLately = (d: Date) => d >= at(-6, 0) && d < at(1, 0);
const isSoon = (d: Date) => d.getTime() > Date.now() && d.getTime() - Date.now() < 6 * 24 * 3600_000;

/** The short form for a list: "09:41", "Sun", or "20 Dec". */
export function whenShort(ts: Timestamp | undefined): string {
  if (!ts) return "";
  const d = timestampDate(ts);
  if (isOn(d, 0)) return hours(d);
  return isLately(d) ? weekday(d, "short") : dateText(d, { day: "numeric", month: "short" });
}

/** The year is necessary only when it is not the present one, and not for the next days. */
function dateOf(d: Date): Intl.DateTimeFormatOptions {
  const isClear = isSoon(d) || onClock(d).getUTCFullYear() === onClock(new Date()).getUTCFullYear();
  return { day: "numeric", month: "short", year: isClear ? undefined : "numeric" };
}

const nearDay = (d: Date) =>
  isOn(d, 0) ? "Today" : isOn(d, -1) ? "Yesterday" : isOn(d, 1) ? "Tomorrow" : undefined;

const longDate = (d: Date) => dateText(d, { ...dateOf(d), weekday: "long", month: "long" });

/** "Today", "Sunday", or a date for a day that is not in the last week. */
export function day(ts: Timestamp | undefined): string {
  if (!ts) return "";
  const d = timestampDate(ts);
  return nearDay(d) ?? (isLately(d) ? weekday(d) : longDate(d));
}

/** For a day before or after now, where "Sunday" alone is not clear: "today", or "Sunday 3 May". */
export function dueDay(ts: Timestamp): string {
  const d = timestampDate(ts);
  return nearDay(d)?.toLowerCase() ?? longDate(d);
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
  if (!ts) return "";
  const d = timestampDate(ts);
  return nearDay(d)?.toLowerCase() ?? `on ${dateText(d, { ...dateOf(d), month: "long" })}`;
}

/** After "until": "today", "Friday", or "12 January". */
export function lastDay(ts: Timestamp): string {
  const d = timestampDate(ts);
  return isSoon(d) && !nearDay(d) ? weekday(d) : onDay(ts).replace(/^on /, "");
}

/** After "Last message": "at 09:42", "yesterday", or "on Sunday". */
export function lastSaid(ts: Timestamp): string {
  const name = day(ts);
  if (name === "Today") return `at ${time(ts)}`;
  return name === "Yesterday" ? "yesterday" : `on ${name}`;
}

/** For example "30 September 2026". */
export const onDate = (d: Date) => dateText(d, { day: "numeric", month: "long", year: "numeric" });

/** For a list without the days: "09:41", "Yesterday, 16:20", "Sunday, 17:05", or "Tomorrow, 08:00". */
export function dayTime(ts: Timestamp | undefined): string {
  if (!ts) return "";
  const d = timestampDate(ts);
  if (isOn(d, 0)) return hours(d);
  return `${nearDay(d) ?? (isLately(d) ? weekday(d) : dateText(d, dateOf(d)))}, ${hours(d)}`;
}

const inside = (text: string) => text.replace(/^(Today|Yesterday|Tomorrow)/, (name) => name.toLowerCase());
/** After a word such as "since": "09:41", "yesterday, 16:20", or "Sunday, 17:05". */
export const timeInside = (ts: Timestamp | undefined) => inside(dayTime(ts));
/** For the middle of a sentence: "today", "Sunday", or "Monday 3 May". */
export const dayInside = (ts: Timestamp | undefined) => inside(day(ts));
/** For the middle of a sentence: "today at 08:15", or "Monday 3 May at 08:15". */
export const dayAt = (ts: Timestamp | undefined) => `${dayInside(ts)} at ${time(ts)}`;

function at(days: number, hour: number): Date {
  const now = onClock(new Date());
  return fromClock(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate() + days, hour * 60);
}

/** The last minute of a day. Today is the day 0. */
export const endOfDay = (days: number) => new Date(at(days + 1, 0).getTime() - 60_000);

type Later = { label: string; date: Date };

/** When a reminder comes that the user set with one press. */
export const tomorrowMorning = () => at(1, 8);

/** The usual times for a message that leaves later. "Tomorrow morning" is always the last one. */
export const sendLaterChoices = (): Later[] => [
  ...(onClock(new Date()).getUTCHours() < 17 ? [{ label: "Tonight", date: at(0, 18) }] : []),
  { label: "Tomorrow morning", date: tomorrowMorning() },
];

export function remindChoices(): Later[] {
  const now = new Date();
  const toMonday = (8 - onClock(now).getUTCDay()) % 7 || 7;
  return [
    { label: "In 1 hour", date: new Date(now.getTime() + 3600_000) },
    ...sendLaterChoices(),
    // On a Sunday, tomorrow is Monday.
    ...(toMonday > 1 ? [{ label: "Monday morning", date: at(toMonday, 8) }] : []),
  ];
}

/** For example "Tue 08:00", or "31 Jan, 08:00" for a time after this week. */
export function whenLater(d: Date): string {
  const time = hours(d);
  if (isOn(d, 0)) return time;
  const date = isSoon(d) ? weekday(d, "short") : dateText(d, dateOf(d));
  return `${date} ${time}`;
}

/** In a sentence about the next days: "today, 18:00", "tomorrow, 09:00", or "Monday, 09:00". */
export function soonTime(ts: Timestamp): string {
  const d = timestampDate(ts);
  const name = isOn(d, 0) ? "today" : isOn(d, 1) ? "tomorrow" : weekday(d);
  return `${name}, ${hours(d)}`;
}

/** The time of a minute of the day, for a text beside other times. */
export const minuteTime = (minute: number) => hours(new Date(minute * 60_000), "UTC");

/** Writes the times of a text with has_times, such as "17:00 to 21:00", with the clock of the user. */
export const withYourClock = (text: string) =>
  text.replace(/\b(?:[01]\d|2[0-3]):[0-5]\d\b/g, (at) => minuteTime(minutesOfDay(at) ?? 0));

/** For a list of times: "18:00" for today, and "Tue 29 Dec, 08:00" for each other day. */
export function whenFull(d: Date): string {
  const time = hours(d);
  if (isOn(d, 0)) return time;
  return `${weekday(d, "short")} ${dateText(d, dateOf(d))}, ${time}`;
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
