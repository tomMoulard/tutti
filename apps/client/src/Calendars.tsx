import { useState } from "react";
import { api, useAction, useLive } from "./api";
import { ChangeKind, type Event } from "./gen/tutti/v1/tutti_pb";
import { Close } from "./icons";
import { Button, Card, ErrorText, Field, IconButton, ListRow, Section, SwitchRow, T } from "./kit";
import { when } from "./time";

const eventTime = (e: Event) =>
  e.allDay ? when(e.start).replace(/ \S*\d\d:\d\d.*$/, ", all day") : when(e.start);

/** The calendars that Tutti reads, and what the assistant gets from them. */
export function Calendars(props: { read: boolean; onRead: (on: boolean) => void }) {
  const { data } = useLive("calendars", [ChangeKind.TOOLS], (hub) => hub.listCalendars({}));
  const { data: next } = useLive("events", [ChangeKind.TOOLS], (hub) => hub.listEvents({}));
  const [name, setName] = useState("");
  const [url, setUrl] = useState("");
  const { run, error, busy } = useAction();
  const add = () =>
    void run(() => api.addCalendar({ name, url })).then((ok) => {
      if (!ok) return;
      setName("");
      setUrl("");
    });
  const calendars = data?.calendars ?? [];
  return (
    <Section
      title="Calendar"
      note="Tutti only reads it. The model gets the free and busy times, and never the name of an event."
    >
      {calendars.length > 0 && (
        <Card>
          {calendars.map((c) => (
            <ListRow
              key={c.id}
              title={c.name}
              subtitle={c.host}
              right={
                <IconButton
                  label={`Remove the calendar ${c.name}`}
                  icon={Close}
                  size={38}
                  onPress={() => void run(() => api.deleteCalendar({ calendarId: c.id }))}
                />
              }
            />
          ))}
          <SwitchRow
            title="The assistant can use my free and busy times"
            on={props.read}
            onChange={props.onRead}
          />
        </Card>
      )}
      {calendars.map((c) => (
        <ErrorText key={c.id} text={c.error && `${c.name}: ${c.error}`} />
      ))}
      {(next?.events.length ?? 0) > 0 && (
        <T size={14} muted>
          Next:{" "}
          {next?.events
            .slice(0, 3)
            .map((e) => `${e.title || "Event"} (${eventTime(e)})`)
            .join(", ")}
        </T>
      )}
      <Card padded>
        <Field label="Name of the calendar" placeholder="Work" value={name} onChangeText={setName} />
        <Field
          label="Private address in the iCal format"
          placeholder="https://calendar.example.com/private/basic.ics"
          autoCapitalize="none"
          value={url}
          onChangeText={setUrl}
          onSubmitEditing={() => url.trim() && add()}
        />
        <T size={13} muted>
          In Google Calendar: Settings, your calendar, "Secret address in iCal format". In Outlook: Settings,
          Shared calendars, Publish a calendar. Each person with this address can read your calendar, so Tutti
          encrypts it.
        </T>
        <Button label="Add the calendar" disabled={busy || !url.trim()} onPress={add} />
        <ErrorText text={error} />
      </Card>
    </Section>
  );
}
