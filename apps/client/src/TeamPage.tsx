import { timestampDate } from "@bufbuild/protobuf/wkt";
import { type ReactNode, useState } from "react";
import { View } from "react-native";
import { AboutPage, type Fact, type Ways } from "./AboutChat";
import { api, useAction, useLive } from "./api";
import {
  type Chat,
  type Message,
  type Network,
  type Team,
  type TeamMember,
  TeamMode,
} from "./gen/tutti/v1/tutti_pb";
import { Plus } from "./icons";
import {
  Avatar,
  Button,
  Card,
  Chip,
  ErrorText,
  Field,
  ListRow,
  Net,
  OptionRow,
  Row,
  Section,
  Select,
  Sheet,
  SheetButtons,
  T,
} from "./kit";
import { NoticesSheet, PeopleSheet, type PersonChat, usePeople } from "./NewTeam";
import { readable, withArticle } from "./targets";
import { onDate } from "./time";

type Change =
  | { case: "removeIdentityId"; value: string }
  | { case: "add"; value: { personId: string; network: string } }
  | { case: "leave"; value: boolean };

/** The page about the chat with a team: its people, and what the network lets the user change. */
export function TeamPage(
  props: Ways & {
    teams: Team[];
    chat?: Chat;
    networks: Network[];
    name: string;
    avatar: ReactNode;
    pinned: Message[];
    /** The name of one team of the chat. */
    nameOf: (team: Team) => string;
    /** Shows only the messages of one team of the chat. */
    onOnly: (teamId: string) => void;
    /** Opens the chat of a member. */
    onChat?: (target: Chat["target"]) => void;
  },
) {
  const { teams, chat, networks, name, avatar, nameOf, onOnly, onChat, ...ways } = props;
  const [id, setId] = useState("");
  const [first] = teams;
  const team = teams.find((x) => x.id === id) ?? first;
  if (!first || !team) return null;
  return (
    <AboutPage
      {...ways}
      id={{ teamId: first.id }}
      chat={chat}
      networks={networks}
      name={name}
      line={lineOf(first, teams, networks)}
      avatar={avatar}
      facts={factsOf(team, chat)}
    >
      {teams.length > 1 && (
        <Row>
          {teams.map((x) => (
            <Chip
              key={x.id}
              label={nameOf(x)}
              hint={`Show the members of ${nameOf(x)}`}
              selected={x.id === team.id}
              onPress={() => setId(x.id)}
            />
          ))}
          <Button
            kind="quiet"
            label="Show only its messages"
            hint={`Show only ${nameOf(team)}`}
            onPress={() => onOnly(team.id)}
          />
        </Row>
      )}
      <Members key={team.id} team={team} networks={networks} onChat={onChat} />
    </AboutPage>
  );
}

const labelIn = (networks: Network[]) => (id: string) => networks.find((n) => n.id === id)?.label ?? id;

/** For example "A Slack group, 3 people and you". The teams of a chat have the same people. */
function lineOf(first: Team, teams: Team[], networks: Network[]): string {
  const count = new Set(first.members.map((m) => m.personId)).size;
  const people = count === 1 ? "1 person" : `${count} people`;
  const kind = teams.length > 1 ? `${teams.length} groups` : kindOf(first, networks);
  return `${kind}, ${people}${teams.every((x) => x.left) ? "" : " and you"}`;
}

function kindOf(team: Team, networks: Network[]): string {
  if (team.mode === TeamMode.RELAY) return "A team in Tutti";
  if (team.mail) return "An email";
  return `${withArticle(labelIn(networks)(team.members[0]?.network ?? ""))} group`;
}

function factsOf(team: Team, chat?: Chat): Fact[] {
  if (team.mail) return [{ name: "Subject", value: chat?.subject || team.name }];
  if (team.mode === TeamMode.RELAY && team.createdAt)
    return [{ name: "Made by", value: `You, on ${onDate(timestampDate(team.createdAt))}` }];
  return [];
}

/** The people and the name of a team. */
function Members(props: { team: Team; networks: Network[]; onChat?: (target: Chat["target"]) => void }) {
  const { team, onChat } = props;
  const mail = Boolean(team.mail);
  const relay = team.mode === TeamMode.RELAY;
  const network = team.members[0]?.network ?? "";
  const label = labelIn(props.networks);
  const [adds, setAdds] = useState(false);
  const [person, setPerson] = useState<PersonChat>();
  const [leaves, setLeaves] = useState(false);
  const [removes, setRemoves] = useState<TeamMember>();
  const { run, error, busy } = useAction();
  const people = usePeople().filter(
    (c) =>
      !team.members.some((m) => m.personId === c.target.value) && (relay || c.networks.includes(network)),
  );
  const change = (to: Change) => run(() => api.changeTeam({ teamId: team.id, change: to }));
  const none = !team.canRename && !team.canAdd && !team.canRemove && !team.canLeave;
  return (
    <>
      <Section
        title="People"
        note={`What each one uses. Select a person to see your chat together.${
          relay ? " Tutti copies the messages between their networks." : ""
        }`}
      >
        <ErrorText text={error} />
        <Card strong>
          {team.members.map((m) => (
            <ListRow
              key={m.identityId}
              height={56}
              left={<Avatar name={m.name} of={{ case: "personId", value: m.personId }} size={40} />}
              title={m.name}
              subtitle={mail ? m.address : [label(m.network), readable(m.address)].filter(Boolean).join(", ")}
              hint={`Open the chat with ${m.name}`}
              right={<Net network={m.network} />}
              opens
              beside={
                team.canRemove && (
                  <Button
                    kind="quiet"
                    label="Remove"
                    hint={`Remove ${m.name}`}
                    disabled={busy}
                    onPress={() => setRemoves(m)}
                  />
                )
              }
              onPress={onChat && (() => onChat({ case: "personId", value: m.personId }))}
            />
          ))}
        </Card>
        {relay && team.canRemove && (
          <T size={14} muted>
            Tutti does not tell the team when you remove a person.
          </T>
        )}
        {(team.canAdd || team.canLeave) && (
          <Row>
            {team.canAdd && (
              <Button space="roomy" icon={Plus} label="Add a person" onPress={() => setAdds(true)} />
            )}
            {team.canLeave && (
              <Button
                danger
                label={relay ? "Stop this team" : "Leave the group"}
                onPress={() => setLeaves(true)}
              />
            )}
          </Row>
        )}
        {none && !mail && (
          <T size={14} muted>
            {team.left
              ? "You are not in this team now."
              : `Change this group in the app of ${label(network)}. Tutti cannot do it there.`}
          </T>
        )}
      </Section>
      {team.canRename && <TeamName team={team} />}
      {adds && (
        <PeopleSheet
          people={people}
          networks={props.networks}
          onClose={() => setAdds(false)}
          onPress={(c) => {
            setAdds(false);
            if (relay) setPerson(c);
            else void change({ case: "add", value: { personId: c.target.value, network } });
          }}
        />
      )}
      {person && (
        <JoinSheet
          team={team}
          person={person}
          networks={props.networks}
          onClose={() => setPerson(undefined)}
        />
      )}
      {removes && (
        <Sheet title={`Remove ${removes.name}`} onClose={() => setRemoves(undefined)}>
          <T>
            {relay
              ? `${removes.name} gets no more messages of ${team.name}.`
              : `You remove ${removes.name} from ${team.name} on ${label(network)}. The members can see it.`}
          </T>
          <SheetButtons>
            <Button label="Cancel" onPress={() => setRemoves(undefined)} />
            <Button
              kind="danger"
              label="Remove"
              disabled={busy}
              onPress={() =>
                void change({ case: "removeIdentityId", value: removes.identityId }).then(() =>
                  setRemoves(undefined),
                )
              }
            />
          </SheetButtons>
        </Sheet>
      )}
      {leaves &&
        (relay ? (
          <ConsentSheet
            team={team}
            change={{ case: "leave", value: true }}
            networks={props.networks}
            title="Stop this team"
            note="Tutti copies no more messages between the members. Each member gets this message."
            button="Send these messages and stop"
            danger
            onClose={() => setLeaves(false)}
          />
        ) : (
          <Sheet title="Leave the group" onClose={() => setLeaves(false)}>
            <T>
              You leave {team.name} on {label(network)}. Only a member can add you again. The messages stay in
              Tutti.
            </T>
            <SheetButtons>
              <Button label="Cancel" onPress={() => setLeaves(false)} />
              <Button
                kind="danger"
                label="Leave"
                disabled={busy}
                onPress={() => void change({ case: "leave", value: true }).then(() => setLeaves(false))}
              />
            </SheetButtons>
          </Sheet>
        ))}
    </>
  );
}

function TeamName(props: { team: Team }) {
  const { team } = props;
  const [name, setName] = useState(team.name);
  const { run, error, busy } = useAction();
  return (
    <View style={{ gap: 10 }}>
      <View style={{ flexDirection: "row", alignItems: "flex-end", gap: 8 }}>
        <Field label="Team name" value={name} onChangeText={setName} />
        <Button
          label="Save"
          hint="Save the name"
          disabled={busy || !name.trim() || name.trim() === team.name}
          onPress={() =>
            void run(() => api.changeTeam({ teamId: team.id, change: { case: "name", value: name } }))
          }
        />
      </View>
      {team.mode === TeamMode.RELAY && (
        <T size={14} muted>
          Only you see the new name. The groups on the networks keep their old name.
        </T>
      )}
      <ErrorText text={error} />
    </View>
  );
}

/** A new member of a relay, on the network that the user selects. */
function JoinSheet(props: { team: Team; person: PersonChat; networks: Network[]; onClose: () => void }) {
  const { person } = props;
  const [network, setNetwork] = useState(person.lastNetwork || person.networks[0] || "");
  const label = labelIn(props.networks);
  return (
    <ConsentSheet
      {...props}
      key={network}
      change={{ case: "add", value: { personId: person.target.value, network } }}
      title={`Add ${person.title}`}
      note="Each member gets this message when you add the person."
      button="Send these messages and add"
    >
      <OptionRow title="Network" subtitle={`Where ${person.title} gets the messages`}>
        <Select
          place
          roomy
          label={`Network for ${person.title}`}
          value={network}
          onChange={setNetwork}
          options={person.networks.map((n) => ({ label: label(n), value: n, network: n }))}
        />
      </OptionRow>
    </ConsentSheet>
  );
}

/** Asks the hub what a change sends, and makes the change after the answer of the user. */
function ConsentSheet(props: {
  team: Team;
  change: Change;
  networks: Network[];
  title: string;
  note: string;
  button: string;
  danger?: boolean;
  onClose: () => void;
  children?: ReactNode;
}) {
  const { team, change, ...rest } = props;
  const { run, error, busy } = useAction();
  // Without the consent, the hub only gives the messages.
  const { data, error: problem } = useLive(`change/${team.id}/${JSON.stringify(change)}`, [], (hub) =>
    hub.changeTeam({ teamId: team.id, change }),
  );
  return (
    <NoticesSheet
      {...rest}
      notices={data?.notices ?? []}
      error={error || problem}
      busy={busy || !data}
      onSend={() =>
        void run(() => api.changeTeam({ teamId: team.id, change, acceptRelay: true })).then(
          (ok) => ok && props.onClose(),
        )
      }
    />
  );
}
