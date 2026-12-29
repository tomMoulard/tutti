import { useState } from "react";
import { Pressable, ScrollView, View } from "react-native";
import { api, useAction, useLive } from "./api";
import { useBack } from "./back";
import { Composer, type Target } from "./Composer";
import { ForwardSheet } from "./Forward";
import {
  ChangeKind,
  type GetThreadResponse,
  type Message,
  type Network,
  TeamMode,
} from "./gen/tutti/v1/tutti_pb";
import { Check, Close } from "./icons";
import { Bubble, Separator } from "./Messages";
import { usePrefs } from "./prefs";
import { useMarkRead } from "./read";
import { useTheme } from "./theme";
import { day } from "./time";
import { Avatar, Badge, ErrorText, Header, IconButton, Net, Page, type Press, Segments, T } from "./ui";

const kinds = [ChangeKind.CHAT, ChangeKind.DIRECTORY];

const empty = {
  all: "No message has a reply yet.",
  mine: "The threads where you write show here.",
  unread: "You read all the replies to you.",
};

const replies = (n: number) => (n === 1 ? "1 reply" : `${n} replies`);

/** For example "Noor, Theo and you". */
function people(messages: Message[]): string {
  const others = [...new Set(messages.filter((m) => !m.fromMe).map((m) => m.senderName))];
  const all = messages.some((m) => m.fromMe) ? [...others, "you"] : others;
  return all.length > 1 ? `${all.slice(0, -1).join(", ")} and ${all.at(-1)}` : (all[0] ?? "");
}

/** The messages of a thread. A click on "more" shows the hidden ones. */
function ThreadMessages(props: {
  thread: GetThreadResponse;
  networks: Network[];
  onMore?: () => void;
  onUnread?: (m: Message) => void;
}) {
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
    <>
      <View role="log" aria-label="Thread">
        {messages.map((m, i) => (
          <View key={m.id}>
            {day(messages[i - 1]?.sentAt) !== day(m.sentAt) && <Separator text={day(m.sentAt)} />}
            <Bubble
              message={m}
              first
              last
              inThread
              showSender
              networks={props.networks}
              canReact={reacts}
              onForward={(m) => setForward([m])}
              onUnread={props.onUnread}
            />
            {i === 0 && missing > 0 && (
              <View style={{ alignItems: "flex-start", paddingTop: 10, paddingLeft: 32 }}>
                <Pressable role="button" aria-label="Show all the replies" onPress={props.onMore}>
                  <T size={14} weight="medium">
                    {missing} more {missing === 1 ? "reply" : "replies"}
                  </T>
                </Pressable>
              </View>
            )}
            {i === 0 && missing <= 0 && total > 0 && <Separator text={replies(total)} />}
          </View>
        ))}
      </View>
      {forward && (
        <ForwardSheet messages={forward} networks={props.networks} onClose={() => setForward(undefined)} />
      )}
    </>
  );
}

function ThreadComposer(props: { thread: GetThreadResponse; networks: Network[] }) {
  const { thread } = props;
  const { repliesInChat } = usePrefs();
  const root = thread.messages[0];
  const teamId = root?.teamId ?? "";
  const { data: team } = useLive(`thread-team/${teamId}`, [ChangeKind.DIRECTORY], async () =>
    teamId ? (await api.getTeamChat({ teamId, limit: 1 })).teams.find((x) => x.id === teamId) : undefined,
  );
  if (!root) return null;
  const relay = team?.mode === TeamMode.RELAY;
  const id = team ? (team.members[0]?.network ?? "") : root.network;
  const network = props.networks.find((n) => n.id === id);
  const target: Target = relay
    ? {
        id: teamId,
        label: "All networks",
        network: "",
        detail: "Everyone, each on their own network",
        people: team.members.length,
        files: true,
      }
    : {
        id: teamId || id,
        label: network?.label ?? id,
        network: id,
        detail: `To ${thread.title}`,
        files: network?.canSendFiles,
      };
  // An email answers the last mail of the other person. Slack needs the first
  // message of the thread.
  const last = thread.messages.findLast((m) => !m.fromMe);
  const replyTo = root.network === "email" ? (last ?? root).id : root.id;
  // A mail always shows in the chat, because a chat of mails has nothing else.
  const alsoIn = repliesInChat || id === "email" ? undefined : thread.title;
  return (
    <Composer
      draftKey={`thread/${root.id}`}
      to={thread.title}
      targets={[target]}
      defaultTarget={!teamId || team ? target.id : undefined}
      filterKey=""
      thread={{ alsoIn }}
      onSend={({ target: to, ...m }) =>
        teamId
          ? api.sendTeamMessage({ ...m, teamId: to, replyTo })
          : api.sendMessage({ ...m, personId: thread.chat.value ?? "", network: to, replyTo })
      }
    />
  );
}

/** One thread, beside its chat. */
export function ThreadPanel(props: { messageId: string; networks: Network[]; onClose: () => void }) {
  const { data, error } = useLive(`thread/${props.messageId}`, kinds, () =>
    api.getThread({ messageId: props.messageId }),
  );
  const root = data?.messages[0];
  const { run, error: unreadError } = useAction();
  const stopReading = useMarkRead({ case: "threadId", value: root?.id ?? "" }, data?.messages);
  const count = (data?.messages.length ?? 1) - 1;
  useBack(props.onClose);
  return (
    <View role="region" aria-label="Thread" style={{ flex: 1, minWidth: 0 }}>
      <Header
        title={root ? (root.fromMe ? "Replies to you" : `Replies to ${root.senderName}`) : "Thread"}
        subtitle={data && `${replies(count)}. ${people(data.messages)}.`}
      >
        <IconButton label="Close the thread" icon={Close} onPress={props.onClose} />
      </Header>
      <ScrollView style={{ flex: 1 }} contentContainerStyle={{ padding: 20 }}>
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
      {data && <ThreadComposer thread={data} networks={props.networks} />}
    </View>
  );
}

/** The threads of all the chats, or only those where the user takes part. */
export function ThreadsPage(props: {
  networks: Network[];
  onThread: (id: string) => void;
  onBack?: () => void;
}) {
  const [show, setShow] = useState<keyof typeof empty>("all");
  const { data, error } = useLive(`threads/${show}`, kinds, () =>
    api.listThreads({ onlyUnread: show === "unread", onlyMine: show === "mine" }),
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
        <Segments
          value={show}
          onChange={setShow}
          options={[
            { label: "All", value: "all" },
            { label: "Yours", value: "mine" },
            { label: "Unread", value: "unread" },
          ]}
        />
        <IconButton label="Mark all as read" icon={Check} disabled={unread === 0} onPress={markAll} />
      </Header>
      <Page max={760}>
        <View style={{ width: "100%", gap: 28 }}>
          <ErrorText text={error ?? readError} />
          {data && threads.length === 0 && (
            <T muted style={{ textAlign: "center", padding: 24 }}>
              {empty[show]}
            </T>
          )}
          {threads.map((x) => (
            <ThreadCard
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

function ThreadCard(props: { thread: GetThreadResponse; networks: Network[]; onOpen: () => void }) {
  const t = useTheme();
  const { thread } = props;
  const [writes, setWrites] = useState(false);
  const root = thread.messages[0];
  const network = props.networks.find((n) => n.id === root?.network);
  return (
    <View role="region" aria-label={`Thread in ${thread.title}`} style={{ gap: 10 }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: 12 }}>
        <Avatar name={thread.title} group={thread.chat.case === "teamId"} size={40} />
        <View style={{ flex: 1, minWidth: 0 }}>
          <T weight="medium" lines={1}>
            {thread.title}
          </T>
          <T size={13} muted lines={1}>
            {people(thread.messages)}
          </T>
        </View>
        <Badge value={root?.thread?.unread ?? 0} />
      </View>
      <View style={{ padding: 16, gap: 14, borderRadius: t.radius, borderWidth: 1, borderColor: t.line }}>
        <ThreadMessages thread={thread} networks={props.networks} onMore={props.onOpen} />
        {writes ? (
          <ThreadComposer thread={thread} networks={props.networks} />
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
            <T muted>Reply{network ? ` by ${network.label}` : ""}</T>
          </Pressable>
        )}
      </View>
    </View>
  );
}
