import { useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { api, useAction, useLive } from "./api";
import { cardNotes, wordsWithoutText } from "./cards";
import { aboutMessage, FileLine } from "./files";
import { ChangeKind, type Chat, type Message, type Network, type OtherSpace } from "./gen/tutti/v1/tutti_pb";
import { Search, Send } from "./icons";
import {
  Button,
  Card,
  CheckRow,
  ErrorText,
  Field,
  IconButton,
  MediaCard,
  Net,
  OptionRow,
  Row,
  Segments,
  Select,
  Sheet,
  SwitchRow,
  T,
} from "./kit";
import { ChatAvatar } from "./mail";
import { firstName, firstNames } from "./names";
import { chatKey, usePrefs } from "./prefs";
import { useSpaces } from "./Spaces";
import { accountName, fileNotes, placeAtWork, placeName, readable, takesFiles } from "./targets";
import { useTheme } from "./theme";

/** The networks of a chat that can carry what the user sends. */
export const carriers = (c: Chat, networks: Network[], files: boolean) =>
  c.networks.filter((id) => networks.some((n) => n.id === id && (!files || takesFiles(n))));

/**
 * The search of a sheet that asks for a chat. The chosen chats stay first. Without a search, it
 * offers the last chats, but not the open one, until the list has `most` rows.
 */
export function useChatSearch(chats: Chat[], most = 8, openChat = "", chosen: Chat[] = []) {
  const [search, setSearch] = useState("");
  const words = search.trim().toLowerCase();
  const offered = chats
    .filter((c) => !chosen.includes(c))
    .filter((c) => (words ? c.title.toLowerCase().includes(words) : c.lastAt && c.target.value !== openChat))
    .slice(0, words ? 20 : Math.max(most - chosen.length, 0));
  const field = (
    <Field
      label="Find a person or a team"
      hideLabel
      pale
      icon={Search}
      placeholder="Search people and teams"
      value={search}
      onChangeText={setSearch}
    />
  );
  return { shown: [...chosen, ...offered], field };
}

/** For example "The photo is", or "The 3 messages are". */
function whatIs(messages: Message[]): string {
  if (messages.length > 1) return `The ${messages.length} messages are`;
  const files = messages[0]?.attachments ?? [];
  if (files.length === 0) return "The message is";
  if (files.length > 1) return `The ${files.length} files are`;
  return files[0]?.mediaType.startsWith("image/") ? "The photo is" : "The file is";
}

/** Your account that sends the copy, when you have many on its network. */
const senderAccount = (network: Network | undefined, accountId: string) =>
  accountId && accountName(network, accountId);

/** For example "Slack, @theo in Northlight". Empty for a person who gets nothing. */
function placeOf(c: Chat, network: Network | undefined, accountId: string): string {
  if (!network) return "";
  // With two addresses on a network, the hub selects the one of the last message.
  const [there, other] = c.identities.filter((i) => i.network === network.id);
  const account = senderAccount(network, accountId);
  // Your account tells the workspace already.
  const atWork = !account && placeAtWork(there, network);
  const place = [network.label, !other && (atWork || placeName(there))].filter(Boolean).join(", ");
  if (!account) return place;
  return readable(account) ? `${place}, from ${account}` : `${place} in ${account}`;
}

/** The chats and the networks of a space that can get a copy. The page has the ones of the open space. */
function useReceivers(spaceId: string, onPage: Network[]) {
  const isOpen = spaceId === "";
  const { data: chats } = useLive(
    `forward-chats/${spaceId}`,
    [ChangeKind.CHAT, ChangeKind.DIRECTORY],
    (hub) => hub.listChats({ spaceId }),
  );
  const { data: networks } = useLive(`forward-networks/${spaceId}`, [ChangeKind.ACCOUNT], async (hub) =>
    isOpen ? undefined : hub.listNetworks({ spaceId }),
  );
  return { chats: chats?.chats ?? [], networks: isOpen ? onPage : (networks?.networks ?? []) };
}

/** Asks before a copy leaves its space. */
function OtherSpaceQuestion(props: {
  asks: OtherSpace;
  messages: Message[];
  text: string;
  onSend: () => void;
  onCancel: () => void;
}) {
  const { spaces } = useSpaces();
  const nameOf = (id: string) => spaces.find((s) => s.id === id)?.name ?? "Everything";
  const title = `Send this from ${nameOf(props.asks.toSpaceId)}?`;
  return (
    <View role="alert" aria-label={title} style={{ gap: 10 }}>
      <T bold>{title}</T>
      <T>
        {whatIs(props.messages)} from {nameOf(props.asks.fromSpaceId)}. {props.text}
      </T>
      <Row>
        <Button kind="solid" label="Send" onPress={props.onSend} />
        <Button label="Cancel" onPress={props.onCancel} />
      </Row>
    </View>
  );
}

/** What the user agreed to. */
type Consent = { fromHidden?: boolean; authorDeleted?: boolean };

/** The hub refuses these messages until the user agrees. */
const questions: { asks: RegExp; text: string; consent: Consent }[] = [
  {
    asks: /hidden chat: confirm/,
    text: "This comes from a hidden chat. The copy is not hidden.",
    consent: { fromHidden: true },
  },
  {
    asks: /author deleted this message: confirm/,
    text: "The author took this message back. The copy tells what it said.",
    consent: { authorDeleted: true },
  },
];

/** Tells who gets the copy, and sends it. */
function ForwardFooter(props: {
  receivers: string[];
  many: boolean;
  needsAuthor: boolean;
  busy: boolean;
  error: string;
  onSend: (more?: Consent) => void;
}) {
  const { receivers, busy, error, onSend } = props;
  const question = questions.find((q) => q.asks.test(error));
  const count = receivers.length === 1 ? "1 chat" : `${receivers.length} chats`;
  return (
    <View style={{ gap: 8 }}>
      {question ? (
        <View role="alert" style={{ flexDirection: "row", alignItems: "center", gap: 12 }}>
          <T size={14} style={{ flex: 1 }}>
            {question.text}
          </T>
          <Button label="Forward anyway" disabled={busy} onPress={() => onSend(question.consent)} />
        </View>
      ) : (
        <ErrorText text={error} />
      )}
      <View style={{ flexDirection: "row", alignItems: "center", gap: 10 }}>
        <View style={{ flex: 1, minWidth: 0 }}>
          <T leading={1.3} size={14} weight="medium">
            {receivers.length === 0
              ? "Select one chat or more"
              : props.needsAuthor
                ? "Answer the question about the author"
                : `Forward to ${count}`}
          </T>
          <T leading={1.3} size={13} muted lines={2}>
            {receivers.join(", ")}
          </T>
        </View>
        <IconButton
          solid
          round
          label={props.many ? "Forward the messages" : "Forward the message"}
          icon={Send}
          disabled={busy || receivers.length === 0 || props.needsAuthor}
          onPress={() => onSend()}
        />
      </View>
    </View>
  );
}

/** Sends a copy of one message or more to other chats. */
export function ForwardSheet(props: {
  messages: Message[];
  /** The ID of the person or of the team of the messages. */
  from: string;
  networks: Network[];
  onClose: () => void;
  onSent?: () => void;
}) {
  const t = useTheme();
  const { messages } = props;
  const { spaces, open, unlock } = useSpaces();
  // Empty for the open space.
  const [spaceId, setSpaceId] = useState("");
  const { chats, networks } = useReceivers(spaceId, props.networks);
  // The messages of the start. The chat can change below the sheet.
  const [all] = useState(messages);
  const others = firstNames(all.filter((m) => !m.fromMe).map((m) => m.senderName));
  // The network of each selected chat. A team has an empty text.
  const [to, setTo] = useState<Record<string, string>>({});
  // Your account that sends the copy to each selected person, on each network.
  const [accounts, setAccounts] = useState<Record<string, Record<string, string>>>({});
  const accountOf = (c: Chat) => accounts[chatKey(c)]?.[to[chatKey(c)] ?? ""] ?? "";
  const { forwardSilent, askForward } = usePrefs();
  // Undefined until the user answers.
  const [sayAuthor, setSayAuthor] = useState(
    others.length === 0 ? false : askForward ? undefined : !forwardSilent,
  );
  const [comment, setComment] = useState("");
  const [clientId] = useState(() => `forward-${all[0]?.id}-${Date.now().toString(36)}`);
  const { run, error, busy } = useAction();
  const files = all.some((m) => m.attachments.length > 0);
  const label = (id: string) => networks.find((n) => n.id === id)?.label ?? id;
  const usable = (c: Chat) => carriers(c, networks, files);
  // With more chats, the options below them are not visible.
  const most = useWindowDimensions().width < 600 ? 3 : 5;
  // In the order of the selection.
  const chosen = Object.keys(to).flatMap((key) => chats.find((c) => chatKey(c) === key) ?? []);
  const { shown, field } = useChatSearch(chats, most, props.from, chosen);
  const place = (c: Chat) => {
    const network = to[chatKey(c)];
    return network ? `${firstName(c.title)} by ${label(network)}` : c.title;
  };
  const cards = all.flatMap((m) => m.card ?? []);
  /** What the networks of a selected chat get in a different form. */
  const changesFor = (c: Chat) => {
    const goesTo = networks.filter((n) =>
      c.target.case === "teamId" ? c.networks.includes(n.id) : to[chatKey(c)] === n.id,
    );
    const changes = [files && fileNotes(goesTo), cardNotes(goesTo, cards, { author: sayAuthor })];
    const account = changes.some(Boolean) && senderAccount(goesTo[0], accountOf(c));
    return [...changes, account && `From ${account}.`].filter(Boolean).join(" ");
  };
  const findAccounts = (c: Chat) =>
    void run(async () => {
      const personId = c.target.value;
      const { defaultAccounts } = await api.getPersonChat({ personId, spaceId, limit: 1 });
      setAccounts((all) => ({ ...all, [chatKey(c)]: defaultAccounts }));
    });
  const toggle = (c: Chat) => {
    const next = { ...to };
    if (next[chatKey(c)] !== undefined) delete next[chatKey(c)];
    else if (c.target.case === "teamId") next[chatKey(c)] = "";
    else {
      const can = usable(c);
      next[chatKey(c)] = can.includes(c.lastNetwork) ? c.lastNetwork : (can[0] ?? "");
      findAccounts(c);
    }
    setTo(next);
  };
  const [question, setQuestion] = useState<{ other: OtherSpace; to: typeof to }>();
  const [consent, setConsent] = useState<Consent>({});
  // An answer is only for the receivers of its question.
  const asks = question?.to === to ? question : undefined;
  const send = (more: Consent = {}, toOtherSpace = false) =>
    void run(async () => {
      const agreed = { ...consent, ...more };
      setConsent(agreed);
      setQuestion(undefined);
      const { otherSpace } = await api.forwardMessage({
        ...agreed,
        toOtherSpace,
        spaceId,
        messageId: all[0]?.id,
        moreMessageIds: all.slice(1).map((m) => m.id),
        sayAuthor,
        comment: comment.trim(),
        clientId,
        targets: chosen.map((c) =>
          c.target.case === "teamId"
            ? { teamId: c.target.value }
            : { personId: c.target.value, network: to[chatKey(c)], accountId: accountOf(c) },
        ),
      });
      if (otherSpace) return setQuestion({ other: otherSpace, to });
      props.onSent?.();
      props.onClose();
    });
  const [first] = chosen;
  const network = first && to[chatKey(first)];
  const whoGets =
    first && chosen.length === 1
      ? `${network ? `${firstName(first.title)} gets it by ${label(network)}` : `${first.title} gets it`}.`
      : `${chosen.map(place).join(", ")} get it.`;
  return (
    <Sheet
      page
      title="Forward"
      width={500}
      openFooter
      onClose={props.onClose}
      footer={
        asks ? (
          <OtherSpaceQuestion
            asks={asks.other}
            messages={all}
            text={whoGets}
            onSend={() => send({}, true)}
            onCancel={() => setQuestion(undefined)}
          />
        ) : (
          <ForwardFooter
            receivers={chosen.map(place)}
            many={all.length > 1}
            needsAuthor={sayAuthor === undefined}
            busy={busy}
            error={error}
            onSend={send}
          />
        )
      }
    >
      {all.slice(0, 3).map((m) => (
        <View key={m.id} style={{ backgroundColor: t.panel, borderRadius: t.radius, padding: 12, gap: 8 }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: 7 }}>
            {m.network !== "" && <Net network={m.network} />}
            <T size={13} muted>
              {aboutMessage(m).from}
            </T>
          </View>
          {m.attachments.slice(0, 3).map((a) => (
            <MediaCard key={a.id} size="wide">
              <FileLine file={a} />
            </MediaCard>
          ))}
          {m.attachments.length > 3 && (
            <T size={14} muted>
              And {m.attachments.length - 3} more files
            </T>
          )}
          {wordsWithoutText(m) && <T>{wordsWithoutText(m)}</T>}
          {m.body !== "" && <T lines={all.length > 1 ? 2 : 4}>{m.body}</T>}
        </View>
      ))}
      {all.length > 3 && (
        <T size={14} muted>
          And {all.length - 3} more
        </T>
      )}
      {open && spaces.length > 1 && (
        <Segments
          fill
          options={spaces.map((s) => ({ label: s.name, hint: `Send to ${s.name}`, value: s.id }))}
          value={spaceId || open.id}
          onChange={(id) =>
            unlock(id, () => {
              setSpaceId(id === open.id ? "" : id);
              setTo({});
            })
          }
        />
      )}
      {field}
      <Card lineRoom>
        {shown.map((c) => {
          const key = chatKey(c);
          const on = to[key] !== undefined;
          const person = c.target.case === "personId";
          const can = usable(c);
          const off = person && can.length === 0;
          const network = networks.find((n) => n.id === to[key]);
          const place = person ? placeOf(c, network, accountOf(c)) : `${c.members} people`;
          return (
            <CheckRow
              key={key}
              title={c.title}
              subtitle={
                off
                  ? `${c.networks.map(label).join(" and ")} cannot carry files`
                  : (on && changesFor(c)) || place
              }
              hint={`${c.title}, ${c.networks.map(label).join(" and ")}`}
              left={<ChatAvatar chat={c} size={40} />}
              on={on}
              disabled={off}
              onPress={() => toggle(c)}
            >
              {on && person && (
                <Select
                  place
                  label={`Network for ${c.title}`}
                  value={to[key]}
                  onChange={(network) => setTo({ ...to, [key]: network ?? "" })}
                  options={can.map((n) => ({
                    label: label(n),
                    value: n as string | undefined,
                    network: n,
                  }))}
                />
              )}
            </CheckRow>
          );
        })}
      </Card>
      {others.length > 0 && (
        <Card>
          {askForward ? (
            <OptionRow title={`Say that ${others.join(" and ")} wrote it?`}>
              <Segments
                value={sayAuthor}
                onChange={setSayAuthor}
                options={[
                  { label: "Yes", value: true },
                  { label: "No", value: false },
                ]}
              />
            </OptionRow>
          ) : (
            <SwitchRow
              title={`Say that ${others.join(" and ")} wrote it`}
              subtitle="Off: it looks like your own message"
              on={sayAuthor === true}
              onChange={setSayAuthor}
            />
          )}
        </Card>
      )}
      <Field
        label="Add a message"
        hideLabel
        placeholder="Add a message"
        value={comment}
        onChangeText={setComment}
      />
    </Sheet>
  );
}
