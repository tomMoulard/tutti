import { useState } from "react";
import { api, download, useAction } from "./api";
import { sizeText } from "./files";
import type { GetStorageResponse } from "./gen/tutti/v1/tutti_pb";
import { forgetSaved } from "./saved";
import { saveFile } from "./shell";
import { onDate } from "./time";
import { Button, type Cell, ErrorText, Row, Select, Sheet, T } from "./ui";

const times = [0, 30, 90, 180, 365, 1095];
const names: Record<number, string> = {
  0: "Always",
  30: "1 month",
  180: "6 months",
  365: "1 year",
  1095: "3 years",
};
export const keepText = (days: number) => names[days] ?? `${days} days`;
const keepOptions = (now?: number) =>
  [...new Set([...times, now ?? 0])]
    .toSorted((a, b) => (a || -1) - (b || -1))
    .map((value) => ({ label: keepText(value), value: value as number | undefined }));

/** The chat or the network of the rule. Without one, the rule is for all. */
type Scope = { personId?: string; teamId?: string; network?: string };

/** Saves all the data of the user in a file. */
export async function exportData() {
  const url = URL.createObjectURL(await (await download("/export")).blob());
  await saveFile(url, `tutti-${new Date().toISOString().slice(0, 10)}.zip`);
  setTimeout(() => URL.revokeObjectURL(url), 60_000);
}

/** How long Tutti keeps messages. It asks before a choice that deletes some. */
export function KeepSelect(props: {
  label: string;
  value?: number;
  scope?: Scope;
  /** The name of the wider rule, for example "Same". Without it, each choice is a time. */
  same?: string;
  cell?: Cell;
  onChange: (days?: number) => void;
}) {
  const [wanted, setWanted] = useState<{ days?: number; loss: GetStorageResponse }>();
  const { run, error, busy } = useAction();
  const file = useAction();
  const pick = (days?: number) =>
    void run(async () => {
      const loss = await api.getStorage({ check: { ...props.scope, days } });
      // A time also deletes messages later, so it always asks.
      if (days || loss.oldMessages > 0n) setWanted({ days, loss });
      else props.onChange(days);
    });
  const close = () => setWanted(undefined);
  const days = wanted?.days;
  const count = Number(wanted?.loss.oldMessages ?? 0);
  const size = wanted?.loss.oldBytes ? ` and ${sizeText(wanted.loss.oldBytes)} of files` : "";
  const since = days ? ` from before ${onDate(new Date(Date.now() - days * 24 * 3600_000))}` : "";
  const time = days ? keepText(days) : "";
  return (
    <>
      <Select
        label={props.label}
        value={props.value}
        cell={props.cell}
        onChange={pick}
        options={[
          ...(props.same ? [{ label: props.same, value: undefined }] : []),
          ...keepOptions(props.value),
        ]}
      />
      {!wanted && <ErrorText text={error} />}
      {wanted && (
        <Sheet
          title={days ? `Keep messages for ${time}?` : "Keep messages as the wider rule says?"}
          onClose={close}
        >
          <T>
            {count > 0
              ? `Tutti deletes ${count.toLocaleString("en-US")} ${count === 1 ? "message" : "messages"}${size}${since}.`
              : `No message is${since}. Tutti deletes each message that becomes older.`}
          </T>
          <T>Pinned messages stay. The networks keep their copy.</T>
          <T>You cannot undo this. Export first if you want your own copy.</T>
          <ErrorText text={file.error || error} />
          <Button
            wide
            label={file.busy ? "Please wait" : "Export"}
            hint="Export everything first"
            disabled={file.busy}
            onPress={() => void file.run(exportData)}
          />
          <Row end>
            <Button kind="quiet" label="Keep all messages" onPress={close} />
            <Button
              kind="danger"
              label={days ? `Delete, then keep ${time}` : "Delete"}
              disabled={busy}
              onPress={() => {
                props.onChange(days);
                void forgetSaved(); // The copy has the old messages too.
                close();
              }}
            />
          </Row>
        </Sheet>
      )}
    </>
  );
}
