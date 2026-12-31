import { type ComponentProps, type ReactNode, useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { type Chat, type Network, type Team, type TeamMember, TeamMode } from "./gen/tutti/v1/tutti_pb";
import { Plus } from "./icons";
import {
  Avatar,
  Button,
  Card,
  Chip,
  Column,
  ErrorText,
  Field,
  Header,
  ListRow,
  Net,
  OptionRow,
  Page,
  Row,
  Section,
  Select,
  Sheet,
  T,
} from "./kit";
import { NoticesSheet, PeopleSheet, type PersonChat, usePeople } from "./NewTeam";

type Change =
  | { case: "name" | "removeIdentityId"; value: string }
  | { case: "add"; value: { personId: string; network: string } }
  | { case: "leave"; value: boolean };

/** Who is in a chat. A chat of several teams has one choice for each of them. */
export function TeamPage(
  props: Omit<ComponentProps<typeof OneTeam>, "team" | "choice"> & {
    teams: Team[];
    /** The team that the page starts with. */
    first: string;
    nameOf: (team: Team) => string;
  },
) {
  const { teams, first, nameOf, ...rest } = props;
  const [id, setId] = useState(first);
  const team = teams.find((x) => x.id === id) ?? teams[0];
  if (!team) return null;
  return (
    <OneTeam
      {...rest}
      key={team.id}
      team={team}
      choice={
        teams.length > 1 && (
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
          </Row>
        )
      }
    />
  );
}

/** The name and the members of a team, and what the network lets the user change. */
function OneTeam(props: {
  team: Team;
  networks: Network[];
  choice: ReactNode;
  /** Opens the chat of a member. */
  onChat?: (target: Chat["target"]) => void;
  onBack: () => void;
}) {
  const { team, onChat } = props;
  const mail = Boolean(team.mail);
  const relay = team.mode === TeamMode.RELAY;
  const network = team.members[0]?.network ?? "";
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  const [name, setName] = useState(team.name);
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
  const kind = relay
    ? "Tutti copies the messages between the networks of the members."
    : mail
      ? "This is an email with several people."
      : `This is a group on ${label(network)}.`;
  return (
    <View style={{ flex: 1 }}>
      <Header title={mail ? "People in this email" : "Team and members"} onBack={props.onBack} />
      <Page max={640}>
        <Column>
          {props.choice}
          <Section title={team.canRename ? undefined : team.name} note={kind}>
            {team.canRename && (
              <View style={{ flexDirection: "row", alignItems: "flex-end", gap: 8 }}>
                <Field label="Team name" value={name} onChangeText={setName} />
                <Button
                  label="Save"
                  hint="Save the name"
                  disabled={busy || !name.trim() || name.trim() === team.name}
                  onPress={() => void change({ case: "name", value: name })}
                />
              </View>
            )}
            {team.canRename && relay && (
              <T size={14} muted>
                Only you see the new name. The groups on the networks keep their old name.
              </T>
            )}
            <ErrorText text={error} />
          </Section>
          <Section title={mail ? "People" : "Members"} note={`${team.members.length} without you.`}>
            <Card>
              {team.members.map((m) => (
                <View key={m.identityId} style={{ flexDirection: "row", alignItems: "center" }}>
                  <View style={{ flex: 1, minWidth: 0 }}>
                    <ListRow
                      left={<Avatar name={m.name} of={{ case: "personId", value: m.personId }} size={40} />}
                      title={m.name}
                      subtitle={mail ? m.address : label(m.network)}
                      hint={`Open the chat with ${m.name}`}
                      right={<Net network={m.network} />}
                      onPress={onChat && (() => onChat({ case: "personId", value: m.personId }))}
                    />
                  </View>
                  {team.canRemove && (
                    <View style={{ paddingRight: 16 }}>
                      <Button
                        label="Remove"
                        hint={`Remove ${m.name}`}
                        disabled={busy}
                        onPress={() => setRemoves(m)}
                      />
                    </View>
                  )}
                </View>
              ))}
            </Card>
            {relay && team.canRemove && (
              <T size={14} muted>
                Tutti does not tell the team when you remove a person.
              </T>
            )}
            <Row>
              {team.canAdd && <Button icon={Plus} label="Add a person" onPress={() => setAdds(true)} />}
              {team.canLeave && (
                <Button
                  danger
                  label={relay ? "Stop this team" : "Leave the group"}
                  onPress={() => setLeaves(true)}
                />
              )}
            </Row>
            {none && !mail && (
              <T size={14} muted>
                {team.left
                  ? "You are not in this team now."
                  : `Change this group in the app of ${label(network)}. Tutti cannot do it there.`}
              </T>
            )}
          </Section>
        </Column>
      </Page>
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
          <Row end>
            <Button kind="quiet" label="Cancel" onPress={() => setRemoves(undefined)} />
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
          </Row>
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
            <Row end>
              <Button kind="quiet" label="Cancel" onPress={() => setLeaves(false)} />
              <Button
                kind="danger"
                label="Leave"
                disabled={busy}
                onPress={() => void change({ case: "leave", value: true }).then(() => setLeaves(false))}
              />
            </Row>
          </Sheet>
        ))}
    </View>
  );
}

/** A new member of a relay, on the network that the user selects. */
function JoinSheet(props: { team: Team; person: PersonChat; networks: Network[]; onClose: () => void }) {
  const { person } = props;
  const [network, setNetwork] = useState(person.lastNetwork || person.networks[0] || "");
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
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
