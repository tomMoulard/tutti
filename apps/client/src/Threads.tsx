import type { MessageInitShape } from "@bufbuild/protobuf";
import { type ComponentRef, useEffect, useRef, useState } from "react";
import { ScrollView, useWindowDimensions, View } from "react-native";
import { Album } from "./Album";
import { api, type ChatId, idOf, useAction, useLive } from "./api";
import { useBack } from "./back";
import { Composer, eachOnTheirs, type Put, route, sendLabel, type Target, targetMark } from "./Composer";
import { wordsWithoutText } from "./cards";
import { hasDraft } from "./drafts";
import { ForwardSheet } from "./Forward";
import {
  ChangeKind,
  type Chat,
  DeliveryStatus,
  type GetThreadResponse,
  type ListThreadsRequestSchema,
  type ListThreadsResponse,
  type Message,
  type Network,
  TeamMode,
} from "./gen/tutti/v1/tutti_pb";
import { useThreadBeside } from "./InPlace";
import { Check, Close } from "./icons";
import {
  Avatar,
  Badge,
  Button,
  Card,
  Chip,
  ChipRow,
  Destination,
  ErrorText,
  Header,
  IconButton,
  Net,
  Page,
  Separator,
  T,
  Tap,
  useFocusBack,
} from "./kit";
import { Bubble, lastOfOthers, threadFailed } from "./Messages";
import { useDrafts } from "./Models";
import { PeopleAvatar, senderOf, useMailReply } from "./mail";
import { choicesOf, groupsIn } from "./mentions";
import { firstName, firstNames, names } from "./names";
import { sendOrWait, useOutbox } from "./outbox";
import { spaced } from "./phone";
import { PlaceContext, usePrefs } from "./prefs";
import { useMarkRead } from "./read";
import { sharedFirstNames } from "./Sender";
import { accountName, lastNetworkOf, networksOf, othersFor, wayOf } from "./targets";
import { useTheme } from "./theme";
import { whenShort } from "./time";
import { Outbox } from "./Waiting";

type OpenChat = (chat: Chat["target"]) => void;

const kinds = [ChangeKind.CHAT, ChangeKind.DIRECTORY];

const firstLine = (m: Message) => (wordsWithoutText(m) ?? m.body).trim().split("\n")[0] ?? "";
/** A short start, such as "Mr.", is no sentence. */
const firstSentence = (m: Message) => /^(\S+\s+){2,}?\S*[.!?](?=\s)/.exec(firstLine(m))?.[0] ?? firstLine(m);
const draftKey = (root: Message) => `thread/${root.id}`;
const replies = (n: number) => (n === 1 ? "1 reply" : `${n} replies`);

/** For example "Noor, Theo and you". */
function people(messages: Message[]): string {
  const others = firstNames(messages.filter((m) => !m.fromMe).map((m) => m.senderName));
  return names(messages.some((m) => m.fromMe) ? [...others, "you"] : others);
}

/** The subject of an email, which is the name of its chat when it has many people. */
const subjectOf = ({ subject, messages: [root] }: GetThreadResponse) =>
  subject || (root?.network === "email" ? root.subject : "");

/** The chat of a thread in a sentence: the first name of the person, or the name of the team. */
const chatName = ({ chat, title }: GetThreadResponse) =>
  chat.case === "personId" ? firstName(title) : title;

/** The networks that can send a failed reply in place of its own. */
function useOthers({ chat, messages }: GetThreadResponse, networks: Network[]): (m: Message) => Network[] {
  const failed = messages.some((m) => m.deliveries.some((d) => d.status === DeliveryStatus.FAILED));
  const personId = failed && chat.case === "personId" ? chat.value : "";
  const { data } = useLive(`thread-person/${personId}`, kinds, async (hub) =>
    personId ? hub.getPersonChat({ personId }) : undefined,
  );
  return (m) => othersFor(networksOf(networks, data?.person), m, lastNetworkOf(data?.messages ?? []));
}

/** The messages of a thread. A click on "more" shows the hidden ones. */
function ThreadMessages(props: {
  thread: GetThreadResponse;
  networks: Network[];
  onMore?: () => void;
  onUnread?: (m: Message) => void;
  /** Changes what is in the field of the thread. */
  onPut: (put: Put) => void;
  /** Opens the chat of a person that a message names. */
  onChat?: OpenChat;
}) {
  const { messages, chat } = props.thread;
  const [forward, setForward] = useState<Message[]>();
  const others = useOthers(props.thread, props.networks);
  const shared = sharedFirstNames(messages);
  const total = messages[0]?.thread?.replies ?? 0;
  const missing = total - (messages.length - 1);
  const theirs = lastOfOthers(messages);
  // The later messages of the first one are in the chat, and not in this thread.
  const canUnread = (m: Message, i: number) => !m.fromMe || (i > 0 && i < theirs);
  const team = chat.case === "teamId";
  const reacts = (m: Message) =>
    team
      ? props.networks.some((n) => n.canReact)
      : Boolean(props.networks.find((n) => n.id === m.network)?.canReact);
  return (
    <Album messages={messages}>
      <PlaceContext value={props.thread.chat}>
        <View role="log" aria-label="Thread">
          {messages.map((m, i) => (
            <View key={m.id}>
              <Bubble
                message={m}
                first
                last
                flat={i === 0 && props.onMore !== undefined}
                inThread
                root={i === 0}
                textOnly={i === 0 && props.onMore !== undefined && m.body !== ""}
                showSender
                fullName={shared.has(firstName(m.senderName))}
                networks={props.networks}
                canReact={reacts}
                others={others}
                to={team ? undefined : chatName(props.thread)}
                onForward={(m) => setForward([m])}
                onUnread={canUnread(m, i) ? props.onUnread : undefined}
                onChat={props.onChat}
                // A message to one person has no mentions.
                onWriteName={team ? (name) => props.onPut({ name }) : undefined}
                onUndo={(message) =>
                  props.onPut({ undo: { message, target: message.teamId || message.network } })
                }
              />
              {i === 0 && missing > 0 && (
                <View style={{ alignItems: "flex-start", paddingTop: 14, paddingLeft: 18 }}>
                  <Button
                    small
                    opens
                    kind="quiet"
                    label={`${missing} more ${missing === 1 ? "reply" : "replies"}`}
                    hint="Show all the replies"
                    onPress={() => props.onMore?.()}
                  />
                </View>
              )}
              {i === 0 && !props.onMore && missing <= 0 && total > 0 && <Separator text={replies(total)} />}
            </View>
          ))}
        </View>
      </PlaceContext>
      {forward && (
        <ForwardSheet
          messages={forward}
          from={props.thread.chat.value ?? ""}
          networks={props.networks}
          onClose={() => setForward(undefined)}
        />
      )}
    </Album>
  );
}

const counts = ["One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine"];

/** For example "Jonas and Priya get it with a quote". A phone has less space, and a card on it even less. */
function quoteNote(people: string[], phone: boolean, inCard: boolean): string {
  const n = people.length;
  if (n === 0) return eachOnTheirs(phone);
  if (phone && inCard) return `${counts[n - 1] ?? n} with a quote`;
  if (phone) return `${people.join(", ")}: as a quote`;
  return `${names(people)} ${n === 1 ? "gets" : "get"} it with a quote`;
}

/** Where a reply in a thread goes, and the message that it answers. */
function useReply(thread: GetThreadResponse, networks: Network[], inCard = false) {
  const root = thread.messages[0];
  const teamId = root?.teamId ?? "";
  const { data: teams } = useLive(`thread-team/${teamId}`, [ChangeKind.DIRECTORY], async (hub) =>
    teamId ? (await hub.getTeamChat({ teamId, limit: 1 })).teams : undefined,
  );
  const team = teams?.find((x) => x.id === teamId);
  const phone = useWindowDimensions().width < 600;
  const quotes = (id: string) => !networks.find((n) => n.id === id)?.hasThreads;
  const id = team?.members[0]?.network ?? root?.network ?? "";
  const network = networks.find((n) => n.id === id);
  // A network without threads shows the first words of a message above the reply.
  const quoted = (team?.members ?? []).filter((m) => quotes(m.network)).map((m) => firstName(m.name));
  const relay = team?.mode === TeamMode.RELAY;
  const named = [...choicesOf(team, networks), ...groupsIn(thread.messages, teamId)];
  const fromQuotes = relay ? quoted.length === team.members.length : quotes(id);
  const target: Target = relay
    ? {
        id: teamId,
        label: "All networks",
        network: "",
        detail: quoteNote(quoted, phone, inCard),
        people: team.members.length,
        files: true,
        ...wayOf(
          networks.filter((n) => team.members.some((m) => m.network === n.id)),
          true,
        ),
        names: named,
      }
    : {
        id: teamId || id,
        label: network?.label ?? id,
        network: id,
        detail: fromQuotes ? "Goes with a quote of the last reply" : `To ${chatName(thread)}`,
        from: accountName(network, root?.accountId ?? ""),
        files: network?.canSendFiles,
        ...wayOf(network ? [network] : []),
        signature: network?.signature,
        mail: team?.mail && team,
        names: named,
      };
  const theirs = thread.messages.findLast((m) => !m.fromMe);
  // An email answers the last mail of the other person, and a quote shows the last message that
  // left. A network with threads needs the first message.
  const answered = id === "email" ? theirs : fromQuotes ? thread.messages.findLast(hasLeft) : root;
  return {
    target,
    /** False while the team loads. */
    ready: !teamId || team !== undefined,
    replyTo: (answered ?? root)?.id ?? "",
    sender: senderOf(thread.messages, team),
    // Teams with the same people are one chat, and the list of the chats names
    // it with its first team. The draft needs this name to know a hidden chat.
    chat: teams?.[0]?.id ?? thread.chat.value,
    // The chat has a mail anyway, and it never has a reply with a quote.
    canShowInChat: !fromQuotes && id !== "email",
  };
}

const hasLeft = (m: Message) =>
  !m.deleted && !m.held && m.deliveries.every((d) => d.status === DeliveryStatus.SENT);

/** What goes in the field of a thread, until the page gives something newer. */
function usePut(given?: Put): [Put | undefined, (put: Put) => void] {
  const [own, setOwn] = useState<{ put: Put; after?: Put }>();
  const put = own && own.after === given ? own.put : given;
  return [put, (put) => setOwn({ put, after: given })];
}

function ThreadComposer(props: {
  thread: GetThreadResponse;
  reply: ReturnType<typeof useReply>;
  put?: Put;
  inCard?: boolean;
}) {
  const { thread, reply } = props;
  const { repliesInChat } = usePrefs();
  const canDraft = useDrafts();
  const { replyTo } = reply;
  const root = thread.messages[0];
  const key = root ? draftKey(root) : "";
  const outbox = useOutbox(key);
  if (!root) return null;
  return (
    <>
      {outbox.length > 0 && (
        <View style={{ paddingHorizontal: props.inCard ? 0 : 28 }}>
          <Outbox list={outbox} />
        </View>
      )}
      <Composer
        inCard={props.inCard}
        draftKey={key}
        to={chatName(thread)}
        targets={[reply.target]}
        defaultTarget={reply.ready ? reply.target.id : undefined}
        filterKey=""
        put={props.put}
        thread={{
          alsoIn: reply.canShowInChat && !repliesInChat ? thread.title : undefined,
          chat: reply.chat,
        }}
        sender={reply.sender}
        onDraft={
          canDraft
            ? async (_, draft) => {
                const target = root.teamId ? ({ case: "teamId", value: root.teamId } as const) : thread.chat;
                const { network } = reply.target;
                return (await api.draftReply({ target, network, threadId: root.id, ...draft })).body;
              }
            : undefined
        }
        onSend={({ target: to, receivers, onlyAddress, mentions, subject: _s, files, ...m }) => {
          const { network, label } = reply.target;
          const letter = {
            key,
            chat: reply.chat ?? "",
            target: to,
            files,
            network,
            to: root.teamId ? "" : chatName(thread),
            way: network ? `by ${label}` : "to all the networks",
          };
          if (root.teamId)
            return sendOrWait({
              ...letter,
              team: { ...m, receivers, onlyAddress, mentions, teamId: to, replyTo },
            });
          const person = { ...m, personId: thread.chat.value ?? "", network: to, replyTo };
          return sendOrWait({ ...letter, account: root.accountId, person });
        }}
      />
    </>
  );
}

/** One thread, beside its chat or in its place. */
export function ThreadPanel(props: {
  messageId: string;
  networks: Network[];
  /** What a new object puts in the message field. */
  put?: Put;
  onChat?: OpenChat;
  onClose: () => void;
}) {
  const { data, error } = useLive(`thread/${props.messageId}`, kinds, (hub) =>
    hub.getThread({ messageId: props.messageId }),
  );
  const root = data?.messages[0];
  const [put, onPut] = usePut(props.put);
  const facts = root && `${replies(data.messages.length - 1)}. ${people(data.messages)}.`;
  const { run, error: unreadError } = useAction();
  const stopReading = useMarkRead({ case: "threadId", value: root?.id ?? "" }, data?.messages);
  const beside = useThreadBeside();
  useBack(beside ? props.onClose : undefined);
  useFocusBack();
  const side = useWindowDimensions().width < 600 ? 16 : 28;
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  // The newest reply stays in view, until the user scrolls up. The message field below grows
  // before the view moves, so a distance from the end alone does not tell it.
  const atEnd = useRef(true);
  const top = useRef(0);
  const toEnd = () => {
    if (atEnd.current) scroll.current?.scrollToEnd({ animated: false });
  };
  const last = data?.messages.at(-1);
  useEffect(() => {
    // The user always sees the own reply.
    if (last?.id && last.fromMe) scroll.current?.scrollToEnd({ animated: false });
  }, [last?.id, last?.fromMe]);
  return (
    <View role="region" aria-label="Thread" style={{ flex: 1, minWidth: 0 }}>
      <Header
        start={beside ? side : undefined}
        onBack={beside ? undefined : props.onClose}
        title={
          !root
            ? "Thread"
            : root.subject || (root.fromMe ? "Replies to you" : `Replies to ${firstName(root.senderName)}`)
        }
        subtitle={
          root &&
          (root.thread?.fromQuotes
            ? "Built from the quotes in this chat"
            : (!root.subject && firstSentence(root)) || facts)
        }
      >
        {beside && <IconButton label="Close the thread" icon={Close} onPress={props.onClose} />}
      </Header>
      <ScrollView
        ref={scroll}
        style={{ flex: 1 }}
        // Each move counts. A larger number loses a move that comes just after another one,
        // and the next reply then takes the user away from the place that they read.
        scrollEventThrottle={1}
        onScroll={({ nativeEvent: e }) => {
          const { y } = e.contentOffset;
          if (e.contentSize.height - y - e.layoutMeasurement.height < 40) atEnd.current = true;
          else if (y < top.current) atEnd.current = false;
          top.current = y;
        }}
        onContentSizeChange={toEnd}
        // The message field below comes later, and grows with its text.
        onLayout={toEnd}
        contentContainerStyle={{ flexGrow: 1, justifyContent: "flex-end", padding: side }}
      >
        <ErrorText text={error ?? unreadError} />
        {data && (
          <ThreadMessages
            thread={data}
            networks={props.networks}
            onPut={onPut}
            onChat={props.onChat}
            onUnread={(m) => {
              stopReading();
              void run(() => api.markUnread({ messageId: m.id })).then((ok) => ok && props.onClose());
            }}
          />
        )}
      </ScrollView>
      {data && <PanelComposer thread={data} networks={props.networks} put={put} />}
    </View>
  );
}

function PanelComposer(props: { thread: GetThreadResponse; networks: Network[]; put?: Put }) {
  const reply = useReply(props.thread, props.networks);
  return <ThreadComposer thread={props.thread} reply={reply} put={props.put} />;
}

type Filter = { label: string; count: number; ask: MessageInitShape<typeof ListThreadsRequestSchema> };

/** The chips above the threads: all, the new ones, one for each network, and the ones from quotes. */
function filtersOf(data: ListThreadsResponse | undefined, networks: Network[]): Filter[] {
  if (!data) return [];
  const some = [
    ...networks.map((n) => ({ label: n.label, count: data.networks[n.id] ?? 0, ask: { network: n.id } })),
    { label: "From quotes", count: data.fromQuotes, ask: { onlyFromQuotes: true } },
  ];
  return [
    { label: "All", count: data.total, ask: {} },
    { label: "New", count: data.unread, ask: { onlyUnread: true } },
    ...some.filter((x) => x.count > 0),
  ];
}

const unreadOf = (x: GetThreadResponse) => x.messages[0]?.thread?.unread ?? 0;
/** A thread with new replies for the user, or with a draft, has a card. */
const hasCard = (x: GetThreadResponse) => {
  const root = x.messages[0];
  return root !== undefined && ((unreadOf(x) > 0 && root.thread?.mine) || hasDraft(draftKey(root)));
};

/** The threads of all the chats, or of one chat. The ones with new replies are cards, and the other ones are rows. */
export function ThreadsPage(props: {
  /** The chat of the threads. */
  only?: ChatId;
  networks: Network[];
  onThread: (id: string) => void;
  onChat: OpenChat;
  onBack?: () => void;
}) {
  const phone = useWindowDimensions().width < 600;
  const { only } = props;
  const [show, setShow] = useState("All");
  const [ask, setAsk] = useState<Filter["ask"]>({});
  const { data, error } = useLive(`threads/${show}/${only && idOf(only)}`, kinds, (hub) =>
    hub.listThreads({ ...only, ...ask }),
  );
  const { run, error: readError } = useAction();
  // The chips stay while the threads of a different one load.
  const [counts, setCounts] = useState(data);
  if (data && data !== counts) setCounts(data);
  const threads = data?.threads ?? [];
  const cards = threads.filter(hasCard);
  const rows = threads.filter((x) => !hasCard(x));
  const markAll = () =>
    void run(() =>
      Promise.all(
        threads.filter(unreadOf).map((x) =>
          api.markRead({
            target: { case: "threadId", value: x.messages[0]?.id ?? "" },
            lastMessageId: x.messages.at(-1)?.id,
          }),
        ),
      ),
    );
  return (
    <View style={{ flex: 1 }}>
      <Header
        title={only ? "Threads in this chat" : "Threads"}
        subtitle={counts && countWords(counts)}
        onBack={props.onBack}
      >
        <IconButton
          label="Mark all as read"
          icon={Check}
          disabled={!threads.some(unreadOf)}
          onPress={markAll}
        />
      </Header>
      <Page max={760}>
        <View style={{ width: "100%", gap: phone ? 26 : 30 }}>
          <ErrorText text={error ?? readError} />
          {counts && counts.total > 0 && (
            <View role="group" aria-label="Which threads">
              <ChipRow side={0} gap={6}>
                {filtersOf(counts, props.networks).map((f) => (
                  <Chip
                    key={f.label}
                    block="wide"
                    label={`${f.label} ${f.count}`}
                    selected={f.label === show}
                    onPress={() => {
                      setShow(f.label);
                      setAsk(f.ask);
                    }}
                  />
                ))}
              </ChipRow>
            </View>
          )}
          {data && threads.length === 0 && (
            <T muted style={{ textAlign: "center", padding: 24 }}>
              {data.total > 0 ? "No thread is here now." : "No message has a reply yet."}
            </T>
          )}
          {cards.map((x, i) => (
            <ThreadCard
              // The newest thread is ready for an answer.
              ready={i === 0}
              key={x.messages[0]?.id}
              thread={x}
              networks={props.networks}
              onOpen={() => props.onThread(x.messages[0]?.id ?? "")}
              onChat={props.onChat}
            />
          ))}
          {rows.length > 0 && (
            <View style={{ gap: 10 }}>
              <T size={13} weight="medium" muted heading style={{ paddingHorizontal: 4 }}>
                {rows.some(unreadOf) ? "Other threads" : "Read"}
              </T>
              <Card>
                {rows.map((x) => (
                  <ThreadRow
                    key={x.messages[0]?.id}
                    thread={x}
                    onPress={() =>
                      x.people.length > 0 ? props.onChat(x.chat) : props.onThread(x.messages[0]?.id ?? "")
                    }
                  />
                ))}
              </Card>
            </View>
          )}
        </View>
      </Page>
    </View>
  );
}

/** For example "9 threads, 2 with new replies". */
const countWords = (c: ListThreadsResponse) =>
  `${c.total === 1 ? "1 thread" : `${c.total} threads`}, ${c.unread || "none"} with new replies`;

/** The network of a thread. A thread of a relay team has many, and then it has none here. */
const networkOf = (x: GetThreadResponse) =>
  x.messages.find((m) => m.network)?.network ?? x.messages[0]?.deliveries[0]?.network ?? "";

/** A thread in one row: its first message, its chat, and its last reply. */
function ThreadRow(props: { thread: GetThreadResponse; onPress: () => void }) {
  const { thread } = props;
  const root = thread.messages[0];
  const last = thread.messages.at(-1);
  if (!root || !last) return null;
  const title = subjectOf(thread) || firstLine(root) || "File";
  const count = `${spaced(thread.title)}, ${(root.thread?.replies ?? 0) + 1} messages`;
  const failed = root.thread?.failed;
  const text = failed
    ? threadFailed
    : `${last.fromMe ? "You" : firstName(last.senderName)}: ${firstLine(last) || "File"}`;
  return (
    <Tap
      label={`${title}. ${count}. ${text}`}
      onPress={props.onPress}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 14,
        minHeight: 68,
        paddingHorizontal: 14,
        paddingVertical: 8,
      }}
    >
      <Net network={networkOf(thread)} />
      <View style={{ flex: 1, minWidth: 0, gap: 1 }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: 10 }}>
          <T weight="medium" lines={1} style={{ flex: 1, minWidth: 0 }}>
            {title}
          </T>
          <T size={13} muted>
            {whenShort(last.sentAt)}
          </T>
        </View>
        <T size={14} muted lines={1}>
          {count}
        </T>
        <T size={14} muted={!failed} danger={failed} lines={1}>
          {text}
        </T>
      </View>
      <Badge value={unreadOf(thread)} />
    </Tap>
  );
}

function ThreadCard(props: {
  thread: GetThreadResponse;
  networks: Network[];
  ready: boolean;
  onOpen: () => void;
  onChat: OpenChat;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const { thread } = props;
  const root = thread.messages[0];
  const mail = thread.people.length > 0;
  const openChat = () => props.onChat(thread.chat);
  const reply = useReply(thread, props.networks, true);
  // It stays open when a different thread becomes the newest one.
  const [writes, setWrites] = useState(props.ready || (root && hasDraft(draftKey(root))));
  const [put, setPut] = usePut();
  const onPut = (next: Put) => {
    setPut(next);
    setWrites(true);
  };
  return (
    <View role="region" aria-label={`Thread in ${thread.title}`} style={{ gap: 10 }}>
      <Tap
        corner="control"
        label={`Open the chat ${thread.title}`}
        onPress={openChat}
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: 12,
          minHeight: 44,
          paddingHorizontal: 4,
          paddingVertical: 2,
        }}
      >
        {mail ? (
          <PeopleAvatar names={thread.people} ids={thread.peopleIds} size={40} />
        ) : (
          <Avatar name={thread.title} of={thread.chat} group={thread.chat.case === "teamId"} size={40} />
        )}
        <View style={{ flex: 1, minWidth: 0 }}>
          <T bold lines={1}>
            {thread.title}
          </T>
          <T size={13} muted lines={1}>
            {subjectOf(thread) || people(thread.messages)}
          </T>
        </View>
        <Badge value={unreadOf(thread)} />
      </Tap>
      <View
        style={{
          padding: phone ? 12 : 18,
          gap: 14,
          // The card is around the messages, so its corners are larger than theirs.
          borderRadius: t.radius && t.radius + 2,
          borderWidth: 1,
          borderColor: t.line,
          backgroundColor: t.surface,
        }}
      >
        <ThreadMessages
          thread={thread}
          networks={props.networks}
          onMore={mail ? openChat : props.onOpen}
          onPut={onPut}
          onChat={props.onChat}
        />
        {writes ? (
          <ThreadComposer inCard thread={thread} reply={reply} put={put} />
        ) : (
          <ClosedField reply={reply} onPress={() => setWrites(true)} />
        )}
      </View>
    </View>
  );
}

/** The place of the message field, until the user presses it. */
function ClosedField(props: { reply: ReturnType<typeof useReply>; onPress: () => void }) {
  const { target, sender } = props.reply;
  const mail = useMailReply(target.mail, sender, undefined, () => {});
  const title = mail?.list ? `Reply to ${mail.who}` : mail ? "Reply" : sendLabel(target, "Reply");
  const note = mail ? mail.why : route(target);
  return (
    <Tap
      kind="card"
      corner="bar"
      label={[title, note].filter(Boolean).join(". ")}
      onPress={props.onPress}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 10,
        minHeight: 54,
        paddingHorizontal: 14,
        paddingVertical: 4,
      }}
    >
      <Destination mark={targetMark(target, true)} title={title} note={note} />
    </Tap>
  );
}
