import { type ReactNode, useRef, useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { region } from "./device";
import { newClientId } from "./drafts";
import {
  ChangeKind,
  type Chat,
  type GetMentionResponse,
  type Identity,
  type Mention,
  type Message,
  type Network,
  type TeamMember,
} from "./gen/tutti/v1/tutti_pb";
import { Send } from "./icons";
import { Avatar, Button, ErrorText, IconButton, InfoCard, ListRow, Net, SendBox, SendField, T } from "./kit";
import { useUser } from "./Login";
import type { PressedName } from "./mentions";
import { firstName, names } from "./names";
import { networkLabel } from "./Sender";
import { accountName, placeName } from "./targets";

/** The members of a large group that have a row. The card counts the other ones. */
const shownOfEveryone = 2;

type Shown = { case: "name" } | { case: "person"; person: TeamMember } | { case: "write"; to: TeamMember[] };

/** A chat with at least one message. Each known person is in the list of the hub. */
type Known = { chat?: Chat; identities: Identity[]; contact: boolean };

/** What the hub and the address book know about the people of a card. */
function useKnown(chats: Chat[]): (p: TeamMember) => Known {
  const { data } = useLive("contacts", [ChangeKind.DIRECTORY], (hub) => hub.listContacts({}));
  return ({ personId }) => {
    const chat = chats.find((c) => c.target.case === "personId" && c.target.value === personId);
    return {
      chat: chat?.lastAt && chat,
      identities: chat?.identities ?? [],
      contact: data?.contacts.some((c) => c.personIds.includes(personId)) ?? false,
    };
  };
}

/** Who a name in a message is. It sends nothing, and it makes no chat before the first message. */
export function MentionCard(
  props: PressedName & {
    message: Message;
    networks: Network[];
    onChat?: (target: Chat["target"]) => void;
    onWriteName?: (name: string) => void;
    onClose: () => void;
  },
) {
  const { message: m, start, text, networks, onClose } = props;
  const mention = m.mentions.find((x) => x.start === start);
  const { data, error } = useLive(`mention/${m.id}/${start}`, [ChangeKind.DIRECTORY], (hub) =>
    hub.getMention({ messageId: m.id, start }),
  );
  const [views, setViews] = useState<Shown[]>([{ case: "name" }]);
  const list = useLive("chats", [ChangeKind.DIRECTORY], (hub) => hub.listChats({}));
  const chats = list.data?.chats ?? [];
  const knows = useKnown(chats);
  const view = views.at(-1);
  // The card opens in its place only when its size is known.
  if (!view || !mention || (!data && !error)) return null;
  const open = (next: Shown) => setViews([...views, next]);
  const write = (to: TeamMember[]) => open({ case: "write", to });
  const person = (p: TeamMember) => (
    <PersonCard
      person={p}
      known={knows(p)}
      networks={networks}
      onChat={props.onChat}
      onWrite={() => write([p])}
    />
  );
  const [one] = data?.people ?? [];
  const isGroup = mention.everyone || mention.groupId !== "";
  const content = () => {
    if (!data) return <ErrorText text={error} />;
    if (view.case === "write")
      return <FirstMessage to={view.to} accounts={data.accounts} known={knows} networks={networks} />;
    if (view.case === "person") return person(view.person);
    if (isGroup)
      return (
        <GroupCard
          {...{ mention, text, networks, data, knows }}
          message={m}
          chat={chats.find((c) => c.target.value === m.teamId)?.title ?? "This chat"}
          onPerson={(p) => open({ case: "person", person: p })}
          onWrite={write}
          onWriteName={
            props.onWriteName &&
            (() => {
              onClose();
              props.onWriteName?.(text);
            })
          }
        />
      );
    if (mention.me || !one) return <NoPerson name={text.slice(1)} me={mention.me} />;
    return person(one);
  };
  return (
    <InfoCard
      // Each part has its own size, and thus its own place.
      key={views.length}
      anchor={props.anchor}
      title={titleOf(view, mention)}
      width={300}
      radius={18}
      onBack={views.length > 1 ? () => setViews(views.slice(0, -1)) : undefined}
      onClose={onClose}
    >
      {content()}
    </InfoCard>
  );
}

function titleOf(view: Shown, mention: Mention): string {
  if (view.case === "write") return "New message";
  if (view.case === "person") return "Person";
  return mention.everyone ? "Everyone here" : mention.groupId ? "Group" : "Person";
}

/** The first line of a card: a face or a network, a name, and what Tutti knows. */
const Head = (props: { left: ReactNode; name: string; line: string }) => (
  <View
    style={{
      flexDirection: "row",
      alignItems: "center",
      gap: 12,
      paddingTop: 4,
      paddingHorizontal: 10,
      paddingBottom: 10,
    }}
  >
    {props.left}
    <View style={{ flex: 1, minWidth: 0 }}>
      <T size={17} bold lines={1}>
        {props.name}
      </T>
      <T size={14} muted>
        {props.line}
      </T>
    </View>
  </View>
);

const Buttons = (props: { children: ReactNode }) => (
  <View style={{ gap: 6, paddingTop: 8, paddingHorizontal: 10, paddingBottom: 6 }}>{props.children}</View>
);

/** The user, and a name that Tutti cannot connect with a person. */
function NoPerson(props: { name: string; me: boolean }) {
  const user = useUser()?.name ?? "";
  return (
    <Head
      left={<Avatar name={props.me ? user : props.name} size={52} letters={16} />}
      name={props.me ? user : props.name}
      line={props.me ? "You" : "Tutti does not know this person"}
    />
  );
}

function PersonCard(props: {
  person: TeamMember;
  known: Known;
  networks: Network[];
  onChat?: (target: Chat["target"]) => void;
  onWrite: () => void;
}) {
  const { person: p, known, networks, onChat, onWrite } = props;
  const { run, error, busy } = useAction();
  const [added, setAdded] = useState(false);
  const [first = "", ...last] = p.name.split(" ");
  const add = () =>
    void run(() =>
      api.saveContact({
        contact: { firstName: first, lastName: last.join(" ") },
        personId: p.personId,
        region: region(),
        key: crypto.getRandomValues(new Uint8Array(16)),
      }),
    ).then((ok) => ok && setAdded(true));
  const line = known.chat
    ? "You have a chat"
    : known.contact && !added
      ? "In your contacts"
      : "Not in your contacts";
  return (
    <>
      <Head
        left={<Avatar name={p.name} of={{ case: "personId", value: p.personId }} size={52} letters={16} />}
        name={p.name}
        line={added ? "In your contacts" : line}
      />
      {known.identities.map((i) => (
        <View
          key={i.id}
          style={{
            minHeight: 36,
            flexDirection: "row",
            alignItems: "center",
            gap: 10,
            paddingHorizontal: 10,
          }}
        >
          <Net network={i.network} />
          <T size={14} lines={1} style={{ flex: 1, minWidth: 0 }}>
            {placeName(i) || networkLabel(networks, i.network)}
          </T>
        </View>
      ))}
      <Buttons>
        {known.chat && onChat && (
          <Button
            wide
            kind="solid"
            label="Open your chat"
            onPress={() => onChat({ case: "personId", value: p.personId })}
          />
        )}
        <Button
          wide
          kind={known.chat && onChat ? "soft" : "solid"}
          label={known.chat ? "Send a message from here" : "Send a message"}
          onPress={onWrite}
        />
        {!known.chat && (!known.contact || added) && (
          <Button
            wide
            label={added ? "Added to contacts" : "Add to contacts"}
            disabled={busy || added}
            onPress={add}
          />
        )}
        <ErrorText text={error} />
      </Buttons>
    </>
  );
}

const countOf = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

function GroupCard(props: {
  mention: Mention;
  text: string;
  message: Message;
  /** The name of the chat with the message. */
  chat: string;
  networks: Network[];
  data: GetMentionResponse;
  knows: (p: TeamMember) => Known;
  onPerson: (p: TeamMember) => void;
  onWrite: (to: TeamMember[]) => void;
  /** Puts the name of the group in the message field. */
  onWriteName?: () => void;
}) {
  const { mention, text, message: m, data, knows } = props;
  const { people, count } = data;
  const network = m.network || people[0]?.network || "";
  const label = networkLabel(props.networks, network);
  const place = mention.everyone ? props.chat : workspaceOf(props.networks, m) || label;
  const shown = mention.everyone ? people.slice(0, shownOfEveryone) : people;
  return (
    <>
      <Head
        left={<Net network={network} />}
        name={text}
        line={count > 0 ? `${place}, ${countOf(count, "person", "people")}` : place}
      />
      {/* The face of a row starts below the icon of the group. */}
      <View style={{ marginHorizontal: -6 }}>
        {shown.map((p) => {
          const known = knows(p);
          return (
            <ListRow
              key={p.identityId}
              height={44}
              left={
                <Avatar name={p.name} of={{ case: "personId", value: p.personId }} size={32} letters={12} />
              }
              title={p.name}
              right={
                !known.chat &&
                !known.contact && (
                  <T size={14} muted>
                    Not a contact
                  </T>
                )
              }
              onPress={() => props.onPerson(p)}
            />
          );
        })}
      </View>
      {count > shown.length && (
        <View style={{ minHeight: 44, justifyContent: "center", paddingHorizontal: 10 }}>
          <T weight="medium">{countOf(count - shown.length, "more person", "more people")}</T>
        </View>
      )}
      {count === 0 && (
        <T size={14} muted style={{ paddingHorizontal: 10, paddingBottom: 8 }}>
          {label} does not say who is in {mention.everyone ? "this chat" : "this group"}.
        </T>
      )}
      {!mention.everyone && (
        <Buttons>
          {people.length > 1 && (
            <Button
              wide
              kind="solid"
              label={`New chat with these ${people.length}`}
              onPress={() => props.onWrite(people)}
            />
          )}
          {props.onWriteName && <Button wide label={`Write ${text} here`} onPress={props.onWriteName} />}
        </Buttons>
      )}
    </>
  );
}

/** The workspace of an account such as "tom in Acme", or nothing. */
function workspaceOf(networks: Network[], m: Message): string {
  const accounts = networks.find((n) => n.id === m.network)?.accounts ?? [];
  const address = (accounts.find((a) => a.id === m.accountId) ?? accounts[0])?.address ?? "";
  return / in (.+)$/.exec(address)?.[1] ?? "";
}

/** The first message to the people of a card. Its send makes the chat, and nothing before it. */
function FirstMessage(props: {
  to: TeamMember[];
  /** Your account on each network. */
  accounts: GetMentionResponse["accounts"];
  known: (p: TeamMember) => Known;
  networks: Network[];
}) {
  const { to, accounts, networks } = props;
  const [one] = to;
  const [text, setText] = useState("");
  const [focus, setFocus] = useState(false);
  const [sent, setSent] = useState(false);
  const { run, error, busy } = useAction();
  // An answer can be lost, so a second try has the same IDs. A changed text is a new message.
  const teamClientId = useRef(newClientId()).current;
  const tried = useRef({ body: "", clientId: "" });
  if (!one) return null;
  const { network } = one;
  const label = networkLabel(networks, network);
  const alone = to.length === 1;
  const who = alone ? one.name : names(to.map((p) => firstName(p.name)));
  const identity = props.known(one).identities.find((i) => i.id === one.identityId);
  const accountId = accounts[network] ?? "";
  const from = accountName(
    networks.find((n) => n.id === network),
    accountId,
  );
  const body = text.trim();
  const makeTeam = async () => {
    // The name can leave, so it has no name of the address book.
    const name = names(to.map((p) => firstName(p.networkName || p.name)));
    const members = to.map((p) => ({ personId: p.personId, network }));
    const { team } = await api.createTeam({ name, members, accountId, clientId: teamClientId });
    return team?.id;
  };
  const send = () => {
    if (tried.current.body !== body) tried.current = { body, clientId: newClientId() };
    const { clientId } = tried.current;
    void run(async () =>
      alone
        ? api.sendMessage({ personId: one.personId, network, accountId, body, clientId })
        : api.sendTeamMessage({ teamId: await makeTeam(), body, clientId }),
    ).then((ok) => ok && setSent(true));
  };
  if (sent)
    return (
      <View
        role="status"
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: 10,
          paddingVertical: 12,
          paddingHorizontal: 10,
        }}
      >
        <Net network={network} />
        <T weight="medium" style={{ flex: 1 }}>
          Sent to {alone ? one.name : `${to.length} people`}
        </T>
      </View>
    );
  return (
    <>
      <View style={{ paddingHorizontal: 10, paddingBottom: 8 }}>
        <T weight="medium">{who}</T>
        <T size={14} muted>
          {alone && props.known(one).chat
            ? "Goes into the chat you already have."
            : `Creates a new chat in ${label} when you send. Not before.`}
        </T>
      </View>
      <View style={{ paddingHorizontal: 4, paddingBottom: 4, gap: 6 }}>
        <SendBox focus={focus}>
          <SendField
            autoFocus
            label="Message"
            placeholder="Message"
            value={text}
            onChangeText={setText}
            onFocus={() => setFocus(true)}
            onBlur={() => setFocus(false)}
            style={{ height: 72, paddingHorizontal: 12 }}
          />
          <View style={{ flexDirection: "row", alignItems: "center", gap: 6, padding: 6, paddingLeft: 8 }}>
            <Net network={network} next />
            <T size={13} muted lines={1} style={{ flex: 1, minWidth: 0 }}>
              {from ? `From ${from}` : (alone && placeName(identity)) || label}
            </T>
            <IconButton
              solid
              strong
              round
              icon={Send}
              label={`Send by ${label}`}
              disabled={busy || body === ""}
              onPress={send}
            />
          </View>
        </SendBox>
        <ErrorText text={error} />
      </View>
    </>
  );
}
