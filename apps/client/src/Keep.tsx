import { useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { api, download, useAction } from "./api";
import { sizeText } from "./files";
import type { Chat, ChatOptions, GetStorageResponse, Settings } from "./gen/tutti/v1/tutti_pb";
import { Button, ErrorText, type PickerLook, Row, Select, Sheet, T } from "./kit";
import { forgetSaved } from "./saved";
import { saveFile } from "./shell";
import { onDate } from "./time";

const times = [0, 365, 90];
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
    .toSorted((a, b) => (b || Number.POSITIVE_INFINITY) - (a || Number.POSITIVE_INFINITY))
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
  /** How the button looks. */
  look?: PickerLook;
  onChange: (days?: number) => void;
}) {
  const [wanted, setWanted] = useState<{ days?: number; loss: GetStorageResponse }>();
  const { run, error, busy } = useAction();
  const pick = (days?: number) =>
    void run(async () => {
      const loss = await api.getStorage({ check: { ...props.scope, days } });
      // A time also deletes messages later, so it always asks.
      if (days || loss.oldMessages > 0n) setWanted({ days, loss });
      else props.onChange(days);
    });
  return (
    <>
      <Select
        {...props.look}
        label={props.label}
        value={props.value}
        onChange={pick}
        options={[
          ...(props.same ? [{ label: props.same, value: undefined }] : []),
          ...keepOptions(props.value),
        ]}
      />
      {!wanted && <ErrorText text={error} />}
      {wanted && (
        <KeepQuestion {...wanted} busy={busy} onClose={() => setWanted(undefined)} onAgree={props.onChange} />
      )}
    </>
  );
}

/** Tells what a shorter time deletes, and asks. Without days, the wider rule is the next one. */
export function KeepQuestion(props: {
  days?: number;
  loss: GetStorageResponse;
  busy?: boolean;
  onClose: () => void;
  onAgree: (days?: number) => void;
}) {
  const { days, loss } = props;
  const file = useAction();
  const phone = useWindowDimensions().width < 600;
  const count = Number(loss.oldMessages);
  const size = loss.oldBytes ? ` and ${sizeText(loss.oldBytes)} of files` : "";
  const since = days ? ` from before ${onDate(new Date(Date.now() - days * 24 * 3600_000))}` : "";
  const time = days ? keepText(days) : "";
  const keep = <Button wide={phone} label="Keep all messages" onPress={props.onClose} />;
  const remove = (
    <Button
      kind="danger"
      wide={phone}
      label={days ? `Delete, then keep ${time}` : "Delete"}
      disabled={props.busy}
      onPress={() => {
        props.onAgree(days);
        void forgetSaved(); // The copy has the old messages too.
        props.onClose();
      }}
    />
  );
  return (
    <Sheet
      title={days ? `Keep messages for ${time}?` : "Keep messages as the wider rule says?"}
      onClose={props.onClose}
    >
      <T>
        {count > 0
          ? `Tutti deletes ${count.toLocaleString("en-US")} ${count === 1 ? "message" : "messages"}${size}${since}.`
          : `No message is${since}. Tutti deletes each message that becomes older.`}
      </T>
      <T>Pinned messages stay. The networks keep their copy.</T>
      <T size={14} muted>
        You cannot undo this. Export first if you want your own copy.
      </T>
      <ErrorText text={file.error} />
      <Button
        wide
        label={file.busy ? "Please wait" : "Export"}
        hint="Export everything first"
        disabled={file.busy}
        onPress={() => void file.run(exportData)}
      />
      {phone ? (
        <View style={{ gap: 8 }}>
          {remove}
          {keep}
        </View>
      ) : (
        <Row end>
          {keep}
          {remove}
        </Row>
      )}
    </Sheet>
  );
}

type Rule = Scope & { days?: number };
/** What a file changes in the times to keep messages. */
function changedRules(now: Settings, next: Settings, chats: Map<Chat, ChatOptions>): Rule[] {
  const networks = new Set([...Object.keys(now.networkRules), ...Object.keys(next.networkRules)]);
  return [
    { was: now.keepDays, days: next.keepDays },
    ...[...networks].map((network) => ({
      network,
      was: now.networkRules[network]?.keepDays,
      days: next.networkRules[network]?.keepDays,
    })),
    ...[...chats].map(([chat, options]) => ({
      [chat.target.case ?? ""]: chat.target.value,
      was: chat.options?.keepDays,
      days: options.keepDays,
    })),
  ].flatMap(({ was, ...rule }) => (was === rule.days ? [] : [rule]));
}

/** The number of the messages that new times delete now. Undefined when they delete nothing, also later. */
export async function deletedBy(
  now: Settings,
  next: { settings: Settings; chats: Map<Chat, ChatOptions> },
): Promise<number | undefined> {
  const rules = changedRules(now, next.settings, next.chats);
  const losses = await Promise.all(rules.map((check) => api.getStorage({ check })));
  const messages = losses.reduce((n, loss) => n + Number(loss.oldMessages), 0);
  return messages > 0 || rules.some((r) => r.days) ? messages : undefined;
}

/** Asks before a file with new times to keep messages. */
export function SaveAndDelete(props: { messages: number; onClose: () => void; onAgree: () => void }) {
  const { messages } = props;
  return (
    <Sheet title="Save the file and delete messages?" onClose={props.onClose}>
      <T>
        {messages > 0
          ? `The file has new times to keep messages. Tutti deletes ${messages.toLocaleString("en-US")} ${messages === 1 ? "message" : "messages"} now, and each message that becomes older.`
          : "The file has new times to keep messages. Tutti deletes each message that becomes older."}
      </T>
      <T size={14} muted>
        You cannot undo this. Pinned messages stay, and the networks keep their copy.
      </T>
      <Row end>
        <Button label="Cancel" onPress={props.onClose} />
        <Button
          kind="danger"
          label="Save and delete"
          onPress={() => {
            props.onClose();
            props.onAgree();
          }}
        />
      </Row>
    </Sheet>
  );
}
