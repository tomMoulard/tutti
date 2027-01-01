import { create as message } from "@bufbuild/protobuf";
import { type ReactNode, useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import {
  ChangeKind,
  type Chat,
  MessageSchema,
  type Network,
  TeamMode,
  type TeamNotice,
} from "./gen/tutti/v1/tutti_pb";
import { Plus, Search } from "./icons";
import {
  Avatar,
  BubbleText,
  Button,
  Card,
  CheckRow,
  Column,
  ErrorText,
  Field,
  Header,
  ListRow,
  Net,
  Notice,
  Page,
  Row,
  Section,
  Select,
  Sheet,
  T,
} from "./kit";
import { Bubble } from "./Messages";
import { firstName } from "./names";
import { spaced } from "./phone";
import { placeAtWork, placeName } from "./targets";

export type PersonChat = Chat & { target: { case: "personId"; value: string } };

/** The persons that can be in a team. */
export function usePeople(): PersonChat[] {
  const { data } = useLive("chats", [ChangeKind.DIRECTORY], (hub) => hub.listChats({}));
  return (data?.chats ?? []).filter((c): c is PersonChat => c.target.case === "personId");
}

const labelOf = (networks: Network[], id: string) => networks.find((n) => n.id === id)?.label ?? id;

export function NewTeamPage(props: {
  networks: Network[];
  /** The IDs of the people that are in it at the start. */
  people: string[];
  onBack: () => void;
  onCreated: (teamId: string) => void;
}) {
  const people = usePeople();
  const [name, setName] = useState("");
  // The key is a person ID. The value is a network, or empty for automatic.
  const [members, setMembers] = useState<Record<string, string>>(() =>
    Object.fromEntries(props.people.map((id) => [id, ""])),
  );
  const [sheet, setSheet] = useState<"people" | "notices">();
  const { run, error, busy } = useAction();
  const input = {
    name,
    members: Object.entries(members).map(([personId, network]) => ({ personId, network })),
  };
  const complete = name.trim() !== "" && input.members.length > 1;
  // The key has all the input, so the preview always shows the real result.
  const { data: preview, error: previewError } = useLive(
    JSON.stringify(input),
    [ChangeKind.DIRECTORY],
    async (hub) => (complete ? hub.previewTeam(input) : undefined),
  );
  const relay = preview?.mode === TeamMode.RELAY;
  const label = (id: string) => labelOf(props.networks, id);
  const create = () =>
    void run(async () => {
      const r = await api.createTeam({ ...input, acceptRelay: relay });
      if (r.team) props.onCreated(r.team.id);
    });
  const toggle = (c: PersonChat) => {
    const { [c.target.value]: old, ...rest } = members;
    setMembers(old === undefined ? { ...members, [c.target.value]: "" } : rest);
  };
  const chosen = Object.keys(members).flatMap((id) => people.find((c) => c.target.value === id) ?? []);
  return (
    <View style={{ flex: 1 }}>
      <Header title="New team" onBack={props.onBack}>
        <Button
          space="roomy"
          kind="solid"
          label="Create team"
          disabled={busy || !preview}
          // Nothing leaves before the user sees each message.
          onPress={relay ? () => setSheet("notices") : create}
        />
      </Header>
      <Page max={920} gap={36}>
        <Column width={368} grow={1.15}>
          <Field
            label="Team name"
            placeholder="For example, Studio move"
            value={name}
            onChangeText={setName}
          />
          <Section title="People" note="Choose the network for each person.">
            {chosen.length > 0 && (
              <Card>
                {chosen.map((c) => {
                  const id = c.target.value;
                  const used = preview?.members.find((m) => m.personId === id);
                  const network = members[id] || used?.network || c.lastNetwork || c.networks[0] || "";
                  // With many addresses on the network, only the hub knows which one it uses.
                  const here = c.identities.filter((i) => i.network === network);
                  const identity = here.length > 1 ? here.find((i) => i.id === used?.identityId) : here[0];
                  const place =
                    placeAtWork(
                      identity,
                      props.networks.find((n) => n.id === network),
                    ) || placeName(identity);
                  return (
                    <ListRow
                      key={id}
                      left={<Avatar name={c.title} of={c.target} size={40} />}
                      title={c.title}
                      subtitle={!place || place === spaced(c.title) ? label(network) : place}
                      right={
                        <Select
                          place
                          roomy
                          label={`Network for ${c.title}`}
                          value={network}
                          onChange={(n) => setMembers({ ...members, [id]: n })}
                          options={c.networks.map((n) => ({ label: label(n), value: n, network: n }))}
                        />
                      }
                    />
                  );
                })}
              </Card>
            )}
            <Row>
              <Button space="roomy" icon={Plus} label="Add a person" onPress={() => setSheet("people")} />
            </Row>
          </Section>
        </Column>
        <Column>
          <Section
            title="Preview"
            note={
              !preview
                ? "Enter a name and select two people or more."
                : relay
                  ? "Everyone sees every message and every reply, each on their own network. Tutti passes them on. Addresses stay private."
                  : `Tutti creates a group on ${label(preview.members[0]?.network ?? "")}. Everyone in it sees the addresses of the others.`
            }
          >
            {preview && <TeamPreview name={name} members={preview.members} networks={props.networks} />}
            <ErrorText text={error || previewError} />
          </Section>
        </Column>
      </Page>
      {sheet === "people" && (
        <PeopleSheet
          people={people}
          networks={props.networks}
          chosen={Object.keys(members)}
          onPress={toggle}
          onClose={() => setSheet(undefined)}
          footer={<Button wide kind="solid" label="Done" onPress={() => setSheet(undefined)} />}
        />
      )}
      {sheet === "notices" && preview && (
        <NoticesSheet
          title="First message"
          note="Each person gets it when you start the team."
          warnings={preview.warnings}
          notices={preview.notices}
          networks={props.networks}
          error={error}
          button="Send these messages and start"
          busy={busy}
          onSend={create}
          onClose={() => setSheet(undefined)}
        />
      )}
    </View>
  );
}

/** The team as a chat, with an example. */
function TeamPreview(props: {
  name: string;
  members: { personId: string; name: string; network: string }[];
  networks: Network[];
}) {
  const { members } = props;
  const name = (m: (typeof members)[number]) => firstName(m.name);
  const places = [...new Set(members.map((m) => m.network))];
  const answers = [
    [members[1], "I can, from 8 to 12."],
    [members[2] ?? members[0], "I have a client call until 10. After that, yes."],
  ] as const;
  return (
    <Card style={{ borderRadius: 18 }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: 12, padding: 12, paddingLeft: 16 }}>
        <Avatar name={props.name} group size={40} />
        <View style={{ flex: 1, minWidth: 0 }}>
          <T bold lines={1}>
            {props.name.trim()}
          </T>
          <T size={13} muted lines={1}>
            {members.map(name).join(", ")}
          </T>
        </View>
      </View>
      <View aria-hidden style={{ padding: 16, pointerEvents: "none" }}>
        <View style={{ flexDirection: "row", justifyContent: "flex-end", gap: 8 }}>
          <View style={{ flexShrink: 1, gap: 4 }}>
            <BubbleText kind="mine">Who can carry boxes on Friday?</BubbleText>
            <T size={13} muted style={{ textAlign: "right", paddingRight: 4 }}>
              Everyone
            </T>
          </View>
          <View style={{ flexDirection: "row", gap: 4, paddingTop: 12 }}>
            {places.map((n) => (
              <Net key={n} network={n} />
            ))}
          </View>
        </View>
        {answers.map(
          ([m, body]) =>
            m && (
              // The space that a time has below a message. The example has no time.
              <View key={body} style={{ paddingBottom: 5 }}>
                <Bubble
                  first
                  last
                  showSender
                  networks={props.networks}
                  message={message(MessageSchema, {
                    network: m.network,
                    body,
                    senderName: m.name,
                    senderPersonId: m.personId,
                    translation: {},
                  })}
                />
              </View>
            ),
        )}
      </View>
    </Card>
  );
}

/** Selects people. The rows have boxes when the user can select many. */
export function PeopleSheet(props: {
  people: PersonChat[];
  networks: Network[];
  chosen?: string[];
  onPress: (c: PersonChat) => void;
  onClose: () => void;
  footer?: ReactNode;
}) {
  const { chosen } = props;
  const [search, setSearch] = useState("");
  const text = search.trim().toLowerCase();
  const shown = props.people.filter((c) => (text ? c.title.toLowerCase().includes(text) : c.lastAt));
  return (
    <Sheet title="Add a person" onClose={props.onClose} footer={props.footer}>
      <Field
        label="Find a person"
        hideLabel
        icon={Search}
        placeholder="Find a person"
        value={search}
        onChangeText={setSearch}
      />
      {shown.length > 0 ? (
        <Card>
          {shown.map((c) => {
            const places = c.networks.map((n) => labelOf(props.networks, n)).join(", ");
            const row = {
              title: c.title,
              subtitle: places,
              hint: `Member ${c.title}, ${places}`,
              left: <Avatar name={c.title} of={c.target} size={40} />,
              onPress: () => props.onPress(c),
            };
            return chosen ? (
              <CheckRow key={c.target.value} high on={chosen.includes(c.target.value)} {...row} />
            ) : (
              <ListRow key={c.target.value} {...row} />
            );
          })}
        </Card>
      ) : (
        <T muted>No person matches this search.</T>
      )}
    </Sheet>
  );
}

/** Shows each message of a relay before it leaves. */
export function NoticesSheet(props: {
  title: string;
  note: string;
  warnings?: string[];
  notices: TeamNotice[];
  networks: Network[];
  error?: string;
  button: string;
  danger?: boolean;
  busy: boolean;
  onSend: () => void;
  onClose: () => void;
  children?: ReactNode;
}) {
  return (
    <Sheet
      title={props.title}
      onClose={props.onClose}
      footer={
        <Button
          wide
          kind={props.danger ? "danger" : "solid"}
          disabled={props.busy}
          label={props.button}
          onPress={props.onSend}
        />
      }
    >
      <T muted>{props.note}</T>
      {props.children}
      {props.warnings?.map((w) => (
        <Notice key={w} title={w} />
      ))}
      {props.notices.map((n) => (
        <View key={`${n.network}${n.recipient}`} style={{ gap: 4 }}>
          <Row gap={7}>
            <Net network={n.network} next />
            <T size={13} muted>
              To {n.recipient} by {labelOf(props.networks, n.network)}
            </T>
          </Row>
          <BubbleText kind="waits">{n.body}</BubbleText>
        </View>
      ))}
      <ErrorText text={props.error} />
    </Sheet>
  );
}
