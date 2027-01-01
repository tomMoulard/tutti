import { create } from "@bufbuild/protobuf";
import { useState } from "react";
import { api, useAction } from "./api";
import { Calendars } from "./Calendars";
import { type AssistantSettings, AssistantSettingsSchema, type Settings } from "./gen/tutti/v1/tutti_pb";
import {
  Button,
  Card,
  ErrorText,
  ListRow,
  OptionRow,
  Section,
  Select,
  Sheet,
  SheetButtons,
  SwitchRow,
  T,
} from "./kit";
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
          <ClearTalk />
        </Card>
      </Section>
      <Calendars read={a.readCalendar} onRead={(readCalendar) => change({ readCalendar })} />
    </>
  );
}

/** Removes all the messages of the conversation with the assistant, after a question. */
function ClearTalk() {
  const [asks, setAsks] = useState(false);
  const { run, error, busy } = useAction();
  const close = () => setAsks(false);
  return (
    <>
      <ListRow
        deletes
        title="Clear the conversation"
        subtitle="Your questions and the answers of the assistant."
        onPress={() => setAsks(true)}
      />
      {asks && (
        <Sheet title="Clear the conversation?" onClose={close}>
          <T>Your questions and the answers of the assistant go. Your chats stay as they are.</T>
          <ErrorText text={error} />
          <SheetButtons>
            <Button label="Cancel" onPress={close} />
            <Button
              kind="danger"
              label="Clear"
              disabled={busy}
              onPress={() => void run(() => api.clearAssistantMessages({})).then((ok) => ok && close())}
            />
          </SheetButtons>
        </Sheet>
      )}
    </>
  );
}
