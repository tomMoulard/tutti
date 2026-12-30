import { type ReactNode, useEffect, useState } from "react";
import { Image, Pressable, useWindowDimensions, View } from "react-native";
import { api, useAction, useLive } from "./api";
import { onlyTouch } from "./device";
import { pickFiles } from "./files";
import { ChangeKind, type Person } from "./gen/tutti/v1/tutti_pb";
import { Camera, Picture } from "./icons";
import { usePhoto } from "./photos";
import { shrink } from "./pictures";
import { shell } from "./shell";
import { useTheme } from "./theme";
import { Avatar, Button, Card, ErrorText, ListRow, Net, type Press, Row, Sheet, SwitchRow, T } from "./ui";

const own = "own";
/** The hub makes a smaller copy. */
const maxSide = 512;

/** A photo at any size. The initials take its place when there is none. */
export function Preview(props: { name: string; size: number; url?: string }) {
  if (!props.url) return <Avatar name={props.name} size={props.size} />;
  const style = { width: props.size, height: props.size, borderRadius: props.size / 2 };
  return <Image aria-hidden source={{ uri: props.url }} resizeMode="cover" style={style} />;
}

function Choice(props: {
  label: string;
  icon?: ReactNode;
  name: string;
  url?: string;
  on: boolean;
  /** The part of the line, from 0 to 1. */
  part: number;
  onPress: () => void;
}) {
  const t = useTheme();
  return (
    <Pressable
      role="radio"
      aria-label={props.label}
      aria-checked={props.on}
      onPress={props.onPress}
      style={({ hovered }: Press) => ({
        flexGrow: 1,
        flexShrink: 1,
        // Less than its part, because of the space between two choices.
        flexBasis: `${Math.floor(props.part * 95)}%`,
        maxWidth: `${props.part * 100}%`,
        alignItems: "center",
        gap: 8,
        paddingTop: 12,
        paddingHorizontal: 4,
        paddingBottom: 10,
        borderRadius: 16,
        backgroundColor: hovered ? t.soft : "transparent",
      })}
    >
      <View
        style={{
          padding: 3,
          borderRadius: 40,
          borderWidth: 2.5,
          borderColor: props.on ? t.ink : "transparent",
        }}
      >
        <Preview name={props.name} size={64} url={props.url} />
      </View>
      <Row gap={6}>
        {props.icon}
        <T size={14} weight="medium" lines={1}>
          {props.label}
        </T>
      </Row>
    </Pressable>
  );
}

function StoredChoice(props: Omit<Parameters<typeof Choice>[0], "url"> & { photoId: string }) {
  return <Choice {...props} url={usePhoto(props.photoId)} />;
}

/** The large avatar of a person, with a camera mark. It opens the choice of the photo. */
export function PhotoButton(props: { name: string; personId: string; onPress: () => void }) {
  const t = useTheme();
  return (
    <Pressable
      role="button"
      aria-label="Change contact photo"
      onPress={props.onPress}
      style={({ pressed, hovered }: Press) => ({ opacity: pressed || hovered ? 0.8 : 1 })}
    >
      <Avatar name={props.name} of={{ case: "personId", value: props.personId }} size={84} />
      <View
        style={{
          position: "absolute",
          right: -4,
          bottom: -4,
          width: 32,
          height: 32,
          borderRadius: 16,
          borderWidth: 2,
          borderColor: t.surface,
          backgroundColor: t.ink,
          alignItems: "center",
          justifyContent: "center",
        }}
      >
        <Camera size={16} color={t.onInk} />
      </View>
    </Pressable>
  );
}

/** Selects the photo of a person. It changes nothing on a network. */
export function ContactPhoto(props: { person: Person; onClose: () => void }) {
  const { person } = props;
  const phone = useWindowDimensions().width < 600;
  const { data, error: missing } = useLive(
    `photo-choices/${person.id}`,
    [ChangeKind.PHOTO, ChangeKind.DIRECTORY],
    (hub) => hub.listPhotoChoices({ personId: person.id }),
  );
  const { data: nets } = useLive("networks", [ChangeKind.ACCOUNT], (hub) => hub.listNetworks({}));
  const [chosen, setChosen] = useState<string>();
  const [follows, setFollows] = useState<boolean>();
  const [file, setFile] = useState<{ data: Uint8Array; url: string }>();
  const { run, error, busy } = useAction();
  useEffect(() => () => file && URL.revokeObjectURL(file.url), [file]);

  const choices = data?.choices.filter((c) => !(file && c.id === own)) ?? [];
  const picked = chosen ?? data?.selected ?? "";
  const keeps = follows ?? data?.keepUpToDate ?? true;
  // Only a network and the address book can give a new photo.
  const changes = picked !== "" && picked !== own;
  const current = usePhoto(choices.find((c) => c.id === picked)?.photoId);
  const pick = (camera: boolean) =>
    pickFiles(
      (list) =>
        void run(async () => {
          const [chosenFile] = list ?? [];
          if (!chosenFile) return;
          const small = await shrink(chosenFile, maxSide);
          setFile({ data: new Uint8Array(await small.arrayBuffer()), url: URL.createObjectURL(small) });
          setChosen(own);
        }),
      { only: "image/*", camera },
    );
  const save = () =>
    void run(() =>
      api.setPhoto({
        personId: person.id,
        keepUpToDate: changes && keeps,
        photo:
          picked === ""
            ? { case: "initials", value: true }
            : picked === own && file
              ? { case: "data", value: file.data }
              : { case: "choiceId", value: picked },
      }),
    ).then((ok) => ok && props.onClose());
  const label = (c: { id: string; network: string }) =>
    c.id === own
      ? "Your photo"
      : c.network
        ? (nets?.networks.find((n) => n.id === c.network)?.label ?? c.network)
        : "Contacts";
  // A line has four choices at most, and three on a phone. Four choices on a phone are two lines of two.
  const count = choices.length + (file ? 2 : 1);
  const line = phone && count === 4 ? 2 : count > (phone ? 3 : 4) ? 3 : count;
  const part = 1 / line;
  return (
    <Sheet title="Contact photo" onClose={props.onClose}>
      <View style={{ alignItems: "center", gap: 10 }}>
        <Preview name={person.name} size={128} url={picked === own && file ? file.url : current} />
        <T size={14} muted>
          Only you see this photo.
        </T>
      </View>
      <View
        role="radiogroup"
        aria-label="Photo to show"
        style={{ flexDirection: "row", flexWrap: "wrap", justifyContent: "center", gap: 4 }}
      >
        {choices.map((c) => (
          <StoredChoice
            key={c.id}
            label={label(c)}
            icon={c.network !== "" && <Net network={c.network} />}
            name={person.name}
            photoId={c.photoId}
            part={part}
            on={picked === c.id}
            onPress={() => setChosen(c.id)}
          />
        ))}
        {file && (
          <Choice
            label="Your photo"
            name={person.name}
            url={file.url}
            part={part}
            on={picked === own}
            onPress={() => setChosen(own)}
          />
        )}
        <Choice
          label="Initials"
          name={person.name}
          part={part}
          on={picked === ""}
          onPress={() => setChosen("")}
        />
      </View>
      <Card>
        {/* The Android app has no camera for the page, and a mouse has no camera. */}
        {onlyTouch() && !shell() && (
          <ListRow icon={Camera} title="Take a photo" height={54} opens onPress={() => pick(true)} />
        )}
        <ListRow
          icon={Picture}
          title="Choose from your photos"
          height={54}
          opens
          onPress={() => pick(false)}
        />
      </Card>
      {changes && (
        <Card>
          <SwitchRow
            title="Keep it up to date"
            subtitle={`When ${person.name.split(" ")[0]} changes the photo`}
            on={keeps}
            onChange={setFollows}
          />
        </Card>
      )}
      <ErrorText text={error || missing || ""} />
      <Button kind="solid" height={48} label="Use this photo" disabled={busy || !data} onPress={save} />
    </Sheet>
  );
}
