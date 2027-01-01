import { type ReactNode, useRef, useState } from "react";
import { ScrollView, useWindowDimensions, View } from "react-native";
import { api, useAction, useLive } from "./api";
import {
  ChangeKind,
  type Chat,
  type Contact,
  type Identity,
  type MergeSuggestion,
  type Network,
  type Person,
} from "./gen/tutti/v1/tutti_pb";
import { Merge as MergeIcon, Person as PersonIcon, Search } from "./icons";
import {
  Avatar,
  Button,
  Card,
  CheckBox,
  ErrorText,
  Field,
  ListRow,
  Net,
  PlaceRow,
  Row,
  Section,
  Sheet,
  T,
} from "./kit";
import { Bubble } from "./Messages";
import { firstName } from "./names";
import { spaced } from "./phone";
import { placeName } from "./targets";
import { corners, useTheme } from "./theme";
import { offerUndo } from "./undo";

/** A number or an address has no first name. */
const firstNameOf = (name: string) => (/^\+?\d|@/.test(name) ? "" : firstName(name));

const networksOf = (list: Identity[]) => [...new Set(list.map((i) => i.network))];

/** Merges people, and shows the way back. */
async function merge(keep: { id: string; name: string }, others: string[]) {
  const [mergePersonId = "", ...morePersonIds] = others;
  const { mergeIds } = await api.mergePersons({ keepPersonId: keep.id, mergePersonId, morePersonIds });
  offerUndo({
    text: `Merged into one chat with ${firstNameOf(keep.name) || keep.name}.`,
    label: "Undo the merge",
    always: true,
    run: async () => {
      for (const mergeId of [...mergeIds].reverse()) await api.undoMerge({ mergeId });
    },
  });
}

/** Gives one address its own chat again, and shows the way back. */
export async function split(personId: string, identity: Identity, network: string) {
  const { personId: other } = await api.splitPerson({ personId, identityId: identity.id });
  offerUndo({
    text: `${network} has its own chat now.`,
    label: "Undo the split",
    always: true,
    run: () => api.mergePersons({ keepPersonId: personId, mergePersonId: other }),
  });
}

/** A row above the chats, which opens the question about each suggestion. */
export function SamePerson(props: { networks: Network[] }) {
  const t = useTheme();
  const { data } = useLive("suggestions", [ChangeKind.CHAT, ChangeKind.DIRECTORY], (hub) =>
    hub.listMergeSuggestions({}),
  );
  const { run, error, busy } = useAction();
  const [open, setOpen] = useState(false);
  const [preview, setPreview] = useState<MergeSuggestion>();
  const list = data?.suggestions ?? [];
  // Each answer makes the list shorter, and the count goes on.
  const most = useRef(0);
  most.current = list.length === 0 ? 0 : Math.max(most.current, list.length);
  const { keep, merge: other } = list[0] ?? {};
  const sheet = preview?.keep && (
    <MergeSheet
      person={preview.keep}
      with={[preview.merge?.id ?? ""]}
      networks={props.networks}
      onClose={() => setPreview(undefined)}
    />
  );
  if (!keep || !other) return sheet;
  return (
    <>
      <PlaceRow
        label="Same person?"
        icon={MergeIcon}
        note={`${list.length} to check`}
        expanded={open}
        onPress={() => setOpen(!open)}
      />
      {open && (
        <View
          role="region"
          aria-label="Is this the same person?"
          style={{
            marginTop: 2,
            marginHorizontal: 4,
            marginBottom: 6,
            padding: 12,
            gap: 10,
            borderRadius: corners.bar,
            borderWidth: 1,
            borderColor: t.edge,
            backgroundColor: t.surface,
          }}
        >
          <View style={{ gap: 4 }}>
            <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
              <T bold style={{ flex: 1 }}>
                Is this the same person?
              </T>
              <T size={13} muted>
                {most.current - list.length + 1} of {most.current}
              </T>
            </View>
            <View style={{ flexDirection: "row", flexWrap: "wrap", columnGap: 6, rowGap: 4 }}>
              {[keep, other].map((p) => (
                <View
                  key={p.id}
                  style={{ flexDirection: "row", alignItems: "center", gap: 6, flexShrink: 1, minWidth: 0 }}
                >
                  {networksOf(p.identities).map((n) => (
                    <Net key={n} network={n} />
                  ))}
                  <T size={14} muted lines={1} style={{ flexShrink: 1 }}>
                    {p.name}
                  </T>
                </View>
              ))}
            </View>
          </View>
          <ErrorText text={error} />
          <View style={{ flexDirection: "row", gap: 8 }}>
            <View style={{ flex: 1 }}>
              <Button
                wide
                kind="solid"
                label="Merge"
                disabled={busy}
                onPress={() => void run(() => merge(keep, [other.id]))}
              />
            </View>
            <View style={{ flex: 1 }}>
              <Button wide label="Preview" onPress={() => setPreview(list[0])} />
            </View>
          </View>
          <Button
            wide
            kind="quiet"
            label="Not the same person"
            disabled={busy}
            onPress={() =>
              void run(() => api.dismissMergeSuggestion({ personId: keep.id, otherPersonId: other.id }))
            }
          />
        </View>
      )}
      {sheet}
    </>
  );
}

type Entry = { id: string; name: string; text: string; identities: Identity[] };

const sentence = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

/** Selects the other chats of one person, and shows the result before the merge. */
export function MergeSheet(props: {
  person: Pick<Person, "id" | "name">;
  /** The persons that are selected at the start. */
  with?: string[];
  networks: Network[];
  onClose: () => void;
}) {
  const t = useTheme();
  const { person } = props;
  const wide = useWindowDimensions().width >= 820;
  const [chosen, setChosen] = useState<string[]>(props.with ?? []);
  const [search, setSearch] = useState("");
  const { run, error, busy } = useAction();
  const { data: chats } = useLive("chats", [ChangeKind.CHAT, ChangeKind.DIRECTORY], (hub) =>
    hub.listChats({}),
  );
  const { data: suggested } = useLive(
    `suggestions/${person.id}`,
    [ChangeKind.CHAT, ChangeKind.DIRECTORY],
    (hub) => hub.listMergeSuggestions({ personId: person.id }),
  );
  const { data: contacts } = useLive(`contact/${person.id}`, [ChangeKind.DIRECTORY], (hub) =>
    hub.listContacts({ personId: person.id }),
  );
  const { data: preview, error: previewError } = useLive(
    `merge/${person.id}/${chosen.join()}`,
    [ChangeKind.CHAT, ChangeKind.DIRECTORY],
    async (hub) =>
      chosen.length > 0
        ? (await hub.previewMerge({ keepPersonId: person.id, personIds: chosen, limit: 5 })).chat
        : hub.getPersonChat({ personId: person.id, limit: 5 }),
  );
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  const text = search.trim().toLowerCase();
  const digits = text.replace(/[\s().-]/g, "");
  const matches = (e: Entry) =>
    [e.name, ...e.identities.flatMap((i) => [i.address, i.displayName, i.phone, i.email])].some((x) => {
      const value = x.toLowerCase();
      return value.includes(text) || (digits !== "" && value.replace(/\s/g, "").includes(digits));
    });
  const probable: Entry[] = (suggested?.suggestions ?? []).flatMap((s) =>
    s.merge
      ? [{ id: s.merge.id, name: s.merge.name, text: sentence(s.reason), identities: s.merge.identities }]
      : [],
  );
  const others: Entry[] = (chats?.chats ?? [])
    .filter((c): c is Chat & { target: { case: "personId"; value: string } } => c.target.case === "personId")
    .filter((c) => c.target.value !== person.id && !probable.some((p) => p.id === c.target.value))
    .filter((c) => chosen.includes(c.target.value) || text || c.lastAt)
    .map((c) => ({
      id: c.target.value,
      name: c.title,
      text: c.networks.length > 1 ? `${c.networks.length} networks` : c.networks.map(label).join(),
      identities: c.identities,
    }));
  // What the user selected stays on the screen during a search.
  const shown = (list: Entry[], most: number) => {
    const on = list.filter((e) => chosen.includes(e.id));
    const rest = list.filter((e) => !chosen.includes(e.id) && matches(e));
    return [...on, ...rest.slice(0, text ? 20 : most)];
  };
  const name = firstNameOf(person.name);
  const icons = (all: Identity[]) => (
    <Row gap={4} wrap={false}>
      {networksOf(all).map((n) => (
        <Net key={n} network={n} />
      ))}
    </Row>
  );
  const row = (e: Entry, right?: ReactNode) => {
    const on = chosen.includes(e.id);
    return (
      <ListRow
        key={e.id}
        left={
          <>
            <CheckBox on={on} />
            <Avatar name={e.name} of={{ case: "personId", value: e.id }} size={40} selected={on} />
          </>
        }
        title={e.name}
        subtitle={e.text}
        hint={`Merge ${e.name}, ${networksOf(e.identities).map(label).join(", ")}`}
        right={right}
        selected={on}
        onPress={() => setChosen(on ? chosen.filter((x) => x !== e.id) : [...chosen, e.id])}
      />
    );
  };
  const first = shown(probable, wide ? 8 : 3).map((e) => row(e, icons(e.identities)));
  // On a phone, a long list hides the result, so only the search shows the other chats.
  const rest = shown(others, wide ? 2 : 0).map((e) => row(e));
  const known = (contacts?.contacts ?? []).filter((c) => !c.madeHere);
  const after = preview?.person;
  const next = after?.identities.find((i) => i.id === preview?.defaultIdentityId);
  const added = new Set(
    [...probable, ...others]
      .filter((e) => chosen.includes(e.id))
      .flatMap((e) => e.identities.map((i) => i.id)),
  );
  return (
    <Sheet title={`Merge with ${person.name}`} width={wide ? 900 : undefined} onClose={props.onClose}>
      <View style={{ flexDirection: wide ? "row" : "column", gap: wide ? 28 : 18 }}>
        <View style={{ flex: wide ? 1 : undefined, minWidth: 0, gap: 18 }}>
          <Field
            label="Search a name, number or address"
            hideLabel
            icon={Search}
            placeholder="Search a name, number or address"
            value={search}
            onChangeText={setSearch}
          />
          {first.length > 0 && (
            <Section title={name ? `Probably ${name} too` : "Probably the same person"}>
              <Card>{first}</Card>
            </Section>
          )}
          {known.length > 0 && (
            <Section title="Also in your contacts" note="Tutti only reads them. It does not change them.">
              <Card>
                {known.map((c) => (
                  <ContactRow key={c.id} contact={c} identities={after?.identities ?? []} />
                ))}
              </Card>
            </Section>
          )}
          {rest.length > 0 && (
            <Section title="Other chats">
              <Card>{rest}</Card>
            </Section>
          )}
          {text !== "" && first.length === 0 && rest.length === 0 && (
            <T muted>No person matches this search.</T>
          )}
        </View>
        <View style={{ flex: wide ? 1 : undefined, minWidth: 0, gap: 18 }}>
          <Section title="After the merge">
            {preview && after && (
              <Card>
                <View
                  style={{
                    flexDirection: "row",
                    alignItems: "center",
                    gap: 12,
                    padding: 12,
                    paddingHorizontal: 16,
                  }}
                >
                  <Avatar name={after.name} of={{ case: "personId", value: person.id }} />
                  <T weight="medium" lines={1} style={{ flex: 1 }}>
                    {after.name}
                  </T>
                  {/* The networks that the merge adds come last. */}
                  {icons(
                    after.identities.toSorted((a, b) => Number(added.has(a.id)) - Number(added.has(b.id))),
                  )}
                </View>
                {wide && preview.messages.length > 0 && (
                  <ScrollView style={{ maxHeight: 320 }}>
                    <View
                      role="log"
                      aria-label="The chat after the merge"
                      style={{ padding: 16, paddingTop: 2, pointerEvents: "none" }}
                    >
                      {preview.messages.map((m) => (
                        <Bubble key={m.id} message={m} first last networks={props.networks} />
                      ))}
                    </View>
                  </ScrollView>
                )}
                {next && (
                  <Line
                    left={<Net network={next.network} next />}
                    text={`Replies go to ${placeName(next)}`}
                  />
                )}
                <Line left={<PersonIcon color={t.ink} />} text={`Shown in Tutti as ${after.name}`} />
              </Card>
            )}
          </Section>
          <ErrorText text={error || previewError} />
          <View style={{ gap: 8 }}>
            <Button
              wide
              kind="solid"
              label={chosen.length > 0 ? `Merge ${chosen.length + 1} chats` : "Select a chat to merge"}
              disabled={busy || chosen.length === 0}
              onPress={() => void run(() => merge(person, chosen)).then((ok) => ok && props.onClose())}
            />
            <T size={13} muted>
              {name || "This person"} is not told. You can split them again at any time.
            </T>
          </View>
        </View>
      </View>
    </Sheet>
  );
}

function Line(props: { left: ReactNode; text: string }) {
  return (
    <View
      style={{ flexDirection: "row", alignItems: "center", gap: 8, minHeight: 42, paddingHorizontal: 16 }}
    >
      {props.left}
      <T size={14} lines={1} style={{ flexShrink: 1 }}>
        {props.text}
      </T>
    </View>
  );
}

/** The address that a contact and a person share. */
function sharedAddress({ phones, emails }: Contact, identities: Identity[]): string {
  const phone = phones.find((p) => identities.some((i) => i.phone === p));
  if (phone) return `Same phone number, ${spaced(phone).replaceAll(" ", "\u00a0")}`; // One line for a number.
  const email = emails.find((e) => identities.some((i) => i.email === e));
  return email ? `Same email address, ${email}` : [...phones.map(spaced), ...emails].join(", ");
}

/** A contact of the address book. Its address puts it in the chat, so the user cannot remove it here. */
function ContactRow(props: { contact: Contact; identities: Identity[] }) {
  const t = useTheme();
  const { contact } = props;
  const name = `${contact.firstName} ${contact.lastName}`.trim();
  return (
    <View style={{ backgroundColor: t.soft }}>
      <ListRow
        left={
          <>
            <CheckBox on />
            <Avatar name={name} photo={contact.photoId} size={40} />
          </>
        }
        title={name}
        subtitle={sharedAddress(contact, props.identities)}
      />
    </View>
  );
}
