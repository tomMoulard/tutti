import { timestampDate, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { type ReactNode, useMemo, useState } from "react";
import { View } from "react-native";
import { api, useAction } from "./api";
import { saveCalendar, saveEvent, startOf } from "./cards";
import type { Message, PlannedEvent } from "./gen/tutti/v1/tutti_pb";
import { AddToCalendar, Alarm, Check, Close, type Icon, MapPin } from "./icons";
import { keptName } from "./kept";
import { Button, ErrorText, IconButton, LineLink, T } from "./kit";
import { searchMap } from "./place";
import { calendarFile, type Suggestion, suggestionsOf } from "./suggest";
import { useTheme } from "./theme";
import { whenLater } from "./time";

/** The device keeps the last answers of the user only. A suggestion is short-lived. */
const maxAnswers = 200;

type Answer = "hidden" | "done";
/** What the user did with each suggestion, by the ID of its message. All the bubbles share it. */
function answers(): Record<string, Answer> {
  try {
    return JSON.parse(localStorage.getItem(keptName("suggestions")) ?? "{}");
  } catch {
    return {}; // The device has no such storage.
  }
}
function keepAnswer(id: string, answer: Answer) {
  const all = Object.entries({ ...answers(), [id]: answer }).slice(-maxAnswers);
  localStorage.setItem(keptName("suggestions"), JSON.stringify(Object.fromEntries(all)));
}

async function addToCalendar(m: Message, { at, allDay }: Extract<Suggestion, { kind: "event" }>) {
  if (m.card?.event) await saveEvent(m.id, m.card.event);
  else await saveCalendar(calendarFile(m.id, m.body, at, allDay));
}

/** For example "18:00", "Tue 18:00", or "12 Jan". */
const dayOnly = (at: Date) => whenLater(at).replace(/,? \S*\d[:.]\d\d.*$/, "");

/** An event that somebody planned, while it is not over. */
function comingEvent(e: PlannedEvent): Suggestion[] {
  const at = startOf(e);
  const end = at.getTime() + (e.allDay ? 24 * 3600_000 : 0);
  return end > Date.now() ? [{ kind: "event", at, allDay: e.allDay }] : [];
}

/** What the user can do with a date or an address in a message, below its text. */
export function Suggestions({ message: m }: { message: Message }) {
  const sent = m.sentAt;
  const event = m.card?.event;
  const found = useMemo(
    () => (event ? comingEvent(event) : sent ? suggestionsOf(m.body, timestampDate(sent)) : []),
    [m.body, event, sent],
  );
  if (found.length === 0) return null;
  return (
    <>
      {found.map((x) => (
        <One key={x.kind} message={m} suggestion={x} />
      ))}
    </>
  );
}

function One(props: { message: Message; suggestion: Suggestion }) {
  const { message: m, suggestion: x } = props;
  const id = `${m.id}/${x.kind}`;
  const [answer, setAnswer] = useState(() => answers()[id]);
  const { run, error, busy } = useAction();
  const keep = (to: Answer) => {
    setAnswer(to);
    keepAnswer(id, to);
  };
  const offer = (look: { solid?: boolean; icon: Icon; label: string; hint?: string }, act: () => void) => (
    <View style={{ maxWidth: "100%", gap: 4 }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: 4, maxWidth: "100%" }}>
        <View style={{ flexShrink: 1 }}>
          <Button
            kind={look.solid ? "solid" : "light"}
            icon={look.icon}
            label={look.label}
            hint={look.hint}
            small
            disabled={busy}
            onPress={act}
          />
        </View>
        <IconButton quiet label="Hide this suggestion" icon={Close} onPress={() => keep("hidden")} />
      </View>
      <ErrorText text={error} />
    </View>
  );
  if (x.kind === "alarm") {
    const when = whenLater(x.at);
    const set = (at?: Date) =>
      void run(() => api.setReminder({ messageId: m.id, at: at && timestampFromDate(at) }));
    // The status line tells the reminder of a different time.
    if (m.remindAt && Math.abs(timestampDate(m.remindAt).getTime() - x.at.getTime()) < 60_000)
      return (
        <Done text={`Alarm set for ${when}`}>
          <LineLink label="Undo" hint="Undo the alarm" onPress={() => set()} />
        </Done>
      );
    if (answer) return null;
    return offer({ solid: true, icon: Alarm, label: `Set alarm for ${when}` }, () => set(x.at));
  }
  if (answer === "hidden") return null;
  if (x.kind === "place")
    return offer(
      { icon: MapPin, label: "Show on the map", hint: `Show ${x.address} on the map` },
      () => void window.open(searchMap(x.address), "_blank", "noopener"),
    );
  const when = x.allDay ? dayOnly(x.at) : whenLater(x.at);
  // Tutti gives the event to the calendar of the device, and does not see what it does with it.
  if (answer === "done") return <Done text={`Calendar file saved, ${when}`} />;
  return offer(
    { icon: AddToCalendar, label: `Add to calendar, ${when}` },
    () => void run(() => addToCalendar(m, x)).then((ok) => ok && keep("done")),
  );
}

function Done(props: { text: string; children?: ReactNode }) {
  const t = useTheme();
  return (
    <View
      role="status"
      style={{ flexDirection: "row", alignItems: "center", gap: 8, minHeight: 28, paddingHorizontal: 4 }}
    >
      <Check size={16} color={t.ink} />
      <T size={14} weight="medium">
        {props.text}
      </T>
      {props.children}
    </View>
  );
}
