import { create, equals, fromJsonString, toJsonString } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useEffect, useState } from "react";
import { Pressable, ScrollView, useWindowDimensions, View } from "react-native";
import { Account } from "./Account";
import { Accounts } from "./Accounts";
import { AssistantOptions } from "./AssistantOptions";
import { type ActionInfo, keysOf, keysOfEvent, pauseShortcuts } from "./actions";
import { api, download, inOrder, setUnlockToken, useAction, useLive } from "./api";
import { Calendars } from "./Calendars";
import { ChatOptionsSheet } from "./ChatOptions";
import {
  AssistantSettingsSchema,
  BackgroundSchema,
  ChangeKind,
  type Chat,
  ChatAction,
  Clock,
  Density,
  Font,
  type GetSettingsResponse,
  MessageAction,
  MessageSchema,
  type Network,
  NotificationSettingsSchema,
  type Settings,
  SettingsSchema,
  TextSize,
  Theme,
} from "./gen/tutti/v1/tutti_pb";
import { lockNow, UnlockForm } from "./Hidden";
import {
  Bell,
  Bot,
  Chats,
  Download,
  Draft,
  Gesture,
  Hide,
  type Icon,
  Keyboard,
  Look as LookIcon,
  Move,
  Person,
  Search,
  Settings as SettingsIcon,
} from "./icons";
import { BackgroundRow, ColorsSection, FontRow } from "./look";
import { Bubble } from "./Messages";
import { Models } from "./Models";
import { Keys } from "./Palette";
import { People } from "./People";
import { addPasskey, canUsePasskeys, needsLocalhost } from "./passkeys";
import { chatKey, readLanguages, usePrefs } from "./prefs";
import { languages, NetworkTable, Notifications, PauseButton, undoOptions } from "./Rules";
import { allGroups, SectionsSheet, useSections } from "./Sections";
import { saveFile } from "./shell";
import { useTheme } from "./theme";
import { when } from "./time";
import {
  Button,
  Card,
  Chip,
  Column,
  ErrorText,
  Field,
  Header,
  ListRow,
  Net,
  OptionRow,
  Page,
  type Press,
  Row,
  Section,
  Segments,
  Select,
  SwitchRow,
  T,
} from "./ui";
import { VersionPage } from "./Version";
import { ViewsSheet } from "./Views";

export type Tab =
  | "account"
  | "networks"
  | "look"
  | "chats"
  | "notifications"
  | "rules"
  | "gestures"
  | "keys"
  | "people"
  | "assistant"
  | "privacy"
  | "advanced"
  | "version";
type Change = Partial<Omit<Settings, "$typeName" | "$unknown">>;
/** A function gets the newest values, for a change of a part of an option. */
type Set = (change: Change | ((now: Settings) => Change)) => void;

/** The pages, with more words for the search. */
const pages: { id: Tab; title: string; text: string; words: string; icon: Icon }[] = [
  {
    id: "account",
    title: "Your account",
    text: "Password, log out, other users",
    words: "login logout sign out session user add family name",
    icon: Person,
  },
  {
    id: "networks",
    title: "Networks",
    text: "The accounts that you connect",
    words: "login account email whatsapp sms imessage slack telegram teams linkedin disconnect",
    icon: Chats,
  },
  {
    id: "look",
    title: "Appearance",
    text: "Theme, colors, font, background",
    words:
      "color palette wallpaper picture background dark light black large small compact comfortable font clock hours contrast",
    icon: LookIcon,
  },
  {
    id: "chats",
    title: "Chats and messages",
    text: "Sending, receipts, previews, filters",
    words:
      "enter key send hide preview list undo thread reply group read receipt typing link translate language filter tab emoji",
    icon: Draft,
  },
  {
    id: "notifications",
    title: "Notifications",
    text: "Banner, sound, quiet hours",
    words: "words mute pause night weekend alert",
    icon: Bell,
  },
  {
    id: "gestures",
    title: "Gestures",
    text: "Swipe, double tap",
    words: "pin archive reply copy topic network",
    icon: Gesture,
  },
  {
    id: "keys",
    title: "Shortcuts",
    text: "The keys of each action",
    words: "keyboard quick access",
    icon: Keyboard,
  },
  {
    id: "people",
    title: "People",
    text: "Merge the chats of one person",
    words: "contacts same person split undo suggestion",
    icon: Person,
  },
  {
    id: "rules",
    title: "Rules by network",
    text: "Different values for each network",
    words: "language person undo quiet assistant",
    icon: Move,
  },
  {
    id: "assistant",
    title: "Assistant",
    text: "What it can do, its model, your calendar",
    words: "ai llm claude openai local calendar busy endpoint model api key permission level stop",
    icon: Bot,
  },
  {
    id: "privacy",
    title: "Privacy and data",
    text: "Hidden chats, passphrase, lock",
    words: "hide unlock password passkey face finger touch id",
    icon: Hide,
  },
  {
    id: "advanced",
    title: "Advanced",
    text: "All the options as text, export",
    words: "configuration json file copy export backup zip",
    icon: SettingsIcon,
  },
  {
    id: "version",
    title: "Version",
    text: "The version of the app, updates",
    words: "about update upgrade latest new release build number reload refresh",
    icon: Download,
  },
];

/** The list of the pages. It takes the place of the chat list. */
export function SettingsMenu(props: { wide: boolean; tab?: Tab; onTab: (tab: Tab) => void }) {
  const t = useTheme();
  const [search, setSearch] = useState("");
  const words = search.toLowerCase().split(/\s+/).filter(Boolean);
  const found = pages.filter((p) => {
    const all = `${p.title} ${p.text} ${p.words}`.toLowerCase();
    return words.every((w) => all.includes(w));
  });
  return (
    <View style={{ flex: 1, minHeight: 0 }}>
      <View
        style={{
          minHeight: 44,
          justifyContent: "center",
          paddingHorizontal: 20,
          paddingTop: props.wide ? 14 : 18,
          paddingBottom: 6,
        }}
      >
        <T bold size={props.wide ? 20 : 26} heading>
          Settings
        </T>
      </View>
      <View style={{ paddingHorizontal: 16, paddingBottom: 10 }}>
        <Field
          label="Search the settings"
          hideLabel
          icon={Search}
          placeholder="Search the settings"
          value={search}
          onChangeText={setSearch}
        />
      </View>
      <ScrollView
        contentContainerStyle={{ paddingHorizontal: props.wide ? 8 : 16, paddingBottom: 16, gap: 2 }}
      >
        {props.wide ? (
          found.map((p) => (
            <Pressable
              key={p.id}
              role="button"
              aria-label={p.title}
              aria-current={p.id === props.tab ? "page" : undefined}
              onPress={() => props.onTab(p.id)}
              style={({ pressed, hovered }: Press) => ({
                flexDirection: "row",
                alignItems: "center",
                gap: 14,
                minHeight: 60,
                paddingHorizontal: 14,
                paddingVertical: 6,
                borderRadius: 14,
                backgroundColor: pressed
                  ? t.pressed
                  : p.id === props.tab
                    ? t.selected
                    : hovered
                      ? t.hover
                      : "transparent",
              })}
            >
              <p.icon color={t.ink} />
              <View style={{ flex: 1, minWidth: 0 }}>
                <T weight="medium">{p.title}</T>
                <T size={13} muted lines={1}>
                  {p.text}
                </T>
              </View>
            </Pressable>
          ))
        ) : (
          <Card>
            {found.map((p) => (
              <ListRow
                key={p.id}
                opens
                icon={p.icon}
                title={p.title}
                subtitle={p.text}
                onPress={() => props.onTab(p.id)}
              />
            ))}
          </Card>
        )}
        {found.length === 0 && (
          <T muted style={{ padding: 12 }}>
            No setting matches this search.
          </T>
        )}
      </ScrollView>
    </View>
  );
}

/** The options of a page that "Reset this page" sets to their default. */
const defaults: Partial<Record<Tab, Change>> = {
  look: {
    theme: Theme.UNSPECIFIED,
    textSize: TextSize.UNSPECIFIED,
    density: Density.UNSPECIFIED,
    clock: Clock.CLOCK_UNSPECIFIED,
    highContrast: false,
    font: Font.UNSPECIFIED,
    background: undefined,
    colors: undefined,
  },
  // The filters stay, because the user wrote them.
  chats: {
    enterIsSend: false,
    hidePreviews: false,
    longPreviews: false,
    undoSendSeconds: 0,
    repliesInChat: false,
    textEmoji: false,
    language: "",
    languages: [],
    openLastChat: false,
    readReceipts: false,
    typingSignal: false,
    hideLinkPreviews: false,
  },
  notifications: { notifications: undefined },
  rules: { networkRules: {} },
  gestures: {
    chatSwipeRight: ChatAction.UNSPECIFIED,
    chatSwipeLeft: ChatAction.UNSPECIFIED,
    messageSwipe: MessageAction.UNSPECIFIED,
    messageDoubleTap: MessageAction.UNSPECIFIED,
    composerSwipe: false,
  },
  keys: { shortcuts: {} },
};

const none = create(NotificationSettingsSchema);

function isChanged(s: Settings, start: Change): boolean {
  return Object.entries(start).some(([name, value]) => {
    const now = s[name as keyof Settings];
    if (name === "notifications")
      return Boolean(now) && !equals(NotificationSettingsSchema, s.notifications ?? none, none);
    if (name === "networkRules" || name === "shortcuts") return Object.keys(now ?? {}).length > 0;
    return now !== value;
  });
}

export function SettingsPage(props: {
  tab: Tab;
  current: GetSettingsResponse;
  actions: ActionInfo[];
  networks: Network[];
  chats: Chat[];
  onBack?: () => void;
}) {
  const { tab } = props;
  const { run, error } = useAction();
  const [sheet, setSheet] = useState<Chat | "sections" | "views">();
  const groups = allGroups(props.chats, useSections());
  const groupNames = groups
    .filter((g) => g.id !== "archived")
    .map((g) => g.title)
    .join(", ");
  const s = props.current.settings;
  const info = pages.find((p) => p.id === tab);
  if (!s || !info) return null;
  const set: Set = (change) =>
    void run(() =>
      inOrder(async () => {
        // The values on the screen can be older than the last save.
        const now = (await api.getSettings({})).settings ?? s;
        const values = typeof change === "function" ? change(now) : change;
        await api.updateSettings({ settings: { ...now, ...values } });
      }),
    );
  const start = defaults[tab];
  return (
    <View style={{ flex: 1 }}>
      <Header title={info.title} subtitle={info.text} onBack={props.onBack}>
        {tab === "notifications" && <PauseButton settings={s} set={set} />}
        {start && isChanged(s, start) && (
          <Button kind="quiet" label="Reset this page" onPress={() => set(start)} />
        )}
      </Header>
      {/* The key puts each page at its top. */}
      <Page key={tab} max={tab === "look" || tab === "rules" ? 1120 : 720}>
        <Column>
          <ErrorText text={error} />
          {tab === "account" && <Account />}
          {tab === "networks" && <Accounts />}
          {tab === "look" && <Look settings={s} set={set} />}
          {tab === "chats" && (
            <Section title="Messages">
              <Card>
                <SwitchRow
                  title="Enter key sends"
                  subtitle="Press Shift and Enter for a new line"
                  on={s.enterIsSend}
                  onChange={(enterIsSend) => set({ enterIsSend })}
                />
                <OptionRow title="Undo send" subtitle="Holds each message for this time">
                  <Select
                    label="Undo send"
                    value={s.undoSendSeconds}
                    onChange={(undoSendSeconds) => set({ undoSendSeconds })}
                    options={undoOptions(s.undoSendSeconds)}
                  />
                </OptionRow>
                <SwitchRow
                  title="Show the replies in the chat"
                  subtitle="And not only in their thread"
                  on={s.repliesInChat}
                  onChange={(repliesInChat) => set({ repliesInChat })}
                />
                <SwitchRow
                  title="Change :) into an emoji"
                  subtitle="When you send the message"
                  on={s.textEmoji}
                  onChange={(textEmoji) => set({ textEmoji })}
                />
                <Languages value={readLanguages(s)} onChange={(x) => set({ languages: x, language: "" })} />
                <SwitchRow
                  title="Translate the messages automatically"
                  subtitle={`Into ${readLanguages(s)[0]}, when you do not read their language. ${props.current.localTranslation ? "It is free, and the messages stay on the computer of Tutti." : "Your model gets each received message that you look at."} A hidden chat has no automatic translation.`}
                  on={s.autoTranslate}
                  onChange={(autoTranslate) => set({ autoTranslate })}
                />
              </Card>
            </Section>
          )}
          {tab === "chats" && (
            <Section
              title="What other people see"
              note="Each network can have its own value, in Rules by network. SMS and email have no such signals."
            >
              <Card>
                <SwitchRow
                  title="Tell people that you read their message"
                  on={s.readReceipts}
                  onChange={(readReceipts) => set({ readReceipts })}
                />
                <SwitchRow
                  title="Show when you are typing"
                  on={s.typingSignal}
                  onChange={(typingSignal) => set({ typingSignal })}
                />
                <SwitchRow
                  title="Show link previews"
                  subtitle="Tutti opens the page of a link. It never opens a link of an email, or of a person that you never wrote to."
                  on={!s.hideLinkPreviews}
                  onChange={(on) => set({ hideLinkPreviews: !on })}
                />
              </Card>
            </Section>
          )}
          {tab === "chats" && (
            <Section title="Chat list">
              <Card>
                <SwitchRow
                  title="Open the last chat at the start"
                  on={s.openLastChat}
                  onChange={(openLastChat) => set({ openLastChat })}
                />
                <OptionRow title="Filters" subtitle="Tabs above the chat list">
                  <Button label="Edit" hint="Edit the filters" onPress={() => setSheet("views")} />
                </OptionRow>
                <OptionRow title="Sections" subtitle={groupNames}>
                  <Button
                    label="Organize"
                    hint="Organize the sections"
                    onPress={() => setSheet("sections")}
                  />
                </OptionRow>
                <SwitchRow
                  title="Hide message previews"
                  subtitle="The list shows the networks in place of the last message"
                  on={s.hidePreviews}
                  onChange={(hidePreviews) => set({ hidePreviews })}
                />
                <SwitchRow
                  title="Long message previews"
                  subtitle="Two lines of the last message"
                  on={s.longPreviews}
                  onChange={(longPreviews) => set({ longPreviews })}
                />
              </Card>
            </Section>
          )}
          {tab === "gestures" && <Gestures settings={s} set={set} />}
          {tab === "keys" && <Shortcuts settings={s} actions={props.actions} set={set} />}
          {tab === "people" && <People />}
          {tab === "notifications" && <Notifications settings={s} set={set} />}
          {tab === "rules" && (
            <NetworkTable
              settings={s}
              set={set}
              networks={props.networks}
              chats={props.chats}
              onChat={setSheet}
            />
          )}
          {tab === "assistant" && (
            <>
              <Models />
              <Calendars
                read={s.assistant?.readCalendar ?? false}
                onRead={(readCalendar) =>
                  set({ assistant: { ...(s.assistant ?? create(AssistantSettingsSchema)), readCalendar } })
                }
              />
              <AssistantOptions settings={s} set={set} networks={props.networks} chats={props.chats} />
            </>
          )}
          {tab === "privacy" && (
            <HiddenChats current={props.current} onAutoLock={(autoLockMinutes) => set({ autoLockMinutes })} />
          )}
          {tab === "privacy" && props.current.hasPassphrase && <Passkeys unlocked={props.current.unlocked} />}
          {tab === "version" && <VersionPage />}
          {tab === "advanced" && <AsText settings={s} />}
          {tab === "advanced" && <Export locked={props.current.hasPassphrase && !props.current.unlocked} />}
        </Column>
        {tab === "look" && (
          <Column>
            <Section title="Preview">
              <Sample />
            </Section>
          </Column>
        )}
      </Page>
      {sheet === "sections" && (
        <SectionsSheet chats={props.chats} networks={props.networks} onClose={() => setSheet(undefined)} />
      )}
      {sheet === "views" && (
        <ViewsSheet
          views={s.views}
          chats={props.chats}
          onChange={(views) => set({ views })}
          onClose={() => setSheet(undefined)}
        />
      )}
      {sheet && sheet !== "sections" && sheet !== "views" && (
        <ChatOptionsSheet
          title={sheet.title}
          // The list has the newest options. The sheet keeps the chat of the click.
          chat={props.chats.find((c) => chatKey(c) === chatKey(sheet)) ?? sheet}
          networks={props.networks}
          onClose={() => setSheet(undefined)}
        />
      )}
    </View>
  );
}

function Look(props: { settings: Settings; set: Set }) {
  const { settings: s, set } = props;
  const phone = useWindowDimensions().width < 600;
  return (
    <>
      <Section title="Theme and text">
        <Card>
          <OptionRow title="Theme">
            <Segments
              value={s.theme}
              onChange={(theme) => set({ theme })}
              options={[
                { label: phone ? "Device" : "Same as device", value: Theme.UNSPECIFIED },
                { label: "Light", value: Theme.LIGHT },
                { label: "Dark", value: Theme.DARK },
                { label: "Black", value: Theme.BLACK },
              ]}
            />
          </OptionRow>
          <OptionRow title="Text size">
            <Segments
              value={s.textSize}
              onChange={(textSize) => set({ textSize })}
              options={[
                { label: "Small", value: TextSize.SMALL },
                { label: "Medium", value: TextSize.UNSPECIFIED },
                { label: "Large", value: TextSize.LARGE },
              ]}
            />
          </OptionRow>
          <OptionRow title="Density">
            <Segments
              value={s.density}
              onChange={(density) => set({ density })}
              options={[
                { label: "Comfortable", value: Density.UNSPECIFIED },
                { label: "Compact", value: Density.COMPACT },
              ]}
            />
          </OptionRow>
          <OptionRow title="Clock">
            <Segments
              value={s.clock}
              onChange={(clock) => set({ clock })}
              options={[
                { label: phone ? "Device" : "Same as device", value: Clock.CLOCK_UNSPECIFIED },
                { label: "24 h", value: Clock.CLOCK_24 },
                { label: "12 h", value: Clock.CLOCK_12 },
              ]}
            />
          </OptionRow>
          <SwitchRow
            title="High contrast"
            subtitle="Stronger lines and clearer gray text"
            on={s.highContrast}
            onChange={(highContrast) => set({ highContrast })}
          />
          <FontRow value={s.font} onChange={(font) => set({ font })} />
          <BackgroundRow
            value={s.background}
            onChange={(background) => set({ background: background && create(BackgroundSchema, background) })}
          />
        </Card>
      </Section>
      <ColorsSection value={s.colors} onChange={(change) => set((now) => ({ colors: change(now.colors) }))} />
    </>
  );
}

const sampleTime = timestampFromDate(new Date(2027, 0, 5, 9, 42));
const samples = [
  create(MessageSchema, {
    id: "1",
    network: "whatsapp",
    body: "Can you send me the door code?",
    translation: {},
    sentAt: sampleTime,
  }),
  create(MessageSchema, {
    id: "2",
    network: "whatsapp",
    fromMe: true,
    body: "Sure, at 17:30.",
    sentAt: sampleTime,
  }),
];

/** Two messages that show the options immediately. */
function Sample() {
  const t = useTheme();
  return (
    <View
      aria-hidden
      style={{ pointerEvents: "none", padding: 16, borderRadius: 16, borderWidth: 1, borderColor: t.line }}
    >
      {samples.map((m) => (
        <Bubble key={m.id} message={m} first last networks={[]} />
      ))}
    </View>
  );
}

const chatActions = [
  { label: "Nothing", value: ChatAction.NONE },
  { label: "Pin", value: ChatAction.PIN },
  { label: "Archive", value: ChatAction.ARCHIVE },
  { label: "Hide", value: ChatAction.HIDE },
];
const messageActions = [
  { label: "Nothing", value: MessageAction.NONE },
  { label: "Reply", value: MessageAction.QUOTE },
  { label: "Copy", value: MessageAction.COPY },
  { label: "Topic", value: MessageAction.TOPIC },
];

function Gestures(props: { settings: Settings; set: Set }) {
  const { settings: s, set } = props;
  const now = usePrefs();
  return (
    <>
      <Section title="On a chat in the list" note="With a mouse, hold the button and move to the side.">
        <Card>
          <Choice
            title="Swipe right"
            options={chatActions}
            value={now.swipeRight}
            onChange={(v) => set({ chatSwipeRight: v })}
          />
          <Choice
            title="Swipe left"
            options={chatActions}
            value={now.swipeLeft}
            onChange={(v) => set({ chatSwipeLeft: v })}
          />
        </Card>
      </Section>
      <Section title="On a message" note="A swipe on a message needs a touch screen.">
        <Card>
          <Choice
            title="Swipe right"
            name="Message swipe right"
            options={messageActions}
            value={now.messageSwipe}
            onChange={(v) => set({ messageSwipe: v })}
          />
          <Choice
            title="Double tap"
            options={messageActions}
            value={now.doubleTap}
            onChange={(v) => set({ messageDoubleTap: v })}
          />
        </Card>
      </Section>
      <Section title="On the message field">
        <Card>
          <SwitchRow
            title="Swipe to change the network"
            subtitle="Look at the yellow icon before you send"
            on={s.composerSwipe}
            onChange={(composerSwipe) => set({ composerSwipe })}
          />
        </Card>
      </Section>
    </>
  );
}

function Choice<V>(props: {
  title: string;
  /** Read by a screen reader when the title alone is not clear. */
  name?: string;
  options: { label: string; value: V }[];
  value: V;
  onChange: (v: V) => void;
}) {
  const name = props.name ?? props.title;
  return (
    <OptionRow title={props.title} name={name}>
      <Select label={name} options={props.options} value={props.value} onChange={props.onChange} />
    </OptionRow>
  );
}

function Shortcuts(props: { settings: Settings; actions: ActionInfo[]; set: Set }) {
  const t = useTheme();
  const { settings: s, actions, set } = props;
  const [recording, setRecording] = useState<string>();
  const [problem, setProblem] = useState("");
  const { shortcuts } = s;
  // The effect reads the latest values without a new listener for each render.
  const save = (id: string, keys: string) => {
    const other = actions.find((a) => a.id !== id && keys && keysOf(a, shortcuts) === keys);
    setRecording(undefined);
    if (other) return setProblem(`"${other.label}" uses these keys. Change or remove them first.`);
    setProblem("");
    const next = { ...shortcuts, [id]: keys };
    if (actions.find((a) => a.id === id)?.keys === keys) delete next[id];
    set({ shortcuts: next });
  };
  useEffect(() => {
    if (!recording) return;
    pauseShortcuts(true);
    const onKey = (e: KeyboardEvent) => {
      e.preventDefault();
      e.stopPropagation();
      const keys = keysOfEvent(e);
      if (keys === "escape") setRecording(undefined);
      else if (keys) save(recording, keys === "backspace" || keys === "delete" ? "" : keys);
    };
    document.addEventListener("keydown", onKey, true);
    return () => {
      pauseShortcuts(false);
      document.removeEventListener("keydown", onKey, true);
    };
  });
  return (
    <Section
      title="Keyboard shortcuts"
      note="Select an action, then press the new keys. Press Backspace to remove the shortcut, or Escape to keep it."
    >
      <ErrorText text={problem} />
      <Card>
        {actions.map((a) => {
          const keys = keysOf(a, shortcuts);
          return (
            <Pressable
              key={a.id}
              role="button"
              aria-label={`Change the keys of ${a.label}`}
              aria-pressed={recording === a.id}
              onPress={() => setRecording(a.id)}
              style={({ hovered }: Press) => ({
                flexDirection: "row",
                alignItems: "center",
                gap: 10,
                minHeight: 48,
                paddingHorizontal: 16,
                backgroundColor: recording === a.id ? t.selected : hovered ? t.soft : "transparent",
              })}
            >
              {a.network && <Net network={a.network} />}
              <View style={{ flex: 1, minWidth: 0 }}>
                <T weight="medium" lines={1}>
                  {a.label}
                </T>
              </View>
              {recording === a.id ? (
                <T size={13} bold>
                  Press the keys
                </T>
              ) : keys ? (
                <Keys keys={keys} />
              ) : (
                <T size={13} muted>
                  None
                </T>
              )}
            </Pressable>
          );
        })}
      </Card>
    </Section>
  );
}

/** One file with all the messages, the files, and the options. */
function Export(props: { locked: boolean }) {
  const { run, error, busy } = useAction();
  const save = async () => {
    const url = URL.createObjectURL(await (await download("/export")).blob());
    await saveFile(url, `tutti-${new Date().toISOString().slice(0, 10)}.zip`);
    setTimeout(() => URL.revokeObjectURL(url), 60_000);
  };
  return (
    <Section
      title="Export everything"
      note="A ZIP file with your messages, your files, and your options. The file has no protection, so keep it in a safe place."
    >
      <Card padded>
        {props.locked && (
          <T size={14} muted>
            The hidden chats are not in the file. To include them, unlock them first.
          </T>
        )}
        <Button
          label={busy ? "Please wait" : "Export"}
          hint="Export everything"
          disabled={busy}
          onPress={() => void run(save)}
        />
        <ErrorText text={error} />
      </Card>
    </Section>
  );
}

/** All the options as text, to copy to another computer or to keep in a file. */
function AsText(props: { settings: Settings }) {
  const saved = toJsonString(SettingsSchema, props.settings, { prettySpaces: 2, alwaysEmitImplicit: true });
  const [text, setText] = useState<string>();
  const { run, error, busy } = useAction();
  const changed = text !== undefined && text !== saved;
  return (
    <Section
      title="Configuration as text"
      note="These are all the options, without the passphrase and the API key."
    >
      <Card padded>
        <Field
          label="Configuration"
          hideLabel
          multiline
          spellCheck={false}
          autoCapitalize="none"
          value={text ?? saved}
          onChangeText={setText}
          style={{ fontFamily: "monospace", fontSize: 12, maxHeight: 260 }}
        />
        <Row>
          <Button
            kind="solid"
            label="Apply"
            disabled={busy || !changed}
            onPress={() =>
              void run(async () => {
                const settings = fromJsonString(SettingsSchema, text ?? saved);
                await api.updateSettings({ settings: settings });
              }).then((ok) => ok && setText(undefined))
            }
          />
          {changed && <Button kind="quiet" label="Cancel" onPress={() => setText(undefined)} />}
        </Row>
        <ErrorText text={error} />
      </Card>
    </Section>
  );
}

function HiddenChats(props: { current: GetSettingsResponse; onAutoLock: (minutes: number) => void }) {
  const { hasPassphrase, unlocked, settings } = props.current;
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const { run, error, busy } = useAction();
  return (
    <Section
      title="Hidden chats"
      note="A hidden chat disappears until you enter the passphrase. If you forget the passphrase, the app cannot show the chat again."
    >
      {hasPassphrase && (
        <Card>
          <View style={{ padding: 16, gap: 12 }}>
            {unlocked ? <Button label="Lock now" onPress={lockNow} /> : <UnlockForm />}
          </View>
          <OptionRow title="Lock after" subtitle="Without a touch or a key">
            <Segments
              value={settings?.autoLockMinutes ?? 0}
              onChange={props.onAutoLock}
              options={[1, 5, 15, 60].map((m) => ({ label: `${m} min`, value: m }))}
            />
          </OptionRow>
        </Card>
      )}
      <Card padded>
        {hasPassphrase && (
          <Field label="Current passphrase" secureTextEntry value={current} onChangeText={setCurrent} />
        )}
        <Field
          label="New passphrase"
          placeholder="6 characters or more"
          secureTextEntry
          value={next}
          onChangeText={setNext}
        />
        <Button
          label={hasPassphrase ? "Change passphrase" : "Set passphrase"}
          disabled={busy || next.length < 6}
          onPress={() =>
            void run(() => api.setPassphrase({ current, new: next })).then((ok) => {
              if (!ok) return;
              setCurrent("");
              setNext("");
              setUnlockToken("");
            })
          }
        />
        <ErrorText text={error} />
      </Card>
    </Section>
  );
}

/** A face, a finger, or a PIN in place of the passphrase. */
function Passkeys(props: { unlocked: boolean }) {
  const { data } = useLive("passkeys", [ChangeKind.DIRECTORY], () => api.listPasskeys({}));
  const [name, setName] = useState("");
  const { run, error, busy } = useAction();
  const passkeys = data?.passkeys ?? [];
  const can = canUsePasskeys() && !needsLocalhost();
  return (
    <Section
      title="Face, fingerprint, or PIN"
      note="A passkey unlocks the hidden chats in place of the passphrase. Your device keeps your face and your finger."
    >
      <Card>
        {passkeys.map((p) => (
          <ListRow
            key={p.id}
            title={p.name}
            subtitle={`Added ${when(p.createdAt)}`}
            right={
              <Button
                kind="quiet"
                danger
                label="Remove"
                hint={`Remove ${p.name}`}
                disabled={busy}
                onPress={() => void run(() => api.deletePasskey({ passkeyId: p.id }))}
              />
            }
          />
        ))}
        <View style={{ padding: 16, gap: 12 }}>
          {can && props.unlocked ? (
            <>
              <Field
                label="Name of this device"
                placeholder="For example: my Mac"
                value={name}
                onChangeText={setName}
              />
              <Button
                label="Add a passkey"
                disabled={busy || !name.trim()}
                onPress={() => void run(() => addPasskey(name.trim())).then((ok) => ok && setName(""))}
              />
            </>
          ) : (
            <T size={14} muted>
              {can
                ? "Unlock the hidden chats first. Then you can add a passkey."
                : needsLocalhost()
                  ? `A browser refuses a passkey at this address. Open Tutti at http://localhost:${location.port} to add one.`
                  : "This browser has no passkeys."}
            </T>
          )}
          <ErrorText text={error} />
        </View>
      </Card>
    </Section>
  );
}

/** A person can read more than one language. One of them stays selected. */
function Languages(props: { value: string[]; onChange: (languages: string[]) => void }) {
  const { value } = props;
  return (
    <OptionRow
      title="Languages that you read"
      subtitle="The menu of a message has a translation into each of them"
    >
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 6 }}>
        {[...new Set([...languages, ...value])].map((l) => {
          const on = value.includes(l);
          return (
            <Chip
              key={l}
              label={l}
              selected={on}
              onPress={() => {
                if (!on) props.onChange([...value, l]);
                else if (value.length > 1) props.onChange(value.filter((x) => x !== l));
              }}
            />
          );
        })}
      </View>
    </OptionRow>
  );
}
