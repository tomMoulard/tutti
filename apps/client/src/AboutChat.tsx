import { timestampDate } from "@bufbuild/protobuf/wkt";
import { type ReactNode, useContext } from "react";
import { useWindowDimensions, View } from "react-native";
import { type ChatId, changesPerson, idOf, useAction, useLive } from "./api";
import { FilesAndLinks } from "./FilesAndLinks";
import {
  ChangeKind,
  type Chat,
  type GetChatFactsResponse,
  type Message,
  type Network,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import { keepText } from "./Keep";
import { Card, Column, ErrorText, FactRow, Header, ListRow, Page, Section, SwitchRow, T } from "./kit";
import { names } from "./names";
import { PinnedMessages } from "./Pinned";
import { changeChat, PrefsContext } from "./prefs";
import { sectionName, useSections } from "./Sections";
import { hasRollChoice, savesPhotos } from "./saving";
import { plural } from "./Topics";
import { onDate } from "./time";
import { isVip, VipCard } from "./Vip";

export type Fact = { name: string; value: string };

type Common = {
  id: ChatId;
  /** The row of the list. A merge can take it away. */
  chat?: Chat;
  networks: Network[];
};

/** Where the user goes from the page about a chat. */
export type Ways = {
  /** Answers a message in the chat, with a text for the message field. */
  onReply: (m: Message, text?: string) => void;
  /** Shows a message in the chat. */
  onMessage: (m: Message) => void;
  onSearch: () => void;
  onThreads: () => void;
  onOptions: () => void;
  onBack: () => void;
};

/** The page "About this chat", the same for a person and for a team. */
export function AboutPage(
  props: Common &
    Ways & {
      name: string;
      /** One line below the name. */
      line: string;
      avatar: ReactNode;
      /** What only this kind of chat tells, before the other facts. */
      facts?: Fact[];
      buttons?: ReactNode;
      topics?: ReactNode;
      pinned: Message[];
      /** More rows of "Go to", for the pages that only this kind of chat has. */
      moreWays?: ReactNode;
      children: ReactNode;
    },
) {
  const { id, chat, networks } = props;
  const { run, error } = useAction();
  const phone = useWindowDimensions().width < 600;
  const gap = phone ? 22 : 28;
  const wayOut = <GoTo {...props} />;
  return (
    <View style={{ flex: 1 }}>
      <Header title="About this chat" onBack={props.onBack}>
        {props.buttons}
      </Header>
      <Page max={880} gap={gap}>
        <View style={{ width: "100%", flexDirection: "row", alignItems: "center", gap: 18 }}>
          {props.avatar}
          <View style={{ flex: 1, minWidth: 0 }}>
            <T bold size={phone ? 24 : 26} heading lines={2}>
              {props.name}
            </T>
            <T size={14} muted>
              {props.line}
            </T>
          </View>
        </View>
        <Column gap={gap}>
          <ErrorText text={error} />
          {chat && "personId" in id && (
            <VipCard on={isVip(chat)} onChange={(vip) => void run(() => changeChat(chat, { vip }))} />
          )}
          <Facts id={id} chat={chat} networks={networks} first={props.facts ?? []} />
          {props.children}
          {!phone && wayOut}
        </Column>
        <Column gap={gap}>
          {props.topics}
          <PinnedMessages messages={props.pinned} onOpen={props.onMessage} />
          <View style={{ gap: 10 }}>
            <FilesAndLinks id={id} networks={networks} onReply={props.onReply} onMessage={props.onMessage} />
            {chat && <RollCard chat={chat} networks={networks} run={run} />}
          </View>
          {phone && wayOut}
        </Column>
      </Page>
    </View>
  );
}

function Facts(props: Common & { first: Fact[] }) {
  const { id, chat } = props;
  const settings = useContext(PrefsContext);
  const { sections } = useSections();
  const { data, error } = useLive(
    `facts/${idOf(id)}`,
    [ChangeKind.CHAT, ChangeKind.DIRECTORY],
    (hub) => hub.getChatFacts(id),
    "personId" in id ? changesPerson(id.personId) : undefined,
  );
  const label = (network: string) =>
    network === "email" ? "email" : (props.networks.find((n) => n.id === network)?.label ?? network);
  const facts = data && [
    ...props.first,
    ...countFacts(
      data,
      "personId" in id && data.firstNetwork
        ? `by ${label(data.firstNetwork)}`
        : `from ${data.firstSender || "you"}`,
    ),
    ...spaceFact(data, label),
    ...(chat
      ? [
          { name: "Section", value: sectionName(chat, sections) },
          { name: "Kept", value: `${keptFor(chat, settings, label)}, on your server` },
        ]
      : []),
  ];
  return (
    <Section title="About this chat">
      <ErrorText text={error} />
      {facts && (
        <Card>
          {facts.map((x) => (
            <FactRow key={x.name} {...x} />
          ))}
        </Card>
      )}
    </Section>
  );
}

function countFacts(facts: GetChatFactsResponse, firstBy: string): Fact[] {
  const { firstAt, messages, files, threads } = facts;
  const count = messages.toLocaleString("en-US");
  return [
    ...(firstAt ? [{ name: "First message", value: `${onDate(timestampDate(firstAt))}, ${firstBy}` }] : []),
    { name: "Messages", value: files > 0 ? `${count}, and ${plural(files, "file")}` : count },
    ...(threads > 0 ? [{ name: "Threads", value: String(threads) }] : []),
  ];
}

type OnNetwork = { network: string; value: string };

/** The value when all the networks have the same one, or each value with its networks. */
function perNetwork(all: OnNetwork[], say: (value: string, networks: string[]) => string): string {
  const values = [...new Set(all.map((x) => x.value))];
  if (values.length === 1) return values[0] ?? "";
  const having = (value: string) => all.filter((x) => x.value === value).map((x) => x.network);
  return values
    .filter(Boolean)
    .map((value) => say(value, having(value)))
    .join(", ");
}

/** For example "Private", or "Telegram in Private, Slack in Work". A network in no space has no name here. */
function spaceFact({ spaces }: GetChatFactsResponse, label: (network: string) => string): Fact[] {
  const all = spaces.map((s) => ({ network: s.network, value: s.spaceName }));
  const value = perNetwork(all, (space, on) => `${names(on.map(label))} in ${space}`);
  return value ? [{ name: "Space", value }] : [];
}

/** For example "Always", or "1 year for Slack, Always for SMS". The rule of a chat wins over a network. */
function keptFor(chat: Chat, s: Settings, label: (network: string) => string): string {
  const days = (network: string) => chat.options?.keepDays ?? s.networkRules[network]?.keepDays ?? s.keepDays;
  const on = chat.networks.length > 0 ? chat.networks : [""];
  const all = on.map((network) => ({ network, value: keepText(days(network)) }));
  return perNetwork(all, (time, networks) => `${time} for ${names(networks.map(label))}`);
}

function RollCard(props: { chat: Chat; networks: Network[]; run: (f: () => Promise<unknown>) => unknown }) {
  const { chat, run } = props;
  const settings = useContext(PrefsContext);
  if (!hasRollChoice(settings, chat, props.networks)) return null;
  const saves = savesPhotos(settings, chat);
  return (
    <Card>
      <SwitchRow
        title="Save photos to your camera roll"
        subtitle={saves ? "On: the Android app puts new ones on the phone" : "Off: they stay in Tutti"}
        on={saves}
        onChange={(cameraRoll) => void run(() => changeChat(chat, { cameraRoll }))}
      />
    </Card>
  );
}

function GoTo({ onSearch, onThreads, onOptions, moreWays }: Ways & { moreWays?: ReactNode }) {
  return (
    <Section title="Go to">
      <Card>
        <ListRow opens height={52} title="Search in this chat" onPress={onSearch} />
        <ListRow opens height={52} title="Threads in this chat" onPress={onThreads} />
        <ListRow opens height={52} title="Chat options" onPress={onOptions} />
        {moreWays}
      </Card>
    </Section>
  );
}
