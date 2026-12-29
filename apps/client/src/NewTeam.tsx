import { useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { ChangeKind, type Chat, type Network, TeamMode } from "./gen/tutti/v1/tutti_pb";
import { Search } from "./icons";
import { useTheme } from "./theme";
import {
  Avatar,
  Button,
  Card,
  CheckBox,
  Column,
  ErrorText,
  Field,
  Header,
  ListRow,
  Net,
  Page,
  Row,
  Section,
  Select,
  T,
} from "./ui";

type PersonChat = Chat & { target: { case: "personId"; value: string } };

export function NewTeamPage(props: {
  networks: Network[];
  onBack: () => void;
  onCreated: (teamId: string) => void;
}) {
  const t = useTheme();
  const { data } = useLive("chats", [ChangeKind.DIRECTORY], (hub) => hub.listChats({}));
  const [name, setName] = useState("");
  const [search, setSearch] = useState("");
  // A long list pushes the preview off the screen of a phone.
  const [all, setAll] = useState(false);
  // The key is a person ID. The value is a network, or empty for automatic.
  const [members, setMembers] = useState<Record<string, string>>({});
  const { run, error, busy } = useAction();
  const people = (data?.chats ?? []).filter((c): c is PersonChat => c.target.case === "personId");
  const text = search.trim().toLowerCase();
  const shown = people.filter((c) => c.target.value in members || c.title.toLowerCase().includes(text));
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
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  const create = () =>
    void run(async () => {
      const r = await api.createTeam({ ...input, acceptRelay: relay });
      if (r.team) props.onCreated(r.team.id);
    });
  return (
    <View style={{ flex: 1 }}>
      <Header title="New team" onBack={props.onBack} />
      <Page>
        <Column>
          <Field
            label="Team name"
            placeholder="For example, Studio move"
            value={name}
            onChangeText={setName}
          />
          <Section title="People" note="Each person can stay on their own network.">
            <Card>
              <View style={{ padding: 12 }}>
                <Field
                  label="Find a person"
                  hideLabel
                  icon={Search}
                  placeholder="Find a person"
                  value={search}
                  onChangeText={setSearch}
                />
              </View>
              {(all || text ? shown : shown.filter((c, i) => i < 8 || c.target.value in members)).map((c) => {
                const id = c.target.value;
                const selected = id in members;
                const places = c.networks.map(label).join(", ");
                return (
                  <View
                    key={id}
                    style={{
                      flexDirection: "row",
                      alignItems: "center",
                      backgroundColor: selected ? t.soft : "transparent",
                    }}
                  >
                    <View style={{ flex: 1, minWidth: 0 }}>
                      <ListRow
                        left={
                          <>
                            <CheckBox on={selected} />
                            <Avatar name={c.title} of={c.target} size={40} />
                          </>
                        }
                        title={c.title}
                        subtitle={places}
                        hint={`Member ${c.title}, ${places}`}
                        selected={selected}
                        onPress={() => {
                          const { [id]: _, ...rest } = members;
                          setMembers(selected ? rest : { ...members, [id]: "" });
                        }}
                      />
                    </View>
                    {selected && c.networks.length > 1 && (
                      <View style={{ paddingHorizontal: 12 }}>
                        <Select
                          label={`Network for ${c.title}`}
                          value={members[id] ?? ""}
                          onChange={(n) => setMembers({ ...members, [id]: n })}
                          options={[
                            { label: "Automatic", value: "" },
                            ...c.networks.map((n) => ({ label: label(n), value: n, network: n })),
                          ]}
                        />
                      </View>
                    )}
                  </View>
                );
              })}
              {!all && !text && shown.length > 8 && (
                <ListRow opens title={`Show all ${shown.length} people`} onPress={() => setAll(true)} />
              )}
            </Card>
          </Section>
        </Column>
        <Column>
          <Section
            title="Preview"
            note={
              !preview
                ? "Enter a name and select two people or more."
                : relay
                  ? "These people do not share a network, so Tutti copies the messages between them."
                  : `Tutti creates a group on ${label(preview.members[0]?.network ?? "")}.`
            }
          >
            {preview && (
              <>
                {preview.warnings.map((w) => (
                  <View key={w} style={{ padding: 14, borderRadius: t.radius, backgroundColor: t.soft }}>
                    <T weight="medium">{w}</T>
                  </View>
                ))}
                <Card>
                  {preview.members.map((m) => (
                    <ListRow
                      key={m.personId}
                      left={<Net network={m.network} next />}
                      title={m.name}
                      subtitle={`By ${label(m.network)}`}
                    />
                  ))}
                </Card>
                {preview.notices.length > 0 && (
                  <Section title="First message" note="Each person gets it when you start the team.">
                    {preview.notices.map((n) => (
                      <View key={`${n.network}${n.recipient}`} style={{ gap: 4 }}>
                        <Row gap={7}>
                          <Net network={n.network} next />
                          <T size={13} muted>
                            To {n.recipient} by {label(n.network)}
                          </T>
                        </Row>
                        <View
                          style={{
                            borderRadius: t.radius,
                            borderWidth: 1.5,
                            borderColor: t.strong,
                            paddingHorizontal: 14,
                            paddingVertical: 10,
                          }}
                        >
                          <T>{n.body}</T>
                        </View>
                      </View>
                    ))}
                  </Section>
                )}
                <Button
                  wide
                  kind="solid"
                  disabled={busy}
                  label={relay ? "Send these messages and start" : "Create group"}
                  onPress={create}
                />
              </>
            )}
            <ErrorText text={error || previewError} />
          </Section>
        </Column>
      </Page>
    </View>
  );
}
