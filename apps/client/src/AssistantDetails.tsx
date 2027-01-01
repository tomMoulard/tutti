import { create } from "@bufbuild/protobuf";
import { Calendars } from "./Calendars";
import { type AssistantSettings, AssistantSettingsSchema, type Settings } from "./gen/tutti/v1/tutti_pb";
import { Card, OptionRow, Section, Select, SwitchRow } from "./kit";
import { dailyLimit, withAssistant } from "./levels";
import type { SetOptions } from "./Settings";

/** The options of the assistant that few people change. */
export function AssistantDetails(props: { settings: Settings; set: SetOptions }) {
  const a = props.settings.assistant ?? create(AssistantSettingsSchema);
  const change = (value: Partial<AssistantSettings>) => props.set((now) => withAssistant(now, value));
  const limit = dailyLimit(a);
  return (
    <>
      <Section title="Assistant">
        <Card>
          <SwitchRow
            title="Sort messages by topic"
            subtitle="Only in the chats of a person that it can read by itself. Your model gets the new messages every few minutes."
            on={!a.noTopicSort}
            onChange={(on) => change({ noTopicSort: !on })}
          />
          <OptionRow title="Messages in a day" subtitle="It asks you before it sends more.">
            <Select
              label="Messages in a day"
              value={limit}
              onChange={(maxMessagesADay) => change({ maxMessagesADay })}
              options={[...new Set([5, 10, 20, 50, 100, limit])]
                .toSorted((x, y) => x - y)
                .map((n) => ({ label: String(n), value: n }))}
            />
          </OptionRow>
        </Card>
      </Section>
      <Calendars read={a.readCalendar} onRead={(readCalendar) => change({ readCalendar })} />
    </>
  );
}
