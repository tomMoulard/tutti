import { View } from "react-native";
import type { Network } from "./gen/tutti/v1/tutti_pb";
import { DayChips, days, flipDay } from "./Hours";
import { Chip, Field, Row, Segments, Select, T } from "./kit";
import { Labeled } from "./StepForm";

/** When a workflow at a set time starts. */
export type At = {
  time: string;
  /** 0 is Sunday. */
  days: number[];
  /** True for a date of each year. */
  yearly: boolean;
  day: string;
  /** 1 is January. */
  month: number;
};

const months = [
  "January",
  "February",
  "March",
  "April",
  "May",
  "June",
  "July",
  "August",
  "September",
  "October",
  "November",
  "December",
];

/** For example "Every weekday at 08:00". */
export function atText(at: At): string {
  if (at.yearly) return `Each year on ${at.day} ${months[at.month - 1]} at ${at.time}`;
  const names = days.filter((d) => at.days.includes(d.value)).map((d) => d.label);
  if (names.length === 0 || names.length === 7) return `Every day at ${at.time}`;
  if (names.length === 5 && !at.days.includes(0) && !at.days.includes(6))
    return `Every weekday at ${at.time}`;
  return `Every ${names.join(", ")} at ${at.time}`;
}

export const validDay = (at: At) =>
  !at.yearly ||
  (/^\d+$/.test(at.day) &&
    new Date(2024, at.month - 1, Number(at.day)).getDate() === Number(at.day) &&
    at.day !== "0");

export function SetTimeForm(props: { at: At; onChange: (at: At) => void }) {
  const { at } = props;
  const set = (change: Partial<At>) => props.onChange({ ...at, ...change });
  return (
    <>
      <Field label="Time" value={at.time} onChangeText={(time) => set({ time })} />
      <Segments
        value={at.yearly}
        onChange={(yearly) => set({ yearly })}
        options={[
          { label: "Days of the week", value: false },
          { label: "Each year", value: true },
        ]}
      />
      {at.yearly ? (
        <Row wrap={false}>
          <Field label="Day" value={at.day} onChangeText={(day) => set({ day })} />
          <Labeled title="Month">
            <Select
              label="Month"
              value={at.month}
              onChange={(month) => set({ month })}
              options={months.map((label, i) => ({ label, value: i + 1 }))}
            />
          </Labeled>
        </Row>
      ) : (
        <View style={{ gap: 8 }}>
          <DayChips days={at.days} onFlip={(day) => set({ days: flipDay(at.days, day) })} />
          <T size={13} muted>
            Without a day, it is each day.
          </T>
        </View>
      )}
    </>
  );
}

/** Selects one or more networks. */
export function NetworkChips(props: {
  title: string;
  networks: Network[];
  selected: string[];
  onChange: (ids: string[]) => void;
}) {
  const { selected } = props;
  return (
    <Labeled title={props.title}>
      <Row>
        {props.networks.map((n) => (
          <Chip
            key={n.id}
            label={n.label}
            hint={`Start by ${n.label}`}
            network={n.id}
            selected={selected.includes(n.id)}
            onPress={() =>
              props.onChange(
                selected.includes(n.id) ? selected.filter((x) => x !== n.id) : [...selected, n.id],
              )
            }
          />
        ))}
      </Row>
    </Labeled>
  );
}
