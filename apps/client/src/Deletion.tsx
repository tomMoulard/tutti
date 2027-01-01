import { useContext, useState } from "react";
import { View } from "react-native";
import { api, useAction } from "./api";
import { summary } from "./change";
import { nobody } from "./delivery";
import type { Chat, Message, MessageCopy, Network } from "./gen/tutti/v1/tutti_pb";
import { Check } from "./icons";
import { Button, Card, ChoiceCards, ErrorText, LineLink, ListRow, Net, Sheet, SwitchRow, T } from "./kit";
import { firstName, names } from "./names";
import { changeChat, PrefsContext } from "./prefs";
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
  return names(people.map(firstName)) || "the group";
}

/** What the place of a deleted message says. */
export const goneText = (m: Message) =>
  m.fromMe || m.deletedByMe ? "You deleted this message" : `${firstName(m.senderName)} deleted this message`;

const allows = (c: MessageCopy, networks: Network[]) =>
  `${labelsOf([c], networks)} allows this for ${timerText(Number(c.limitSeconds))}.`;

/** Why a network does not delete its copy now. */
function whyStays(c: MessageCopy, networks: Network[]): string {
  if (c.notConnected) return `${labelsOf([c], networks)} is not connected.`;
  if (c.limitSeconds > 0) return allows(c, networks);
  return `${labelsOf([c], networks)} cannot take a message back.`;
}

/** Starts with a capital letter, because it is its own sentence. */
const refusal = (c: MessageCopy) => `${capital(c.error)}.`;

async function remove(m: Message, forEveryone: boolean) {
  const { undoUntil } = await api.deleteMessage({ messageId: m.id, forEveryone });
  if (!undoUntil) return;
  offerUndo({
    text: forEveryone ? "Deleted for everyone" : "Deleted for you",
    label: "Undo the deletion",
    seconds: wait,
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
  const reasons = new Set(m.copies.filter((c) => !c.deleted).map((c) => whyStays(c, networks)));
  return `${[...reasons].join(" ")} This takes it out of Tutti, and ${keepers(m)} it.`;
}

/** Asks who loses the message. */
export function DeleteSheet(props: { message: Message; networks: Network[]; onClose: () => void }) {
  const t = useTheme();
  const { message: m, networks } = props;
  const [forEveryone, setForEveryone] = useState(m.canDeleteForEveryone);
  const kept = keepers(m);
  return (
    <Sheet bare="question" title="Delete this message?" width={440} onClose={props.onClose}>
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
      <DeleteButtons
        close="Cancel"
        label="Delete"
        onDelete={() => remove(m, forEveryone)}
        onClose={props.onClose}
      />
    </Sheet>
  );
}

/** The end of a sheet that deletes a message, or closes without a change. */
function DeleteButtons(props: {
  close: string;
  label: string;
  /** White, because the user can also keep the message. */
  quiet?: boolean;
  onDelete: () => Promise<unknown>;
  onClose: () => void;
}) {
  const { run, error, busy } = useAction();
  return (
    <>
      <ErrorText text={error} />
      <View style={{ flexDirection: "row", gap: spaces.gap }}>
        <View style={{ flex: 1 }}>
          <Button wide height={48} label={props.close} onPress={props.onClose} />
        </View>
        <View style={{ flex: 1 }}>
          <Button
            wide
            height={48}
            danger={props.quiet}
            kind={props.quiet ? "light" : "danger"}
            label={props.label}
            disabled={busy}
            onPress={() => void run(props.onDelete).then((ok) => ok && props.onClose())}
          />
        </View>
      </View>
    </>
  );
}

/** The name of the option of one chat. */
export const keepTitle = (chat: Chat) =>
  chat.target.case === "personId"
    ? `Keep messages that ${firstName(chat.title)} deletes`
    : "Keep messages that people delete";

/** Explains a message that Tutti keeps after its author deleted it. */
export function KeptSheet(props: { message: Message; chat?: Chat; onClose: () => void }) {
  const { message: m, chat } = props;
  return (
    <Sheet
      bare="question"
      title={goneText(m)}
      text={`Tutti kept its copy. Only you see it, and ${firstName(m.senderName)} is not told.`}
      width={440}
      onClose={props.onClose}
    >
      {chat && <KeepSwitch chat={chat} />}
      <DeleteButtons
        close="Close"
        label="Delete it here too"
        quiet
        onDelete={() => remove(m, false)}
        onClose={props.onClose}
      />
    </Sheet>
  );
}

function KeepSwitch({ chat }: { chat: Chat }) {
  const usual = useContext(PrefsContext).keepDeleted;
  // Show the choice immediately. The list loads again a moment later.
  const [chosen, setChosen] = useState<boolean>();
  const { run, error } = useAction();
  const change = async (keepDeleted: boolean) => {
    setChosen(keepDeleted);
    if (!(await run(() => changeChat(chat, { keepDeleted })))) setChosen(undefined);
  };
  return (
    <>
      <Card>
        <SwitchRow
          title={keepTitle(chat)}
          subtitle="For this chat"
          on={chosen ?? chat.options?.keepDeleted ?? usual}
          onChange={change}
        />
      </Card>
      <ErrorText text={error} />
    </>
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
            Still there for {peopleOf([c])}. {refusal(c)}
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

/** The user deleted the message, and only some of its people lost it. */
export const someHaveIt = (m: Message) =>
  m.fromMe && m.deletedByMe && m.copies.some((c) => c.deleted) && m.copies.some((c) => !c.deleted);

/** Opens the list of the people who still have a message of a team. */
export function StillThere(props: { message: Message; networks: Network[] }) {
  const { message: m } = props;
  const [open, setOpen] = useState(false);
  const stays = m.copies.filter((c) => !c.deleted);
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
  const copies = props.message.copies.toSorted((a, b) => Number(b.deleted) - Number(a.deleted));
  const state = (c: MessageCopy, people: string) => {
    if (c.deleted) return "Deleted";
    if (c.error) return refusal(c);
    if (c.limitSeconds > 0) return `Too late. ${whyStays(c, networks)}`;
    return c.notConnected ? whyStays(c, networks) : `${labelsOf([c], networks)} stays with ${people}`;
  };
  // The people of one network with the same answer share a row.
  const keyOf = (c: MessageCopy) => `${c.network} ${state(c, "")}`;
  const rows = [...new Set(copies.map(keyOf))].map((key) => copies.filter((c) => keyOf(c) === key));
  return (
    <Card>
      {rows.map((row) => {
        const [c] = row;
        const people = peopleOf(row);
        return (
          c && (
            <ListRow
              key={`${c.network} ${people}`}
              left={<Net network={c.network} />}
              title={capital(people)}
              subtitle={state(c, people)}
              right={c.deleted && <Check color={t.ink} />}
            />
          )
        );
      })}
    </Card>
  );
}
