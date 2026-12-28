import { useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import {
  ChangeKind,
  type Chat,
  type Network,
  type PreviewTeamResponse,
  TeamMode,
} from "./gen/tutti/v1/tutti_pb";
import { Check } from "./icons";
import { useTheme } from "./theme";
import { Avatar, Button, Card, Chip, ErrorText, Field, Glyph, ListRow, Row, Section, Sheet, T } from "./ui";

export function NewTeamSheet(props: {
  networks: Network[];
  onClose: () => void;
  onCreated: (teamId: string) => void;
}) {
  const t = useTheme();
  const { data } = useLive("chats", [ChangeKind.DIRECTORY], () => api.listChats({}));
  const [name, setName] = useState("");
  // The key is a person ID. The value is a network, or empty for automatic.
  const [members, setMembers] = useState<Record<string, string>>({});
  const [preview, setPreview] = useState<PreviewTeamResponse>();
  const { run, error, busy } = useAction();
  const people = (data?.chats ?? []).filter(
    (c): c is Chat & { target: { case: "personId"; value: string } } => c.target.case === "personId",
  );
  const input = {
    name,
    members: Object.entries(members).map(([personId, network]) => ({ personId, network })),
  };
  const change = (next: Record<string, string>) => {
    setMembers(next);
    setPreview(undefined); // The preview must always show the real result.
  };
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  return (
    <Sheet title="New team" onClose={props.onClose}>
      <Card padded>
        <Field
          label="Team name"
          value={name}
          onChangeText={(v) => {
            setName(v);
            setPreview(undefined);
          }}
        />
      </Card>
      <Section title="Members">
        <Card>
          {people.map((c) => {
            const id = c.target.value;
            const selected = id in members;
            const places = c.networks.map(label).join(", ");
            return (
              <View key={id}>
                <ListRow
                  left={<Avatar name={c.title} networks={c.networks} size={38} />}
                  title={c.title}
                  subtitle={places}
                  hint={`Member ${c.title}, ${places}`}
                  selected={selected}
                  right={
                    <View
                      style={{
                        width: 24,
                        height: 24,
                        borderRadius: 12,
                        borderWidth: selected ? 0 : 2,
                        borderColor: t.line,
                        backgroundColor: selected ? t.ink : "transparent",
                        alignItems: "center",
                        justifyContent: "center",
                      }}
                    >
                      {selected && <Check size={15} color={t.onInk} strokeWidth={3} />}
                    </View>
                  }
                  onPress={() => {
                    const { [id]: _, ...rest } = members;
                    change(selected ? rest : { ...members, [id]: "" });
                  }}
                />
                {selected && c.networks.length > 1 && (
                  <View style={{ paddingLeft: 64, paddingRight: 14, paddingBottom: 12 }}>
                    <Row gap={6}>
                      {["", ...c.networks].map((n) => (
                        <Chip
                          key={n}
                          label={n ? label(n) : "Automatic"}
                          hint={`Reach ${c.title} by ${n ? label(n) : "automatic choice"}`}
                          network={n || undefined}
                          selected={members[id] === n}
                          onPress={() => change({ ...members, [id]: n })}
                        />
                      ))}
                    </Row>
                  </View>
                )}
              </View>
            );
          })}
        </Card>
      </Section>
      {!preview && (
        <Button
          kind="solid"
          label="Preview"
          disabled={busy || !name.trim() || input.members.length < 2}
          onPress={() => void run(async () => setPreview(await api.previewTeam(input)))}
        />
      )}
      {preview && (
        <Section title={preview.mode === TeamMode.RELAY ? "Relay between networks" : "One real group"}>
          <T>
            {preview.mode === TeamMode.RELAY
              ? "The members do not share a network, so Tutti copies the messages between them."
              : `Tutti creates a group on ${label(preview.members[0]?.network ?? "")}.`}
          </T>
          {preview.warnings.map((w) => (
            <T key={w} bold>
              {w}
            </T>
          ))}
          {preview.notices.length > 0 && (
            <Card>
              {preview.notices.map((n) => (
                <View key={`${n.network}${n.recipient}`} style={{ padding: 14, gap: 4 }}>
                  <Row gap={6}>
                    <Glyph network={n.network} />
                    <T size={13} muted>
                      {n.recipient} receives by {label(n.network)}:
                    </T>
                  </Row>
                  <T size={14}>{n.body}</T>
                </View>
              ))}
            </Card>
          )}
          <Button
            kind="solid"
            disabled={busy}
            label={preview.mode === TeamMode.RELAY ? "Send these messages and start" : "Create group"}
            onPress={() =>
              void run(async () => {
                const r = await api.createTeam({ ...input, acceptRelay: preview.mode === TeamMode.RELAY });
                if (r.team) props.onCreated(r.team.id);
              })
            }
          />
        </Section>
      )}
      <ErrorText text={error} />
    </Sheet>
  );
}
