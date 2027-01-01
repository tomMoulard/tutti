import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useWindowDimensions, View } from "react-native";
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
import {
  Avatar,
  Card,
  Folded,
  Net,
  OptionRow,
  Picker,
  Section,
  Segments,
  Select,
  Slider,
  SwitchRow,
  T,
  Tap,
} from "./kit";
import { BackgroundRow, ColorSetRow, colorsNote, OwnColors } from "./look";
import { Bubble } from "./Messages";
import {
  DatesRow,
  LanguageRow,
  LanguagesRow,
  RegionSection,
  TimeZoneRow,
  TranslateRow,
  WeekRow,
} from "./Region";
import type { Common } from "./Rules";
import { networkLabel } from "./Sender";
import type { SetOptions } from "./Settings";
import { contrastWanted, textPx, themeOfSet, useTheme } from "./theme";
import { fromClock, time } from "./time";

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
export const themes = [
  { label: "Device", value: Theme.UNSPECIFIED },
  { label: "Light", value: Theme.LIGHT },
  { label: "Dark", value: Theme.DARK },
];
const allThemes = [...themes, { label: "Black", value: Theme.BLACK }];
export const densities = [
  { label: "Compact", value: Density.COMPACT },
  { label: "Standard", value: Density.UNSPECIFIED },
  { label: "Roomy", value: Density.ROOMY },
];
const textSizes = [
  { label: "Small", value: 13 },
  { label: "Standard", value: 15 },
  { label: "Large", value: 18 },
];
/** True when the text does not have the size of the device. */
export const own = (s: Settings) => s.textPx > 0 || s.textSize !== TextSize.UNSPECIFIED;

/** One option with a few choices: side by side on a computer, and in a menu on a phone. */
function FewRow<V>(props: {
  title: string;
  subtitle?: string;
  value: V;
  /** The name in the menu of a phone can be longer. */
  options: { label: string; long?: string; value: V }[];
  /** The width of the menu of a phone. Without this, it comes from the options. */
  width?: number;
  onChange: (value: V) => void;
}) {
  const { title, value, options, onChange } = props;
  if (usePhone())
    return (
      <OptionRow title={title}>
        <Select
          label={title}
          width={props.width}
          value={value}
          onChange={onChange}
          options={options.map((o) => ({ label: o.long ?? o.label, value: o.value }))}
        />
      </OptionRow>
    );
  return (
    <OptionRow title={title} subtitle={props.subtitle}>
      <Segments high="button" value={value} onChange={onChange} options={options} />
    </OptionRow>
  );
}

const usePhone = () => useWindowDimensions().width < 600;

type Props = {
  settings: Settings;
  set: SetOptions;
  /** How many different fonts are in use. */
  fonts: number;
  onFonts: () => void;
};

/** The page "Appearance". */
export function LookPage(props: Props) {
  return usePhone() ? <PhoneLook {...props} /> : <ComputerLook {...props} />;
}

function PhoneLook(props: Props) {
  const { settings: s, set } = props;
  const size = Math.round(textPx(s));
  return (
    <>
      <Card>
        <OptionRow below title="Theme">
          <Segments
            fill
            high="button"
            value={s.theme}
            onChange={(theme) => set({ theme })}
            options={allThemes}
          />
        </OptionRow>
        <OptionRow below title="Colours" subtitle={colorsNote}>
          <ColorSetRow settings={s} set={set} />
        </OptionRow>
        <OptionRow below title="Density">
          <Segments
            fill
            high="button"
            value={s.density}
            onChange={(density) => set({ density })}
            options={densities}
          />
        </OptionRow>
        <TranslateRow settings={s} set={set} />
        <LanguagesRow settings={s} set={set} />
        <OptionRow title="Text size">
          <Select
            label="Text size"
            value={own(s) ? size : 0}
            onChange={(textPx) => set({ textPx, textSize: TextSize.UNSPECIFIED })}
            options={[
              { label: "Same as device", value: 0 },
              ...textSizes,
              // The computer has each size between 13 and 20.
              ...(textSizes.some((x) => x.value === size)
                ? []
                : [{ label: px(size), value: size, old: true }]),
            ]}
          />
        </OptionRow>
        <ClockRow settings={s} set={set} />
        <CornersRow settings={s} set={set} />
        <StyleRow settings={s} set={set} />
        <PhotosRow settings={s} set={set} />
        <SenderRow settings={s} set={set} />
        <MentionRow settings={s} set={set} />
        <SwitchRow
          title="Network names"
          on={s.networkNames}
          onChange={(networkNames) => set({ networkNames })}
        />
        <MotionRow settings={s} set={set} />
        <FontsRow {...props} />
      </Card>
      <Folded>
        <Card>
          <FollowRow settings={s} set={set} />
          <MarkRow settings={s} set={set} />
          <ContrastRow settings={s} set={set} />
          <IconRow settings={s} set={set} />
          <GroupRow settings={s} set={set} />
          <LanguageRow />
          <DatesRow settings={s} set={set} />
          <WeekRow settings={s} set={set} />
          <TimeZoneRow settings={s} set={set} />
        </Card>
        <RareLook settings={s} set={set} />
      </Folded>
    </>
  );
}

function ComputerLook(props: Props) {
  const { settings: s, set } = props;
  return (
    <>
      <Section title="This device">
        <Card>
          <FollowRow settings={s} set={set} />
        </Card>
      </Section>
      <Section title="Theme">
        <Card>
          <OptionRow title="Theme">
            <Segments
              high="button"
              value={s.theme}
              onChange={(theme) => set({ theme })}
              options={allThemes}
            />
          </OptionRow>
          <MarkRow settings={s} set={set} />
          <ContrastRow settings={s} set={set} />
          <FontsRow {...props} />
        </Card>
      </Section>
      <Section title="Colours" note={colorsNote}>
        <View role="group" aria-label="Colours">
          <ColorSetRow settings={s} set={set} />
        </View>
      </Section>
      <Section title="Size">
        <Card>
          <OptionRow title="Density">
            <Segments
              high="button"
              value={s.density}
              onChange={(density) => set({ density })}
              options={densities}
            />
          </OptionRow>
          <OptionRow title="Text">
            <Segments
              high="button"
              value={own(s)}
              onChange={(mine) => set({ textPx: mine ? 15 : 0, textSize: TextSize.UNSPECIFIED })}
              options={[
                { label: "Device", value: false },
                { label: "My size", value: true },
              ]}
            />
          </OptionRow>
          <OptionRow title="My size" subtitle="Moving this turns off Device">
            <Slider
              label="Text size"
              from={13}
              to={20}
              value={Math.round(textPx(s))}
              text={px}
              onChange={(n) => set({ textPx: n, textSize: TextSize.UNSPECIFIED })}
            />
          </OptionRow>
          <CornersRow settings={s} set={set} />
          <OptionRow title="Chat list width">
            <Slider
              label="Chat list width"
              from={260}
              to={480}
              step={4}
              value={s.listWidth || 344}
              text={px}
              onChange={(listWidth) => set({ listWidth })}
            />
          </OptionRow>
          <OptionRow title="When the chat list is folded">
            <Select
              label="When the chat list is folded"
              value={s.hideFoldedChats ? "hide" : s.foldedNames ? "names" : "faces"}
              onChange={(v) => set({ hideFoldedChats: v === "hide", foldedNames: v === "names" })}
              options={[
                { label: "Show faces", value: "faces" },
                { label: "Show names", value: "names" },
                { label: "Hide it", value: "hide" },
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
              from={320}
              to={900}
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
          <StyleRow settings={s} set={set} />
          <PhotosRow settings={s} set={set} />
          <SenderRow settings={s} set={set} />
          <MentionRow settings={s} set={set} />
          <IconRow settings={s} set={set} />
          <OptionRow title="Network names" subtitle="Next to the icon">
            <Segments
              high="button"
              value={s.networkNames}
              onChange={(networkNames) => set({ networkNames })}
              options={[
                { label: "Hide", value: false },
                { label: "Show", value: true },
              ]}
            />
          </OptionRow>
          <ClockRow settings={s} set={set} />
          <GroupRow settings={s} set={set} />
          <MotionRow settings={s} set={set} />
        </Card>
      </Section>
      <RegionSection settings={s} set={set} />
      <Folded>
        <RareLook settings={s} set={set} />
      </Folded>
    </>
  );
}

/** The parts of the look that few people change. */
function RareLook({ settings: s, set }: Common) {
  return (
    <>
      <Card>
        <TilesRow settings={s} set={set} />
        <FaceRow settings={s} set={set} />
        <PictureRow settings={s} set={set} />
      </Card>
      <OwnColors settings={s} set={set} />
    </>
  );
}

function FollowRow({ settings: s, set }: Common) {
  const follows =
    s.theme === Theme.UNSPECIFIED &&
    s.clock === Clock.CLOCK_UNSPECIFIED &&
    contrastWanted(s) === Contrast.UNSPECIFIED &&
    s.dates === DateStyle.UNSPECIFIED &&
    !own(s);
  return (
    <SwitchRow
      title="Follow this device"
      subtitle="Theme, clock, text size, contrast, dates. Change any of them below."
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
  );
}

function MarkRow({ settings: s, set }: Common) {
  const t = useTheme();
  return (
    <OptionRow title="Destination colour" subtitle="Marks where the next message goes">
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
  );
}

function TilesRow({ settings: s, set }: Common) {
  return (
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
  );
}

function ContrastRow({ settings: s, set }: Common) {
  return (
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
  );
}

function FontsRow({ fonts, onFonts }: Props) {
  const text = `${fonts} in use`;
  return (
    <OptionRow title="Fonts">
      <Picker label={`Fonts, ${text}`} text={text} onPress={onFonts} />
    </OptionRow>
  );
}

const PictureRow = ({ settings: s, set }: Common) => (
  <BackgroundRow
    value={s.background}
    onChange={(background) => set({ background: background && create(BackgroundSchema, background) })}
  />
);

function CornersRow({ settings: s, set }: Common) {
  return (
    <OptionRow title="Corners">
      <Slider
        label="Corners"
        from={0}
        to={22}
        value={s.corners ?? 16}
        text={px}
        onChange={(corners) => set({ corners })}
      />
    </OptionRow>
  );
}

function StyleRow({ settings: s, set }: Common) {
  return (
    <FewRow
      title="Message style"
      subtitle="Compact puts each message on one line"
      value={s.compactMessages ? "compact" : s.messageLines ? "lines" : "bubbles"}
      onChange={(style) => set({ messageLines: style === "lines", compactMessages: style === "compact" })}
      options={[
        { label: "Bubbles", value: "bubbles" },
        { label: "Lines", value: "lines" },
        { label: "Compact", value: "compact" },
      ]}
    />
  );
}

function PhotosRow({ settings: s, set }: Common) {
  return (
    <FewRow
      title="Photos in chats"
      subtitle="Beside each message you get"
      value={s.photosInChats}
      onChange={(photosInChats) => set({ photosInChats })}
      options={[
        { label: "All chats", value: PhotosInChats.UNSPECIFIED },
        { label: "Teams", long: "Groups only", value: PhotosInChats.TEAMS },
        { label: "Off", long: "Never", value: PhotosInChats.OFF },
      ]}
    />
  );
}

function SenderRow({ settings: s, set }: Common) {
  return (
    <FewRow
      title="Name of the sender"
      subtitle="In teams, and in Lines and Compact"
      width={166}
      value={s.fullSenderNames}
      onChange={(fullSenderNames) => set({ fullSenderNames })}
      options={[
        { label: "Full", value: true },
        { label: "Short", value: false },
      ]}
    />
  );
}

function MentionRow({ settings: s, set }: Common) {
  return (
    <FewRow
      title="Names in a mention"
      subtitle="After the @"
      width={166}
      value={s.shortMentions}
      onChange={(shortMentions) => set({ shortMentions })}
      options={[
        { label: "Full", value: false },
        { label: "Short", value: true },
      ]}
    />
  );
}

function FaceRow({ settings: s, set }: Common) {
  return (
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
  );
}

function IconRow({ settings: s, set }: Common) {
  return (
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
  );
}

function ClockRow({ settings: s, set }: Common) {
  return (
    <FewRow
      title="Clock"
      value={s.clock}
      onChange={(clock) => set({ clock })}
      options={[
        { label: "Device", long: "Same as device", value: Clock.CLOCK_UNSPECIFIED },
        { label: "24 h", long: "24 hours", value: Clock.CLOCK_24 },
        { label: "12 h", long: "12 hours", value: Clock.CLOCK_12 },
      ]}
    />
  );
}

function GroupRow({ settings: s, set }: Common) {
  return (
    <OptionRow title="Group messages sent within">
      <Select
        label="Group messages sent within"
        value={s.groupMinutes ?? 5}
        onChange={(groupMinutes) => set({ groupMinutes })}
        options={groups}
      />
    </OptionRow>
  );
}

const MotionRow = ({ settings: s, set }: Common) => (
  <SwitchRow title="Movement and animation" on={!s.noMotion} onChange={(on) => set({ noMotion: !on })} />
);

function Swatch(props: { name: string; hex: string; on: boolean; onPress: () => void }) {
  const t = useTheme();
  return (
    <Tap
      label={`Destination colour ${props.name}`}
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

const at = (hour: number, minute: number) => timestampFromDate(fromClock(2027, 0, 5, hour * 60 + minute));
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
        <Bubble key={m.id} message={m} first last sample="timed" networks={props.networks} />
      ))}
    </View>
  );
}

/** A small chat list and a small chat that show each option immediately. */
export function Sample(props: { settings: Settings; networks: Network[] }) {
  const t = useTheme();
  const { density, networkNames } = props.settings;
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
              minHeight: compact ? 38 : density === Density.ROOMY ? 78 : 62,
              flexDirection: "row",
              alignItems: "center",
              gap: 10,
              paddingHorizontal: 10,
              borderRadius: Math.min(12, t.radius),
              backgroundColor: i === 0 ? t.soft : "transparent",
            }}
          >
            {!compact && <Avatar name={p.name} size={36} />}
            <View
              style={{
                flex: 1,
                minWidth: 0,
                flexDirection: compact ? "row" : "column",
                columnGap: 10,
                rowGap: 2,
              }}
            >
              <T weight="medium" lines={1}>
                {p.name}
              </T>
              <View style={{ flexShrink: 1, flexDirection: "row", alignItems: "center", gap: 6 }}>
                <Net network={p.network} />
                <T muted lines={1} style={{ flexShrink: 1 }}>
                  {networkNames ? `${networkLabel(props.networks, p.network)} ${p.text}` : p.text}
                </T>
              </View>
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
        <Bubble
          key={m.id}
          message={m}
          first
          last
          sample="bare"
          showSender={m.teamId !== ""}
          networks={props.networks}
        />
      ))}
    </View>
  );
}
