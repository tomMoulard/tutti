import { type Timestamp, timestampDate } from "@bufbuild/protobuf/wkt";

export function when(ts: Timestamp | undefined): string {
  if (!ts) return "";
  const d = timestampDate(ts);
  const time = d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  if (d.toDateString() === new Date().toDateString()) return time;
  return `${d.toLocaleDateString([], { day: "numeric", month: "short" })} ${time}`;
}

function at(days: number, hour: number): Date {
  const d = new Date();
  d.setDate(d.getDate() + days);
  d.setHours(hour, 0, 0, 0);
  return d;
}

export function laterChoices(): { label: string; date: Date }[] {
  const toMonday = (8 - new Date().getDay()) % 7 || 7;
  return [
    { label: "In 1 hour", date: new Date(Date.now() + 3600_000) },
    { label: "Tomorrow 9:00", date: at(1, 9) },
    { label: "Monday 9:00", date: at(toMonday, 9) },
  ];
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
