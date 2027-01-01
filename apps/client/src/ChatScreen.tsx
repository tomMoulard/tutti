import { type ComponentProps, type ReactNode, useEffect, useRef, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import type { Ways } from "./AboutChat";
import { AnalyzeSheet } from "./Analyze";
import { useWorkflows } from "./Approval";
import { usePaneWidth } from "./AttachSheet";
import { useActions } from "./actions";
import { api, type ChatId, changesPerson, useAction, useLive } from "./api";
import { CallSheet, TeamCallSheet } from "./CallSheet";
import { ChatOptionsSheet } from "./ChatOptions";
import { Composer, type Put } from "./Composer";
import { KeptSheet } from "./Deletion";
import { useWorkflowDraft } from "./drafts";
import { ForwardSheet } from "./Forward";
import {
  ChangeKind,
  type Chat,
  type Message,
  type Network,
  type Team,
  TeamMode,
  type Topic,
} from "./gen/tutti/v1/tutti_pb";
import { messageActions } from "./gestures";
import { FixedNetwork, useThreadBeside } from "./InPlace";
import { Dots, More, Phone } from "./icons";
import {
  Avatar,
  Button,
  ErrorText,
  Header,
  IconButton,
  ListRow,
  Net,
  NetFilter,
  Notice,
  Row,
  T,
} from "./kit";
import { LiveBar } from "./live";
import { ChatLook } from "./look";
import { MergeSheet } from "./Merge";
import { MessageList, maxMessages } from "./Messages";
import { useDrafts } from "./Models";
import { aiRows } from "./MoreOptions";
import { mailLine, PeopleAvatar, peopleTitle } from "./mail";
import { chatOfName, choicesOf } from "./mentions";
import { firstName, firstNames, names } from "./names";
import { BelowBar, OfflineBar } from "./OfflineBar";
import { sendOrWait, useOutbox } from "./outbox";
import { PersonPage } from "./PersonPage";
import { PinnedBar } from "./Pinned";
import { chatKey, toggleFlag, usePrefs } from "./prefs";
import { useReadUpTo } from "./read";
import { PresenceLine } from "./Safety";
import { SearchPage } from "./SearchPage";
import { SelectionBar, useSelection } from "./Selection";
import { Elsewhere } from "./Spaces";
import { TeamPage } from "./TeamPage";
import { ThreadPanel, ThreadsPage } from "./Threads";
import { TimerBar, TimerSheet, timerOf } from "./Timers";
import { noTopic, noTopicName, plural, topicFilter, topicsOf } from "./Topics";
import {
  accountName,
  lastNetworkOf,
  mailTargets,
  networksOf,
  offered,
  othersFor,
  placeName,
  readMail,
  readTarget,
  targetId,
  targetOf,
  targetsOf,
  undoneTarget,
  wayOf,
} from "./targets";
import { sizes, useTheme } from "./theme";
import { TypingBubble } from "./typing";
import { WorkflowsPage } from "./Workflows";

/** A page in the place of the messages. */
type ChatPage = "about" | "search" | "threads" | "workflows";

type Common = {
  networks: Network[];
  chat?: Chat;
  focus?: Focus;
  onBack?: () => void;
  /** Opens a different chat. */
  onChat?: (target: Chat["target"]) => void;
};

function toggle(list: string[], id: string): string[] {
  return list.includes(id) ? list.filter((x) => x !== id) : [...list, id];
}

/** Tells what the chat shows while a filter hides the other messages. */
function FilterBar(props: { only: string[]; onClear: () => void }) {
  if (props.only.length === 0) return null;
  return (
    <Notice bar title={`Only ${names(props.only)}`}>
      <Button kind="light" label="Show all" onPress={props.onClear} />
    </Notice>
  );
}

function Problem(props: { text?: string }) {
  return props.text ? (
    <View style={{ paddingHorizontal: 28, paddingVertical: 10 }}>
      <ErrorText text={props.text} />
    </View>
  ) : null;
}

/** What to show first in a chat: one message, or one thread. */
export type Focus = {
  messageId?: string;
  threadId?: string;
  files?: File[];
  target?: string;
  /** A text for the composer. The user reads it, and sends it or not. */
  text?: string;
  /** The message in a thread that the target answers. */
  reply?: Message;
  /** The message that a draft of the assistant answers. */
  question?: string;
};

/** The thread to open for a reply that the chat does not show. */
const threadOf = (m: Message, shown: Message[] = []) => (shown.some((x) => x.id === m.id) ? "" : m.threadId);

/** What the composer gets when the chat opens. */
function putOf({ files, target, text, reply }: Focus = {}): Put | undefined {
  if (!files && !target && !text) return undefined;
  return { files, target, text, reply: reply && target ? { to: reply, target } : undefined };
}

/** The thread is beside the chat, or in its place on a small screen. */
function WithThread(props: { panel?: ReactNode; children: ReactNode }) {
  const t = useTheme();
  const both = useThreadBeside();
  const marginRight = usePaneWidth();
  // The panel of the files covers the thread beside the chat, or it takes a part of the page.
  if (!props.panel || !both) {
    return (
      <View key={props.panel ? "thread" : "alone"} style={{ flex: 1, minWidth: 0, marginRight }}>
        {props.panel ? <BelowBar>{props.panel}</BelowBar> : props.children}
      </View>
    );
  }
  return (
    <View style={{ flex: 1, flexDirection: "row" }}>
      <View style={{ flex: 1, minWidth: 0 }}>{props.children}</View>
      <View style={{ width: 440, borderLeftWidth: 1, borderColor: t.line }}>{props.panel}</View>
    </View>
  );
}

/** The search or the threads of only one chat. */
function OnlyChat(props: {
  page: "search" | "threads";
  id: ChatId;
  networks: Network[];
  onMessage: (m: Message) => void;
  onThread: (id: string) => void;
  onChat: (chat: Chat["target"]) => void;
  onBack: () => void;
}) {
  const { page, id, networks, onMessage, onThread, onChat, onBack } = props;
  const wide = useWindowDimensions().width >= 820;
  const [query, setQuery] = useState("");
  if (page === "threads")
    return <ThreadsPage only={id} networks={networks} onThread={onThread} onChat={onChat} onBack={onBack} />;
  return (
    <SearchPage
      only={id}
      wide={wide}
      networks={networks}
      query={query}
      onQuery={setQuery}
      onMessage={({ message }) => message && onMessage(message)}
      onClose={onBack}
    />
  );
}

/** The actions of an open chat, for the keyboard and for quick access. */
function flagActions(chat: Chat | undefined, run: (f: () => Promise<unknown>) => unknown) {
  if (!chat) return [];
  return [
    { id: "pin", run: () => void run(() => toggleFlag(chat, "pinned")) },
    { id: "mute", run: () => void run(() => toggleFlag(chat, "muted")) },
    { id: "archive", run: () => void run(() => toggleFlag(chat, "archived")) },
    { id: "hide", run: () => void run(() => toggleFlag(chat, "hidden")) },
  ];
}

/** The network can refuse the signal, and that is not a problem for the user. */
const tellTyping = (r: Parameters<typeof api.setTyping>[0]) => void api.setTyping(r).catch(() => undefined);

/** Enough messages to start at the first new one. */
const firstLimit = (chat?: Chat) => Math.min(maxMessages, Math.max(200, (chat?.unread ?? 0) + 50));

/** A jump to a message far away doubles the number, so it needs few steps. */
const moreLimit = (limit: number, far?: boolean) => Math.min(maxMessages, far ? limit * 2 : limit + 400);

/**
 * Loads the chat again when it asks for more messages. The messages on the
 * screen stay until the answer is there.
 */
function useLimit(limit: number, reload: () => Promise<void>) {
  const asked = useRef(limit);
  useEffect(() => {
    if (asked.current === limit) return;
    asked.current = limit;
    void reload();
  }, [limit, reload]);
}

/** Asks the networks for the messages from before the first one. */
function useOlder(
  has: boolean | undefined,
  chat: { personId?: string; teamId?: string; networks?: string[] },
  onDone: () => void,
  reload: () => Promise<void>,
) {
  const { run, error, busy } = useAction();
  const load = () => void run(() => api.loadOlderMessages(chat)).then((ok) => ok && onDone());
  /** The user did not ask for these, so a problem shows only the button. */
  const fill = () => api.loadOlderMessages(chat).then(reload, () => undefined);
  return { has: has ?? false, busy, error, load, fill };
}

/** Where the user is in a chat: at a message, in a thread, or on a page in the place of the messages. */
function usePlaces(focus: Focus | undefined, shown: Message[] | undefined) {
  const [page, setPage] = useState<ChatPage>();
  const [thread, setThread] = useState(focus?.threadId);
  const [jump, setJump] = useState(() => (focus?.messageId ? { id: focus.messageId } : undefined));
  const openThread = (id: string) => {
    setPage(undefined);
    setThread(id);
  };
  const showMessage = (m: Message) => {
    const id = threadOf(m, shown);
    if (id) return openThread(id);
    setPage(undefined);
    setJump({ id: m.id });
  };
  /** The ways out of the page about the chat. */
  const waysOut = (reply: Ways["onReply"], onOptions: () => void): Ways => ({
    onReply: (m, text) => {
      setPage(undefined);
      reply(m, text);
    },
    onMessage: showMessage,
    onSearch: () => setPage("search"),
    onThreads: () => setPage("threads"),
    onOptions,
    onBack: () => setPage(undefined),
  });
  return { page, setPage, thread, setThread, jump, openThread, showMessage, waysOut };
}

/** Changes the font and the background for one chat. */
export function PersonChat(props: ComponentProps<typeof PersonView>) {
  return (
    <ChatLook chat={props.chat}>
      <PersonView {...props} />
    </ChatLook>
  );
}

export function TeamChat(props: ComponentProps<typeof TeamView>) {
  return (
    <ChatLook chat={props.chat}>
      <TeamView {...props} />
    </ChatLook>
  );
}

function PersonView(props: Common & { personId: string; topics: Topic[] }) {
  const { personId } = props;
  const [networks, setNetworks] = useState<string[]>([]);
  const [topicId, setTopicId] = useState("");
  const [limit, setLimit] = useState(() => firstLimit(props.chat));
  const [sheet, setSheet] = useState<"call" | "more" | "analyze" | "merge">();
  const [timing, setTiming] = useState(false);
  const { asksNetwork, newEmail, threadsOn } = usePrefs();
  const filterKey = `${networks.join()}/${topicId}`;
  const { data, error, old, reload } = useLive(
    `${personId}/${filterKey}`,
    // The sheet of the calls shows the network of the last call.
    [ChangeKind.CHAT, ChangeKind.DIRECTORY, ChangeKind.CALL],
    (hub) => hub.getPersonChat({ personId, networks, ...topicFilter(topicId), limit }),
    changesPerson(personId),
  );
  useLimit(limit, reload);
  const { page, setPage, thread, setThread, jump, openThread, showMessage, waysOut } = usePlaces(
    props.focus,
    data?.messages,
  );
  const { run, error: callError } = useAction();
  const canDraft = useDrafts();
  const waiting = useWorkflows().data?.waiting.find((r) => r.target.value === personId);
  const more = (far?: boolean) => setLimit(moreLimit(limit, far));
  const older = useOlder(data?.hasOlder, { personId, networks }, more, reload);
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  const mine = networksOf(props.networks, data?.person);
  const facts = {
    networks: mine,
    person: data?.person,
    topics: data?.topics ?? [],
    lastNetwork: lastNetworkOf(data?.messages ?? []),
  };
  // The networks stay in the header while a filter loads. A filter also hides who wrote last, and where.
  const [known, setKnown] = useState(facts);
  if (data && data.person !== known.person)
    setKnown(filterKey === "/" ? facts : { ...facts, lastNetwork: known.lastNetwork });
  const topics = topicsOf(props.topics, known.topics);
  const [put, setPut] = useState(() => putOf(props.focus));
  // A merge can delete the topic of the filter. The page of the person needs the chat until it closes.
  const lost = data && !old && !topicsOf(props.topics, data.topics).some((x) => x.id === topicId);
  if (lost && !page && topicId && topicId !== noTopic) setTopicId("");
  useWorkflowDraft(data && { case: "personId", value: personId }, (text, id) =>
    setPut({ text, target: targetId(network(id), data?.defaultAccounts[id]) }),
  );
  const [forward, setForward] = useState<Message[]>();
  const [kept, setKept] = useState<Message>();
  const [newFrom, setNewFrom] = useState<string>();
  const [threadPut, setThreadPut] = useState<Put>();
  const network = (id: string) => props.networks.find((n) => n.id === id);
  /** A bank can send an SMS with a name in place of a number, and it reads no answer. */
  const addresses = known.person?.identities ?? [];
  const answers = (id: string) => addresses.some((i) => i.network === id && !i.noReply);
  const silent = addresses.length > 0 && addresses.every((i) => i.noReply);
  const outbox = useOutbox(personId);
  const reading = useReadUpTo({ case: "personId", value: personId });
  const { selection, chosen, ...select } = useSelection(data?.messages);
  const markUnread = (m: Message) => {
    reading.stop();
    setNewFrom(m.id);
    void run(() => api.markUnread({ messageId: m.id }));
  };
  const reply = (m: Message, text?: string) => {
    if (!answers(m.network)) return;
    if (threadsOn(network(m.network))) {
      setThread(m.threadId || m.id);
      setThreadPut({ text });
    } else setPut({ reply: { to: m, target: targetOf(props.networks, m) }, text });
  };
  const filter = (to: { network?: string; topicId?: string }) => {
    setPage(undefined);
    setNetworks(to.network ? [to.network] : []);
    setTopicId(to.topicId ?? "");
  };
  const clear = () => {
    setNetworks([]);
    setTopicId("");
  };
  const only = [
    ...networks.map(label),
    ...topics.filter((x) => x.id === topicId).map((x) => x.name),
    ...(topicId === noTopic ? [noTopicName] : []),
  ];
  const openPage = (to: typeof page) => {
    setSheet(undefined);
    setPage(to);
  };
  useActions([
    ...(data && data.callOptions.length > 0 ? [{ id: "call", run: () => setSheet("call") }] : []),
    { id: "more", run: () => setSheet("more") },
    ...(data && data.timers.length > 0 ? [{ id: "timers", run: () => setTiming(true) }] : []),
    { id: "person", run: () => openPage("about") },
    { id: "merge", run: () => setSheet("merge") },
    { id: "analyze", run: () => setSheet("analyze") },
    { id: "workflows", run: () => openPage("workflows") },
    ...(filterKey === "/" ? [] : [{ id: "clear-filters", run: clear }]),
    ...(known.networks.length > 1
      ? known.networks.map((n) => ({
          id: `show:${n.id}`,
          run: () => setNetworks(toggle(networks, n.id)),
        }))
      : []),
    { id: "search-chat", run: () => openPage("search") },
    ...messageActions,
    ...flagActions(props.chat, run),
  ]);
  const name = props.chat?.title ?? known.person?.name ?? "";
  // A short name reads better in a sentence.
  const timers = { timers: data?.timers ?? [], networks: props.networks, chat: props.chat };
  const shortName = firstName(name);
  const openTimers = () => {
    setSheet(undefined);
    setTiming(true);
  };
  const address = (network: string) => {
    const all = known.person?.identities.filter((i) => i.network === network) ?? [];
    return all.length > 1 ? "The address with the latest message" : placeName(all[0]);
  };

  const sheets = (
    <>
      {sheet === "call" && data && (
        <CallSheet
          personId={personId}
          name={name}
          options={data.callOptions}
          run={run}
          onClose={() => setSheet(undefined)}
        />
      )}
      {sheet === "more" && (
        <ChatOptionsSheet
          chat={props.chat}
          networks={props.networks}
          onClose={() => setSheet(undefined)}
          about={
            <ListRow
              opens
              title="Person and topics"
              subtitle={[
                plural(known.networks.length, "network"),
                ...(known.topics.length > 0 ? [plural(known.topics.length, "topic")] : []),
              ].join(", ")}
              onPress={() => openPage("about")}
            />
          }
          pages={[
            <ListRow
              key="merge"
              opens
              title="Merge with another chat"
              subtitle="Same person, one chat"
              onPress={() => setSheet("merge")}
            />,
            (known.person?.identities.length ?? 0) > 1 && (
              <ListRow
                key="split"
                opens
                title="Split this chat"
                subtitle="Give one network its own chat again"
                onPress={() => openPage("about")}
              />
            ),
          ]}
          rarePages={[
            timers.timers.length > 0 && (
              <ListRow key="timers" opens title="Messages that delete themselves" onPress={openTimers} />
            ),
            ...aiRows(
              () => setSheet("analyze"),
              () => openPage("workflows"),
            ),
          ]}
        />
      )}
      {sheet === "merge" && (
        <MergeSheet
          person={{ id: personId, name }}
          networks={props.networks}
          onClose={() => setSheet(undefined)}
        />
      )}
      {timing && data && (
        <TimerSheet
          {...timers}
          to={shortName}
          personId={personId}
          onDone={() => void reload()}
          onClose={() => setTiming(false)}
        />
      )}
      {sheet === "analyze" && (
        <AnalyzeSheet
          scope={only.join(", ")}
          ask={(question) =>
            api.analyzeChat({
              target: { case: "personId", value: personId },
              networks,
              ...topicFilter(topicId),
              question,
            })
          }
          onClose={() => setSheet(undefined)}
        />
      )}
      {forward && (
        <ForwardSheet
          messages={forward}
          from={personId}
          networks={props.networks}
          onClose={() => setForward(undefined)}
          onSent={select.stop}
        />
      )}
      {kept && <KeptSheet message={kept} chat={props.chat} onClose={() => setKept(undefined)} />}
    </>
  );

  if (page === "about" && data) {
    return (
      <BelowBar>
        <PersonPage
          data={data}
          chat={props.chat}
          networks={props.networks}
          topics={topics}
          {...waysOut(reply, () => setSheet("more"))}
          onTopic={(topicId) => filter({ topicId })}
          onNetwork={(network) => filter({ network })}
          onMerge={() => setSheet("merge")}
        />
        {sheets}
      </BelowBar>
    );
  }
  if (page === "search" || page === "threads") {
    return (
      <BelowBar>
        <OnlyChat
          page={page}
          id={{ personId }}
          networks={props.networks}
          onMessage={(m) => {
            clear();
            showMessage(m);
          }}
          onThread={openThread}
          onChat={() => setPage(undefined)}
          onBack={() => setPage("about")}
        />
      </BelowBar>
    );
  }
  if (page === "workflows") {
    return (
      <BelowBar>
        <WorkflowsPage only={`personId/${personId}`} onBack={() => setPage(undefined)} />
      </BelowBar>
    );
  }
  return (
    <WithThread
      panel={
        thread && (
          <ThreadPanel
            key={thread}
            messageId={thread}
            networks={props.networks}
            put={threadPut}
            onClose={() => setThread(undefined)}
          />
        )
      }
    >
      <Header
        title={name}
        // As in the mockups, only a chat with a timer has the photo here.
        left={
          timers.timers.some((x) => x.seconds > 0) && (
            <Avatar name={name} of={{ case: "personId", value: personId }} size={sizes.avatar.list} />
          )
        }
        onBack={props.onBack}
        titleHint="About this chat"
        onTitle={() => openPage("about")}
        below={
          <Row gap={4} wrap={false}>
            {known.networks.length > 1
              ? known.networks.map((n) => (
                  <NetFilter
                    key={n.id}
                    network={n.id}
                    label={n.label}
                    on={networks.includes(n.id)}
                    pale={networks.length > 0 && !networks.includes(n.id)}
                    onPress={() => setNetworks(toggle(networks, n.id))}
                  />
                ))
              : known.networks.map((n) => <Net key={n.id} network={n.id} />)}
            {known.networks.some((n) => n.hasPresence) && (
              <PresenceLine personId={personId} networks={known.networks} />
            )}
          </Row>
        }
      >
        {!silent && (
          <IconButton
            label="Call"
            icon={Phone}
            disabled={!data || data.callOptions.length === 0}
            onPress={() => setSheet("call")}
          />
        )}
        <IconButton label="Chat options" icon={More} onPress={() => setSheet("more")} />
      </Header>
      {/* Not the known ones, which are from before the network stopped. */}
      <OfflineBar networks={props.networks.filter((n) => known.networks.some((k) => k.id === n.id))} />
      <LiveBar />
      <FilterBar only={only} onClear={clear} />
      {data && <Elsewhere name={name} places={data.elsewhere} />}
      <Problem text={error || callError || older.error} />
      <TimerBar {...timers} to={shortName} onOpen={openTimers} />
      {data && <PinnedBar messages={data.pinned} onOpen={showMessage} />}
      <View style={{ flex: 1 }}>
        {data && (
          <MessageList
            // The first answer of the hub can have new messages, so the list starts again.
            key={String(old)}
            messages={data.messages}
            scheduled={data.scheduled}
            hasMore={data.hasMore}
            onMore={more}
            older={older}
            outbox={outbox}
            onStop={(undo) => setPut({ undo })}
            writers={<TypingBubble chats={[personId]} person={{ id: personId, name }} />}
            networks={props.networks}
            topics={topics}
            onChat={props.onChat}
            jump={jump}
            // A filter hides messages, and a hidden message must stay unread.
            onSeen={filterKey === "/" ? reading.seen : undefined}
            newFrom={newFrom}
            onUnread={markUnread}
            selection={selection}
            onSelect={select.start}
            canReply={(m) => answers(m.network)}
            canReact={(m) => answers(m.network) && Boolean(network(m.network)?.canReact)}
            emojiTo={(m) => ({ networks: [m.network] })}
            onEmoji={(m, body, clientId) =>
              api.sendMessage({
                personId,
                network: m.network,
                accountId: m.accountId,
                topicId: m.topicId,
                body,
                replyTo: m.id,
                clientId,
              })
            }
            threads={(m) => threadsOn(network(m.network))}
            onReply={reply}
            onForward={(m) => setForward([m])}
            onKept={setKept}
            onThread={setThread}
            placeOf={(m) => {
              const name = accountName(network(m.network), m.accountId);
              return name && `${m.fromMe ? "from" : "to"} ${name}`;
            }}
            onUndo={(message) => setPut({ undo: { message, target: undoneTarget(props.networks, message) } })}
            onShareLive={(m) => setPut({ live: targetOf(props.networks, m) })}
            others={(m) => othersFor(mine, m, known.lastNetwork)}
          />
        )}
      </View>
      {selection && (
        <SelectionBar count={chosen.length} onForward={() => setForward(chosen)} onClose={select.stop} />
      )}
      {silent && (
        <T muted style={{ textAlign: "center", padding: 20 }}>
          You cannot reply to this sender.
        </T>
      )}
      <Composer
        hidden={Boolean(selection) || silent}
        onTyping={(target) => tellTyping({ personId, ...readTarget(target) })}
        draftKey={personId}
        besideThread={Boolean(thread)}
        to={shortName}
        targets={targetsOf(
          offered(
            props.networks.filter((n) => known.networks.some((k) => k.id === n.id) && answers(n.id)),
            [data?.defaultNetwork, put?.reply?.target, put?.undo?.target, put?.target].map(
              (id) => readTarget(id ?? "").network,
            ),
          ),
          (n) => ({
            detail: address(n.id),
            first: data?.newNetworks.includes(n.id),
          }),
        )
          .flatMap((x) => mailTargets(x, data?.mailThreads ?? [], newEmail))
          .map((x) => ({ ...x, timer: timerOf(timers, x.id, shortName) }))}
        onTimer={timers.timers.length > 0 ? openTimers : undefined}
        defaultTarget={
          data && targetId(network(data.defaultNetwork), data.defaultAccounts[data.defaultNetwork])
        }
        filterKey={filterKey}
        fixes={(id, onDone) => {
          const to = readTarget(id).network;
          return (
            props.chat &&
            known.networks.length > 1 && (
              <FixedNetwork
                chat={props.chat}
                network={to}
                label={label(to)}
                to={shortName}
                run={run}
                onDone={onDone}
              />
            )
          );
        }}
        // The user already selected the network of this chat, or of a filter with one network.
        asksNetwork={asksNetwork && networks.length !== 1 && !data?.options?.replyBy}
        put={put}
        messages={data?.messages}
        onSend={({ target, receivers: _r, mentions: _m, files, ...m }) => {
          const to = readTarget(target);
          const accounts = network(to.network)?.accounts ?? [];
          return sendOrWait({
            key: personId,
            chat: personId,
            to: shortName,
            target,
            files,
            network: to.network,
            way: `by ${label(to.network)}`,
            account: accounts.length === 1 ? accounts[0]?.id : undefined,
            person: {
              personId,
              ...to,
              topicId: topicId === noTopic ? "" : topicId,
              // An answer is in the discussion of its question.
              ...(!m.replyTo && readMail(target)),
              ...m,
            },
          });
        }}
        onDraft={
          canDraft
            ? async (target, draft) => {
                const { network } = readTarget(target);
                // The message that the draft answers can be in a different discussion.
                const threadId = draft.messageId ? undefined : readMail(target).threadId;
                const to = { case: "personId", value: personId } as const;
                return (await api.draftReply({ target: to, network, threadId, ...draft })).body;
              }
            : undefined
        }
        waiting={
          data &&
          waiting && {
            id: waiting.id,
            text: waiting.body,
            target: targetId(network(waiting.network), data.defaultAccounts[waiting.network]),
          }
        }
      />
      {sheets}
    </WithThread>
  );
}

/** For example "WhatsApp group. Inès, Noor and you". On a phone, it is only the people. */
function groupLine(group: Team, network: string, phone: boolean): string {
  const people = firstNames(group.members.map((m) => m.name));
  const all = names(group.left ? people : [...people, "you"]);
  return phone ? all : `${network} group. ${all}`;
}

function TeamView(props: Common & { teamId: string }) {
  const { teamId } = props;
  const phone = useWindowDimensions().width < 600;
  const [only, setOnly] = useState<string[]>([]);
  const [limit, setLimit] = useState(() => firstLimit(props.chat));
  const [sheet, setSheet] = useState<"call" | "more" | "analyze">();
  const [timing, setTiming] = useState(false);
  const filterKey = only.join();
  const { data, error, old, reload } = useLive(
    `${teamId}/${filterKey}`,
    [ChangeKind.CHAT, ChangeKind.DIRECTORY],
    (hub) => hub.getTeamChat({ teamId, onlyTeamIds: only, limit }),
  );
  useLimit(limit, reload);
  const { page, setPage, thread, setThread, jump, openThread, showMessage, waysOut } = usePlaces(
    props.focus,
    data?.messages,
  );
  const [teams, setTeams] = useState(data?.teams ?? []);
  if (data && teams !== data.teams) setTeams(data.teams);
  const [put, setPut] = useState(() => putOf(props.focus));
  useWorkflowDraft(data && { case: "teamId", value: teamId }, (text) => setPut({ text, target: teamId }));
  const [forward, setForward] = useState<Message[]>();
  const [kept, setKept] = useState<Message>();
  const [newFrom, setNewFrom] = useState<string>();
  const [threadPut, setThreadPut] = useState<Put>();
  const { threadsOn } = usePrefs();
  const canDraft = useDrafts();
  const { run, error: flagError } = useAction();
  const more = (far?: boolean) => setLimit(moreLimit(limit, far));
  const older = useOlder(data?.hasOlder, { teamId }, more, reload);
  const outbox = useOutbox(teamId);
  const reading = useReadUpTo({ case: "teamId", value: teamId });
  const { selection, chosen, ...select } = useSelection(data?.messages);
  const markUnread = (m: Message) => {
    reading.stop();
    setNewFrom(m.id);
    void run(() => api.markUnread({ messageId: m.id }));
  };
  const openPage = (to: ChatPage) => {
    setSheet(undefined);
    setPage(to);
  };
  /** Opens the chat of a member, or the page with all of them. */
  const openNamed = (chat: Chat["target"]) =>
    chat.case === "personId" ? props.onChat?.(chat) : openPage("about");
  // An email has no call.
  const canCall = teams.some((x) => !x.mail);
  useActions([
    ...(canCall ? [{ id: "call", run: () => setSheet("call") }] : []),
    { id: "more", run: () => setSheet("more") },
    ...(teams[0] ? [{ id: "person", run: () => openPage("about") }] : []),
    ...(data && data.timers.length > 0 ? [{ id: "timers", run: () => setTiming(true) }] : []),
    { id: "analyze", run: () => setSheet("analyze") },
    { id: "workflows", run: () => openPage("workflows") },
    ...(only.length > 0 ? [{ id: "clear-filters", run: () => setOnly([]) }] : []),
    { id: "search-chat", run: () => openPage("search") },
    ...messageActions,
    ...flagActions(props.chat, run),
  ]);
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  // A relay team can do what one of its networks can do.
  const some = (id: string, can: (n: Network) => boolean) => {
    const members: Team["members"] = teams.find((x) => x.id === id)?.members ?? [];
    return props.networks.some((n) => can(n) && members.some((m) => m.network === n.id));
  };
  // The replies of an email are in the chat.
  const hasThread = (m: Message) => !teams.find((x) => x.id === m.teamId)?.mail && some(m.teamId, threadsOn);
  const reply = (m: Message, text?: string) => {
    if (hasThread(m)) {
      setThread(m.threadId || m.id);
      setThreadPut({ text });
    } else setPut({ reply: { to: m, target: m.teamId }, text });
  };
  const nameOfPlace = (x: Team) =>
    `${x.mode === TeamMode.RELAY ? "All networks" : label(x.members[0]?.network ?? "")}: ${x.name}`;
  const places = teams.map((x) => {
    const relay = x.mode === TeamMode.RELAY;
    const network = relay ? "" : (x.members[0]?.network ?? "");
    return {
      id: x.id,
      network,
      name: x.name,
      label: nameOfPlace(x),
      detail: relay ? "Everyone, each on their own network" : `The group ${x.name}`,
      people: relay ? x.members.length : undefined,
      files: some(x.id, (n) => n.canSendFiles),
      ...wayOf(
        props.networks.filter((n) => x.members.some((m) => m.network === n.id)),
        relay,
      ),
      signature: props.networks.find((n) => n.id === network)?.signature,
      mail: x.mail && x,
      names: choicesOf(x, props.networks),
    };
  });
  const nets = props.networks.filter((n) => teams.some((x) => x.members.some((m) => m.network === n.id)));
  const shownPlaces = places.filter((x) => only.includes(x.id)).map((x) => x.label);
  // No message can go to a team that the user left.
  const targets = places.filter((x) => !teams.find((team) => team.id === x.id)?.left);
  const everyone = [...new Set(teams.flatMap((x) => x.members.map((m) => m.name)))];
  const placeOf = (m: Message) =>
    m.network ? label(m.network) : (places.find((x) => x.id === m.teamId)?.label ?? "");
  // An email has the names of its people. The other groups have their own name.
  const last = teams.find((x) => x.id === data?.defaultTeamId) ?? teams[0];
  const mail = teams.every((x) => x.mail) ? last : undefined;
  const people = mail ? everyone : [];
  const peopleIds = people.map(
    (n) => teams.flatMap((x) => x.members).find((m) => m.name === n)?.personId ?? "",
  );
  const group = teams.length === 1 && !mail && teams[0]?.mode === TeamMode.NATIVE ? teams[0] : undefined;
  const subtitle = mail
    ? props.chat?.subject || mail.name
    : group?.membersKnown
      ? groupLine(group, label(group.members[0]?.network ?? ""), phone)
      : firstNames(everyone).join(", ");
  const name = mail ? peopleTitle(people) : (props.chat?.title ?? data?.title ?? "");
  const timers = { timers: data?.timers ?? [], networks: props.networks, chat: props.chat };
  const openTimers = () => {
    setSheet(undefined);
    setTiming(true);
  };
  const relays = teams.filter((x) => x.mode === TeamMode.RELAY && !x.left);

  const avatar = (size: number) =>
    mail && people.length > 1 ? (
      <PeopleAvatar names={people} ids={peopleIds} size={size} />
    ) : (
      <Avatar group name={name} of={{ case: "teamId", value: teamId }} size={size} />
    );
  const sheets = (
    <>
      {sheet === "call" && (
        <TeamCallSheet
          name={name}
          members={teams.flatMap((x) => x.members)}
          networks={props.networks}
          run={run}
          onClose={() => setSheet(undefined)}
        />
      )}
      {sheet === "more" && (
        <ChatOptionsSheet
          chat={props.chat}
          networks={props.networks}
          onClose={() => setSheet(undefined)}
          about={
            teams.length > 0 && (
              <ListRow
                opens
                title={mail ? "People in this email" : "Team and members"}
                onPress={() => openPage("about")}
              />
            )
          }
          rarePages={[
            timers.timers.length > 0 && (
              <ListRow key="timers" opens title="Messages that delete themselves" onPress={openTimers} />
            ),
            ...aiRows(
              () => setSheet("analyze"),
              () => openPage("workflows"),
            ),
          ]}
        >
          {relays.map((x) => (
            <T key={x.id} size={14} muted>
              {x.name}: members on SMS or email start a message with #{x.tag} to write to the team. Their
              other messages stay private.
            </T>
          ))}
        </ChatOptionsSheet>
      )}
      {timing && data && (
        <TimerSheet
          {...timers}
          to="The group"
          onDone={() => void reload()}
          onClose={() => setTiming(false)}
        />
      )}
      {sheet === "analyze" && (
        <AnalyzeSheet
          scope={shownPlaces.join(", ")}
          ask={(question) =>
            api.analyzeChat({ target: { case: "teamId", value: teamId }, onlyTeamIds: only, question })
          }
          onClose={() => setSheet(undefined)}
        />
      )}
      {forward && (
        <ForwardSheet
          messages={forward}
          from={teamId}
          networks={props.networks}
          onClose={() => setForward(undefined)}
          onSent={select.stop}
        />
      )}
      {kept && <KeptSheet message={kept} chat={props.chat} onClose={() => setKept(undefined)} />}
    </>
  );

  if (page === "about")
    return (
      <BelowBar>
        <TeamPage
          teams={teams}
          chat={props.chat}
          networks={props.networks}
          name={name}
          avatar={avatar(sizes.avatar.page)}
          nameOf={nameOfPlace}
          onOnly={(id) => {
            setPage(undefined);
            setOnly([id]);
          }}
          onChat={props.onChat}
          {...waysOut(reply, () => setSheet("more"))}
        />
        {sheets}
      </BelowBar>
    );
  if (page === "search" || page === "threads")
    return (
      <BelowBar>
        <OnlyChat
          page={page}
          id={{ teamId }}
          networks={props.networks}
          onMessage={(m) => {
            setOnly([]);
            showMessage(m);
          }}
          onThread={openThread}
          onChat={(chat) => (chat.case === "personId" ? props.onChat?.(chat) : setPage(undefined))}
          onBack={() => setPage("about")}
        />
      </BelowBar>
    );
  if (page === "workflows") {
    const only = props.chat ? chatKey(props.chat) : `teamId/${teamId}`;
    return (
      <BelowBar>
        <WorkflowsPage only={only} onBack={() => setPage(undefined)} />
      </BelowBar>
    );
  }
  return (
    <WithThread
      panel={
        thread && (
          <ThreadPanel
            key={thread}
            messageId={thread}
            networks={props.networks}
            put={threadPut}
            onChat={openNamed}
            onClose={() => setThread(undefined)}
          />
        )
      }
    >
      <Header
        title={name}
        subtitle={subtitle}
        left={mail && people.length > 1 && avatar(sizes.avatar.list)}
        titleHint="About this chat"
        onTitle={teams.length > 0 ? () => openPage("about") : undefined}
        foot={mail?.mail && mailLine(mail.mail)}
        onBack={props.onBack}
      >
        {canCall && <IconButton label="Call" icon={Phone} onPress={() => setSheet("call")} />}
        <IconButton label="Chat options" icon={mail ? Dots : More} onPress={() => setSheet("more")} />
      </Header>
      <OfflineBar networks={nets} />
      <LiveBar />
      <FilterBar only={shownPlaces} onClear={() => setOnly([])} />
      <Problem text={error || flagError || older.error} />
      <TimerBar {...timers} to={"The group"} onOpen={openTimers} />
      {data && <PinnedBar messages={data.pinned} onOpen={showMessage} />}
      <View style={{ flex: 1 }}>
        {data && (
          <MessageList
            // The first answer of the hub can have new messages, so the list starts again.
            key={String(old)}
            messages={data.messages}
            scheduled={data.scheduled}
            hasMore={data.hasMore}
            onMore={more}
            older={older}
            outbox={outbox}
            onStop={(undo) => setPut({ undo })}
            writers={
              <TypingBubble
                chats={[teamId, ...teams.map((x) => x.id)]}
                members={teams.flatMap((x) => x.members)}
              />
            }
            networks={props.networks}
            placeOf={places.length > 1 ? placeOf : undefined}
            mail={mail}
            onChat={props.onChat}
            onName={(who) => openNamed(chatOfName(teams, who, { case: "teamId", value: teamId }))}
            showSender
            jump={jump}
            onSeen={filterKey === "" ? reading.seen : undefined}
            newFrom={newFrom}
            onUnread={markUnread}
            selection={selection}
            onSelect={select.start}
            threads={hasThread}
            canReact={(m) => some(m.teamId, (n) => n.canReact)}
            emojiTo={(m) => {
              const x = teams.find((team) => team.id === m.teamId);
              return {
                networks: (x?.members ?? []).map((member) => member.network),
                people: targets.find((target) => target.id === m.teamId)?.people,
              };
            }}
            onEmoji={(m, body, clientId) =>
              api.sendTeamMessage({ teamId: m.teamId, body, replyTo: m.id, clientId })
            }
            onReply={reply}
            onForward={(m) => setForward([m])}
            onKept={setKept}
            onThread={setThread}
            onUndo={(message) => setPut({ undo: { message, target: message.teamId } })}
            onShareLive={(m) => setPut({ live: m.teamId })}
          />
        )}
      </View>
      {selection && (
        <SelectionBar count={chosen.length} onForward={() => setForward(chosen)} onClose={select.stop} />
      )}
      {teams.length > 0 && targets.length === 0 ? (
        <T muted style={{ textAlign: "center", padding: 20 }}>
          You are not in this team now. The messages stay here.
        </T>
      ) : (
        <Composer
          hidden={Boolean(selection)}
          onTyping={(id) => tellTyping({ teamId: id })}
          draftKey={teamId}
          besideThread={Boolean(thread)}
          to={teams.some((x) => x.mode === TeamMode.RELAY) ? "the team" : "the group"}
          targets={targets.map((x) => ({
            ...x,
            timer: timerOf(
              { ...timers, timers: timers.timers.filter((y) => y.teamId === x.id) },
              x.network,
              "the group",
            ),
          }))}
          onTimer={timers.timers.length > 0 ? openTimers : undefined}
          defaultTarget={data?.defaultTeamId}
          filterKey={filterKey}
          put={put}
          messages={data?.messages}
          onSend={({ target, subject: _s, files, ...m }) => {
            const place = places.find((x) => x.id === target);
            return sendOrWait({
              key: teamId,
              chat: teamId,
              to: "",
              target,
              files,
              network: place?.network ?? "",
              way: place?.people ? `to ${place.people} people` : `by ${label(place?.network ?? "")}`,
              team: { teamId: target, ...m },
            });
          }}
          onDraft={
            canDraft
              ? async (target, draft) =>
                  (await api.draftReply({ target: { case: "teamId", value: target }, ...draft })).body
              : undefined
          }
        />
      )}
      {sheets}
    </WithThread>
  );
}
