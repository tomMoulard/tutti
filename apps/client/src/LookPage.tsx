import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Pressable, View } from "react-native";
import {
  BackgroundSchema,
  Clock,
  ColorsSchema,
  Contrast,
  DateStyle,
  Density,
  MessageSchema,
  type Network,
  type Settings,
  TextSize,
  Theme,
} from "./gen/tutti/v1/tutti_pb";
import { Close, Down, Send } from "./icons";
import { BackgroundRow, ColorsSection, FontRow } from "./look";
import { Bubble } from "./Messages";
import { readLanguages } from "./prefs";
import { languages } from "./Rules";
import type { SetOptions } from "./Settings";
import { contrastWanted, textPx, useTheme } from "./theme";
import { time } from "./time";
import {
  Avatar,
  Card,
  Net,
  OptionRow,
  type Press,
  Section,
  Segments,
  Select,
  Slider,
  SwitchRow,
  T,
} from "./ui";

const px = (n: number) => `${n} px`;
const marks = [
  { name: "Yellow", hex: "" },
  { name: "Blue", hex: "#8EC5FF" },
  { name: "Orange", hex: "#FFB07A" },
  { name: "White", hex: "#FFFFFF" },
];
const groups = [
  { label: "Never", value: 0 },
  { label: "1 minute", value: 1 },
  { label: "5 minutes", value: 5 },
  { label: "15 minutes", value: 15 },
  { label: "1 hour", value: 60 },
];
const own = (s: Settings) => s.textPx > 0 || s.textSize !== TextSize.UNSPECIFIED;

/** The page "Appearance". */
export function LookPage(props: { settings: Settings; set: SetOptions; freeTranslation: boolean }) {
  const { settings: s, set } = props;
  const follows =
    s.theme === Theme.UNSPECIFIED &&
    s.clock === Clock.CLOCK_UNSPECIFIED &&
    contrastWanted(s) === Contrast.UNSPECIFIED &&
    s.dates === DateStyle.UNSPECIFIED &&
    !own(s);
  const read = readLanguages(s);
  return (
    <>
      <Section title="This device">
        <Card>
          <SwitchRow
            title="Follow this device"
            subtitle="Theme, clock, dates, text size, and contrast. A change of any of them below turns this off."
            on={follows}
            onChange={(on) =>
              set(
                on
                  ? {
                      theme: Theme.UNSPECIFIED,
                      clock: Clock.CLOCK_UNSPECIFIED,
                      contrast: Contrast.UNSPECIFIED,
                      highContrast: false,
                      dates: DateStyle.UNSPECIFIED,
                      textPx: 0,
                      textSize: TextSize.UNSPECIFIED,
                    }
                  : { textPx: 15 },
              )
            }
          />
        </Card>
      </Section>
      <Section title="Theme">
        <Card>
          <OptionRow title="Theme">
            <Segments
              value={s.theme}
              onChange={(theme) => set({ theme })}
              options={[
                { label: "Device", value: Theme.UNSPECIFIED },
                { label: "Light", value: Theme.LIGHT },
                { label: "Dark", value: Theme.DARK },
                { label: "Black", value: Theme.BLACK },
              ]}
            />
          </OptionRow>
          <OptionRow title="Destination color" subtitle="Marks where the next message goes">
            <View style={{ flexDirection: "row", gap: 10 }}>
              {marks.map((m) => (
                <Swatch
                  key={m.name}
                  {...m}
                  on={(s.colors?.highlight ?? "") === m.hex}
                  onPress={() =>
                    set((now) => ({ colors: { ...(now.colors ?? create(ColorsSchema)), highlight: m.hex } }))
                  }
                />
              ))}
            </View>
          </OptionRow>
          <OptionRow title="Network icons" subtitle="The color of each network, or the color of the text">
            <Select
              label="Network icons"
              value={s.networkIconsOneColor}
              onChange={(networkIconsOneColor) => set({ networkIconsOneColor })}
              options={[
                { label: "In their own colors", value: false },
                { label: "In one color", value: true },
              ]}
            />
          </OptionRow>
          <OptionRow title="High contrast">
            <Select
              label="High contrast"
              value={contrastWanted(s)}
              onChange={(contrast) => set({ contrast, highContrast: false })}
              options={[
                { label: "Same as device", value: Contrast.UNSPECIFIED },
                { label: "On", value: Contrast.HIGH },
                { label: "Off", value: Contrast.NORMAL },
              ]}
            />
          </OptionRow>
          <FontRow value={s.font} onChange={(font) => set({ font })} />
          <BackgroundRow
            value={s.background}
            onChange={(background) => set({ background: background && create(BackgroundSchema, background) })}
          />
        </Card>
      </Section>
      <Section title="Size">
        <Card>
          <OptionRow title="Density">
            <Segments
              value={s.density}
              onChange={(density) => set({ density })}
              options={[
                { label: "Compact", value: Density.COMPACT },
                { label: "Standard", value: Density.UNSPECIFIED },
                { label: "Roomy", value: Density.ROOMY },
              ]}
            />
          </OptionRow>
          <OptionRow title="Text">
            <Segments
              value={own(s)}
              onChange={(mine) => set({ textPx: mine ? 15 : 0, textSize: TextSize.UNSPECIFIED })}
              options={[
                { label: "Device", value: false },
                { label: "My size", value: true },
              ]}
            />
          </OptionRow>
          <OptionRow title="My size" subtitle="A move of this turns off Device">
            <Slider
              label="Text size"
              from={12}
              to={22}
              value={Math.round(textPx(s))}
              text={px}
              onChange={(n) => set({ textPx: n, textSize: TextSize.UNSPECIFIED })}
            />
          </OptionRow>
          <OptionRow title="Corners">
            <Slider
              label="Corners"
              from={0}
              to={24}
              value={s.corners ?? 16}
              text={px}
              onChange={(corners) => set({ corners })}
            />
          </OptionRow>
          <OptionRow title="Chat list width">
            <Slider
              label="Chat list width"
              from={280}
              to={460}
              step={4}
              value={s.listWidth || 344}
              text={px}
              onChange={(listWidth) => set({ listWidth })}
            />
          </OptionRow>
          <OptionRow title="When the chat list is folded">
            <Select
              label="When the chat list is folded"
              value={s.hideFoldedChats}
              onChange={(hideFoldedChats) => set({ hideFoldedChats })}
              options={[
                { label: "Show faces", value: false },
                { label: "Show no chats", value: true },
              ]}
            />
          </OptionRow>
          <SwitchRow
            title="Fold it by itself"
            subtitle="When the window is narrow"
            on={s.autoFold}
            onChange={(autoFold) => set({ autoFold })}
          />
          <OptionRow title="Longest line of a message">
            <Slider
              label="Longest line"
              from={360}
              to={960}
              step={20}
              value={s.lineWidth || 560}
              text={px}
              onChange={(lineWidth) => set({ lineWidth })}
            />
          </OptionRow>
        </Card>
      </Section>
      <Section title="Messages">
        <Card>
          <OptionRow title="Message style">
            <Segments
              value={s.messageLines}
              onChange={(messageLines) => set({ messageLines })}
              options={[
                { label: "Bubbles", value: false },
                { label: "Lines", value: true },
              ]}
            />
          </OptionRow>
          <OptionRow title="Contact photo" subtitle="From the device contacts, then the network">
            <Select
              label="Contact photo"
              value={s.initialsOnly}
              onChange={(initialsOnly) => set({ initialsOnly })}
              options={[
                { label: "Photo, or initials", value: false },
                { label: "Initials only", value: true },
              ]}
            />
          </OptionRow>
          <OptionRow title="Network icon" subtitle="Beside the messages">
            <Select
              label="Network icon"
              value={s.networkOnChange}
              onChange={(networkOnChange) => set({ networkOnChange })}
              options={[
                { label: "Always", value: false },
                { label: "When it changes", value: true },
              ]}
            />
          </OptionRow>
          <OptionRow title="Network names" subtitle="Beside the time">
            <Segments
              value={s.networkNames}
              onChange={(networkNames) => set({ networkNames })}
              options={[
                { label: "Hide", value: false },
                { label: "Show", value: true },
              ]}
            />
          </OptionRow>
          <OptionRow title="Clock">
            <Segments
              value={s.clock}
              onChange={(clock) => set({ clock })}
              options={[
                { label: "Device", value: Clock.CLOCK_UNSPECIFIED },
                { label: "24 h", value: Clock.CLOCK_24 },
                { label: "12 h", value: Clock.CLOCK_12 },
              ]}
            />
          </OptionRow>
          <OptionRow title="Group messages sent within">
            <Select
              label="Group messages sent within"
              value={s.groupMinutes ?? 5}
              onChange={(groupMinutes) => set({ groupMinutes })}
              options={groups}
            />
          </OptionRow>
          <SwitchRow
            title="Movement and animation"
            on={!s.noMotion}
            onChange={(on) => set({ noMotion: !on })}
          />
        </Card>
      </Section>
      <Section title="Language and region">
        <Card>
          <SwitchRow
            title="Translate messages"
            subtitle={`Into ${read[0]}, from any language that you do not read. ${props.freeTranslation ? "It is free, and the messages stay on the computer of Tutti." : "Your model gets each received message that you look at."} A hidden chat has no automatic translation.`}
            on={s.autoTranslate}
            onChange={(autoTranslate) => set({ autoTranslate })}
          />
          <Languages value={read} onChange={(x) => set({ languages: x, language: "" })} />
          <OptionRow title="Dates">
            <Select
              label="Dates"
              value={s.dates}
              onChange={(dates) => set({ dates })}
              options={[
                { label: "Same as device", value: DateStyle.UNSPECIFIED },
                { label: "28 Dec", value: DateStyle.DAY_FIRST },
                { label: "Dec 28", value: DateStyle.MONTH_FIRST },
                { label: "2026-12-28", value: DateStyle.ISO },
              ]}
            />
          </OptionRow>
        </Card>
      </Section>
      <ColorsSection value={s.colors} onChange={(change) => set((now) => ({ colors: change(now.colors) }))} />
    </>
  );
}

function Swatch(props: { name: string; hex: string; on: boolean; onPress: () => void }) {
  const t = useTheme();
  return (
    <Pressable
      role="button"
      aria-label={`Destination color ${props.name}`}
      aria-pressed={props.on}
      onPress={props.onPress}
      hitSlop={6}
      style={{
        width: 30,
        height: 30,
        borderRadius: 9,
        borderWidth: 2,
        borderColor: props.on ? t.ink : t.edge,
        backgroundColor: props.hex || "#FFDD33",
      }}
    />
  );
}

/** The languages that the user reads. One of them always stays. */
function Languages(props: { value: string[]; onChange: (languages: string[]) => void }) {
  const t = useTheme();
  const { value } = props;
  const others = languages.filter((l) => !value.includes(l));
  return (
    <View
      role="group"
      aria-label="Languages you read"
      style={{ gap: 10, paddingHorizontal: 16, paddingVertical: 12 }}
    >
      <View>
        <T weight="medium">Languages you read</T>
        <T size={14} muted>
          Messages in these languages stay as they are
        </T>
      </View>
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
        {value.map((l) => (
          <View
            key={l}
            style={{
              minHeight: 44,
              flexDirection: "row",
              alignItems: "center",
              gap: 10,
              paddingHorizontal: 14,
              borderRadius: 12,
              borderWidth: 1,
              borderColor: t.edge,
            }}
          >
            <T size={14} weight="medium">
              {l}
            </T>
            {value.length > 1 && (
              <Pressable
                role="button"
                aria-label={`Remove ${l}`}
                hitSlop={8}
                onPress={() => props.onChange(value.filter((x) => x !== l))}
                style={({ hovered }: Press) => ({ opacity: hovered ? 0.6 : 1 })}
              >
                <Close size={15} color={t.ink} />
              </Pressable>
            )}
          </View>
        ))}
        {others.length > 0 && (
          <Select
            label="Add a language"
            text="Add"
            value={undefined as string | undefined}
            onChange={(l) => l && props.onChange([...value, l])}
            options={others.map((l) => ({ label: l, value: l as string | undefined }))}
          />
        )}
      </View>
    </View>
  );
}

const at = (hour: number, minute: number) => timestampFromDate(new Date(2027, 0, 5, hour, minute));
const samples = [
  create(MessageSchema, {
    id: "1",
    network: "whatsapp",
    body: "The agent can show us the place at 18:00.",
    senderName: "Inès Carrel",
    translation: {},
    sentAt: at(9, 38),
  }),
  create(MessageSchema, {
    id: "2",
    network: "whatsapp",
    fromMe: true,
    body: "18:00 works for me.",
    sentAt: at(9, 40),
  }),
  create(MessageSchema, {
    id: "3",
    network: "sms",
    body: "Can you send me the door code?",
    senderName: "Inès Carrel",
    translation: {},
    sentAt: at(9, 42),
  }),
];
const people = [
  { name: "Inès Carrel", network: "whatsapp", text: "Door code?", at: at(9, 42) },
  { name: "Noor Haddad", network: "telegram", text: "Legs off.", at: at(9, 12) },
  { name: "Jonas Weber", network: "teams", text: "Thursday.", at: at(8, 50) },
];

/** A small chat list and a small chat that show each option immediately. */
export function Sample(props: { settings: Settings; networks: Network[] }) {
  const t = useTheme();
  const { density, messageLines } = props.settings;
  const compact = density === Density.COMPACT;
  return (
    <View
      aria-hidden
      style={{
        pointerEvents: "none",
        padding: 14,
        gap: 4,
        borderRadius: t.radius,
        borderWidth: 1,
        borderColor: t.line,
      }}
    >
      {people.map((p, i) => (
        <View
          key={p.name}
          style={{
            minHeight: compact ? 36 : density === Density.ROOMY ? 76 : 62,
            flexDirection: "row",
            alignItems: "center",
            gap: 10,
            paddingHorizontal: 10,
            borderRadius: 14,
            backgroundColor: i === 0 ? t.selected : "transparent",
          }}
        >
          {compact ? <Net network={p.network} /> : <Avatar name={p.name} size={36} selected={i === 0} />}
          <View style={{ flex: 1, minWidth: 0 }}>
            <T weight="medium" lines={1}>
              {p.name}
            </T>
            {!compact && (
              <View style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
                <Net network={p.network} />
                <T size={14} muted lines={1}>
                  {p.text}
                </T>
              </View>
            )}
          </View>
          <T size={13} muted>
            {time(p.at)}
          </T>
        </View>
      ))}
      <View style={{ height: 1, marginTop: 6, backgroundColor: t.line }} />
      {samples.map((m) => (
        <Bubble key={m.id} message={m} first last networks={props.networks} showSender={messageLines} />
      ))}
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: 10,
          marginTop: 12,
          padding: 8,
          paddingLeft: 12,
          borderRadius: t.radius,
          borderWidth: 1,
          borderColor: t.edge,
        }}
      >
        <Net network="whatsapp" next />
        <View style={{ flex: 1, minWidth: 0 }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: 4 }}>
            <T size={14} weight="medium">
              Send by WhatsApp
            </T>
            <Down size={16} color={t.ink} />
          </View>
          <T size={13} muted>
            +33 6 55 50 41 18
          </T>
        </View>
        <View
          style={{
            width: 44,
            height: 44,
            borderRadius: 22,
            alignItems: "center",
            justifyContent: "center",
            backgroundColor: t.ink,
          }}
        >
          <Send color={t.onInk} />
        </View>
      </View>
    </View>
  );
}
