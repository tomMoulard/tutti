import { timestampDate, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useState } from "react";
import { api, useAction } from "./api";
import type { Message } from "./gen/tutti/v1/tutti_pb";
import { Button, Card, ErrorText, Field, ListRow, Sheet, T } from "./kit";
import { laterChoices, parseLocal, whenLater } from "./time";

/** Shows a message again at a later time. Nobody else sees it. */
export function RemindSheet(props: { message: Message; onClose: () => void }) {
  const { message: m } = props;
  const [choices] = useState(laterChoices);
  const [custom, setCustom] = useState("");
  const { run, error, busy } = useAction();
  const set = (date?: Date) =>
    void run(() => api.setReminder({ messageId: m.id, at: date && timestampFromDate(date) })).then(
      (ok) => ok && props.onClose(),
    );
  const own = parseLocal(custom);
  const future = own && own.getTime() > Date.now() ? own : undefined;
  return (
    <Sheet title="Remind me" onClose={props.onClose}>
      <T size={14} muted>
        The message comes back in your activity. Nobody else sees it.
      </T>
      <Card>
        {choices.map((c) => (
          <ListRow
            key={c.label}
            title={c.label}
            subtitle={whenLater(c.date)}
            onPress={() => !busy && set(c.date)}
          />
        ))}
      </Card>
      <Field label="Date and time" placeholder="2027-01-31 09:30" value={custom} onChangeText={setCustom} />
      <Button
        kind="solid"
        label={future ? `Remind me ${whenLater(future)}` : "Select a future time"}
        disabled={busy || !future}
        onPress={() => set(future)}
      />
      {m.remindAt && (
        <Button
          label={`Remove the reminder of ${whenLater(timestampDate(m.remindAt))}`}
          disabled={busy}
          onPress={() => set()}
        />
      )}
      <ErrorText text={error} />
    </Sheet>
  );
}
