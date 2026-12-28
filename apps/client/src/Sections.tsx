import { useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { ChangeKind, type Chat, type Section as ChatSection, type Network } from "./gen/tutti/v1/tutti_pb";
import { Down, Pencil, Up } from "./icons";
import { Button, Card, Chip, ErrorText, Field, IconButton, ListRow, Row, Select, Sheet, T } from "./ui";

export const useSections = () =>
  useLive("sections", [ChangeKind.DIRECTORY], () => api.listSections({})).data?.sections ?? [];

/** Makes the sections of the chat list. */
export function SectionsSheet(props: { chats: Chat[]; networks: Network[]; onClose: () => void }) {
  const sections = useSections();
  const [name, setName] = useState("");
  const [open, setOpen] = useState<string>();
  const { run, error, busy } = useAction();
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  const about = (s: ChatSection) => {
    const n = props.chats.filter((c) => c.lastAt && c.sectionId === s.id).length;
    const count = n === 1 ? "1 chat" : `${n} chats`;
    return s.networks.length > 0 ? `${count}. ${s.networks.map(label).join(" and ")} chats go here.` : count;
  };
  const move = (at: number, by: number) => {
    const ids = sections.map((s) => s.id);
    const [id] = ids.splice(at, 1);
    if (id) ids.splice(at + by, 0, id);
    void run(() => api.orderSections({ sectionIds: ids }));
  };
  const add = () =>
    void run(() => api.saveSection({ section: { name: name.trim() } })).then((ok) => ok && setName(""));
  const now = sections.find((s) => s.id === open);
  return (
    <Sheet title="Sections" onClose={props.onClose}>
      <ErrorText text={error} />
      <T size={14} muted>
        A section groups chats in the list. The pinned chats are always first.
      </T>
      {sections.length > 0 && (
        <Card>
          {sections.map((s, i) => (
            <ListRow
              key={s.id}
              left={<T size={18}>{s.emoji || "•"}</T>}
              title={s.name}
              subtitle={about(s)}
              right={
                <Row gap={0} wrap={false}>
                  <IconButton
                    label={`Move ${s.name} up`}
                    icon={Up}
                    size={38}
                    disabled={busy || i === 0}
                    onPress={() => move(i, -1)}
                  />
                  <IconButton
                    label={`Move ${s.name} down`}
                    icon={Down}
                    size={38}
                    disabled={busy || i === sections.length - 1}
                    onPress={() => move(i, 1)}
                  />
                  <IconButton
                    label={`Change ${s.name}`}
                    icon={Pencil}
                    size={38}
                    active={open === s.id}
                    onPress={() => setOpen(open === s.id ? undefined : s.id)}
                  />
                </Row>
              }
            />
          ))}
        </Card>
      )}
      {now && <Edit key={now.id} section={now} networks={props.networks} onDone={() => setOpen(undefined)} />}
      <View style={{ flexDirection: "row", gap: 8 }}>
        <Field
          label="Name of a new section"
          hideLabel
          placeholder="Name a new section"
          value={name}
          onChangeText={setName}
          onSubmitEditing={() => name.trim() && add()}
        />
        <Button label="Add" hint="Add the section" disabled={busy || !name.trim()} onPress={add} />
      </View>
    </Sheet>
  );
}

function Edit(props: { section: ChatSection; networks: Network[]; onDone: () => void }) {
  const { section: s } = props;
  const [name, setName] = useState(s.name);
  const [emoji, setEmoji] = useState(s.emoji);
  const [networks, setNetworks] = useState(s.networks);
  const { run, error, busy } = useAction();
  return (
    <View role="region" aria-label={`Section ${s.name}`} style={{ gap: 14 }}>
      <View style={{ flexDirection: "row", gap: 8 }}>
        <View style={{ width: 130 }}>
          <Field label="Emoji" value={emoji} onChangeText={setEmoji} />
        </View>
        <Field label="Section name" value={name} onChangeText={setName} />
      </View>
      <View style={{ gap: 6 }}>
        <T size={14} weight="medium">
          New chats from
        </T>
        <Row gap={6}>
          {props.networks.map((n) => (
            <Chip
              key={n.id}
              label={n.label}
              hint={`Chats from ${n.label}`}
              network={n.id}
              selected={networks.includes(n.id)}
              onPress={() =>
                setNetworks(
                  networks.includes(n.id) ? networks.filter((x) => x !== n.id) : [...networks, n.id],
                )
              }
            />
          ))}
        </Row>
        <T size={13} muted>
          A chat that you move yourself stays where you put it.
        </T>
      </View>
      <Row>
        <Button
          kind="solid"
          label="Save section"
          disabled={busy || !name.trim()}
          onPress={() =>
            void run(() =>
              api.saveSection({ section: { id: s.id, name: name.trim(), emoji: emoji.trim(), networks } }),
            ).then((ok) => ok && props.onDone())
          }
        />
        <Button
          kind="quiet"
          danger
          label="Delete section"
          disabled={busy}
          onPress={() =>
            void run(() => api.deleteSection({ sectionId: s.id })).then((ok) => ok && props.onDone())
          }
        />
      </Row>
      <ErrorText text={error} />
    </View>
  );
}

/** Moves one chat to a section. */
export function SectionSelect(props: { chat: Chat; run: (f: () => Promise<unknown>) => unknown }) {
  const sections = useSections();
  const { chat } = props;
  const target = chat.target as { case: "personId"; value: string };
  return (
    <Select
      label="Section"
      value={chat.sectionId}
      onChange={(id) =>
        void props.run(() =>
          api.setChatSection(id === "automatic" ? { target, automatic: true } : { target, sectionId: id }),
        )
      }
      options={[
        { label: "No section", value: "" },
        ...sections.map((s) => ({ label: `${s.emoji} ${s.name}`.trim(), value: s.id })),
        { label: "Let the network decide", value: "automatic" },
      ]}
    />
  );
}
