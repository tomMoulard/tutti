import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { View } from "react-native";
import {
  BackgroundSchema,
  Clock,
  ColorsSchema,
  Contrast,
  DateStyle,
  Density,
  type Message,
  MessageSchema,
  type Network,
  NetworkIcons,
  PhotosInChats,
  type Settings,
  TextSize,
  Theme,
} from "./gen/tutti/v1/tutti_pb";
import { Send } from "./icons";
import { Avatar, Card, Net, OptionRow, Section, Segments, Select, Slider, SwitchRow, T, Tap } from "./kit";
import { BackgroundRow, ColorsSection, FontRow } from "./look";
import { Bubble } from "./Messages";
import type { SetOptions } from "./Settings";
import { contrastWanted, textPx, themeOfSet, useTheme } from "./theme";
import { time } from "./time";

const px = (n: number) => `${n} px`;
const marks = [
  { name: "Yellow", hex: "" },
  { name: "Blue", hex: "#8FC7FF" },
  { name: "Orange", hex: "#FFB37A" },
  { name: "White", hex: "#FFFFFF" },
];
const groups = [
  { label: "Never", value: 0, old: true },
  { label: "1 minute", value: 1 },
  { label: "5 minutes", value: 5 },
  { label: "15 minutes", value: 15, old: true },
  { label: "1 hour", value: 60 },
];
const own = (s: Settings) => s.textPx > 0 || s.textSize !== TextSize.UNSPECIFIED;

/** The page "Appearance". */
export function LookPage(props: { settings: Settings; set: SetOptions }) {
  const t = useTheme();
  const { settings: s, set } = props;
  const follows =
    s.theme === Theme.UNSPECIFIED &&
    s.clock === Clock.CLOCK_UNSPECIFIED &&
    contrastWanted(s) === Contrast.UNSPECIFIED &&
    s.dates === DateStyle.UNSPECIFIED &&
    !own(s);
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
            <View style={{ flexDirection: "row", gap: 2 }}>
              {marks.map((m) => (
                <Swatch
                  key={m.name}
                  {...m}
                  hex={m.hex || themeOfSet(s.colorSet, t.version).signal}
                  on={(s.colors?.highlight ?? "") === m.hex}
                  onPress={() =>
                    set((now) => ({ colors: { ...(now.colors ?? create(ColorsSchema)), highlight: m.hex } }))
                  }
                />
              ))}
            </View>
          </OptionRow>
          <OptionRow title="Network icons" subtitle="A tile in the color of each network, or in gray">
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
      <ColorsSection
        set={s.colorSet}
        value={s.colors}
        onSelect={(colorSet) => set({ colorSet, colors: undefined })}
        onChange={(change) => set((now) => ({ colors: change(now.colors) }))}
      />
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
                { label: "Hide it", value: true },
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
          <OptionRow title="Message style" subtitle="Compact puts each message on one line">
            <Segments
              value={s.compactMessages ? "compact" : s.messageLines ? "lines" : "bubbles"}
              onChange={(style) =>
                set({ messageLines: style === "lines", compactMessages: style === "compact" })
              }
              options={[
                { label: "Bubbles", value: "bubbles" },
                { label: "Lines", value: "lines" },
                { label: "Compact", value: "compact" },
              ]}
            />
          </OptionRow>
          <OptionRow title="Photos in chats" subtitle="Beside each message that you get">
            <Segments
              value={s.photosInChats}
              onChange={(photosInChats) => set({ photosInChats })}
              options={[
                { label: "All chats", value: PhotosInChats.UNSPECIFIED },
                { label: "Teams", value: PhotosInChats.TEAMS },
                { label: "Off", value: PhotosInChats.OFF },
              ]}
            />
          </OptionRow>
          <OptionRow title="Name of the sender" subtitle="In teams, and in Lines and Compact">
            <Segments
              value={s.fullSenderNames}
              onChange={(fullSenderNames) => set({ fullSenderNames })}
              options={[
                { label: "Full", value: true },
                { label: "Short", value: false },
              ]}
            />
          </OptionRow>
          <OptionRow
            title="Names in a mention"
            subtitle="After the @. The network always gets the full name."
          >
            <Segments
              value={s.shortMentions}
              onChange={(shortMentions) => set({ shortMentions })}
              options={[
                { label: "Full", value: false },
                { label: "Short", value: true },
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
          <OptionRow title="Network icon" subtitle="Beside each message">
            <Select<NetworkIcons | "change">
              label="Network icon"
              value={s.networkIcons || (s.networkOnChange ? "change" : NetworkIcons.UNSPECIFIED)}
              onChange={(v) => v !== "change" && set({ networkIcons: v, networkOnChange: false })}
              options={[
                { label: "Always", value: NetworkIcons.UNSPECIFIED },
                { label: "Never", value: NetworkIcons.NEVER },
                { label: "When I point", value: NetworkIcons.ON_POINT },
                { label: "When it changes", value: "change", old: true },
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
      <Section title="Region">
        <Card>
          <OptionRow title="Dates">
            <Select
              label="Dates"
              value={s.dates}
              onChange={(dates) => set({ dates })}
              options={[
                { label: "Same as device", value: DateStyle.UNSPECIFIED },
                { label: "31 December", value: DateStyle.DAY_FIRST },
                { label: "31/12/2026", value: DateStyle.NUMBERS },
                { label: "2026-12-31", value: DateStyle.ISO },
                { label: "December 31", value: DateStyle.MONTH_FIRST, old: true },
              ]}
            />
          </OptionRow>
        </Card>
      </Section>
    </>
  );
}

function Swatch(props: { name: string; hex: string; on: boolean; onPress: () => void }) {
  const t = useTheme();
  return (
    <Tap
      label={`Destination color ${props.name}`}
      kind="bare"
      selected={props.on}
      onPress={props.onPress}
      style={{ width: 44, height: 44, alignItems: "center", justifyContent: "center" }}
    >
      <View
        style={{
          width: 28,
          height: 28,
          borderRadius: 9,
          borderWidth: 2,
          borderColor: props.on ? t.ink : t.edge,
          backgroundColor: props.hex,
        }}
      />
    </Tap>
  );
}

const at = (hour: number, minute: number) => timestampFromDate(new Date(2027, 0, 5, hour, minute));
const onePerson = [
  create(MessageSchema, {
    id: "1",
    network: "whatsapp",
    body: "Can you send me the door code?",
    senderName: "Inès Carrel",
    sentAt: at(9, 42),
  }),
  create(MessageSchema, {
    id: "2",
    network: "whatsapp",
    fromMe: true,
    body: "Sure, at 17:30.",
    sentAt: at(9, 43),
  }),
];
const team = [
  create(MessageSchema, {
    id: "3",
    network: "slack",
    teamId: "1",
    body: "@Noor Haddad, is the van booked?",
    mentions: [{ start: 0, length: 12 }],
    senderName: "Theo Okafor",
    sentAt: at(9, 44),
  }),
];
const people = [
  { name: "Inès Carrel", network: "whatsapp", text: "Door code?", at: at(9, 42) },
  { name: "Noor Haddad", network: "telegram", text: "Legs off.", at: at(9, 12) },
  { name: "Jonas Weber", network: "teams", text: "Thursday.", at: at(8, 50) },
];

/** Two messages at the top of a small screen. They stay while the options below them scroll. */
export function SampleStrip(props: { networks: Network[] }) {
  const t = useTheme();
  return (
    <View
      aria-hidden
      style={{
        pointerEvents: "none",
        paddingHorizontal: 16,
        paddingBottom: 14,
        borderBottomWidth: 1,
        borderColor: t.line,
        backgroundColor: t.panel,
      }}
    >
      {onePerson.map((m) => (
        <Bubble key={m.id} message={m} first last networks={props.networks} />
      ))}
    </View>
  );
}

/** A small chat list and a small chat that show each option immediately. */
export function Sample(props: { settings: Settings; networks: Network[] }) {
  const t = useTheme();
  const { density } = props.settings;
  const compact = density === Density.COMPACT;
  return (
    <View
      aria-hidden
      style={{
        pointerEvents: "none",
        padding: 14,
        gap: 12,
        borderRadius: t.radius + 4,
        borderWidth: 1,
        borderColor: t.line,
      }}
    >
      <View style={{ gap: 2 }}>
        {people.map((p, i) => (
          <View
            key={p.name}
            style={{
              minHeight: compact ? 36 : density === Density.ROOMY ? 76 : 62,
              flexDirection: "row",
              alignItems: "center",
              gap: 10,
              paddingHorizontal: 10,
              borderRadius: Math.min(12, t.radius),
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
      </View>
      <View style={{ height: 1, backgroundColor: t.line }} />
      <SampleChat title="A chat with one person" messages={onePerson} networks={props.networks} />
      <SampleChat title="A team" messages={team} networks={props.networks} />
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          justifyContent: "space-between",
          padding: 8,
          paddingLeft: 12,
          borderRadius: t.radius,
          borderWidth: 1,
          borderColor: t.line,
        }}
      >
        <Net network="whatsapp" next />
        <View
          style={{
            width: 44,
            height: 44,
            borderRadius: 22,
            alignItems: "center",
            justifyContent: "center",
            backgroundColor: t.main,
          }}
        >
          <Send color={t.onMain} />
        </View>
      </View>
    </View>
  );
}

function SampleChat(props: { title: string; messages: Message[]; networks: Network[] }) {
  return (
    <View>
      <T size={13} muted>
        {props.title}
      </T>
      {props.messages.map((m) => (
        <Bubble key={m.id} message={m} first last showSender={m.teamId !== ""} networks={props.networks} />
      ))}
    </View>
  );
}
