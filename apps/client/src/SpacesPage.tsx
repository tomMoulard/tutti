import { create } from "@bufbuild/protobuf";
import { useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { api } from "./api";
import { ClosedSpace, type Settings, type Space, SpaceSchema } from "./gen/tutti/v1/tutti_pb";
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
import { editSpaces, SpaceChoice, useSpaces } from "./Spaces";

const marks = [
  { label: "Nothing", value: ClosedSpace.UNSPECIFIED },
  { label: "A dot", value: ClosedSpace.DOT },
  { label: "A number", value: ClosedSpace.NUMBER },
];

export function SpacesPage(props: { settings: Settings; set: SetOptions; error?: string }) {
  const { settings: s, set } = props;
  const { spaces, change, error } = useSpaces();
  const { networks } = useAccounts();
  const [edit, setEdit] = useState<Space>();
  const accounts = networks.flatMap((n) => n.accounts);
  const reach = useReach();
  const phone = useWindowDimensions().width < 600;
  const save = (id: string, edit: (x: Space) => Partial<Space>) =>
    change(() => editSpaces((x) => (x.id === id ? { ...x, ...edit(x) } : x)));
  return (
    <>
      <Column>
        <ErrorText text={props.error || error} />
        <Section
          title="Your spaces"
          note="A space holds some of your accounts. When you are in one, you see nothing of the others: no chats, no numbers, no notifications."
        >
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
            <ListRow title="Add a space" onPress={() => setEdit(create(SpaceSchema))} />
          </Card>
        </Section>
        {spaces.length > 0 && accounts.length > 0 && (
          <Section title="Networks">
            <Card>
              {accounts.map((a) => (
                <OptionRow
                  key={a.id}
                  below={phone}
                  left={<Net network={a.network} />}
                  title={a.label}
                  subtitle={nameOf(a)}
                  name={`Space of ${a.label}, ${nameOf(a)}`}
                >
                  <View style={phone && { marginLeft: 34, alignItems: "flex-start" }}>
                    <SpaceChoice account={a} />
                  </View>
                </OptionRow>
              ))}
            </Card>
            <T size={14} muted>
              New accounts ask which space they go to. All its chats go with it. An account can show in more
              than one space, and one without a space shows only in “Everything”.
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
              {spaces.map((x) => (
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

/** The name and the hours of a space. A space without an ID is new. */
function SpaceSheet(props: { space: Space; onClose: () => void }) {
  const { space, onClose } = props;
  const { change, error } = useSpaces();
  const [name, setName] = useState(space.name);
  const [hours, setHours] = useState(space.hours);
  const save = () =>
    change(
      () =>
        space.id
          ? editSpaces((s) => (s.id === space.id ? { ...s, name, hours } : s))
          : api.saveSpace({ space: { ...space, name, hours } }),
      onClose,
    );
  return (
    <Sheet title={space.name || "Add a space"} onClose={onClose}>
      <Field
        label="Name"
        placeholder="Work"
        maxLength={40}
        autoFocus
        value={name}
        onChangeText={setName}
        onSubmitEditing={() => name.trim() && save()}
      />
      <HoursCard name={name.trim() || "the space"} hours={hours} onChange={setHours} />
      <ErrorText text={error} />
      <SheetButtons>
        {space.id !== "" && (
          <Button
            kind="danger"
            label="Delete the space"
            onPress={() => change(() => api.deleteSpace({ spaceId: space.id }), onClose)}
          />
        )}
        <Button kind="solid" label="Save" disabled={!name.trim()} onPress={save} />
      </SheetButtons>
      {space.id !== "" && (
        <T size={14} muted>
          Without the space, its accounts and their chats stay in Tutti. Its workflows stop, and its
          conversation with the assistant goes.
        </T>
      )}
    </Sheet>
  );
}
