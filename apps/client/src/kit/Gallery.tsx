import { create } from "@bufbuild/protobuf";
import { type ComponentType, type ReactNode, useEffect, useMemo, useState } from "react";
import { ScrollView, View } from "react-native";
import { useFont } from "../fonts";
import { SettingsSchema, Theme } from "../gen/tutti/v1/tutti_pb";
import {
  Calls,
  Check,
  Clock,
  Close,
  Download,
  Forward,
  MapPin,
  Merge,
  More,
  NoSignal,
  Pencil,
  Phone,
  Pin,
  Plus,
  Search,
  Settings,
  Thread,
  Trash,
} from "../icons";
import {
  corners,
  installWebStyles,
  makeTheme,
  sizes,
  spaces,
  ThemeContext,
  textFont,
  useTheme,
} from "../theme";
import {
  ActionBar,
  ActionSheet,
  AnswerBar,
  AssistantMark,
  Avatar,
  Badge,
  Beside,
  BubbleField,
  BubbleText,
  Button,
  Card,
  CheckBox,
  CheckLine,
  CheckRow,
  Chip,
  ChipRow,
  ChoiceCards,
  ChoiceRows,
  CodeField,
  CodeText,
  Column,
  Count,
  Destination,
  EmojiButton,
  ErrorText,
  FactRow,
  FailedMark,
  Field,
  Folded,
  FullScreen,
  Header,
  IconButton,
  InfoBox,
  InfoCard,
  Input,
  KeptFrame,
  LineLink,
  LineTab,
  ListChip,
  ListRow,
  MediaCard,
  MediaFrame,
  MediaTile,
  MenuLine,
  MenuRow,
  MenuSwitch,
  MenuTitle,
  MessageBox,
  MomentField,
  NavItem,
  Net,
  NetFilter,
  NewLine,
  NextMark,
  Notice,
  OptionRow,
  Page,
  Picker,
  PickItem,
  PickList,
  PictureChoice,
  PlaceRow,
  PlayButton,
  Popover,
  Progress,
  QuoteBox,
  Range,
  Reaction,
  Row,
  Section,
  Segments,
  Select,
  SelectableRow,
  SendBox,
  SenderPhoto,
  SendField,
  Separator,
  Sheet,
  SheetButtons,
  SidePane,
  Slider,
  Spinner,
  Switch,
  SwitchRow,
  T,
  Tap,
  Thumb,
  TileButton,
  Toolbar,
  TopDialog,
  useAnchor,
  VoteRow,
} from ".";
import { Low } from "./low";
import { ShownState } from "./press";

// Each part of the kit in each of its states. e2e/kit.spec.ts opens this page.

const nothing = () => undefined;

/** One state of a part, with its name below it. */
function Shown(props: { name: string; wide?: boolean; children: ReactNode }) {
  return (
    <View
      role="group"
      aria-label={props.name}
      style={{ gap: spaces.gap, width: props.wide ? 360 : "auto", maxWidth: "100%" }}
    >
      <View style={{ alignItems: props.wide ? "stretch" : "flex-start" }}>{props.children}</View>
      <T size={sizes.text.small} muted>
        {props.name}
      </T>
    </View>
  );
}

/** Keeps the states of one kind on their own line. */
function Line(props: { children: ReactNode }) {
  return (
    <View style={{ width: "100%" }}>
      <Row gap={spaces.page}>{props.children}</Row>
    </View>
  );
}

/** The states that the pointer and the keyboard give. */
function Presses(props: { of?: string; wide?: boolean; children: ReactNode }) {
  const name = (state: string) => (props.of ? `${props.of}, ${state.toLowerCase()}` : state);
  return (
    <>
      <Shown name={name("Rest")} wide={props.wide}>
        {props.children}
      </Shown>
      {(["hover", "pressed", "focus"] as const).map((state) => (
        <ShownState key={state} value={state}>
          <Shown name={name(state.charAt(0).toUpperCase() + state.slice(1))} wide={props.wide}>
            {props.children}
          </Shown>
        </ShownState>
      ))}
    </>
  );
}

/** For a part that looks the same below the pointer. */
function Focus(props: { wide?: boolean; children: ReactNode }) {
  return (
    <ShownState value="focus">
      <Shown name="Focus" wide={props.wide}>
        {props.children}
      </Shown>
    </ShownState>
  );
}

function BubbleFieldExample() {
  const [value, setValue] = useState(text);
  return <BubbleField label="Message" value={value} onChangeText={setValue} />;
}

function SegmentsExample(props: { options: { label: string; value: string; network?: string }[] }) {
  const [value, setValue] = useState(props.options[0]?.value ?? "");
  return <Segments options={props.options} value={value} onChange={setValue} />;
}

const sizeOptions = [
  { label: "Small", value: "small" },
  { label: "Medium", value: "medium" },
  { label: "Large", value: "large" },
];

function SelectExample(props: { look?: "same" | "changed" | "add" | "quiet" | "plain"; steps?: boolean }) {
  const [value, setValue] = useState("medium");
  return <Select label="Size" {...props} options={sizeOptions} value={value} onChange={setValue} />;
}

const noMenu = { ref: { current: null }, open: nothing };

/** The menu has "Bell" only because it is the value of this user. */
function OldChoiceExample(props: { value: string }) {
  const [value, setValue] = useState(props.value);
  return (
    <Select
      label="Sound"
      options={[
        { label: "Short tone", value: "tone" },
        { label: "Bell", value: "bell", old: true },
      ]}
      value={value}
      onChange={setValue}
    />
  );
}

const modelRows = [
  { id: "llama", label: "Llama 3.2 3B", detail: "Meta, 2.0 GB" },
  { id: "phi", label: "Phi-4 mini", detail: "Microsoft, 2.5 GB" },
];

function PickListExample(props: { card?: boolean }) {
  const [picked, setPicked] = useState("llama");
  return (
    <PickList
      card={props.card}
      label="Models"
      search="Search models"
      none="No model has this name."
      rows={modelRows}
      selected={[picked]}
      onPick={setPicked}
    />
  );
}

function RangeExample() {
  const [value, setValue] = useState(30);
  const text = `${value} seconds`;
  return (
    <Range label="Position" text={text} value={value} from={0} to={60} width={200} onChange={setValue} />
  );
}

function SliderExample() {
  const [value, setValue] = useState(15);
  return <Slider label="Text" value={value} from={12} to={22} text={(v) => `${v} px`} onChange={setValue} />;
}

function SwitchExample(props: { on: boolean; disabled?: boolean }) {
  const [on, setOn] = useState(props.on);
  return <Switch label="Undo send" on={on} disabled={props.disabled} onChange={setOn} />;
}

const codeSample = '[look]\ntheme        = "device"\nclock        = "device"';

function CodeExample() {
  const [text, setText] = useState(codeSample);
  return (
    <CodeField
      label="File"
      title="tutti.toml"
      value={text}
      onChangeText={setText}
      lines={4}
      buttons={<Button kind="solid" label="Save" small onPress={nothing} />}
      foot={
        <T size={sizes.text.small} muted>
          No errors.
        </T>
      }
    />
  );
}

function CheckLineExample() {
  const [on, setOn] = useState(false);
  return <CheckLine label="Also show in Studio move" on={on} onChange={setOn} />;
}

function ChoicesExample({ as: Choices }: { as: typeof ChoiceCards }) {
  const [everyone, setEveryone] = useState(true);
  return (
    <Choices
      label="For whom"
      value={everyone}
      onChange={setEveryone}
      options={[
        { title: "For everyone", text: "It goes from WhatsApp for Inès too.", value: true },
        { title: "For me", text: "It goes from Tutti on all your devices.", value: false },
      ]}
    />
  );
}

function CheckRowExample() {
  const [on, setOn] = useState(true);
  return (
    <CheckRow
      title="Theo Okafor"
      subtitle="Slack"
      left={<Avatar name="Theo Okafor" size={sizes.avatar.list} />}
      on={on}
      onPress={() => setOn(!on)}
    >
      {on && <Net network="slack" next />}
    </CheckRow>
  );
}

function SelectableExample() {
  const [on, setOn] = useState(true);
  return (
    <SelectableRow label="Select the message" on={on} first onPress={() => setOn(!on)}>
      <View style={{ alignItems: "flex-start" }}>
        <BubbleText kind="theirs">{text}</BubbleText>
      </View>
    </SelectableRow>
  );
}

const person = (name: string) => ({ personId: name, name });
const reactions = [
  { emoji: "🎉", mine: false, people: ["Theo Okafor", "Jonas Weber", "Priya Raman"].map(person), unnamed: 0 },
  { emoji: "👍", mine: true, people: [], unnamed: 0 },
  { emoji: "👀", mine: false, people: [], unnamed: 4 },
];

function ReactionExample(props: { emoji: string }) {
  return <Reaction emoji={props.emoji} all={reactions} user="Ada" network="Google Chat" onToggle={nothing} />;
}

/** Opens something above the page. */
function Opens(props: { name: string; children: (close: () => void) => ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button label={`Open the ${props.name}`} onPress={() => setOpen(true)} />
      {open && props.children(() => setOpen(false))}
    </>
  );
}

function CheckExample() {
  return <Check size={18} color={useTheme().ink} />;
}

function PopoverExample() {
  const { ref, anchor, open, close } = useAnchor();
  return (
    <View ref={ref}>
      <Button label="Open the menu" onPress={open} />
      {anchor && (
        <Popover anchor={anchor} label="Example menu" width={260} onClose={close}>
          <MenuRow label="Mark all as read" onPress={close} />
        </Popover>
      )}
    </View>
  );
}

function InfoCardExample() {
  const { ref, anchor, open, close } = useAnchor();
  return (
    <View ref={ref}>
      <Button label="Open the card" onPress={open} />
      {anchor && (
        <InfoCard anchor={anchor} title="Person" width={300} onBack={close} onClose={close}>
          <ListRow title="Noor Haddad" onPress={close} />
        </InfoCard>
      )}
    </View>
  );
}

const kinds = ["solid", "soft", "quiet", "light", "danger", "inside", "raised"] as const;
const networks =
  "whatsapp sms telegram email slack teams linkedin instagram messenger imessage signal zulip irc bluesky gvoice x googlechat discord phone";
const text = "I will be there at 18:00.";
const photoSize = { width: 180, height: 118 };

const families: { title: string; parts: Record<string, ComponentType> }[] = [
  {
    title: "Text",
    parts: {
      T: () => (
        <>
          <Shown name="Title of a screen on a phone, 26">
            <T bold size={sizes.text.title}>
              Inès Carrel
            </T>
          </Shown>
          <Shown name="Header, 17">
            <T bold size={sizes.text.header}>
              Chat options
            </T>
          </Shown>
          <Shown name="Message, 15">
            <T>18:00 works for me.</T>
          </Shown>
          <Shown name="Second line, 14">
            <T size={sizes.text.second} muted>
              Hold each message for 5 seconds
            </T>
          </Shown>
          <Shown name="Time, 13">
            <T size={sizes.text.small} muted>
              09:40
            </T>
          </Shown>
          <Shown name="Link">
            <T onPress={nothing}>Lease for rue Oberkampf</T>
          </Shown>
        </>
      ),
      ErrorText: () => (
        <>
          <Shown name="Below a field">
            <ErrorText text="This number is too short." />
          </Shown>
          <Shown name="On a page with one form" wide>
            <ErrorText marked text="the password is not correct" />
          </Shown>
        </>
      ),
    },
  },
  {
    title: "Buttons",
    parts: {
      Button: () => (
        <>
          {kinds.map((kind) => (
            <Line key={kind}>
              <Presses of={kind}>
                <Button kind={kind} label="Retry" onPress={nothing} />
              </Presses>
              <Shown name={`${kind}, disabled`}>
                <Button kind={kind} label="Retry" disabled onPress={nothing} />
              </Shown>
            </Line>
          ))}
          <Shown name="Open">
            <Button label="Filters" open onPress={nothing} />
          </Shown>
          <Shown name="With an icon">
            <Button kind="solid" icon={Forward} label="Forward" onPress={nothing} />
          </Shown>
          <Shown name="Below a text, at its left edge">
            <Button kind="quiet" small flush icon={Plus} label="Add here" onPress={nothing} />
          </Shown>
          <Shown name="Strong, disabled">
            <Button strong kind="solid" label="Unlock" disabled onPress={nothing} />
          </Shown>
          <Shown name="Waits until it can start">
            <Button waits kind="solid" label="Next" disabled onPress={nothing} />
          </Shown>
          <Shown name="Roomy">
            <Button space="roomy" label="Keep as drafts" onPress={nothing} />
          </Shown>
          <Shown name="Sends by a network">
            <Button kind="solid" network="sms" next label="Send by SMS" onPress={nothing} />
          </Shown>
          <Shown name="Deletes">
            <Button kind="quiet" danger label="Delete" onPress={nothing} />
          </Shown>
          <Shown name="Stops something">
            <Button kind="light" danger label="Stop sharing" onPress={nothing} />
          </Shown>
          <Shown name="Narrow">
            <Button space="narrow" label="Retry" onPress={nothing} />
          </Shown>
          <Shown name="Without a line around it">
            <Button flat space="narrow" kind="quiet" label="Done" onPress={nothing} />
          </Shown>
          <Shown name="Small">
            <Button small label="Add" onPress={nothing} />
          </Shown>
          <Shown name="Less space at its sides">
            <Button small space="tight" kind="quiet" label="Do not send" onPress={nothing} />
          </Shown>
          <Shown name="Beside the name of an app">
            <Button space="snug" label="Open" onPress={nothing} />
          </Shown>
          <Shown name="More space at its sides">
            <Button space="roomy" kind="solid" network="sms" label="Retry" onPress={nothing} />
          </Shown>
          <Shown name="Much space at its sides">
            <Button space="wide" kind="solid" label="Open Tutti" onPress={nothing} />
          </Shown>
          <Shown name="Continues a text">
            <Button small space="link" kind="quiet" label="Create an account" onPress={nothing} />
          </Shown>
          <Shown name="High, at the end of a sheet">
            <Button height={48} kind="danger" label="Delete" onPress={nothing} />
          </Shown>
          <Shown name="Opens something">
            <Button small opens kind="quiet" label="1 more reply" onPress={nothing} />
          </Shown>
        </>
      ),
      IconButton: () => (
        <>
          <Presses>
            <IconButton icon={Phone} label="Call" onPress={nothing} />
          </Presses>
          <Shown name="Disabled">
            <IconButton icon={Phone} label="Call" disabled onPress={nothing} />
          </Shown>
          <Shown name="Active">
            <IconButton icon={Phone} label="Call" active onPress={nothing} />
          </Shown>
          <Shown name="Solid and round">
            <IconButton icon={Forward} label="Send" solid round onPress={nothing} />
          </Shown>
          <Shown name="Solid, disabled">
            <IconButton icon={Forward} label="Send" solid round disabled onPress={nothing} />
          </Shown>
          <Shown name="Strong, disabled">
            <IconButton icon={Forward} label="Send" solid strong round disabled onPress={nothing} />
          </Shown>
          <Shown name="Second, disabled">
            <IconButton icon={Forward} label="Send" solid second round disabled onPress={nothing} />
          </Shown>
          <Shown name="Waits until it can start, with a tip">
            <IconButton icon={Forward} label="Ask" tip="Ask" solid waits round disabled onPress={nothing} />
          </Shown>
          <Shown name="Raised">
            <IconButton icon={Phone} label="Mute" raised onPress={nothing} />
          </Shown>
          <Shown name="Quiet">
            <IconButton icon={Pencil} label="Edit" quiet onPress={nothing} />
          </Shown>
          <Shown name="Muted">
            <IconButton icon={Close} label="Hide" muted onPress={nothing} />
          </Shown>
          <Shown name="Open">
            <IconButton icon={More} label="More" quiet expanded onPress={nothing} />
          </Shown>
          <Shown name="Inside a field">
            <IconButton icon={Close} label="Clear" size={40} corner="inner" mark={18} onPress={nothing} />
          </Shown>
        </>
      ),
      TileButton: () => (
        <>
          <Presses>
            <TileButton icon={Search} label="Search" onPress={nothing} />
          </Presses>
          <Shown name="High">
            <TileButton high icon={Search} label="Search" onPress={nothing} />
          </Shown>
        </>
      ),
      EmojiButton: () => (
        <>
          {(["grid", "bar", "strip", "large"] as const).map((look) => (
            <Line key={look}>
              <Presses of={look}>
                <EmojiButton look={look} width={52} emoji="👍" label="React with 👍" onPress={nothing} />
              </Presses>
            </Line>
          ))}
          <Shown name="Opens the list of all of them">
            <EmojiButton look="large" width={52} label="Add a reaction" onPress={nothing} />
          </Shown>
        </>
      ),
      Tap: () => {
        const content = <T>Any content</T>;
        const style = { padding: spaces.near };
        return (
          <>
            {(["plain", "list", "tile", "card", "segment", "bare"] as const).map((kind) => (
              <Line key={kind}>
                <Presses of={kind}>
                  <Tap kind={kind} corner="control" label={kind} style={style} onPress={nothing}>
                    {content}
                  </Tap>
                </Presses>
                <Shown name={`${kind}, selected`}>
                  <Tap kind={kind} corner="control" selected label={kind} style={style} onPress={nothing}>
                    {content}
                  </Tap>
                </Shown>
              </Line>
            ))}
            {(["dashed", "faint"] as const).map((edge) => (
              <Shown key={edge} name={`card, ${edge}`}>
                <Tap kind="card" edge={edge} corner="control" label={edge} style={style} onPress={nothing}>
                  {content}
                </Tap>
              </Shown>
            ))}
            <Shown name="card, dashed, selected">
              <Tap
                kind="card"
                edge="dashed"
                corner="control"
                selected
                label="dashed"
                style={style}
                onPress={nothing}
              >
                {content}
              </Tap>
            </Shown>
            <Shown name="Open now">
              <Tap
                kind="list"
                aria-current="true"
                corner="control"
                label="open"
                style={style}
                onPress={nothing}
              >
                {content}
              </Tap>
            </Shown>
            <Shown name="Disabled">
              <Tap kind="card" disabled corner="control" label="disabled" style={style} onPress={nothing}>
                {content}
              </Tap>
            </Shown>
          </>
        );
      },
    },
  },
  {
    title: "Chips",
    parts: {
      Chip: () => (
        <>
          <Presses>
            <Chip label="Unread" selected={false} onPress={nothing} />
          </Presses>
          <Shown name="Selected">
            <Chip label="Unread" selected onPress={nothing} />
          </Shown>
          <Shown name="With a network">
            <Chip label="WhatsApp" network="whatsapp" selected={false} onPress={nothing} />
          </Shown>
          <Shown name="Block">
            <Chip block label="Mon" selected onPress={nothing} />
            <Chip block label="Sat" selected={false} onPress={nothing} />
          </Shown>
          <Shown name="Wide block">
            <Chip block="wide" label="Email 4" selected={false} onPress={nothing} />
          </Shown>
          <Shown name="Does something, with a sentence" wide>
            <Chip long label="Draft replies to all unread messages" onPress={nothing} />
          </Shown>
        </>
      ),
      ListChip: () => (
        <>
          <Shown name="Stays">
            <ListChip label="English" />
          </Shown>
          <Shown name="With a way out">
            <ListChip label="Français" onRemove={nothing} />
          </Shown>
        </>
      ),
      ChipRow: () => (
        <>
          <Shown name="Filters" wide>
            <ChipRow side={0} gap={6}>
              {["All 9", "New 2", "Email 4", "Slack 2", "From quotes 2"].map((label, i) => (
                <Chip key={label} block="wide" label={label} selected={i === 0} onPress={nothing} />
              ))}
            </ChipRow>
          </Shown>
          <Shown name="One row" wide>
            <ChipRow one side={0}>
              {["What did I miss?", "Draft replies to all unread messages"].map((label) => (
                <Chip key={label} long label={label} onPress={nothing} />
              ))}
            </ChipRow>
          </Shown>
        </>
      ),
      LineTab: () => (
        <>
          <Presses>
            <LineTab label="Threads" icon={Clock} selected={false} onPress={nothing} />
          </Presses>
          <Shown name="Selected">
            <LineTab label="Threads" icon={Clock} selected onPress={nothing} />
          </Shown>
          <Shown name="On a phone">
            <LineTab tight label="Threads" selected={false} onPress={nothing} />
          </Shown>
        </>
      ),
      Segments: () => (
        <>
          <Presses>
            <SegmentsExample options={sizeOptions} />
          </Presses>
          <Shown name="Networks, the next message goes to the first">
            <SegmentsExample
              options={[
                { label: "WhatsApp", value: "whatsapp", network: "whatsapp" },
                { label: "SMS", value: "sms", network: "sms" },
              ]}
            />
          </Shown>
          <Shown name="High, with equal parts" wide>
            <Segments fill high options={sizeOptions} value="small" onChange={nothing} />
          </Shown>
          <Shown name="As high as a button">
            <Segments high="button" options={sizeOptions} value="small" onChange={nothing} />
            <Segments high="row" options={sizeOptions} value="small" onChange={nothing} />
            <Segments edged high="row" options={sizeOptions} values={["small"]} onChange={nothing} />
          </Shown>
          <Shown name="More than one">
            <Segments options={sizeOptions} values={["small", "large"]} onChange={nothing} />
          </Shown>
          <Shown name="Disabled">
            <Segments options={sizeOptions} value="small" disabled onChange={nothing} />
          </Shown>
        </>
      ),
    },
  },
  {
    title: "Fields",
    parts: {
      Field: () => (
        <>
          <Shown name="Rest" wide>
            <Field label="Team name" placeholder="For example, Studio move" />
          </Shown>
          <Focus wide>
            <Field label="Team name" defaultValue="Studio mo" />
          </Focus>
          <Shown name="Error" wide>
            <Field label="Phone number" defaultValue="+33 6 55 50" error="This number is too short." />
          </Shown>
          <Shown name="With a note" wide>
            <Field label="API key" placeholder="Paste your key" note="It stays on your Tutti server." />
          </Shown>
          <Shown name="Disabled" wide>
            <Field label="Workspace" defaultValue="Northlight" editable={false} />
          </Shown>
          <Shown name="The user makes it higher" wide>
            <Field multiline resizes label="What it should do" defaultValue="Say yes if I am free." />
          </Shown>
          <Shown name="Search" wide>
            <Field label="Find a chat" hideLabel icon={Search} placeholder="Find a chat" />
          </Shown>
          <Shown name="Pale, above a list" wide>
            <Field pale label="Search the list" hideLabel icon={Search} placeholder="Search the list" />
          </Shown>
          <Shown name="Large" wide>
            <Field large label="Search everything" hideLabel icon={Search} placeholder="Search everything" />
          </Shown>
        </>
      ),
      MomentField: () => (
        <Shown name="A date and a time" wide>
          <MomentField label="Date and time" value="2027-01-31T09:30" onChange={nothing} />
          <MomentField only="date" label="Date" value="2027-01-31" onChange={nothing} />
        </Shown>
      ),
      Input: () => (
        <Shown name="Without a border" wide>
          <Input label="Message" placeholder="Message to Inès" />
        </Shown>
      ),
      CodeField: () => (
        <>
          <Shown name="With a line below" wide>
            <CodeExample />
          </Shown>
          <Focus wide>
            <CodeExample />
          </Focus>
        </>
      ),
      CodeText: () => (
        <Shown name="Rest" wide>
          <CodeText label="Part of a file" text={codeSample} />
        </Shown>
      ),
      Range: () => (
        <Presses wide>
          <RangeExample />
        </Presses>
      ),
      Slider: () => (
        <Shown name="Rest">
          <SliderExample />
        </Shown>
      ),
      Switch: () => (
        <>
          <Shown name="On">
            <SwitchExample on />
          </Shown>
          <Shown name="Off">
            <SwitchExample on={false} />
          </Shown>
          <Shown name="Disabled">
            <SwitchExample on={false} disabled />
          </Shown>
          <Focus>
            <SwitchExample on />
          </Focus>
        </>
      ),
      Destination: () => (
        <Shown name="In a line that the user presses" wide>
          <Tap
            kind="card"
            corner="bar"
            label="Reply to Inès and Camille"
            style={{
              flexDirection: "row",
              alignItems: "center",
              gap: 10,
              minHeight: 54,
              paddingHorizontal: 14,
            }}
            onPress={nothing}
          >
            <Destination
              mark={<Net network="email" next />}
              title="Reply to Inès and Camille"
              note="Everyone in this email"
            />
          </Tap>
        </Shown>
      ),
      SendField: () => (
        <Shown name="In its box" wide>
          <SendBox>
            <SendField label="Message" placeholder="Message to Inès" />
          </SendBox>
        </Shown>
      ),
      SendBox: () => (
        <Shown name="Rest" wide>
          <SendBox>
            <SendField label="Message to Inès" placeholder="Message to Inès" />
          </SendBox>
        </Shown>
      ),
      CheckLine: () => (
        <>
          <Shown name="Rest">
            <CheckLineExample />
          </Shown>
          <Focus>
            <CheckLineExample />
          </Focus>
        </>
      ),
      CheckBox: () => (
        <>
          <Shown name="On">
            <CheckBox on />
          </Shown>
          <Shown name="Off">
            <CheckBox on={false} />
          </Shown>
          <Shown name="In a card">
            <CheckBox look="card" on />
            <CheckBox look="card" on={false} />
          </Shown>
          <Shown name="In a form">
            <CheckBox look="form" on />
            <CheckBox look="form" on={false} />
          </Shown>
          <Shown name="For all the rows">
            <CheckBox look="all" on />
            <CheckBox look="all" on={false} />
          </Shown>
          <Shown name="In a table">
            <CheckBox look="table" on />
            <CheckBox look="table" on={false} />
          </Shown>
        </>
      ),
    },
  },
  {
    title: "Rows",
    parts: {
      Row: () => (
        <Shown name="Two buttons">
          <Row>
            <Button kind="solid" label="Merge" onPress={nothing} />
            <Button label="Preview" onPress={nothing} />
          </Row>
        </Shown>
      ),
      ListRow: () => (
        <>
          <Presses wide>
            <ListRow
              left={<Net network="whatsapp" />}
              title="WhatsApp"
              subtitle="+33 6 55 50 41 18"
              opens
              onPress={nothing}
            />
          </Presses>
          <Shown name="Selected" wide>
            <ListRow title="WhatsApp" subtitle="+33 6 55 50 41 18" selected onPress={nothing} />
          </Shown>
          <Shown name="With a strong title" wide>
            <ListRow bold icon={MapPin} title="Inès sees where you are" subtitle="Until 10:48, 1 hour left" />
          </Shown>
          <Shown name="Error" wide>
            <ListRow icon={Settings} title="LinkedIn" subtitle="Signed out" danger opens />
          </Shown>
          <Shown name="With a button beside it" wide>
            <ListRow
              title="The van is booked."
              subtitle="Noor, 09:30"
              beside={<IconButton icon={Close} label="Unpin" onPress={nothing} />}
              onPress={nothing}
            />
          </Shown>
          <Shown name="Deletes" wide>
            <ListRow deletes icon={Trash} title="Delete" onPress={nothing} />
          </Shown>
          <Shown name="In a card inside another card" wide>
            <Card>
              <ListRow inner title="Look at the calendar" subtitle="Free and busy times only" opens />
            </Card>
          </Shown>
        </>
      ),
      PlaceRow: () => (
        <>
          <Shown name="With news" wide>
            <PlaceRow label="Threads" icon={Thread} count={2} onPress={nothing} />
          </Shown>
          <Shown name="The open page" wide>
            <PlaceRow label="Calls" icon={Calls} on onPress={nothing} />
          </Shown>
          <Shown name="A question" wide>
            <PlaceRow label="Same person?" icon={Merge} note="3 to check" onPress={nothing} />
          </Shown>
          <Shown name="It happens now" wide>
            <PlaceRow bold label="You share your location" icon={MapPin} note="1 chat" onPress={nothing} />
          </Shown>
        </>
      ),
      CheckRow: () => (
        <>
          <Shown name="Rest" wide>
            <CheckRowExample />
          </Shown>
          <Focus wide>
            <CheckRowExample />
          </Focus>
          <Shown name="Disabled" wide>
            <CheckRow title="Maman" subtitle="SMS cannot carry files" on={false} disabled onPress={nothing} />
          </Shown>
          <Shown name="High" wide>
            <CheckRow high title="Theo Okafor" subtitle="Slack" on={false} onPress={nothing} />
          </Shown>
          <Shown name="Always selected" wide>
            <CheckRow high title="Theo Okafor" subtitle="Also in your contacts" on />
          </Shown>
        </>
      ),
      ChoiceCards: () => (
        <>
          <Shown name="Rest" wide>
            <ChoicesExample as={ChoiceCards} />
          </Shown>
          <Focus wide>
            <ChoicesExample as={ChoiceCards} />
          </Focus>
        </>
      ),
      ChoiceRows: () => (
        <Shown name="Rest" wide>
          <ChoicesExample as={ChoiceRows} />
        </Shown>
      ),
      OptionRow: () => (
        <>
          <Shown name="Rest" wide>
            <OptionRow title="Size" subtitle="Of each picture">
              <SelectExample />
            </OptionRow>
          </Shown>
          <Shown name="With an icon" wide>
            <OptionRow left={<Net network="sms" />} title="SMS" subtitle="+33 6 55 50 41 18">
              <SelectExample />
            </OptionRow>
          </Shown>
          <Shown name="Without a card" wide>
            <OptionRow bare title="Size" subtitle="Of each picture">
              <SelectExample />
            </OptionRow>
          </Shown>
          <Shown name="Control below" wide>
            <OptionRow below title="Size">
              <SelectExample />
            </OptionRow>
          </Shown>
        </>
      ),
      FactRow: () => (
        <Shown name="Rest" wide>
          <FactRow name="First message" value="4 March 2023, by SMS" />
        </Shown>
      ),
      SwitchRow: () => (
        <>
          <Shown name="On" wide>
            <SwitchRow title="Undo send" subtitle="Hold each message for 5 seconds" on onChange={nothing} />
          </Shown>
          <Shown name="Off" wide>
            <SwitchRow
              title="Undo send"
              subtitle="Each message leaves at once"
              on={false}
              onChange={nothing}
            />
          </Shown>
          <Shown name="Disabled" wide>
            <SwitchRow
              left={<Net network="slack" />}
              title="Read receipts on Slack"
              subtitle="Slack does not have them"
              on={false}
              disabled
              onChange={nothing}
            />
          </Shown>
        </>
      ),
    },
  },
  {
    title: "Cards",
    parts: {
      Card: () => (
        <>
          <Shown name="With rows" wide>
            <Card>
              <ListRow title="WhatsApp" subtitle="+33 6 55 50 41 18" />
              <ListRow title="Email" subtitle="ines@carrel.example" />
            </Card>
          </Shown>
          <Shown name="Strong" wide>
            <Card strong>
              <ListRow title="First message" />
              <ListRow title="Messages" />
            </Card>
          </Shown>
          <Shown name="With a pixel for each line" wide>
            <Card lineRoom>
              <ListRow title="WhatsApp" subtitle="+33 6 55 50 41 18" />
              <ListRow title="Email" subtitle="ines@carrel.example" />
            </Card>
          </Shown>
          <Shown name="With a space inside" wide>
            <Card padded>
              <T bold>Is this the same person?</T>
            </Card>
          </Shown>
        </>
      ),
      Section: () => (
        <>
          <Shown name="Rest" wide>
            <Section
              title="Section, card and list row"
              note="A section has a title, a line of help and one card."
            >
              <Card>
                <ListRow title="Telegram" subtitle="Telegram signed you out" />
              </Card>
            </Section>
          </Shown>
          <Shown name="In a sheet" wide>
            <Section near title="Logic">
              <Card>
                <ListRow title="Repeat" subtitle="Do steps again, with a limit" />
              </Card>
            </Section>
          </Shown>
          <Shown name="About a network" wide>
            <Section title="Timer on Signal" network="signal">
              <T>1 day</T>
            </Section>
          </Shown>
        </>
      ),
      Folded: () => (
        <Shown name="Closed" wide>
          <Folded>
            <Card>
              <ListRow title="Telegram" subtitle="What few people change" />
            </Card>
          </Folded>
        </Shown>
      ),
      InfoBox: () => (
        <Shown name="Rest" wide>
          <InfoBox text="Messages that are already gone do not come back." />
        </Shown>
      ),
      KeptFrame: () => (
        <Shown name="Around a recording" wide>
          <KeptFrame>
            <T style={{ padding: spaces.side }}>Voice message</T>
          </KeptFrame>
        </Shown>
      ),
      MediaCard: () => (
        <>
          <Presses wide>
            <MediaCard label="Open Plan A.pdf" onPress={nothing}>
              <T style={{ padding: spaces.side }}>Plan A.pdf</T>
            </MediaCard>
          </Presses>
          <Shown name="With a button beside it" wide>
            <MediaCard
              label="Open Plan A.pdf"
              right={<IconButton icon={Download} label="Download Plan A.pdf" onPress={nothing} />}
              onPress={nothing}
            >
              <T style={{ padding: spaces.side }}>Plan A.pdf</T>
            </MediaCard>
          </Shown>
          <Shown name="As wide as its content" wide>
            <MediaCard size="fit">
              <T style={{ padding: spaces.side }}>Plan A.pdf</T>
            </MediaCard>
          </Shown>
          <Shown name="Deleted by its author" wide>
            <MediaCard kept size="wide">
              <T style={{ padding: spaces.side }}>Plan A.pdf</T>
            </MediaCard>
          </Shown>
          <Shown name="Error" wide>
            <MediaCard size="wide" danger>
              <T style={{ padding: spaces.side }}>Plan A.pdf</T>
            </MediaCard>
          </Shown>
        </>
      ),
      MediaFrame: () => (
        <>
          <Shown name="A photo that loads">
            <MediaFrame round label="Open Kitchen.jpg" size={photoSize} onPress={nothing} />
          </Shown>
          <Shown name="Without a background">
            <MediaFrame round clear label="Open Flowers.png" size={photoSize} onPress={nothing}>
              <CheckExample />
            </MediaFrame>
          </Shown>
          <Shown name="Error">
            <MediaFrame
              round
              label="Open Van.jpg"
              size={photoSize}
              error="The file is not here."
              onPress={nothing}
            />
          </Shown>
          <Focus>
            <MediaFrame round label="Open Kitchen.jpg" size={photoSize} onPress={nothing} />
          </Focus>
        </>
      ),
      MediaTile: () => (
        <Presses wide>
          <MediaTile role="button" label="Open Plan A.pdf" name="Plan A.pdf" onPress={nothing}>
            <CheckExample />
          </MediaTile>
        </Presses>
      ),
      PictureChoice: () => (
        <>
          <Shown name="Off">
            <View style={{ width: 150 }}>
              <PictureChoice label="A train" on={false} onPress={nothing}>
                <CheckExample />
              </PictureChoice>
            </View>
          </Shown>
          <Shown name="Selected">
            <View style={{ width: 150 }}>
              <PictureChoice label="A train" on onPress={nothing}>
                <CheckExample />
              </PictureChoice>
            </View>
          </Shown>
          <Shown name="Without its picture">
            <View style={{ width: 150 }}>
              <PictureChoice label="A train" on={false} onPress={nothing} />
            </View>
          </Shown>
        </>
      ),
      VoteRow: () => (
        <>
          <Shown name="One answer" wide>
            <VoteRow label="08:46" who="Inès, Noor" part={0.66} on={false} onPress={nothing} />
            <VoteRow label="10:12" who="You" part={0.33} on onPress={nothing} />
          </Shown>
          <Shown name="Several answers" wide>
            <VoteRow several label="10:12" who="You" part={1} on onPress={nothing} />
          </Shown>
        </>
      ),
      Thumb: () => (
        <>
          <Shown name="Rest">
            <Thumb label="Open Plan A.pdf" on={false} onPress={nothing}>
              <CheckExample />
            </Thumb>
          </Shown>
          <Shown name="Open now">
            <Thumb label="Open Plan B.pdf" on onPress={nothing}>
              <CheckExample />
            </Thumb>
          </Shown>
          <Focus>
            <Thumb label="Open Plan A.pdf" on={false} onPress={nothing}>
              <CheckExample />
            </Thumb>
          </Focus>
        </>
      ),
      PlayButton: () => (
        <>
          <Line>
            <Presses>
              <PlayButton label="Play" plays={false} onPress={nothing} />
            </Presses>
          </Line>
          <Line>
            <Presses of="inside">
              <PlayButton inside label="Play" plays={false} onPress={nothing} />
            </Presses>
          </Line>
          <Shown name="It plays">
            <PlayButton label="Pause" plays onPress={nothing} />
          </Shown>
        </>
      ),
    },
  },
  {
    title: "Menus",
    parts: {
      MenuTitle: () => (
        <Shown name="The name of a group" wide>
          <MenuTitle text="Order of the chats" />
        </Shown>
      ),
      MenuLine: () => (
        <Shown name="Between two groups" wide>
          <MenuLine />
        </Shown>
      ),
      MenuSwitch: () => (
        <>
          <Shown name="An option" wide>
            <MenuSwitch label="Hide when empty" on onChange={nothing} />
          </Shown>
          <Shown name="With the value of now" wide>
            <MenuSwitch
              label="Always use WhatsApp for Alice"
              detail="Now: the network of the last message"
              on={false}
              onChange={nothing}
            />
          </Shown>
        </>
      ),
      MenuRow: () => (
        <>
          <Presses wide>
            <MenuRow left={<Net network="sms" />} label="SMS" onPress={nothing} />
          </Presses>
          <Shown name="Selected" wide>
            <MenuRow left={<Net network="whatsapp" next />} label="WhatsApp" selected onPress={nothing} />
          </Shown>
          <Shown name="With a second line" wide>
            <MenuRow label="Gemma 3 4B" detail="3 GB" onPress={nothing} />
          </Shown>
          <Shown name="Low" wide>
            <Low value={true}>
              <MenuRow left={<CheckExample />} label="Oldest first" onPress={nothing} />
            </Low>
          </Shown>
          <Shown name="One of many results" wide>
            <MenuRow
              label="Square Gardette"
              detail="Park, 200 m"
              onPage
              height={56}
              size={sizes.text.small}
              detailSize={sizes.text.second}
              onPress={nothing}
            />
          </Shown>
          <Shown name="On a page, selected" wide>
            <MenuRow label="Agence Roy" detail="3 rue Oberkampf, 350 m" onPage selected onPress={nothing} />
          </Shown>
          <Shown name="Checked" wide>
            <MenuRow left={<CheckExample />} label="Newest first" checked onPress={nothing} />
          </Shown>
          <Shown name="At a message" wide>
            <MenuRow height={44} size={14} weight="medium" label="Pin" onPress={nothing} />
          </Shown>
          <Shown name="Deletes" wide>
            <MenuRow danger label="Disconnect" detail="Your messages stay in Tutti" onPress={nothing} />
          </Shown>
          <Shown name="With a number" wide>
            <MenuRow label="Work" detail="2 accounts" right={<Badge value={3} />} onPress={nothing} />
          </Shown>
        </>
      ),
      PickList: () => (
        <>
          <Shown name="With a search" wide>
            <PickListExample />
          </Shown>
          <Shown name="On a page" wide>
            <PickListExample card />
          </Shown>
        </>
      ),
      PickItem: () => (
        <>
          <Shown name="Selected" wide>
            <PickItem label="Inter" selected onPress={nothing} />
          </Shown>
          <Shown name="High, with a second line" wide>
            <PickItem
              high
              label="As in settings"
              detail="The Messages font"
              selected={false}
              onPress={nothing}
            />
          </Shown>
        </>
      ),
      Popover: () => (
        <Shown name="Beside its button">
          <PopoverExample />
        </Shown>
      ),
      Picker: () => (
        <>
          <Presses>
            <Picker label="Size: Medium" text="Medium" opens="menu" onPress={nothing} />
          </Presses>
          <Shown name="Roomy">
            <Picker roomy label="Size: Medium" text="Medium" opens="menu" onPress={nothing} />
          </Shown>
          <Shown name="The network of the next message">
            <Picker next="slack" roomy label="Network: Slack" text="Slack" opens="menu" onPress={nothing} />
          </Shown>
        </>
      ),
      Select: () => (
        <>
          <Shown name="Rest">
            <SelectExample />
          </Shown>
          <Shown name="A choice from before">
            <OldChoiceExample value="bell" />
          </Shown>
          <Shown name="Without it">
            <OldChoiceExample value="tone" />
          </Shown>
          {(["same", "changed", "add", "quiet", "plain"] as const).map((look) => (
            <Shown key={look} name={look}>
              <SelectExample look={look} />
            </Shown>
          ))}
          <Shown name="Each press takes the next one">
            <SelectExample look="same" steps />
          </Shown>
        </>
      ),
    },
  },
  {
    title: "Sheets",
    parts: {
      InfoCard: () => (
        <Shown name="Beside its thing">
          <InfoCardExample />
        </Shown>
      ),
      Sheet: () => (
        <>
          <Shown name="The second of two steps">
            <Opens name="step">
              {(close) => (
                <Sheet title="Choose the model" step="2 of 2" onBack={close} onClose={close}>
                  <T>The arrow goes to the first step.</T>
                </Sheet>
              )}
            </Opens>
          </Shown>
          <Shown name="A page of its own">
            <Opens name="page">
              {(close) => (
                <Sheet page title="Chat options" onClose={close}>
                  <TileButton label="Pin" icon={Pin} onPress={close} />
                </Sheet>
              )}
            </Opens>
          </Shown>
          <Shown name="Without a grabber and a cross on a phone">
            <Opens name="question">
              {(close) => (
                <Sheet
                  bare="question"
                  title="Inès deleted this message"
                  text="Tutti kept its copy."
                  onClose={close}
                >
                  <Button label="Close" onPress={close} />
                </Sheet>
              )}
            </Opens>
          </Shown>
          <Shown name="In place of a card beside a thing on a phone">
            <Opens name="card">
              {(close) => (
                <Sheet card title="Who reacted" onClose={close}>
                  <ListRow title="Noor Haddad" />
                </Sheet>
              )}
            </Opens>
          </Shown>
          <Shown name="With more after a scroll on a phone">
            <Opens name="long sheet">
              {(close) => (
                <Sheet title="Message" more={<T>The rest of it.</T>} onClose={close}>
                  <Button label="Reply" onPress={close} />
                </Sheet>
              )}
            </Opens>
          </Shown>
          <Shown name="A dialog, and a sheet from the bottom on a phone">
            <Opens name="sheet">
              {(close) => (
                <Sheet
                  network="whatsapp"
                  title="Merge these two chats?"
                  beside={<IconButton label="More" icon={More} onPress={nothing} />}
                  footer={<Button kind="solid" wide label="Merge" onPress={close} />}
                  onClose={close}
                >
                  <T>You can split them again.</T>
                </Sheet>
              )}
            </Opens>
          </Shown>
        </>
      ),
      SheetButtons: () => (
        <Shown name="The last buttons of a sheet" wide>
          <SheetButtons>
            <Button label="Cancel" onPress={nothing} />
            <Button kind="danger" label="Delete" onPress={nothing} />
          </SheetButtons>
        </Shown>
      ),
      ActionSheet: () => (
        <Shown name="Without a title">
          <Opens name="actions">
            {(close) => (
              <ActionSheet
                title="All actions"
                actions={[
                  { title: "Forward", icon: Forward, run: nothing },
                  { title: "Download", icon: Download, run: nothing },
                ]}
                onClose={close}
              />
            )}
          </Opens>
        </Shown>
      ),
      TopDialog: () => (
        <Shown name="Without a title bar">
          <Opens name="top dialog">
            {(close) => (
              <TopDialog title="Command palette" onClose={close}>
                <ListRow title="Next chat" onPress={close} />
              </TopDialog>
            )}
          </Opens>
        </Shown>
      ),
      SidePane: () => (
        <>
          <Shown name="At the right edge of a wide screen">
            <Opens name="pane">
              {(close) => (
                <SidePane
                  title="Send 2 files to Inès"
                  width={440}
                  footer={<Button kind="solid" label="Send the files" onPress={close} />}
                  onClose={close}
                >
                  <T>The chat beside it stays clear.</T>
                </SidePane>
              )}
            </Opens>
          </Shown>
          <Shown name="With less space, for a form">
            <Opens name="tight pane">
              {(close) => (
                <SidePane
                  tight
                  title="Add to the chat"
                  width={400}
                  footer={<Button kind="solid" label="Send the poll" onPress={close} />}
                  onClose={close}
                >
                  <T>A question and its answers.</T>
                </SidePane>
              )}
            </Opens>
          </Shown>
        </>
      ),
      FullScreen: () => (
        <Shown name="For one thing, such as a photo">
          <Opens name="complete screen">
            {(close) => (
              <FullScreen title="Kitchen.jpg" onClose={close}>
                <Header title="Kitchen.jpg" onBack={close} />
              </FullScreen>
            )}
          </Opens>
        </Shown>
      ),
    },
  },
  {
    title: "Bars and notices",
    parts: {
      Header: () => (
        <>
          <Shown name="With a way back" wide>
            <Header title="Chat options" subtitle="Inès Carrel" onBack={nothing} />
          </Shown>
          <Shown name="With a title that opens a page" wide>
            <Header title="Inès Carrel" titleHint="About this chat" onTitle={nothing} />
          </Shown>
          <Shown name="Large, on a phone" wide>
            <Header large title="Chats" />
          </Shown>
        </>
      ),
      NavItem: () => (
        <>
          <Presses>
            <NavItem label="Settings" icon={Settings} on={false} onPress={nothing} />
          </Presses>
          <Shown name="Open now">
            <NavItem label="Settings" icon={Settings} on onPress={nothing} />
          </Shown>
          <Shown name="Something new">
            <NavItem label="Settings" icon={Settings} on={false} dot="settings" onPress={nothing} />
          </Shown>
          <Shown name="In a column, open now">
            <NavItem column label="Settings" icon={Settings} on onPress={nothing} />
          </Shown>
        </>
      ),
      Notice: () => (
        <>
          <Shown name="Rest" wide>
            <Notice icon={Clock} title="This computer is offline" text="It tries again by itself." />
          </Shown>
          <Shown name="Busy" wide>
            <Notice state="busy" title="Calling your server" text="tutti.home.example" />
          </Shown>
          <Shown name="With an action" wide>
            <Notice network="whatsapp" title="WhatsApp does not answer" text="The other networks work.">
              <Button kind="raised" label="Try now" onPress={nothing} />
            </Notice>
          </Shown>
          <Shown name="A bar below the top of a page" wide>
            <Notice bar icon={NoSignal} title="This computer is offline" text="It tries again by itself." />
          </Shown>
          <Shown name="Error" wide>
            <Notice
              state="danger"
              title="LinkedIn signed you out"
              text="New messages wait on LinkedIn until you sign in."
            />
          </Shown>
        </>
      ),
      ActionBar: () => (
        <>
          <Presses wide>
            <ActionBar text="Deleted for everyone" action="Undo" onPress={nothing} />
          </Presses>
          <Shown name="After a change of an option" wide>
            <ActionBar quiet text="WhatsApp is now fixed for Inès" action="Undo" onPress={nothing} />
          </Shown>
          <Shown name="The one thing that the user wants" wide>
            <ActionBar
              strong
              text="12 new since yesterday, 18:40"
              action="Go to the first"
              onPress={nothing}
            />
          </Shown>
          <Shown name="Above the message field" wide>
            <ActionBar large text="Deleted for you" action="Undo" onPress={nothing} />
          </Shown>
          <Shown name="Above the message field, without an action" wide>
            <ActionBar large text="Pinned in this chat" />
          </Shown>
          <Shown name="Without an action" wide>
            <ActionBar text="Work: 3 messages marked as read" />
          </Shown>
        </>
      ),
      AnswerBar: () => (
        <Presses wide>
          <AnswerBar
            title="18:00. You are in Private now."
            text="Work is quiet until tomorrow, 09:00."
            answers={[
              { label: "Stay in Work", onPress: nothing },
              { label: "OK", onPress: nothing },
            ]}
          />
        </Presses>
      ),
      Progress: () => (
        <>
          <Shown name="Part" wide>
            <Progress label="Telegram" value={0.35} />
          </Shown>
          <Shown name="Done" wide>
            <Progress label="Email" value={1} />
          </Shown>
          <Shown name="On a gray box" wide>
            <Progress onSoft label="All" value={0.43} />
          </Shown>
        </>
      ),
      Spinner: () => (
        <>
          <Shown name="In a card">
            <Spinner />
          </Shown>
          <Shown name="In a bar">
            <Spinner look="bar" />
          </Shown>
        </>
      ),
    },
  },
  {
    title: "Pages",
    parts: {
      Page: () => (
        <Shown name="With two columns">
          <View style={{ width: 640, maxWidth: "100%", height: 160 }}>
            <Page>
              <Column width={200}>
                <T>First column</T>
              </Column>
              <Column width={200}>
                <T>Second column</T>
              </Column>
            </Page>
          </View>
        </Shown>
      ),
      Column: () => (
        <Shown name="Two sections below each other" wide>
          <Row>
            <Column width={200}>
              <T>First section</T>
              <T>Second section</T>
            </Column>
          </Row>
        </Shown>
      ),
    },
  },
  {
    title: "Avatars",
    parts: {
      Avatar: () => (
        <>
          <Shown name="Person page, 84">
            <Avatar name="Jonas Weber" size={sizes.avatar.page} />
          </Shown>
          <Shown name="Chat row, 46">
            <Avatar name="Priya Raman" />
          </Shown>
          <Shown name="List row, 40">
            <Avatar name="Theo Okafor" size={sizes.avatar.list} />
          </Shown>
          <Shown name="Unknown number">
            <Avatar name="+33 6 55 50 64 20" />
          </Shown>
          <Shown name="Team">
            <Avatar name="Studio move" group />
          </Shown>
          <Shown name="On a selected row">
            <Avatar name="Theo Okafor" size={sizes.avatar.list} selected />
          </Shown>
        </>
      ),
      SenderPhoto: () => (
        <>
          <Shown name="Beside a message, 36">
            <SenderPhoto name="Jonas Weber" network="teams" />
          </Shown>
          <Shown name="Without a network icon">
            <SenderPhoto name="Jonas Weber" />
          </Shown>
        </>
      ),
    },
  },
  {
    title: "Network icons and marks",
    parts: {
      Net: () => (
        <>
          {networks.split(" ").map((network) => (
            <Shown key={network} name={network}>
              <Net network={network} />
            </Shown>
          ))}
          <Shown name="Goes here next">
            <Net network="whatsapp" next />
          </Shown>
        </>
      ),
      NextMark: () => (
        <Shown name="Rest">
          <NextMark />
        </Shown>
      ),
      NetFilter: () => (
        <>
          <Shown name="Rest">
            <NetFilter network="sms" label="SMS" on={false} pale={false} onPress={nothing} />
          </Shown>
          <Shown name="Another one is on">
            <NetFilter network="sms" label="SMS" on={false} pale onPress={nothing} />
          </Shown>
          <Focus>
            <NetFilter network="sms" label="SMS" on pale={false} onPress={nothing} />
          </Focus>
        </>
      ),
      AssistantMark: () => (
        <>
          <Shown name="Rest">
            <AssistantMark />
          </Shown>
          <Shown name="Goes here next">
            <AssistantMark next />
          </Shown>
        </>
      ),
      Badge: () => (
        <>
          <Shown name="New messages">
            <Badge value={4} />
          </Shown>
          <Shown name="More than 99">
            <Badge value={120} />
          </Shown>
          <Shown name="Small, on an avatar">
            <Badge small value={4} />
          </Shown>
          <Shown name="Low, at the end of a line">
            <Badge low value={1} />
          </Shown>
        </>
      ),
      FailedMark: () => (
        <Shown name="A message was not sent">
          <FailedMark />
        </Shown>
      ),
      Count: () => (
        <>
          <Shown name="Rest">
            <Count value={4} />
          </Shown>
          <Shown name="People who get the next message">
            <Count value={4} next />
          </Shown>
        </>
      ),
    },
  },
  {
    title: "Messages",
    parts: {
      LineLink: () => (
        <>
          <Shown name="Rest">
            <LineLink label="Show original" onPress={nothing} />
          </Shown>
          <Shown name="Alone">
            <LineLink plain label="1.5x" hint="Speed: 1.5x" onPress={nothing} />
          </Shown>
          <Shown name="Large">
            <LineLink large label="Undo" onPress={nothing} />
          </Shown>
          <Focus>
            <LineLink label="Show original" onPress={nothing} />
          </Focus>
        </>
      ),
      BubbleText: () => (
        <>
          {(["mine", "theirs", "waits", "private", "later", "failed", "deleted", "kept"] as const).map(
            (kind) => (
              <Shown key={kind} name={kind}>
                <BubbleText kind={kind}>{text}</BubbleText>
              </Shown>
            ),
          )}
          <Shown name="Two lines of a long text">
            <BubbleText kind="later" lines={2} selectable>
              {`${text} `.repeat(12)}
            </BubbleText>
          </Shown>
        </>
      ),
      BubbleField: () => (
        <Shown name="The text of a workflow, before it leaves">
          <BubbleFieldExample />
        </Shown>
      ),
      MessageBox: () => (
        <>
          <Shown name="A message">
            <MessageBox kind="theirs">
              <T>{text}</T>
            </MessageBox>
          </Shown>
          <Shown name="Only its text">
            <MessageBox kind="theirs" look="bare">
              <T>{text}</T>
            </MessageBox>
          </Shown>
          <Shown name="Around its own surface">
            <MessageBox kind="theirs" look="frame">
              <MediaCard>
                <T style={{ padding: spaces.side }}>14 rue Oberkampf</T>
              </MediaCard>
            </MessageBox>
          </Shown>
        </>
      ),
      SelectableRow: () => (
        <>
          <Shown name="Rest" wide>
            <SelectableExample />
          </Shown>
          <Focus wide>
            <SelectableExample />
          </Focus>
        </>
      ),
      Reaction: () => (
        <>
          <Shown name="From other people">
            <ReactionExample emoji="🎉" />
          </Shown>
          <Shown name="With yours">
            <ReactionExample emoji="👍" />
          </Shown>
          <Shown name="Without names">
            <ReactionExample emoji="👀" />
          </Shown>
          <Focus>
            <ReactionExample emoji="🎉" />
          </Focus>
        </>
      ),
      Toolbar: () => (
        <Shown name="Below the pointer">
          <View role="article" aria-label={text} style={{ marginTop: 44 }}>
            <BubbleText kind="theirs">{text}</BubbleText>
            <Toolbar label="Message actions">
              <EmojiButton look="bar" width={38} emoji="👍" label="React with 👍" onPress={nothing} />
              <IconButton icon={Forward} label="Forward" size={38} onPress={nothing} />
            </Toolbar>
          </View>
        </Shown>
      ),
      Beside: () => (
        <>
          <Shown name="From a person">
            <Beside icon={<Net network="slack" />} below="09:30">
              <BubbleText kind="theirs">The van is booked.</BubbleText>
            </Beside>
          </Shown>
          <Shown name="From you" wide>
            <Beside right done icon={<Net network="whatsapp" />} below="09:40">
              <BubbleText kind="mine">{text}</BubbleText>
            </Beside>
          </Shown>
        </>
      ),
      QuoteBox: () => (
        <>
          <Shown name="Rest">
            <QuoteBox name="Inès" body="Are you still in the old flat?" />
          </Shown>
          <Shown name="Without its message">
            <QuoteBox short name="Inès" body="Are you still in the old flat?" />
          </Shown>
          <Shown name="Opens the thread">
            <QuoteBox name="Inès" body="Are you still in the old flat?" onPress={nothing} />
          </Shown>
          <Focus>
            <QuoteBox name="Inès" body="Are you still in the old flat?" onPress={nothing} />
          </Focus>
        </>
      ),
      NewLine: () => (
        <>
          <Shown name="Above the first new message" wide>
            <NewLine count={3} menu={noMenu} />
          </Shown>
          <Shown name="Above the first message of the day" wide>
            <NewLine count={3} day="Today" menu={noMenu} />
          </Shown>
        </>
      ),
      Separator: () => (
        <Shown name="A day" wide>
          <Separator text="Today" />
        </Shown>
      ),
    },
  },
];

const colors = [
  { name: "Ink", key: "ink", use: "Text, sent messages, main button" },
  { name: "Grey text", key: "muted", use: "Second line, times" },
  { name: "Edge", key: "edge", use: "Borders of fields and chips" },
  { name: "Soft", key: "soft", use: "Received messages, soft button" },
  { name: "Panel", key: "panel", use: "Chat list" },
  { name: "Signal", key: "signal", use: "Where the next message goes. Nothing else." },
  { name: "Red", key: "danger", use: "Not sent. End or stop." },
] as const;

function Colors() {
  const t = useTheme();
  return (
    <Row gap={spaces.sheet}>
      {colors.map((c) => (
        <View key={c.key} style={{ width: 160, gap: spaces.tight, alignSelf: "flex-start" }}>
          <View
            style={{
              height: 88,
              borderRadius: corners.bar,
              borderWidth: 1,
              borderColor: t.line,
              backgroundColor: t[c.key],
            }}
          />
          <T bold>{c.name}</T>
          <T size={sizes.text.small} muted>
            {t[c.key]}
          </T>
          <T size={sizes.text.small} muted>
            {c.use}
          </T>
        </View>
      ))}
    </Row>
  );
}

function Parts() {
  return (
    <ScrollView style={{ flex: 1 }} contentContainerStyle={{ padding: spaces.page, gap: 40 }}>
      <Section title="Color">
        <Colors />
      </Section>
      {families.map((family) => (
        <View key={family.title} style={{ gap: spaces.page }}>
          <T bold heading size={sizes.text.title}>
            {family.title}
          </T>
          {Object.entries(family.parts).map(([name, Example]) => (
            <View key={name} role="region" aria-label={name}>
              <Section title={name}>
                <Row gap={spaces.page}>
                  <Example />
                </Row>
              </Section>
            </View>
          ))}
        </View>
      ))}
    </ScrollView>
  );
}

const themes = [
  { label: "Light", value: Theme.LIGHT },
  { label: "Dark", value: Theme.DARK },
  { label: "Black", value: Theme.BLACK },
];

export default function Gallery() {
  const [wanted, setWanted] = useState(Theme.LIGHT);
  const theme = useMemo(
    () => makeTheme(create(SettingsSchema, { theme: wanted }), { dark: false, high: false }),
    [wanted],
  );
  useEffect(() => installWebStyles(theme), [theme]);
  if (!useFont(textFont)) return null;
  return (
    <ThemeContext value={theme}>
      <View style={{ flex: 1, backgroundColor: theme.surface }}>
        <Header title="Parts of Tutti">
          <Segments options={themes} value={wanted} onChange={setWanted} />
        </Header>
        <Parts />
      </View>
    </ThemeContext>
  );
}
