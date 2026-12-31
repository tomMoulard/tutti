import { useState } from "react";
import { View } from "react-native";
import { api, useAction } from "./api";
import { summary } from "./change";
import { nobody } from "./delivery";
import { firstName } from "./files";
import type { Message, MessageCopy, Network } from "./gen/tutti/v1/tutti_pb";
import { Check } from "./icons";
import { Button, Card, ChoiceCards, ErrorText, LineLink, ListRow, Net, Sheet, T } from "./kit";
import { names } from "./names";
import { timerText } from "./Timers";
import { corners, spaces, useTheme } from "./theme";
import { offerUndo } from "./undo";
import { capital } from "./workflow";

/** How long the hub waits before it tells the network. */
const wait = 6;

const labelsOf = (copies: MessageCopy[], networks: Network[]) =>
  names([...new Set(copies.map((c) => networks.find((n) => n.id === c.network)?.label ?? c.network))]);

/** The people of these copies, or their number when they are many. */
function peopleOf(copies: MessageCopy[]): string {
  const people = [...new Set(copies.flatMap((c) => c.people))];
  if (people.length > 3) return `${people.length} people`;
  return names(people.map((name) => firstName(name) ?? name)) || "the group";
}

/** What the place of a deleted message says. */
export const goneText = (m: Message) =>
  m.fromMe || m.deletedByMe ? "You deleted this message" : `${firstName(m.senderName)} deleted this message`;

const allows = (c: MessageCopy, networks: Network[]) =>
  `${labelsOf([c], networks)} allows this for ${timerText(Number(c.limitSeconds))}.`;

async function remove(m: Message, forEveryone: boolean) {
  const { undoUntil } = await api.deleteMessage({ messageId: m.id, forEveryone });
  if (!undoUntil) return;
  offerUndo({
    text: forEveryone ? "Deleted for everyone" : "Deleted for you",
    label: "Undo the deletion",
    seconds: wait,
    inChat: true,
    run: () => api.undoDelete({ messageId: m.id }),
  });
}

/** Who keeps the message when it only goes from Tutti. */
function keepers(m: Message): string {
  const copies = m.copies.filter((c) => !c.deleted);
  return m.teamId || copies.length !== 1 ? "the others keep" : `${peopleOf(copies)} keeps`;
}

function forEveryoneText(m: Message, networks: Network[]): string {
  const goes = m.copies.filter((c) => c.canDelete);
  const stays = m.copies.filter((c) => !c.canDelete && !c.deleted);
  const limits = goes.map((c) => Number(c.limitSeconds)).filter((s) => s > 0);
  return [
    `It goes from ${labelsOf(goes, networks)} for ${peopleOf(goes)} too.`,
    limits.length > 0 && `Possible for ${timerText(Math.min(...limits))} after you send it.`,
    stays.length > 0 && `It stays with ${peopleOf(stays)} on ${labelsOf(stays, networks)}.`,
  ]
    .filter(Boolean)
    .join(" ");
}

/** Why the message can only go from Tutti. */
function onlyHereText(m: Message, networks: Network[]): string {
  if (!m.fromMe)
    return "Only the person who wrote it can delete it for everyone. This takes it out of Tutti, on all your devices.";
  if (nobody(m)) return "It was never sent, so nobody else has it.";
  const late = m.copies.find((c) => c.limitSeconds > 0 && !c.deleted);
  const reason = late
    ? allows(late, networks)
    : `${labelsOf(m.copies, networks)} cannot take a message back.`;
  return `${reason} This takes it out of Tutti, and ${keepers(m)} it.`;
}

/** Asks who loses the message. */
export function DeleteSheet(props: { message: Message; networks: Network[]; onClose: () => void }) {
  const t = useTheme();
  const { message: m, networks } = props;
  const [forEveryone, setForEveryone] = useState(m.canDeleteForEveryone);
  const { run, error, busy } = useAction();
  const kept = keepers(m);
  return (
    <Sheet title="Delete this message?" width={440} onClose={props.onClose}>
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: 10,
          paddingVertical: 10,
          paddingHorizontal: 14,
          borderRadius: corners.bar,
          backgroundColor: t.panel,
        }}
      >
        {[...new Set(m.network ? [m.network] : m.copies.map((c) => c.network))].map((n) => (
          <Net key={n} network={n} />
        ))}
        <T lines={1} style={{ flex: 1 }}>
          {summary(m)}
        </T>
      </View>
      {m.canDeleteForEveryone ? (
        <ChoiceCards
          label="For whom"
          value={forEveryone}
          onChange={setForEveryone}
          options={[
            { title: "For everyone", text: forEveryoneText(m, networks), value: true },
            {
              title: "For me",
              text: `It goes from Tutti on all your devices. ${capital(kept)} it.`,
              value: false,
            },
          ]}
        />
      ) : (
        <T>{onlyHereText(m, networks)}</T>
      )}
      <ErrorText text={error} />
      <View style={{ flexDirection: "row", gap: spaces.gap }}>
        <View style={{ flex: 1 }}>
          <Button wide height={48} label="Cancel" onPress={props.onClose} />
        </View>
        <View style={{ flex: 1 }}>
          <Button
            wide
            height={48}
            kind="danger"
            label="Delete"
            disabled={busy}
            onPress={() => void run(() => remove(m, forEveryone)).then((ok) => ok && props.onClose())}
          />
        </View>
      </View>
    </Sheet>
  );
}

/** The networks that did not delete the message, with the reason. */
export const refusals = (m: Message) => (m.deleted ? [] : m.copies.filter((c) => c.error && !c.deleted));

/** Tells who still has a message that the user deleted, and tries again. */
export function Refused(props: { message: Message; right: boolean }) {
  const { message: m, right } = props;
  const { run, error, busy } = useAction();
  return (
    <View style={{ alignItems: right ? "flex-end" : "flex-start", gap: 5 }}>
      <View role="alert" style={{ paddingHorizontal: 4 }}>
        {refusals(m).map((c) => (
          <T key={c.network + c.people} size={13} danger style={{ textAlign: right ? "right" : "left" }}>
            Still there for {peopleOf([c])}. {c.error}.
          </T>
        ))}
      </View>
      {m.canDeleteForEveryone && (
        <Button
          label="Try again"
          hint="Try again to delete the message"
          disabled={busy}
          onPress={() => void run(() => remove(m, true))}
        />
      )}
      <ErrorText text={error} />
    </View>
  );
}

/** Opens the list of the people who still have a message of a team. */
export function StillThere(props: { message: Message; networks: Network[] }) {
  const { message: m } = props;
  const [open, setOpen] = useState(false);
  const stays = m.copies.filter((c) => !c.deleted);
  if (!m.copies.some((c) => c.deleted) || stays.length === 0) return null;
  return (
    <>
      <LineLink
        label={`${capital(peopleOf(stays))} still ${stays.flatMap((c) => c.people).length === 1 ? "has" : "have"} it`}
        onPress={() => setOpen(true)}
      />
      {open && (
        <Sheet title="Who still has it" width={440} onClose={() => setOpen(false)}>
          <Places {...props} />
        </Sheet>
      )}
    </>
  );
}

/** Each network of a message, with its people and what happened there. */
function Places(props: { message: Message; networks: Network[] }) {
  const t = useTheme();
  const { networks } = props;
  const { copies } = props.message;
  const state = (c: MessageCopy) => {
    if (c.deleted) return "Deleted";
    if (c.error) return `${c.error}.`;
    if (c.limitSeconds > 0) return `Too late. ${allows(c, networks)}`;
    return `${labelsOf([c], networks)} cannot take a message back.`;
  };
  // The people of one network with the same answer share a row.
  const keyOf = (c: MessageCopy) => `${c.network} ${state(c)}`;
  return (
    <Card>
      {copies
        .filter((c, i) => copies.findIndex((x) => keyOf(x) === keyOf(c)) === i)
        .map((c) => (
          <ListRow
            key={keyOf(c)}
            left={<Net network={c.network} />}
            title={capital(peopleOf(copies.filter((x) => keyOf(x) === keyOf(c))))}
            subtitle={state(c)}
            right={c.deleted && <Check color={t.ink} />}
          />
        ))}
    </Card>
  );
}
