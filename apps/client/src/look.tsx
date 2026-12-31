import { create } from "@bufbuild/protobuf";
import {
  createContext,
  createElement,
  type ReactNode,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { Image, Platform, View } from "react-native";
import { useAction } from "./api";
import { colorSets } from "./colorSets";
import { canPickFiles, pickFiles } from "./files";
import { fontOptions, useFont } from "./fonts";
import {
  type Background,
  type Chat,
  type ColorSet,
  type Colors,
  ColorsSchema,
  Font,
} from "./gen/tutti/v1/tutti_pb";
import { Button, Card, ErrorText, Field, OptionRow, Row, Section, Segments, Select, T, Tap } from "./kit";
import { savePicture, usePicture } from "./pictures";
import { PlaceContext, PrefsContext } from "./prefs";
import { shell } from "./shell";
import { contrastOf, ThemeContext, themeOfSet, useTheme } from "./theme";

type Picture = Pick<Background, "pictureId" | "fade">;

const BackgroundContext = createContext<Picture | undefined>(undefined);

/** Gives a chat its own font, size of the text, and background. */
export function ChatLook(props: { chat?: Chat; children: ReactNode }) {
  const t = useTheme();
  const app = useContext(PrefsContext);
  const options = props.chat?.options;
  const font = options?.font || app.font;
  const ready = useFont(font);
  const px = options?.textPx;
  // The same theme object, so the messages do not draw again for each event.
  const theme = useMemo(
    () => ({ ...t, font: ready ? font : t.font, scale: px ? px / 15 : t.scale }),
    [t, font, ready, px],
  );
  return (
    <ThemeContext value={theme}>
      <BackgroundContext value={options?.background ?? app.background}>
        <PlaceContext value={props.chat?.target}>{props.children}</PlaceContext>
      </BackgroundContext>
    </ThemeContext>
  );
}

/** The messages, on the background of the chat. */
export function Backdrop(props: { children: ReactNode }) {
  const picture = useContext(BackgroundContext);
  return picture?.pictureId ? (
    <OnPicture picture={picture}>{props.children}</OnPicture>
  ) : (
    <View style={{ flex: 1 }}>{props.children}</View>
  );
}

/**
 * The complete window, with its color also behind the page and in the bars of
 * the phone. A plain page has one form or one text, and no chats.
 */
export function Page(props: { plain?: boolean; children?: ReactNode }) {
  const t = useTheme();
  const color = props.plain ? t.panel : t.surface;
  useEffect(() => {
    shell()?.colors(color, t.dark);
    if (typeof document !== "undefined") document.documentElement.style.backgroundColor = color;
  }, [color, t.dark]);
  return <View style={{ flex: 1, backgroundColor: color }}>{props.children}</View>;
}

const cover = { position: "absolute", top: 0, right: 0, bottom: 0, left: 0 } as const;

function OnPicture(props: { picture: Picture; children: ReactNode }) {
  const t = useTheme();
  const { url } = usePicture(props.picture.pictureId);
  return (
    <View style={{ flex: 1 }}>
      {url && (
        <Image
          aria-label="Background"
          source={{ uri: url }}
          resizeMode="cover"
          style={[cover, { width: "100%", height: "100%" }]}
        />
      )}
      <View style={[cover, { backgroundColor: t.surface, opacity: props.picture.fade / 100 }]} />
      {/* Gray text is hard to read on a picture. */}
      <ThemeContext value={url ? { ...t, muted: t.ink, line: t.edge, picture: true } : t}>
        {props.children}
      </ThemeContext>
    </View>
  );
}

export function FontRow(props: { value: Font; onChange: (font: Font) => void; chat?: boolean }) {
  return (
    <OptionRow title="Font">
      <Select
        label="Font"
        value={props.chat ? props.value : props.value || Font.GEIST}
        onChange={props.onChange}
        options={[
          ...(props.chat ? [{ label: "As in the app", value: Font.UNSPECIFIED }] : []),
          ...fontOptions,
        ]}
      />
    </OptionRow>
  );
}

const fades = [
  { label: "Clear", value: 20 },
  { label: "Soft", value: 50 },
  { label: "Faint", value: 75 },
];

/** Selects the picture behind the messages, of one chat or of all chats. */
export function BackgroundRow(props: {
  value?: Picture;
  onChange: (picture: Picture | undefined) => void;
  chat?: boolean;
}) {
  const { value, onChange } = props;
  const app = useContext(PrefsContext).background;
  const { run, error, busy } = useAction();
  const { missing } = usePicture(value?.pictureId ?? "");
  const choose = () =>
    pickFiles(
      (list) => {
        const file = list?.[0];
        if (!file) return;
        void run(async () => {
          onChange({ pictureId: await savePicture(file), fade: value?.fade || 50 });
        });
      },
      { only: "image/png,image/jpeg,image/gif,image/webp,image/avif" },
    );
  return (
    <View>
      <OptionRow
        title="Background picture"
        subtitle={
          missing
            ? "The picture is on your other device. It comes here when Tutti is open on both."
            : `${props.chat ? "Only for this chat" : "In each chat without its own picture"}. It stays on your devices.`
        }
      >
        <Row>
          {value?.pictureId ? <Thumb id={value.pictureId} /> : null}
          {canPickFiles && (
            <Button
              label={busy ? "Please wait" : value?.pictureId ? "Change" : "Select a picture"}
              hint="Select a background picture"
              disabled={busy}
              onPress={choose}
            />
          )}
          {value?.pictureId ? (
            <Button
              kind="quiet"
              label="Remove"
              hint="Remove the background picture"
              onPress={() => onChange(undefined)}
            />
          ) : (
            props.chat &&
            app?.pictureId && (
              // An empty picture hides the one of the app.
              <Button
                kind="quiet"
                label={value ? "Use the one of the app" : "No picture here"}
                onPress={() => onChange(value ? undefined : { pictureId: "", fade: 0 })}
              />
            )
          )}
        </Row>
      </OptionRow>
      {value?.pictureId ? (
        <OptionRow title="Strength of the picture">
          <Segments value={value.fade} onChange={(fade) => onChange({ ...value, fade })} options={fades} />
        </OptionRow>
      ) : null}
      {error ? (
        <View style={{ padding: 16, paddingTop: 0 }}>
          <ErrorText text={error} />
        </View>
      ) : null}
    </View>
  );
}

function Thumb(props: { id: string }) {
  const t = useTheme();
  const { url } = usePicture(props.id);
  return (
    <View style={{ width: 52, height: 40, borderRadius: 10, overflow: "hidden", backgroundColor: t.tile }}>
      {url && <Image source={{ uri: url }} resizeMode="cover" style={{ width: "100%", height: "100%" }} />}
    </View>
  );
}

type ColorName = Exclude<keyof Colors, `$${string}`>;
const colorNames: { name: ColorName; title: string; subtitle?: string }[] = [
  { name: "highlight", title: "Highlight", subtitle: "Where the next message goes" },
  { name: "background", title: "Background" },
  { name: "list", title: "Chat list" },
  { name: "text", title: "Text and buttons" },
  { name: "myMessages", title: "My messages" },
  { name: "otherMessages", title: "Messages from others" },
];

export function ColorsSection(props: {
  set: ColorSet;
  value?: Colors;
  onSelect: (set: ColorSet) => void;
  onChange: (change: (now?: Colors) => Colors) => void;
}) {
  const t = useTheme();
  const value = props.value ?? create(ColorsSchema);
  // The destination color is an option of its own, so the set stays selected.
  const changed = colorNames.some(({ name }) => name !== "highlight" && value[name]);
  const current: Record<ColorName, string> = {
    highlight: t.signal,
    background: t.surface,
    list: t.panel,
    text: t.ink,
    myMessages: t.mine,
    otherMessages: t.theirs,
  };
  const hard = Math.min(contrastOf(t.ink, t.surface), contrastOf(t.ink, t.panel)) < 4.5;
  return (
    <Section
      title="Colors"
      note="Each set has a light and a dark version. The theme above chooses which one you see. Red always means an error or a deletion."
    >
      <View role="group" aria-label="Colors">
        <Row>
          {colorSets.map((x) => (
            <SetButton
              key={x.name}
              {...x}
              on={x.value === props.set && !changed}
              onPress={() => props.onSelect(x.value)}
            />
          ))}
        </Row>
      </View>
      <Card>
        {colorNames.map(({ name, title, subtitle }) => (
          <ColorRow
            key={name}
            title={title}
            subtitle={subtitle}
            value={value[name]}
            shown={current[name]}
            onChange={(hex) => props.onChange((now) => ({ ...(now ?? create(ColorsSchema)), [name]: hex }))}
          />
        ))}
      </Card>
      {hard && (
        <ErrorText text="The text is hard to read on this background or on this chat list. Select a darker or a lighter color." />
      )}
    </Section>
  );
}

/** The page, the main color, and the destination of a set, in the version of the theme. */
function SetButton(props: { name: string; value: ColorSet; on: boolean; onPress: () => void }) {
  const t = useTheme();
  const { surface, main, signal } = themeOfSet(props.value, t.version);
  return (
    <Tap
      label={`Colors ${props.name}`}
      kind="card"
      corner="bar"
      edge="faint"
      selected={props.on}
      onPress={props.onPress}
      style={{
        minHeight: 44,
        flexDirection: "row",
        alignItems: "center",
        gap: 6,
        paddingLeft: 13,
        paddingRight: 15,
      }}
    >
      {[surface, main, signal].map((color) => (
        <View
          key={color}
          style={{
            width: 16,
            height: 16,
            borderRadius: 8,
            borderWidth: 1,
            borderColor: t.strong,
            backgroundColor: color,
          }}
        />
      ))}
      <T size={14} weight="medium" style={{ marginLeft: 2 }}>
        {props.name}
      </T>
    </Tap>
  );
}

const isHex = (s: string) => /^#[0-9a-f]{6}$/i.test(s);

function ColorRow(props: {
  title: string;
  subtitle?: string;
  value: string;
  /** The color on the screen now. */
  shown: string;
  onChange: (hex: string) => void;
}) {
  const t = useTheme();
  const { value, onChange, title } = props;
  const [text, setText] = useState(value);
  const save = useRef(onChange);
  save.current = onChange;
  // The saved color, or the one on its way to the hub. A newer choice of the user stays.
  const sent = useRef(value);
  useEffect(
    () => setText((now) => (now.toUpperCase() === sent.current.toUpperCase() ? value : now)),
    [value],
  );
  // The color window of the browser gives many colors in one second.
  useEffect(() => {
    if (text === value) sent.current = value;
    if (text === value || (text !== "" && !isHex(text))) return;
    const timer = setTimeout(() => {
      sent.current = text;
      save.current(text.toUpperCase());
    }, 250);
    return () => clearTimeout(timer);
  }, [text, value]);
  const color = (isHex(text) ? text : props.shown).toLowerCase();
  return (
    <OptionRow title={title} subtitle={props.subtitle}>
      <Row wrap={false}>
        {Platform.OS === "web" ? (
          createElement("input", {
            type: "color",
            "aria-label": `Select the color: ${title}`,
            value: color,
            onChange: (e: { target: { value: string } }) => setText(e.target.value),
            style: {
              width: 44,
              height: 40,
              padding: 2,
              border: `1px solid ${t.edge}`,
              borderRadius: 12,
              background: t.surface,
              cursor: "pointer",
            },
          })
        ) : (
          <View
            style={{
              width: 40,
              height: 40,
              borderRadius: 12,
              borderWidth: 1,
              borderColor: t.edge,
              backgroundColor: color,
            }}
          />
        )}
        <View style={{ width: 130 }}>
          <Field
            label={`Color code: ${title}`}
            hideLabel
            placeholder="From the theme"
            autoCapitalize="characters"
            autoCorrect={false}
            maxLength={7}
            value={text}
            onChangeText={(x) => setText(x && !x.startsWith("#") ? `#${x}` : x)}
          />
        </View>
      </Row>
    </OptionRow>
  );
}
