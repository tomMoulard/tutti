import { type ComponentRef, useEffect, useRef, useState } from "react";
import { Pressable, ScrollView, useWindowDimensions, View } from "react-native";
import { Album } from "./Album";
import { api, useAction, useLive } from "./api";
import { useBack } from "./back";
import { Composer, type Put, type Target } from "./Composer";
import { ForwardSheet } from "./Forward";
import {
  ChangeKind,
  type GetThreadResponse,
  type Message,
  type Network,
  TeamMode,
} from "./gen/tutti/v1/tutti_pb";
import { Check, Close, Next } from "./icons";
import { Separator } from "./kit";
import { Bubble } from "./Messages";
import { names } from "./mail";
import { choicesOf } from "./mentions";
import { placeWords } from "./place";
import { usePrefs } from "./prefs";
import { useMarkRead } from "./read";
import { accountName, wayOfPlaces } from "./targets";
import { useTheme } from "./theme";
import { Avatar, Badge, ErrorText, Header, IconButton, Net, Page, type Press, Select, T } from "./ui";

const kinds = [ChangeKind.CHAT, ChangeKind.DIRECTORY];

const empty = {
  all: "No message has a reply yet.",
  mine: "The threads where you write show here.",
  unread: "You read all the replies to you.",
};

const firstLine = (m: Message) => (placeWords(m) ?? m.body).trim().split("\n")[0] ?? "";
const replies = (n: number) => (n === 1 ? "1 reply" : `${n} replies`);

/** For example "Noor, Theo and you". */
function people(messages: Message[]): string {
  const others = [...new Set(messages.filter((m) => !m.fromMe).map((m) => m.senderName))];
  return names(messages.some((m) => m.fromMe) ? [...others, "you"] : others);
}

/** The messages of a thread. A click on "more" shows the hidden ones. */
function ThreadMessages(props: {
  thread: GetThreadResponse;
  networks: Network[];
  onMore?: () => void;
  onUnread?: (m: Message) => void;
}) {
  const t = useTheme();
  const { messages } = props.thread;
  const [forward, setForward] = useState<Message[]>();
  const total = messages[0]?.thread?.replies ?? 0;
  const missing = total - (messages.length - 1);
  const team = props.thread.chat.case === "teamId";
  const reacts = (m: Message) =>
    team
      ? props.networks.some((n) => n.canReact)
      : Boolean(props.networks.find((n) => n.id === m.network)?.canReact);
  return (
    <Album messages={messages}>
      <View role="log" aria-label="Thread">
        {messages.map((m, i) => (
          <View key={m.id}>
            <Bubble
              message={m}
              first
              last
              flat={i === 0 && props.onMore !== undefined}
              inThread
              showSender
              networks={props.networks}
              canReact={reacts}
              onForward={(m) => setForward([m])}
              onUnread={props.onUnread}
            />
            {i === 0 && missing > 0 && (
              <View style={{ alignItems: "flex-start", paddingTop: 14, paddingLeft: 21 }}>
                <Pressable
                  role="button"
                  aria-label="Show all the replies"
                  onPress={props.onMore}
                  style={({ pressed, hovered }: Press) => ({
                    flexDirection: "row",
                    alignItems: "center",
                    gap: 6,
                    minHeight: 44,
                    paddingHorizontal: 12,
                    borderRadius: 12,
                    backgroundColor: pressed ? t.pressed : hovered ? t.soft : "transparent",
                  })}
                >
                  <T size={14} weight="medium">
                    {missing} more {missing === 1 ? "reply" : "replies"}
                  </T>
                  <Next size={16} color={t.ink} />
                </Pressable>
              </View>
            )}
            {i === 0 && !props.onMore && missing <= 0 && total > 0 && <Separator text={replies(total)} />}
          </View>
        ))}
      </View>
      {forward && (
        <ForwardSheet messages={forward} networks={props.networks} onClose={() => setForward(undefined)} />
      )}
    </Album>
  );
}

function ThreadComposer(props: {
  thread: GetThreadResponse;
  networks: Network[];
  put?: Put;
  inCard?: boolean;
}) {
  const { thread } = props;
  const { repliesInChat } = usePrefs();
  const root = thread.messages[0];
  const teamId = root?.teamId ?? "";
  const { data: teams } = useLive(`thread-team/${teamId}`, [ChangeKind.DIRECTORY], async (hub) =>
    teamId ? (await hub.getTeamChat({ teamId, limit: 1 })).teams : undefined,
  );
  const team = teams?.find((x) => x.id === teamId);
  // Teams with the same people are one chat, and the list of the chats names
  // it with its first team. The draft needs this name to know a hidden chat.
  const chat = teamId ? (teams?.[0]?.id ?? thread.chat.value) : thread.chat.value;
  if (!root) return null;
  const relay = team?.mode === TeamMode.RELAY;
  // A network without threads shows the first words of the message above the reply.
  const quoted = (team?.members ?? [])
    .filter((m) => !props.networks.find((n) => n.id === m.network)?.hasThreads)
    .map((m) => m.name);
  const id = team ? (team.members[0]?.network ?? "") : root.network;
  const network = props.networks.find((n) => n.id === id);
  const target: Target = relay
    ? {
        id: teamId,
        label: "All networks",
        network: "",
        detail:
          quoted.length > 0 ? `${names(quoted)} ${quoted.length === 1 ? "gets" : "get"} it with a quote` : "",
        people: team.members.length,
        files: true,
        ...wayOfPlaces(
          props.networks.filter((n) => team.members.some((m) => m.network === n.id)),
          true,
        ),
        names: choicesOf(team, props.networks),
      }
    : {
        id: teamId || id,
        label: network?.label ?? id,
        network: id,
        detail: `To ${thread.title}`,
        from: accountName(network, root.accountId),
        files: network?.canSendFiles,
        ...wayOfPlaces(network ? [network] : []),
        signature: network?.signature,
        mail: team?.mail && team,
        names: choicesOf(team, props.networks),
      };
  // An email answers the last mail of the other person. Slack needs the first
  // message of the thread.
  const last = thread.messages.findLast((m) => !m.fromMe);
  const replyTo = root.network === "email" ? (last ?? root).id : root.id;
  // A mail always shows in the chat, because a chat of mails has nothing else.
  const alsoIn = repliesInChat || id === "email" ? undefined : thread.title;
  return (
    <Composer
      inCard={props.inCard}
      draftKey={`thread/${root.id}`}
      to={thread.title}
      targets={[target]}
      defaultTarget={!teamId || team ? target.id : undefined}
      filterKey=""
      put={props.put}
      thread={{ alsoIn, chat }}
      sender={last?.senderAddress}
      onSend={({ target: to, receivers, mentions, ...m }) =>
        teamId
          ? api.sendTeamMessage({ ...m, receivers, mentions, teamId: to, replyTo })
          : api.sendMessage({ ...m, personId: thread.chat.value ?? "", network: to, replyTo })
      }
    />
  );
}

/** One thread, beside its chat. */
export function ThreadPanel(props: {
  messageId: string;
  networks: Network[];
  /** What a new object puts in the message field. */
  put?: Put;
  onClose: () => void;
}) {
  const { data, error } = useLive(`thread/${props.messageId}`, kinds, (hub) =>
    hub.getThread({ messageId: props.messageId }),
  );
  const root = data?.messages[0];
  const { run, error: unreadError } = useAction();
  const stopReading = useMarkRead({ case: "threadId", value: root?.id ?? "" }, data?.messages);
  const count = (data?.messages.length ?? 1) - 1;
  useBack(props.onClose);
  const side = useWindowDimensions().width < 600 ? 16 : 28;
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  // The newest reply stays in view, until the user scrolls up.
  const atEnd = useRef(true);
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
        start={side}
        title={root ? (root.fromMe ? "Replies to you" : `Replies to ${root.senderName}`) : "Thread"}
        subtitle={root && (firstLine(root) || `${replies(count)}. ${people(data?.messages ?? [])}.`)}
      >
        <IconButton label="Close the thread" icon={Close} onPress={props.onClose} />
      </Header>
      <ScrollView
        ref={scroll}
        style={{ flex: 1 }}
        // Each move counts. A larger number loses a move that comes just after another one,
        // and the next reply then takes the user away from the place that they read.
        scrollEventThrottle={1}
        onScroll={({ nativeEvent: e }) => {
          atEnd.current = e.contentSize.height - e.contentOffset.y - e.layoutMeasurement.height < 40;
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
            onUnread={(m) => {
              stopReading();
              void run(() => api.markUnread({ messageId: m.id })).then((ok) => ok && props.onClose());
            }}
          />
        )}
      </ScrollView>
      {data && <ThreadComposer thread={data} networks={props.networks} put={props.put} />}
    </View>
  );
}

/** The threads of all the chats, or only those where the user takes part. */
export function ThreadsPage(props: {
  networks: Network[];
  onThread: (id: string) => void;
  onBack?: () => void;
}) {
  const phone = useWindowDimensions().width < 600;
  const [show, setShow] = useState<keyof typeof empty>("all");
  const { data, error } = useLive(`threads/${show}`, kinds, (hub) =>
    hub.listThreads({ onlyUnread: show === "unread", onlyMine: show === "mine" }),
  );
  const { run, error: readError } = useAction();
  const threads = data?.threads ?? [];
  const unread = threads.reduce((sum, x) => sum + (x.messages[0]?.thread?.unread ?? 0), 0);
  const markAll = () =>
    void run(() =>
      Promise.all(
        threads
          .filter((x) => x.messages[0]?.thread?.unread)
          .map((x) =>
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
        title="Threads"
        subtitle={unread === 0 ? "No new replies" : unread === 1 ? "1 new reply" : `${unread} new replies`}
        onBack={props.onBack}
      >
        <Select
          look="quiet"
          label="Threads to show"
          value={show}
          onChange={setShow}
          options={[
            { label: "Everything", value: "all" },
            { label: "Yours", value: "mine" },
            { label: "Unread", value: "unread" },
          ]}
        />
        <IconButton label="Mark all as read" icon={Check} disabled={unread === 0} onPress={markAll} />
      </Header>
      <Page max={760}>
        <View style={{ width: "100%", gap: phone ? 26 : 30 }}>
          <ErrorText text={error ?? readError} />
          {data && threads.length === 0 && (
            <T muted style={{ textAlign: "center", padding: 24 }}>
              {empty[show]}
            </T>
          )}
          {threads.map((x, i) => (
            <ThreadCard
              // The newest thread is ready for an answer.
              ready={i === 0}
              key={x.messages[0]?.id}
              thread={x}
              networks={props.networks}
              onOpen={() => props.onThread(x.messages[0]?.id ?? "")}
            />
          ))}
        </View>
      </Page>
    </View>
  );
}

function ThreadCard(props: {
  thread: GetThreadResponse;
  networks: Network[];
  ready: boolean;
  onOpen: () => void;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const { thread } = props;
  // It stays open when a different thread becomes the newest one.
  const [writes, setWrites] = useState(props.ready);
  const root = thread.messages[0];
  const network = props.networks.find((n) => n.id === root?.network);
  return (
    <View role="region" aria-label={`Thread in ${thread.title}`} style={{ gap: 10 }}>
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: 12,
          paddingHorizontal: 4,
          paddingVertical: 2,
        }}
      >
        <Avatar name={thread.title} of={thread.chat} group={thread.chat.case === "teamId"} size={40} />
        <View style={{ flex: 1, minWidth: 0 }}>
          <T bold lines={1}>
            {thread.title}
          </T>
          <T size={13} muted lines={1}>
            {people(thread.messages)}
          </T>
        </View>
        <Badge value={root?.thread?.unread ?? 0} />
      </View>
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
        {/* The name of the first sender has a little more space above it. */}
        <View style={{ marginTop: 8 }}>
          <ThreadMessages thread={thread} networks={props.networks} onMore={props.onOpen} />
        </View>
        {writes ? (
          <ThreadComposer inCard thread={thread} networks={props.networks} />
        ) : (
          <Pressable
            role="button"
            aria-label={`Reply in the thread of ${thread.title}`}
            onPress={() => setWrites(true)}
            style={({ hovered }: Press) => ({
              flexDirection: "row",
              alignItems: "center",
              gap: 10,
              minHeight: 46,
              paddingHorizontal: 12,
              borderRadius: 14,
              borderWidth: 1,
              borderColor: t.edge,
              backgroundColor: hovered ? t.soft : t.surface,
            })}
          >
            {network && <Net network={network.id} />}
            <T muted>
              Reply{network ? ` by ${network.id === "email" ? "email" : network.label}` : " in this thread"}
            </T>
          </Pressable>
        )}
      </View>
    </View>
  );
}
