import { useState } from "react";
import { DateStyle, WeekStart } from "./gen/tutti/v1/tutti_pb";
import { Plus } from "./icons";
import {
  Button,
  Card,
  ListChip,
  OptionRow,
  Picker,
  PickList,
  Row,
  Section,
  Select,
  Sheet,
  SwitchRow,
} from "./kit";
import { LanguageSheet } from "./LanguageSheet";
import { flipLanguage, ownName, readLanguages, translateInto } from "./languages";
import type { Common } from "./Rules";

export function TranslateRow({ settings: s, set }: Common) {
  return (
    <SwitchRow
      title="Translate messages"
      subtitle={`Into ${translateInto(s)}, from any language you do not read`}
      on={s.autoTranslate}
      onChange={(autoTranslate) => set({ autoTranslate })}
    />
  );
}

/** The languages that Tutti does not translate. */
export function LanguagesRow({ settings: s, set }: Common) {
  const [adds, setAdds] = useState(false);
  const read = readLanguages(s);
  return (
    <OptionRow below title="Languages you read" subtitle="Messages in these stay as they are">
      <Row>
        {read.map((name, i) => (
          <ListChip
            key={name}
            label={ownName(name)}
            onRemove={i > 0 ? () => set(flipLanguage(name)) : undefined}
          />
        ))}
        <Button small icon={Plus} label="Add" hint="Add a language" onPress={() => setAdds(true)} />
      </Row>
      {adds && (
        <LanguageSheet
          title="Languages you read"
          selected={read}
          onPick={(name) => set(flipLanguage(name))}
          onClose={() => setAdds(false)}
        />
      )}
    </OptionRow>
  );
}

/** The languages, the dates, the week, and the time zone. */
export function RegionSection({ settings: s, set }: Common) {
  return (
    <Section title="Language and region">
      <Card>
        <LanguageRow />
        <TranslateRow settings={s} set={set} />
        <LanguagesRow settings={s} set={set} />
        <DatesRow settings={s} set={set} />
        <WeekRow settings={s} set={set} />
        <TimeZoneRow settings={s} set={set} />
      </Card>
    </Section>
  );
}

/** The language of Tutti itself. */
export function LanguageRow() {
  return (
    <OptionRow title="Language">
      <Select
        label="Language"
        width={153}
        value="en"
        onChange={() => undefined}
        options={[{ label: "English", value: "en" }]}
      />
    </OptionRow>
  );
}

export function DatesRow({ settings: s, set }: Common) {
  return (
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
  );
}

export function WeekRow({ settings: s, set }: Common) {
  return (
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
  );
}

const device = "device";
const nameOf = (zone: string) => zone.replaceAll("_", " ");
const offsetOf = (timeZone: string) =>
  Intl.DateTimeFormat("en", { timeZone, timeZoneName: "shortOffset" })
    .formatToParts()
    .find((p) => p.type === "timeZoneName")?.value ?? "";

export function TimeZoneRow({ settings: s, set }: Common) {
  const [open, setOpen] = useState(false);
  const text = s.ownTimeZone ? nameOf(s.timeZone) : "Same as device";
  const pick = (id: string) =>
    set(id === device ? { ownTimeZone: false } : { ownTimeZone: true, timeZone: id });
  return (
    <OptionRow title="Time zone">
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
    </OptionRow>
  );
}
