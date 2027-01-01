import { create } from "@bufbuild/protobuf";
import { useContext, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { api, useAction, useLive } from "./api";
import { pickFiles } from "./files";
import { addOwnFont, deviceFont, fontStyle, sampleStyle } from "./fonts";
import {
  type Chat,
  type Font,
  FontKind,
  MessageSchema,
  type Network,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import { Close } from "./icons";
import {
  Avatar,
  Button,
  Card,
  Chip,
  ChipRow,
  Column,
  ErrorText,
  IconButton,
  Net,
  OptionRow,
  Picker,
  PickList,
  type PickRow,
  Row,
  Section,
  Sheet,
  T,
  Tap,
} from "./kit";
import { ChatLook, Written } from "./look";
import { Bubble } from "./Messages";
import { changeChat, chatKey, PrefsContext } from "./prefs";
import type { SetOptions } from "./Settings";
import { codeFont, sizes, spaces, textFont, useTheme } from "./theme";

const places = [
  { option: "font", name: "Tutti itself", start: textFont },
  { option: "messageFont", name: "Messages", start: textFont },
  { option: "emailFont", name: "Emails", start: textFont },
  { option: "codeFont", name: "Code and numbers", start: codeFont },
] as const;
type Place = (typeof places)[number];

const fontIn = (s: Settings, place: Place) => s[place.option] || place.start;
/** Gives places one font. Without a name, each gets its font of the start, which is no change. */
const inPlaces = (list: readonly Place[], font: string): Partial<Record<Place["option"], string>> =>
  Object.fromEntries(list.map((p) => [p.option, font === p.start ? "" : font]));
const withFont = (chats: Chat[]) => chats.filter((c) => c.options?.font);

/** How many different fonts the user sees. */
export const fontsInUse = (s: Settings, chats: Chat[]) =>
  new Set([...places.map((p) => fontIn(s, p)), ...withFont(chats).map((c) => c.options?.font)]).size;

/** Selects a place, and then its font. */
export function FontsPage(props: {
  settings: Settings;
  set: SetOptions;
  chats: Chat[];
  networks: Network[];
  error?: string;
}) {
  const { settings: s, set } = props;
  const phone = useWindowDimensions().width < 600;
  const { run, error } = useAction();
  const fonts = useFonts();
  const [place, setPlace] = useState<Place>(places[1]);
  const [chatId, setChatId] = useState<string>();
  const own = withFont(props.chats);
  // The chat leaves the list when it has no own font.
  const chat = own.find((c) => chatKey(c) === chatId);
  const now = chat?.options?.font || fontIn(s, place);
  const select = (font: string) => {
    if (chat) void run(() => changeChat(chat, { font }));
    else set(inPlaces([place], font));
  };
  const removeFrom = (list: Chat[]) => {
    for (const c of list) void run(() => changeChat(c, { font: "" }));
  };
  const everywhere = () => {
    set(inPlaces(places, now));
    removeFrom(own);
  };
  const remove = (name: string) =>
    void run(async () => {
      const used = places.filter((p) => fontIn(s, p) === name);
      await api.deleteFont({ name });
      set(inPlaces(used, ""));
      removeFrom(own.filter((c) => c.options?.font === name));
      fonts.reload();
    });

  const choices = (
    <View
      role="radiogroup"
      aria-label="Where the font goes"
      style={{ flexDirection: "row", flexWrap: "wrap", gap: 10 }}
    >
      {places.map((p) => (
        <PlaceCard
          key={p.option}
          name={p.name}
          font={fontIn(s, p)}
          on={!chat && p === place}
          onPress={() => {
            setPlace(p);
            setChatId(undefined);
          }}
        />
      ))}
    </View>
  );
  const buttons = (
    <Row wrap>
      <Button label="Use one font everywhere" onPress={everywhere} />
      <Button kind="quiet" label="Back to Geist" onPress={() => set(inPlaces(places, ""))} />
    </Row>
  );
  const chats = (
    <OwnFonts
      chats={own}
      selected={chat}
      onPick={(c) => setChatId(chatKey(c))}
      onRemove={(c) => removeFrom([c])}
    />
  );
  const preview = <Preview chat={chat} networks={props.networks} />;
  const list = (
    <Section title={chat?.title ?? place.name}>
      <FontList card fonts={fonts.all} selected={now} onPick={select} />
    </Section>
  );
  const sources = <Sources own={fonts.own} run={run} onAdd={fonts.reload} onRemove={remove} />;
  const errors = <ErrorText text={props.error || error || fonts.error} />;
  if (phone)
    return (
      <Column>
        {errors}
        {preview}
        {choices}
        {chats}
        {list}
        {buttons}
        {sources}
      </Column>
    );
  return (
    <>
      <Column width={400}>
        {errors}
        <Section title="Where each font goes" note="Choose a place, then a font">
          {choices}
          <View style={{ marginTop: 10 }}>{buttons}</View>
        </Section>
        {chats}
        <Section title="Preview">{preview}</Section>
        {sources}
      </Column>
      <Column width={400} stays>
        {list}
      </Column>
    </>
  );
}

function OwnFonts(props: {
  chats: Chat[];
  selected?: Chat;
  onPick: (chat: Chat) => void;
  onRemove: (chat: Chat) => void;
}) {
  return (
    <Section title="Chats with their own font" note="Add one from the options of a chat. Only you see it.">
      {props.chats.length > 0 && (
        <Card>
          {props.chats.map((c) => (
            <View key={chatKey(c)} style={{ flexDirection: "row", alignItems: "center", paddingRight: 8 }}>
              <Tap
                label={`${c.title}: ${c.options?.font}`}
                corner="frame"
                selected={c === props.selected}
                onPress={() => props.onPick(c)}
                style={{
                  flex: 1,
                  minWidth: 0,
                  minHeight: sizes.row,
                  flexDirection: "row",
                  alignItems: "center",
                  gap: 12,
                  paddingHorizontal: 14,
                  paddingVertical: 8,
                }}
              >
                <Avatar name={c.title} of={c.target} size={36} selected={c === props.selected} />
                <FontOf name={c.title} font={c.options?.font ?? ""} />
              </Tap>
              <IconButton
                label={`Remove the font of ${c.title}`}
                icon={Close}
                onPress={() => props.onRemove(c)}
              />
            </View>
          ))}
        </Card>
      )}
    </Section>
  );
}

function PlaceCard(props: { name: string; font: string; on: boolean; onPress: () => void }) {
  return (
    <Tap
      role="radio"
      kind="card"
      corner="card"
      edge="faint"
      label={`${props.name}: ${props.font}`}
      selected={props.on}
      onPress={props.onPress}
      style={{
        flexGrow: 1,
        flexBasis: "40%",
        minWidth: 0,
        minHeight: 76,
        justifyContent: "center",
        paddingHorizontal: 14,
        paddingVertical: 12,
      }}
    >
      <FontOf {...props} />
    </Tap>
  );
}

/** A place or a chat, and its font. */
function FontOf(props: { name: string; font: string }) {
  return (
    <View style={{ flexShrink: 1, minWidth: 0, gap: 2 }}>
      <T size={14} muted lines={1}>
        {props.name}
      </T>
      <T size={17} lines={1} style={fontStyle(props.font)}>
        {props.font}
      </T>
    </View>
  );
}

const samples = [
  create(MessageSchema, {
    id: "1",
    network: "whatsapp",
    body: "Perfect. Can you also send me the door code?",
    senderName: "Inès Carrel",
  }),
  create(MessageSchema, { id: "2", network: "whatsapp", fromMe: true, body: "It is `4071-B`, from 17:30." }),
];

function Preview(props: { chat?: Chat; networks: Network[] }) {
  const t = useTheme();
  return (
    <View
      aria-hidden
      style={{
        pointerEvents: "none",
        padding: 20,
        borderRadius: t.radius + 4,
        borderWidth: 1,
        borderColor: t.line,
      }}
    >
      <T bold size={17}>
        {props.chat?.title ?? "Any other chat"}
      </T>
      <ChatLook chat={props.chat}>
        {samples.map((m) => (
          <Bubble key={m.id} message={m} first last sample="bare" networks={props.networks} />
        ))}
        <View style={{ flexDirection: "row", gap: 8, paddingTop: 14 }}>
          <View style={{ paddingTop: 12 }}>
            <Net network="email" />
          </View>
          <View
            style={{
              flex: 1,
              gap: 4,
              paddingVertical: 14,
              paddingHorizontal: 16,
              borderWidth: 1,
              borderColor: t.edge,
              borderRadius: t.radius,
            }}
          >
            <Written email>
              <T bold>Lease for rue Oberkampf</T>
              <T>Here is the lease from Camille. Please read clause 7 about the deposit.</T>
            </Written>
          </View>
        </View>
      </ChatLook>
    </View>
  );
}

function Sources(props: {
  own: Font[];
  run: (act: () => Promise<unknown>) => unknown;
  onAdd: () => void;
  onRemove: (name: string) => void;
}) {
  const add = (files: FileList | null) => {
    const file = files?.[0];
    if (!file) return;
    void props.run(async () => {
      const name = nameOf(file);
      await api.addFont({ name, data: new Uint8Array(await file.arrayBuffer()) });
      await addOwnFont(name);
      props.onAdd();
    });
  };
  const phone = useWindowDimensions().width < 600;
  return (
    <Section title={phone ? undefined : "Where fonts come from"}>
      <Card>
        <OptionRow title="Google Fonts" subtitle="All of them, free">
          <T size={14} muted>
            On
          </T>
        </OptionRow>
        <OptionRow title="Your own file" subtitle=".woff2, .ttf or .otf">
          <Button label="Add a file" onPress={() => pickFiles(add, { only: ".woff2,.ttf,.otf" })} />
        </OptionRow>
        {props.own.map(({ name }) => (
          <OptionRow key={name} title={name}>
            <IconButton label={`Delete the font ${name}`} icon={Close} onPress={() => props.onRemove(name)} />
          </OptionRow>
        ))}
      </Card>
      <T size={14} muted>
        Your server fetches a font once and gives it to your devices. Google does not see who reads your
        chats.
      </T>
    </Section>
  );
}

/** The name of a file, without its end and without the signs that a font cannot have. */
const nameOf = (file: File) =>
  file.name
    .replace(/\.[^.]*$/, "")
    .replace(/[^\p{L}\p{N}._+-]+/gu, " ")
    .trim()
    .slice(0, 80);

const kindNames: Record<FontKind, string> = {
  [FontKind.UNSPECIFIED]: "On this device",
  [FontKind.SANS]: "Sans",
  [FontKind.SERIF]: "Serif",
  [FontKind.MONO]: "Mono",
  [FontKind.HAND]: "Hand",
  [FontKind.DISPLAY]: "Display",
  [FontKind.OWN]: "Your file",
};
const filters = [FontKind.SANS, FontKind.SERIF, FontKind.MONO, FontKind.HAND];

/** The fonts at the start of the list. */
const chosenFonts = [
  textFont,
  "Inter",
  "Atkinson Hyperlegible Next",
  "IBM Plex Sans",
  "Nunito",
  "Source Serif 4",
  "Lora",
  "Literata",
  "Fira Code",
  codeFont,
  "Caveat",
  "Comic Neue",
];

const isGoogle = (f: Pick<Font, "kind">) => ![FontKind.OWN, FontKind.UNSPECIFIED].includes(f.kind);

/** All the fonts: the ones of the user, the chosen ones, and then the popular ones. */
function useFonts() {
  const { data, error, reload } = useLive("fonts", [], (hub) => hub.listFonts({}));
  const all = data?.fonts ?? [];
  const own = all.filter((f) => f.kind === FontKind.OWN);
  const google = all.filter(isGoogle);
  return {
    own,
    all: [
      ...own,
      ...chosenFonts.flatMap((name) => google.find((f) => f.name === name) ?? []),
      { name: deviceFont, kind: FontKind.UNSPECIFIED },
      ...google.filter((f) => !chosenFonts.includes(f.name)),
    ],
    error,
    reload,
  };
}

function FontList(props: {
  fonts: Pick<Font, "name" | "kind">[];
  selected: string;
  /** The first row, which means no own font. */
  usual?: PickRow;
  card?: boolean;
  onPick: (name: string) => void;
}) {
  const [kind, setKind] = useState<FontKind>();
  const rows = props.fonts
    .filter((f) => kind === undefined || f.kind === kind)
    .map((f) => ({
      id: f.name,
      label: f.name,
      detail: kindNames[f.kind],
      rare: isGoogle(f) && !chosenFonts.includes(f.name) && f.name !== props.selected,
      style: () => sampleStyle(f.name),
    }));
  return (
    <PickList
      label="Fonts"
      search="Find a font in Google Fonts"
      none="No font has this name."
      card={props.card}
      alone={!props.card}
      rows={props.usual ? [props.usual, ...rows] : rows}
      selected={[props.selected]}
      onPick={props.onPick}
      filter={
        props.card && (
          <ChipRow side={spaces.side} gap={6}>
            {[undefined, ...filters].map((k) => (
              <Chip
                key={k ?? "all"}
                block="wide"
                label={k === undefined ? "All" : kindNames[k]}
                selected={k === kind}
                onPress={() => setKind(k)}
              />
            ))}
          </ChipRow>
        )
      }
    />
  );
}

const usual = "As in settings";

/** The font of the messages of one chat. */
export function ChatFontRow(props: { value: string; onChange: (font: string) => void }) {
  const [open, setOpen] = useState(false);
  const text = props.value || usual;
  return (
    <OptionRow bare title="Font in this chat" subtitle="Only you see it">
      <Picker label={`Font in this chat: ${text}`} opens="dialog" text={text} onPress={() => setOpen(true)} />
      {open && <ChatFontSheet {...props} onClose={() => setOpen(false)} />}
    </OptionRow>
  );
}

function ChatFontSheet(props: { value: string; onChange: (font: string) => void; onClose: () => void }) {
  const { all, error } = useFonts();
  const { messageFont } = useContext(PrefsContext);
  const asInSettings = {
    id: "",
    label: usual,
    detail: "The Messages font",
    style: () => sampleStyle(messageFont || textFont),
  };
  return (
    <Sheet
      title="Font in this chat"
      openFooter
      onClose={props.onClose}
      footer={<Button wide kind="solid" label="Done" onPress={props.onClose} />}
    >
      <ErrorText text={error} />
      <FontList fonts={all} usual={asInSettings} selected={props.value} onPick={props.onChange} />
    </Sheet>
  );
}
