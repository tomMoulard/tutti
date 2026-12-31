import { type ComponentProps, type ReactNode, useEffect, useRef, useState } from "react";
import { ScrollView, useWindowDimensions, View } from "react-native";
import { AnalyzeSheet } from "./Analyze";
import { useWorkflows } from "./Approval";
import { paneWidth, usePaneOpen } from "./AttachSheet";
import { useActions } from "./actions";
import { api, changesPerson, useAction, useLive, useWriter } from "./api";
import { CallSheet, TeamCallSheet } from "./CallSheet";
import { aiRows, ChatOptionsSheet } from "./ChatOptions";
import { Composer, type Put } from "./Composer";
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
import { More, Phone, Tag } from "./icons";
import { ChatLook } from "./look";
import { MergeSheet } from "./Merge";
import { MessageList, maxMessages } from "./Messages";
import { useDrafts } from "./Models";
import { mailLine, PeopleAvatar, peopleTitle } from "./mail";
import { choicesOf } from "./mentions";
import { PersonPage } from "./PersonPage";
import { PinnedBar } from "./Pinned";
import { chatKey, toggleFlag } from "./prefs";
import { useReadUpTo } from "./read";
import { PresenceLine } from "./Safety";
import { SelectionBar, useSelection } from "./Selection";
import { Elsewhere } from "./Spaces";
import { TeamPage } from "./TeamPage";
import { ThreadPanel } from "./Threads";
import { TimerBar, TimerSheet, timerOf } from "./Timers";
import { noTopic, noTopicName, plural, topicFilter, topicsOf } from "./Topics";
import {
  accountName,
  offered,
  readTarget,
  targetId,
  targetOf,
  targetsOf,
  wayOfPlaces,
  whoThere,
} from "./targets";
import { useTheme } from "./theme";
import { Chip, ErrorText, Header, IconButton, ListRow, Net, Row, T } from "./ui";
import { WorkflowsPage } from "./Workflows";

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

/** The filters scroll to the side, so that the header keeps its height. */
function Filters(props: { children: ReactNode }) {
  const t = useTheme();
  return (
    <ScrollView
      horizontal
      showsHorizontalScrollIndicator={false}
      style={{ flexGrow: 0, flexShrink: 0, borderBottomWidth: 1, borderColor: t.line }}
      contentContainerStyle={{ paddingHorizontal: 20, paddingVertical: 8 }}
    >
      <View role="group" aria-label="Show" style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
        {props.children}
      </View>
    </ScrollView>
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

/** What the composer gets when the chat opens. */
function putOf({ files, target, text, reply }: Focus = {}): Put | undefined {
  if (!files && !target && !text) return undefined;
  return { files, target, text, reply: reply && target ? { to: reply, target } : undefined };
}

/** The thread is beside the chat, or in its place on a small screen. */
function WithThread(props: { panel?: ReactNode; children: ReactNode }) {
  const t = useTheme();
  const both = useWindowDimensions().width >= 1220;
  const pane = usePaneOpen();
  // The panel of the files covers the thread beside the chat, or it takes a part of the page.
  if (!props.panel || !both) {
    return (
      <View
        key={props.panel ? "thread" : "alone"}
        style={{ flex: 1, minWidth: 0, marginRight: pane ? paneWidth : 0 }}
      >
        {props.panel ?? props.children}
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

/** The person who writes now. The place stays free, so the messages do not move. */
function WriterLine(props: { ids: string[]; name?: string }) {
  // Only this line follows the signals, so a signal does not draw all the messages again.
  const w = useWriter(props.ids);
  return (
    <View
      aria-live="polite"
      style={{ height: 22, flexDirection: "row", alignItems: "center", gap: 7, paddingHorizontal: 20 }}
    >
      {w && (
        <>
          <Net network={w.network} size={18} />
          <T size={13} muted>
            {props.name || w.name} is typing
          </T>
        </>
      )}
    </View>
  );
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
) {
  const { run, error, busy } = useAction();
  const load = () => void run(() => api.loadOlderMessages(chat)).then((ok) => ok && onDone());
  return { has: has ?? false, busy, error, load };
}

/** Changes the font and the background for one chat. */
export function PersonChat(props: ComponentProps<typeof PersonView>) {
  return (
    <ChatLook options={props.chat?.options}>
      <PersonView {...props} />
    </ChatLook>
  );
}

export function TeamChat(props: ComponentProps<typeof TeamView>) {
  return (
    <ChatLook options={props.chat?.options}>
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
  const [page, setPage] = useState<"person" | "workflows">();
  const [timing, setTiming] = useState(false);
  const filterKey = `${networks.join()}/${topicId}`;
  const { data, error, old, reload } = useLive(
    `${personId}/${filterKey}`,
    // The sheet of the calls shows the network of the last call.
    [ChangeKind.CHAT, ChangeKind.DIRECTORY, ChangeKind.CALL],
    (hub) => hub.getPersonChat({ personId, networks, ...topicFilter(topicId), limit }),
    changesPerson(personId),
  );
  useLimit(limit, reload);
  const { run, error: callError } = useAction();
  const canDraft = useDrafts();
  const waiting = useWorkflows().data?.waiting.find((r) => r.target.value === personId);
  const more = (far?: boolean) => setLimit(moreLimit(limit, far));
  const older = useOlder(data?.hasOlder, { personId, networks }, more);
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  const mine = props.networks.filter((n) => data?.person?.identities.some((i) => i.network === n.id));
  // The filter buttons stay on the screen while a filter loads.
  const [known, setKnown] = useState({ networks: mine, person: data?.person, topics: data?.topics ?? [] });
  if (data && data.person !== known.person)
    setKnown({ networks: mine, person: data.person, topics: data.topics });
  const topics = topicsOf(props.topics, known.topics);
  const [put, setPut] = useState(() => putOf(props.focus));
  // A merge can delete the topic of the filter. The page of the person needs the chat until it closes.
  const lost = data && !old && !topicsOf(props.topics, data.topics).some((x) => x.id === topicId);
  if (lost && !page && topicId && topicId !== noTopic) setTopicId("");
  useWorkflowDraft(data && { case: "personId", value: personId }, (text, id) =>
    setPut({ text, target: targetId(network(id), data?.defaultAccounts[id]) }),
  );
  const [forward, setForward] = useState<Message[]>();
  const [jump, setJump] = useState(() =>
    props.focus?.messageId ? { id: props.focus.messageId } : undefined,
  );
  const [newFrom, setNewFrom] = useState<string>();
  const [thread, setThread] = useState(props.focus?.threadId);
  const [threadPut, setThreadPut] = useState<Put>();
  const network = (id: string) => props.networks.find((n) => n.id === id);
  /** A bank can send an SMS with a name in place of a number, and it reads no answer. */
  const addresses = known.person?.identities ?? [];
  const answers = (id: string) => addresses.some((i) => i.network === id && !i.noReply);
  const silent = addresses.length > 0 && addresses.every((i) => i.noReply);
  const reading = useReadUpTo({ case: "personId", value: personId });
  const { selection, chosen, ...select } = useSelection(data?.messages);
  const markUnread = (m: Message) => {
    reading.stop();
    setNewFrom(m.id);
    void run(() => api.markUnread({ messageId: m.id })).then((ok) => ok && props.onBack?.());
  };
  const reply = (m: Message, text?: string) => {
    if (!answers(m.network)) return;
    if (network(m.network)?.hasThreads) {
      setThread(m.threadId || m.id);
      setThreadPut({ text });
    } else setPut({ reply: { to: m, target: targetOf(props.networks, m) }, text });
  };
  const clear = () => {
    setNetworks([]);
    setTopicId("");
  };
  const openPage = (to: typeof page) => {
    setSheet(undefined);
    setPage(to);
  };
  useActions([
    ...(data && data.callOptions.length > 0 ? [{ id: "call", run: () => setSheet("call") }] : []),
    { id: "more", run: () => setSheet("more") },
    ...(data && data.timers.length > 0 ? [{ id: "timers", run: () => setTiming(true) }] : []),
    { id: "person", run: () => openPage("person") },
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
    ...flagActions(props.chat, run),
  ]);
  const name = props.chat?.title ?? known.person?.name ?? "";
  // A short name reads better in a sentence.
  const timers = { timers: data?.timers ?? [], networks: props.networks, chat: props.chat };
  const firstName = name.split(" ")[0] || name;
  const openTimers = () => {
    setSheet(undefined);
    setTiming(true);
  };
  const address = (network: string) => {
    const all = known.person?.identities.filter((i) => i.network === network) ?? [];
    return all.length > 1 ? "The address with the latest message" : whoThere(all[0]);
  };

  if (page === "person" && data) {
    return (
      <PersonPage
        chat={data}
        networks={props.networks}
        topics={topics}
        onReply={(m, text) => {
          setPage(undefined);
          reply(m, text);
        }}
        onTopic={(id) => {
          setPage(undefined);
          setNetworks([]);
          setTopicId(id);
        }}
        onBack={() => setPage(undefined)}
      />
    );
  }
  if (page === "workflows") {
    return <WorkflowsPage only={`personId/${personId}`} onBack={() => setPage(undefined)} />;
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
        onBack={props.onBack}
        onTitle={() => openPage("person")}
        below={
          <Row gap={4} wrap={false}>
            {known.networks.map((n) => (
              <Net key={n.id} network={n.id} />
            ))}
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
        <IconButton label="More" icon={More} onPress={() => setSheet("more")} />
      </Header>
      {(known.networks.length > 1 || topics.length > 0 || topicId === noTopic) && (
        <Filters>
          {known.networks.length > 1 &&
            known.networks.map((n) => (
              <Chip
                key={n.id}
                label={n.label}
                hint={`Show only ${n.label}`}
                network={n.id}
                selected={networks.includes(n.id)}
                onPress={() => setNetworks(toggle(networks, n.id))}
              />
            ))}
          {topics.map((x) => (
            <Chip
              key={x.id}
              label={x.name}
              hint={`Show only the topic ${x.name}`}
              icon={Tag}
              selected={topicId === x.id}
              onPress={() => setTopicId(topicId === x.id ? "" : x.id)}
            />
          ))}
          {topicId === noTopic && (
            <Chip
              label={noTopicName}
              hint={`Show only ${noTopicName}`}
              icon={Tag}
              selected
              onPress={() => setTopicId("")}
            />
          )}
        </Filters>
      )}
      {data && <Elsewhere name={name} places={data.elsewhere} />}
      <Problem text={error || callError || older.error} />
      <TimerBar {...timers} to={firstName} onOpen={openTimers} />
      {data && (
        <PinnedBar
          messages={data.pinned}
          // A reply is only in its thread.
          onOpen={(m) =>
            m.threadId && !data.messages.some((x) => x.id === m.id)
              ? setThread(m.threadId)
              : setJump({ id: m.id })
          }
        />
      )}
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
            threads={(m) => Boolean(network(m.network)?.hasThreads)}
            onReply={reply}
            onForward={(m) => setForward([m])}
            onThread={setThread}
            placeOf={(m) => {
              const name = accountName(network(m.network), m.accountId);
              return name && `${m.fromMe ? "from" : "to"} ${name}`;
            }}
            onUndo={(message) => setPut({ undo: { message, target: targetOf(props.networks, message) } })}
            onShareLive={(m) => setPut({ live: targetOf(props.networks, m) })}
            others={(m) =>
              mine.filter((n) => n.id !== m.network && (n.canSendFiles || !m.attachments.length))
            }
          />
        )}
      </View>
      <WriterLine ids={[personId]} name={name} />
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
        to={name}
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
        ).map((x) => ({ ...x, timer: timerOf(timers, x.id, firstName) }))}
        onTimer={openTimers}
        defaultTarget={
          data && targetId(network(data.defaultNetwork), data.defaultAccounts[data.defaultNetwork])
        }
        filterKey={filterKey}
        put={put}
        messages={data?.messages}
        onSend={({ target, receivers: _r, mentions: _m, ...m }) =>
          api.sendMessage({
            personId,
            ...readTarget(target),
            topicId: topicId === noTopic ? "" : topicId,
            ...m,
          })
        }
        onDraft={
          canDraft
            ? async (target, draft) => {
                const { network } = readTarget(target);
                const to = { case: "personId", value: personId } as const;
                return (await api.draftReply({ target: to, network, ...draft })).body;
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
          pages={[
            <ListRow
              key="person"
              opens
              title="Person and topics"
              subtitle={[
                plural(known.networks.length, "network"),
                ...(known.topics.length > 0 ? [plural(known.topics.length, "topic")] : []),
              ].join(", ")}
              onPress={() => openPage("person")}
            />,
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
                onPress={() => openPage("person")}
              />
            ),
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
          to={firstName}
          personId={personId}
          onDone={() => void reload()}
          onClose={() => setTiming(false)}
        />
      )}
      {sheet === "analyze" && (
        <AnalyzeSheet
          scope={[
            ...networks.map(label),
            ...topics.filter((x) => x.id === topicId).map((x) => x.name),
            ...(topicId === noTopic ? [noTopicName] : []),
          ].join(", ")}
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
          networks={props.networks}
          onClose={() => setForward(undefined)}
          onSent={select.stop}
        />
      )}
    </WithThread>
  );
}

function TeamView(props: Common & { teamId: string }) {
  const { teamId } = props;
  const [only, setOnly] = useState<string[]>([]);
  const [limit, setLimit] = useState(() => firstLimit(props.chat));
  const [sheet, setSheet] = useState<"call" | "more" | "analyze">();
  const [workflows, setWorkflows] = useState(false);
  const [members, setMembers] = useState<string>();
  const [timing, setTiming] = useState(false);
  const filterKey = only.join();
  const { data, error, old, reload } = useLive(
    `${teamId}/${filterKey}`,
    [ChangeKind.CHAT, ChangeKind.DIRECTORY],
    (hub) => hub.getTeamChat({ teamId, onlyTeamIds: only, limit }),
  );
  useLimit(limit, reload);
  const [teams, setTeams] = useState(data?.teams ?? []);
  if (data && teams !== data.teams) setTeams(data.teams);
  const [put, setPut] = useState(() => putOf(props.focus));
  useWorkflowDraft(data && { case: "teamId", value: teamId }, (text) => setPut({ text, target: teamId }));
  const [forward, setForward] = useState<Message[]>();
  const [jump, setJump] = useState(() =>
    props.focus?.messageId ? { id: props.focus.messageId } : undefined,
  );
  const [newFrom, setNewFrom] = useState<string>();
  const [thread, setThread] = useState(props.focus?.threadId);
  const [threadPut, setThreadPut] = useState<Put>();
  const canDraft = useDrafts();
  const { run, error: flagError } = useAction();
  const more = (far?: boolean) => setLimit(moreLimit(limit, far));
  const older = useOlder(data?.hasOlder, { teamId }, more);
  const reading = useReadUpTo({ case: "teamId", value: teamId });
  const { selection, chosen, ...select } = useSelection(data?.messages);
  const markUnread = (m: Message) => {
    reading.stop();
    setNewFrom(m.id);
    void run(() => api.markUnread({ messageId: m.id })).then((ok) => ok && props.onBack?.());
  };
  const openWorkflows = () => {
    setSheet(undefined);
    setWorkflows(true);
  };
  // An email has no call.
  const canCall = teams.some((x) => !x.mail);
  const openMembers = () => {
    setSheet(undefined);
    setMembers(teams[0]?.id);
  };
  useActions([
    ...(canCall ? [{ id: "call", run: () => setSheet("call") }] : []),
    { id: "more", run: () => setSheet("more") },
    ...(teams[0] ? [{ id: "person", run: () => openMembers() }] : []),
    ...(data && data.timers.length > 0 ? [{ id: "timers", run: () => setTiming(true) }] : []),
    { id: "analyze", run: () => setSheet("analyze") },
    { id: "workflows", run: openWorkflows },
    ...(only.length > 0 ? [{ id: "clear-filters", run: () => setOnly([]) }] : []),
    ...flagActions(props.chat, run),
  ]);
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  // A relay team can do what one of its networks can do.
  const some = (id: string, can: (n: Network) => boolean) => {
    const members: Team["members"] = teams.find((x) => x.id === id)?.members ?? [];
    return props.networks.some((n) => can(n) && members.some((m) => m.network === n.id));
  };
  const reply = (m: Message, text?: string) => {
    if (some(m.teamId, (n) => n.hasThreads)) {
      setThread(m.threadId || m.id);
      setThreadPut({ text });
    } else setPut({ reply: { to: m, target: m.teamId }, text });
  };
  const placeName = (x: Team) =>
    `${x.mode === TeamMode.RELAY ? "All networks" : label(x.members[0]?.network ?? "")}: ${x.name}`;
  const places = teams.map((x) => {
    const relay = x.mode === TeamMode.RELAY;
    const network = relay ? "" : (x.members[0]?.network ?? "");
    return {
      id: x.id,
      network,
      name: x.name,
      label: placeName(x),
      detail: relay ? "Everyone, each on their own network" : `The group ${x.name}`,
      people: relay ? x.members.length : undefined,
      files: some(x.id, (n) => n.canSendFiles),
      ...wayOfPlaces(
        props.networks.filter((n) => x.members.some((m) => m.network === n.id)),
        relay,
      ),
      signature: props.networks.find((n) => n.id === network)?.signature,
      mail: x.mail && x,
      names: choicesOf(x, props.networks),
    };
  });
  // No message can go to a team that the user left.
  const targets = places.filter((x) => !teams.find((team) => team.id === x.id)?.left);
  const names = [...new Set(teams.flatMap((x) => x.members.map((m) => m.name)))].join(", ");
  const placeOf = (m: Message) =>
    m.network ? label(m.network) : (places.find((x) => x.id === m.teamId)?.label ?? "");
  // An email has the names of its people. The other groups have their own name.
  const mail = teams.length > 0 && teams.every((x) => x.mail) ? teams[0] : undefined;
  const people = mail ? [...new Set(teams.flatMap((x) => x.members.map((m) => m.name)))] : [];
  const peopleIds = people.map(
    (n) => teams.flatMap((x) => x.members).find((m) => m.name === n)?.personId ?? "",
  );
  const name = mail ? peopleTitle(people) : (props.chat?.title ?? data?.title ?? "");
  const timers = { timers: data?.timers ?? [], networks: props.networks, chat: props.chat };
  const openTimers = () => {
    setSheet(undefined);
    setTiming(true);
  };
  const relays = teams.filter((x) => x.mode === TeamMode.RELAY && !x.left);

  if (members)
    return (
      <TeamPage
        teams={teams}
        first={members}
        nameOf={placeName}
        networks={props.networks}
        onChat={props.onChat}
        onBack={() => setMembers(undefined)}
      />
    );
  if (workflows) {
    const only = props.chat ? chatKey(props.chat) : `teamId/${teamId}`;
    return <WorkflowsPage only={only} onBack={() => setWorkflows(false)} />;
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
        subtitle={mail ? props.chat?.subject || mail.name : names}
        left={mail && people.length > 1 && <PeopleAvatar names={people} ids={peopleIds} size={40} />}
        onTitle={teams.length > 0 ? () => openMembers() : undefined}
        foot={mail && mailLine(data?.messages.findLast((m) => m.network !== "" && !m.notice))}
        onBack={props.onBack}
      >
        {canCall && <IconButton label="Call" icon={Phone} onPress={() => setSheet("call")} />}
        <IconButton label="More" icon={More} onPress={() => setSheet("more")} />
      </Header>
      {places.length > 1 && (
        <Filters>
          {places.map((x) => (
            <Chip
              key={x.id}
              label={x.label}
              hint={`Show only ${x.label}`}
              network={x.network || undefined}
              selected={only.includes(x.id)}
              onPress={() => setOnly(toggle(only, x.id))}
            />
          ))}
        </Filters>
      )}
      <Problem text={error || flagError || older.error} />
      <TimerBar {...timers} to={"The group"} onOpen={openTimers} />
      {data && (
        <PinnedBar
          messages={data.pinned}
          // A reply is only in its thread.
          onOpen={(m) =>
            m.threadId && !data.messages.some((x) => x.id === m.id)
              ? setThread(m.threadId)
              : setJump({ id: m.id })
          }
        />
      )}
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
            networks={props.networks}
            placeOf={places.length > 1 ? placeOf : undefined}
            mail={mail}
            onChat={props.onChat}
            showSender
            jump={jump}
            onSeen={filterKey === "" ? reading.seen : undefined}
            newFrom={newFrom}
            onUnread={markUnread}
            selection={selection}
            onSelect={select.start}
            threads={(m) => some(m.teamId, (n) => n.hasThreads)}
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
            onThread={setThread}
            onUndo={(message) => setPut({ undo: { message, target: message.teamId } })}
            onShareLive={(m) => setPut({ live: m.teamId })}
          />
        )}
      </View>
      <WriterLine ids={[teamId, ...teams.map((x) => x.id)]} />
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
          to="the team"
          targets={targets.map((x) => ({
            ...x,
            timer: timerOf(
              { ...timers, timers: timers.timers.filter((y) => y.teamId === x.id) },
              x.network,
              "the group",
            ),
          }))}
          onTimer={openTimers}
          defaultTarget={data?.defaultTeamId}
          filterKey={filterKey}
          put={put}
          messages={data?.messages}
          onSend={({ target, ...m }) => api.sendTeamMessage({ teamId: target, ...m })}
          onDraft={
            canDraft
              ? async (target, draft) =>
                  (await api.draftReply({ target: { case: "teamId", value: target }, ...draft })).body
              : undefined
          }
        />
      )}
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
          pages={[
            teams.length > 0 && (
              <ListRow
                key="members"
                opens
                title={mail ? "People in this email" : "Team and members"}
                onPress={() => openMembers()}
              />
            ),
            timers.timers.length > 0 && (
              <ListRow key="timers" opens title="Messages that delete themselves" onPress={openTimers} />
            ),
            ...aiRows(() => setSheet("analyze"), openWorkflows),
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
          scope={places
            .filter((x) => only.includes(x.id))
            .map((x) => x.label)
            .join(", ")}
          ask={(question) =>
            api.analyzeChat({ target: { case: "teamId", value: teamId }, onlyTeamIds: only, question })
          }
          onClose={() => setSheet(undefined)}
        />
      )}
      {forward && (
        <ForwardSheet
          messages={forward}
          networks={props.networks}
          onClose={() => setForward(undefined)}
          onSent={select.stop}
        />
      )}
    </WithThread>
  );
}
