import { useState } from "react";

import { DateStyle, type Settings, WeekStart } from "./gen/tutti/v1/tutti_pb";
import { Button, Card, OptionRow, Picker, PickList, Section, Select, Sheet } from "./kit";
import type { SetOptions } from "./Settings";

/** The dates, the week, and the time zone. */
export function RegionSection({ settings: s, set }: { settings: Settings; set: SetOptions }) {
  return (
    <Section title="Region">
      <Card>
        <OptionRow title="Dates">
          <Select
            label="Dates"
            value={s.dates}
            onChange={(dates) => set({ dates })}
            options={[
              { label: "Same as device", value: DateStyle.UNSPECIFIED },
              { label: "31 December", value: DateStyle.DAY_FIRST },
              { label: "31/12/2026", value: DateStyle.NUMBERS },
              { label: "2026-12-31", value: DateStyle.ISO },
              { label: "December 31", value: DateStyle.MONTH_FIRST, old: true },
            ]}
          />
        </OptionRow>
        <OptionRow title="First day of the week">
          <Select
            label="First day of the week"
            value={s.weekStart}
            onChange={(weekStart) => set({ weekStart })}
            options={[
              { label: "Same as device", value: WeekStart.UNSPECIFIED },
              { label: "Monday", value: WeekStart.MONDAY },
              { label: "Saturday", value: WeekStart.SATURDAY },
              { label: "Sunday", value: WeekStart.SUNDAY },
            ]}
          />
        </OptionRow>
        <OptionRow title="Time zone">
          <TimeZoneSelect settings={s} set={set} />
        </OptionRow>
      </Card>
    </Section>
  );
}

const device = "device";
const nameOf = (zone: string) => zone.replaceAll("_", " ");
const offsetOf = (timeZone: string) =>
  Intl.DateTimeFormat("en", { timeZone, timeZoneName: "shortOffset" })
    .formatToParts()
    .find((p) => p.type === "timeZoneName")?.value ?? "";

function TimeZoneSelect({ settings: s, set }: { settings: Settings; set: SetOptions }) {
  const [open, setOpen] = useState(false);
  const text = s.ownTimeZone ? nameOf(s.timeZone) : "Same as device";
  const pick = (id: string) =>
    set(id === device ? { ownTimeZone: false } : { ownTimeZone: true, timeZone: id });
  return (
    <>
      <Picker label={`Time zone: ${text}`} opens="dialog" text={text} onPress={() => setOpen(true)} />
      {open && (
        <Sheet
          title="Time zone"
          onClose={() => setOpen(false)}
          footer={<Button wide kind="solid" label="Done" onPress={() => setOpen(false)} />}
        >
          <PickList
            label="Time zones"
            search="Search a city"
            none="No city has this name."
            rows={[
              { id: device, label: "Same as device", detail: "" },
              ...Intl.supportedValuesOf("timeZone").map((zone) => ({
                id: zone,
                label: nameOf(zone),
                detail: offsetOf(zone),
              })),
            ]}
            selected={[s.ownTimeZone ? s.timeZone : device]}
            onPick={pick}
          />
        </Sheet>
      )}
    </>
  );
}
