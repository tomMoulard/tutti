import { useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { api } from "./api";
import { ClosedSpace, type Settings, type Space } from "./gen/tutti/v1/tutti_pb";
import { aboutSpace, HoursCard, spacesWithHours } from "./Hours";
import {
  Button,
  Card,
  Column,
  ErrorText,
  Field,
  ListRow,
  Net,
  OptionRow,
  Row,
  Section,
  Segments,
  Sheet,
  SheetButtons,
  SwitchRow,
  T,
} from "./kit";
import { nameOf, useAccounts } from "./NetworksPage";
import { useReach } from "./Reach";
import type { SetOptions } from "./Settings";
import { editSpaces, SpaceChoice, startNames, useSpaces } from "./Spaces";

const marks = [
  { label: "Nothing", value: ClosedSpace.UNSPECIFIED },
  { label: "A dot", value: ClosedSpace.DOT },
  { label: "A number", value: ClosedSpace.NUMBER },
];

/** A space that asks for the passkey keeps its switch. Without one, the first space with hours has it. */
function spacesWithLock(spaces: Space[]): Space[] {
  const locked = spaces.filter((s) => s.askPasskey);
  return locked.length > 0 ? locked : spacesWithHours(spaces).slice(0, 1);
}

/** The first usual name that is free. The user changes it in the row of the space. */
function newName(spaces: Space[]): string {
  const taken = new Set(spaces.map((s) => s.name));
  const names = [...startNames, "Side project"];
  for (let n = 2; n <= spaces.length + 1; n++) names.push(`Side project ${n}`);
  return names.find((name) => !taken.has(name)) ?? "";
}

export function SpacesPage(props: { settings: Settings; set: SetOptions; error?: string }) {
  const { settings: s, set } = props;
  const { spaces, change, error } = useSpaces();
  const { networks } = useAccounts();
  const [edit, setEdit] = useState<Space>();
  const accounts = networks.flatMap((n) => n.accounts);
  const reach = useReach();
  const phone = useWindowDimensions().width < 600;
  const add = () =>
    change(async () => {
      // After two quick presses, the list on the screen does not have the first space yet.
      const { spaces } = await api.listSpaces({});
      await api.saveSpace({ space: { name: newName(spaces) } });
    });
  const save = (id: string, edit: (x: Space) => Partial<Space>) =>
    change(() => editSpaces((x) => (x.id === id ? { ...x, ...edit(x) } : x)));
  return (
    <>
      <Column>
        <ErrorText text={props.error || error} />
        <Section title="Your spaces">
          <Card>
            {spaces.map((x) => (
              <ListRow
                key={x.id}
                title={x.name}
                subtitle={aboutSpace(x, spaces)}
                opens
                onPress={() => setEdit(x)}
              />
            ))}
            <Row>
              <Button kind="quiet" label="Add a space" onPress={add} />
            </Row>
          </Card>
        </Section>
        {spaces.length > 0 && accounts.length > 0 && (
          <Section title="Networks">
            <Card>
              {accounts.map((a) => (
                <OptionRow
                  key={a.id}
                  left={<Net network={a.network} />}
                  title={a.label}
                  subtitle={nameOf(a)}
                  name={`Space of ${a.label}, ${nameOf(a)}`}
                >
                  <View style={phone && { width: "100%", paddingLeft: 34, alignItems: "flex-start" }}>
                    <SpaceChoice account={a} />
                  </View>
                </OptionRow>
              ))}
            </Card>
            <T size={14} muted>
              New accounts ask which space they go to. All its chats go with it. Turn on both, and they show
              in both.
            </T>
          </Section>
        )}
      </Column>
      {spaces.length > 0 && (
        <Column>
          {spacesWithHours(spaces).map((x) => (
            <Section key={x.id} title={`Hours of ${x.name}`}>
              <HoursCard
                name={x.name}
                hours={x.hours}
                onChange={(edit) => save(x.id, ({ hours }) => ({ hours: edit(hours) }))}
              />
            </Section>
          ))}
          <Section title="When a space is closed">
            <Card>
              <OptionRow below title="Outside its hours">
                <Segments
                  fill
                  options={marks}
                  value={s.closedSpace}
                  onChange={(closedSpace) => set({ closedSpace })}
                />
                <T size={14} muted>
                  What you see of a space that is closed. Its messages still arrive.
                </T>
              </OptionRow>
              <ListRow
                title="Who can still reach you"
                subtitle="In every space"
                right={
                  <T size={14} muted lines={2} style={{ maxWidth: 180 }}>
                    {reach.names}
                  </T>
                }
                onPress={reach.change}
              />
              {spacesWithLock(spaces).map((x) => (
                <SwitchRow
                  key={x.id}
                  title={`Ask for my passkey to open ${x.name}`}
                  on={x.askPasskey}
                  onChange={(askPasskey) => save(x.id, () => ({ askPasskey }))}
                />
              ))}
              <SwitchRow
                title="Show “Everything” in the menu"
                subtitle={spaces.length === 2 ? "Both spaces in one list" : "All spaces in one list"}
                on={!s.hideEverything}
                onChange={(on) => set({ hideEverything: !on })}
              />
            </Card>
          </Section>
        </Column>
      )}
      {reach.sheet}
      {edit && <SpaceSheet space={edit} onClose={() => setEdit(undefined)} />}
    </>
  );
}

/** The name and the hours of a space. */
function SpaceSheet(props: { space: Space; onClose: () => void }) {
  const { space, onClose } = props;
  const { change, error } = useSpaces();
  const [name, setName] = useState(space.name);
  const [hours, setHours] = useState(space.hours);
  const save = () =>
    change(() => editSpaces((s) => (s.id === space.id ? { ...s, name, hours } : s)), onClose);
  return (
    <Sheet title={space.name} onClose={onClose}>
      <Field
        label="Name"
        maxLength={40}
        autoFocus
        value={name}
        onChangeText={setName}
        onSubmitEditing={() => name.trim() && save()}
      />
      <HoursCard name={name.trim() || "the space"} hours={hours} onChange={setHours} />
      <ErrorText text={error} />
      <SheetButtons>
        <Button
          kind="danger"
          label="Delete the space"
          onPress={() => change(() => api.deleteSpace({ spaceId: space.id }), onClose)}
        />
        <Button kind="solid" label="Save" disabled={!name.trim()} onPress={save} />
      </SheetButtons>
      <T size={14} muted>
        Without the space, its accounts and their chats stay in Tutti. Its workflows stop, and its
        conversation with the assistant goes.
      </T>
    </Sheet>
  );
}
