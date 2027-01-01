import { create } from "@bufbuild/protobuf";
import { hasFocus, knowsFocus, useFollowFocus } from "./focus";
import { type Space, type SpaceHours, SpaceHoursSchema } from "./gen/tutti/v1/tutti_pb";
import { Card, Chip, OptionRow, Row, Select, SwitchRow } from "./kit";
import { clock, firstWeekday } from "./time";

/** The days of a week. The value of Sunday is 0. */
export const days = ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"].map(
  (label, i) => ({ label, short: label.slice(0, 3), value: (i + 1) % 7 }),
);
const workDays = [1, 2, 3, 4, 5];
const isSame = (a: number[], b: number[]) => a.length === b.length && b.every((d) => a.includes(d));

/** Adds a day to a list, or removes it. */
export const flipDay = (list: number[], day: number) =>
  list.includes(day) ? list.filter((d) => d !== day) : [...list, day].sort();

/** Selects some days of a week. */
export function DayChips(props: { days: number[]; block?: boolean; onFlip: (day: number) => void }) {
  const first = days.findIndex((d) => d.value === firstWeekday());
  const week = [...days.slice(first), ...days.slice(0, first)];
  return (
    <Row gap={props.block ? 6 : undefined}>
      {week.map((d) => (
        <Chip
          key={d.value}
          block={props.block}
          label={d.short}
          hint={d.label}
          selected={props.days.includes(d.value)}
          onPress={() => props.onFlip(d.value)}
        />
      ))}
    </Row>
  );
}

export const hasHours = (s: Space) => (s.hours?.weekdays.length ?? 0) > 0;

/** Tells if the user selected hours before. They stay when the user turns off the last day. */
const wasSet = (h?: SpaceHours): h is SpaceHours =>
  h !== undefined && (h.weekdays.length > 0 || h.startMinute !== h.endMinute);

/** The spaces that the user gave hours, or the first space when there is none yet. */
export function spacesWithHours(spaces: Space[]): Space[] {
  const found = spaces.filter((s) => wasSet(s.hours));
  return found.length > 0 ? found : spaces.slice(0, 1);
}

/** For example ["weekdays", "09:00 to 18:00"], or ["the rest of the time"]. Empty when no space has hours. */
function hoursWords(space: Space, spaces: Space[]): string[] {
  const { hours } = space;
  if (hours && hasHours(space)) {
    const names = days.filter((d) => hours.weekdays.includes(d.value)).map((d) => d.short);
    const on = isSame(hours.weekdays, workDays)
      ? "weekdays"
      : names.length === 7
        ? "every day"
        : names.join(" ");
    return [on, `${clock(hours.startMinute)} to ${clock(hours.endMinute)}`];
  }
  if (!spaces.some(hasHours)) return [];
  return [space === spaces.find((s) => !hasHours(s)) ? "the rest of the time" : "no hours yet"];
}

function countOf(space: Space): string {
  const n = space.accountIds.length;
  return n === 0 ? "No accounts" : `${n} ${n === 1 ? "account" : "accounts"}`;
}

/** For a list: "4 accounts, weekdays 09:00 to 18:00". */
export const aboutSpace = (space: Space, spaces: Space[]) =>
  [countOf(space), hoursWords(space, spaces).join(" ")].filter(Boolean).join(", ");

/** For the menu: "4 accounts. Weekdays, 09:00 to 18:00". */
export function menuTextOf(space: Space, spaces: Space[]): string {
  const words = hoursWords(space, spaces).join(", ");
  return words ? `${countOf(space)}. ${words.slice(0, 1).toUpperCase()}${words.slice(1)}` : countOf(space);
}

const halfHours = Array.from({ length: 48 }, (_, i) => i * 30);

function TimeRow(props: { title: string; of: string; value: number; onChange: (minute: number) => void }) {
  const minutes = [...new Set([...halfHours, props.value])].sort((a, b) => a - b);
  return (
    <OptionRow title={props.title}>
      <Select
        look="plain"
        label={`${props.title}, ${props.of}`}
        value={props.value}
        onChange={props.onChange}
        options={minutes.map((value) => ({ label: clock(value), value }))}
      />
    </OptionRow>
  );
}

function FocusRow(props: { name: string }) {
  const { on, change } = useFollowFocus();
  const isNew = on && !knowsFocus();
  return (
    <SwitchRow
      title="Follow the Focus of this device"
      subtitle={
        isNew
          ? `In the iPhone settings, add Tutti to the filters of a Focus, with the name ${props.name}`
          : `${props.name} Focus opens ${props.name}`
      }
      on={on}
      onChange={change}
    />
  );
}

const usualHours = create(SpaceHoursSchema, { startMinute: 9 * 60, endMinute: 18 * 60 });

type EditHours = (hours?: SpaceHours) => SpaceHours;

/** The days and the times of a space. The first day gives it the usual times. */
export function HoursCard(props: {
  name: string;
  hours?: SpaceHours;
  /** Edits the last hours, because the values on the screen can be older than the last save. */
  onChange: (edit: EditHours) => void;
}) {
  const { name } = props;
  const hours = props.hours?.weekdays.length ? props.hours : undefined;
  const edit = (change: (now: SpaceHours) => Partial<SpaceHours>) =>
    props.onChange((last) => {
      const now = wasSet(last) ? last : usualHours;
      return { ...now, ...change(now) };
    });
  return (
    <Card>
      <OptionRow
        below
        title="Days"
        name={`Days of ${name}`}
        subtitle={hours ? undefined : "Without a day, there are no hours"}
      >
        <DayChips
          block
          days={hours?.weekdays ?? []}
          onFlip={(day) => edit((now) => ({ weekdays: flipDay(now.weekdays, day) }))}
        />
      </OptionRow>
      {hours && [
        <TimeRow
          key="from"
          title="From"
          of={name}
          value={hours.startMinute}
          onChange={(startMinute) => edit(() => ({ startMinute }))}
        />,
        <TimeRow
          key="to"
          title="To"
          of={name}
          value={hours.endMinute}
          onChange={(endMinute) => edit(() => ({ endMinute }))}
        />,
        <SwitchRow
          key="switches"
          title="Switch by itself"
          subtitle="Tutti tells you, and you can stay"
          on={hours.switches}
          onChange={(switches) => edit(() => ({ switches }))}
        />,
      ]}
      {hasFocus() && <FocusRow name={name} />}
    </Card>
  );
}
