import { type ReactNode, useState } from "react";
import { View } from "react-native";
import { ContactPhoto } from "./ContactPhoto";
import { type Message, type Network, NetworkIcons, PhotosInChats } from "./gen/tutti/v1/tutti_pb";
import { Net, SenderPhoto, Tap } from "./kit";
import { firstName } from "./names";
import { usePhotoIdOf } from "./photos";
import { usePrefs } from "./prefs";
import { sizes } from "./theme";

/** The networks of a message. A relay has one or more. */
export const placesOf = (m: Pick<Message, "network" | "deliveries">) =>
  m.network ? [m.network] : [...new Set(m.deliveries.map((d) => d.network))].sort();

/** The name of a network, or its ID while the networks load. */
export const networkLabel = (networks: Network[], id: string) =>
  networks.find((n) => n.id === id)?.label ?? id;

/** The networks of a message, one beside the other. */
export function Mark(props: { message: Pick<Message, "network" | "deliveries">; networks: Network[] }) {
  const places = placesOf(props.message);
  const many = places.length > 1;
  return (
    <View
      role={many ? "img" : undefined}
      aria-label={many ? places.map((n) => networkLabel(props.networks, n)).join(", ") : undefined}
      style={{ flexDirection: "row", gap: 3 }}
    >
      {(places.length > 0 ? places : [""]).map((n) => (
        <Net key={n} network={n} />
      ))}
    </View>
  );
}

/** The width of the networks of a message. */
export const markWidth = (m: Pick<Message, "network" | "deliveries">) =>
  24 * Math.max(placesOf(m).length, 1) - 3;

/** True when the messages of a chat have the photo of the person who wrote. */
export function useHasPhotos(team: boolean) {
  const { photosInChats } = usePrefs();
  return photosInChats !== PhotosInChats.OFF && (team || photosInChats !== PhotosInChats.TEAMS);
}

/** What tells who wrote a message. */
type Written = Pick<
  Message,
  "network" | "fromMe" | "senderName" | "senderPersonId" | "teamId" | "deliveries"
>;

/**
 * Who wrote a message, and by which network, beside the first message of a
 * group. The other messages of the group keep its space.
 */
export function SenderMark(props: {
  message: Written;
  networks: Network[];
  first: boolean;
  /** The user does not want to see the network, or not again below the same one. */
  noMark?: boolean;
}) {
  const { message: m, first } = props;
  const { lines, oneLine, networkIcons } = usePrefs();
  const photos = useHasPhotos(m.teamId !== "");
  const marked = !props.noMark && networkIcons !== NetworkIcons.NEVER;
  const onPoint = networkIcons === NetworkIcons.ON_POINT;
  // With lines, all the messages are on one side, and their texts start at one place.
  const width = photos && (lines || !m.fromMe) ? Math.max(sizes.avatar.message, markWidth(m)) : markWidth(m);
  if (photos && !m.fromMe)
    return (
      <View style={{ width }}>
        {first && <Photo message={m} network={marked ? m.network : undefined} onPoint={onPoint} />}
      </View>
    );
  return (
    <View
      {...(onPoint && { dataSet: { reveal: "" } })}
      style={{ width, alignItems: "center", paddingTop: oneLine ? 0 : lines ? (photos ? 8 : 0) : 12 }}
    >
      {first && marked && <Mark message={m} networks={props.networks} />}
    </View>
  );
}

/** The photo of the sender. The initials open the choice of a photo. */
function Photo(props: { message: Written; network?: string; onPoint: boolean }) {
  const { senderPersonId: id, senderName: name } = props.message;
  const [chooses, setChooses] = useState(false);
  const of = { case: "personId", value: id } as const;
  const known = usePhotoIdOf()(of);
  const { initialsOnly } = usePrefs();
  const photo: ReactNode = (
    <SenderPhoto name={name} of={of} network={props.network} onPoint={props.onPoint} />
  );
  if (known || initialsOnly || !id) return photo;
  return (
    <>
      <Tap kind="bare" label={`Add a photo of ${name}`} onPress={() => setChooses(true)}>
        {photo}
      </Tap>
      {chooses && <ContactPhoto person={{ id, name }} onClose={() => setChooses(false)} />}
    </>
  );
}

/** The first names that more than one person of a chat has. */
export function sharedFirstNames(messages: Message[]): Set<string> {
  const people = new Map(
    messages.filter((m) => !m.fromMe).map((m) => [m.senderPersonId || m.senderName, firstName(m.senderName)]),
  );
  const all = [...people.values()];
  return new Set(all.filter((name, i) => all.indexOf(name) < i));
}
