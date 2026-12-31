import { create, equals, fromJsonString, toJsonString } from "@bufbuild/protobuf";
import { Fragment, useEffect, useState } from "react";
import { Pressable, ScrollView, TextInput, useWindowDimensions, View } from "react-native";
import { Account } from "./Account";
import { AssistantOptions } from "./AssistantOptions";
import { type ActionInfo, keysOf, keysOfEvent, pauseShortcuts } from "./actions";
import { api, errorText, useAction } from "./api";
import { ChatOptionsSheet } from "./ChatOptions";
import { ChatsPage } from "./ChatsPage";
import { GesturesPage } from "./GesturesPage";
import {
  type Chat,
  ChatAction,
  ChatOrder,
  Clock,
  ClosedSpace,
  Contrast,
  DateStyle,
  Density,
  FollowThreads,
  Font,
  type GetSettingsResponse,
  type GetStorageResponse,
  HiddenForward,
  MessageAction,
  type Network,
  NetworkIcons,
  NotificationSettingsSchema,
  PullAction,
  ReplyBy,
  SaveFiles,
  type Settings,
  SettingsSchema,
  TapSpeed,
  TextSize,
  Theme,
} from "./gen/tutti/v1/tutti_pb";
import {
  Bell,
  Bot,
  Chats,
  Check,
  Draft,
  Fork,
  Gesture,
  Grid,
  Group,
  Hide,
  type Icon,
  Keyboard,
  Look as LookIcon,
  Person,
  Refresh,
  Search,
  Settings as SettingsIcon,
} from "./icons";
import { KeepQuestion } from "./Keep";
import { LookPage, Sample, SampleStrip } from "./LookPage";
import { mono } from "./markdown";
import { NetworksPage, needsYou, type OneNetwork, useAccounts } from "./NetworksPage";
import { NotifyPage, PauseButton, pausedUntil } from "./NotifyPage";
import { allOptions, showOption, type Tab } from "./options";
import { Keys } from "./Palette";
import { People } from "./People";
import { PrivacyPage } from "./PrivacyPage";
import { changeSettings, chatKey } from "./prefs";
import { clearAssistant, clearRules, hasAssistant, hasRules, NetworkTable, rulesWidth } from "./Rules";
import { SpacesPage } from "./SpacesPage";
import { useTheme } from "./theme";
import { time } from "./time";
import {
  Button,
  Card,
  Column,
  ErrorText,
  Field,
  Header,
  ListRow,
  MenuRow,
  Net,
  Page,
  type Press,
  Section,
  T,
} from "./ui";
import { thisVersion, useLastLook } from "./update";
import { VersionPage } from "./Version";

export type { Tab };
export type Change = Partial<Omit<Settings, "$typeName" | "$unknown">>;
/** A function gets the newest values, for a change of a part of an option. */
export type SetOptions = (change: Change | ((now: Settings) => Change)) => void;

type PageInfo = {
  id: Tab;
  title: string;
  text: string;
  /** The line below the title of the page on a large screen, when it is not `text`. */
  head?: string;
  words: string;
  icon: Icon;
};

/** The pages in their groups, with more words for the search. */
const groups: { title: string; pages: PageInfo[] }[] = [
  {
    title: "",
    pages: [
      {
        id: "networks",
        title: "Networks",
        text: "Connect, order and tune each network",
        words:
          "login account order signature import history older composer receipts typing file save photo quality camera roll name email whatsapp signal sms imessage slack telegram teams linkedin instagram messenger facebook google voice gvoice x twitter google chat zulip irc bluesky disconnect",
        icon: Chats,
      },
      {
        id: "spaces",
        title: "Spaces",
        text: "Work and private, apart",
        words: "work private account separate everything passkey lock dot number switch",
        icon: Grid,
      },
      {
        id: "account",
        title: "Your account",
        text: "Password, devices, people, log out",
        head: "",
        words: "login logout sign out up session user add remove family name join server lost phone",
        icon: Person,
      },
    ],
  },
  {
    title: "More settings",
    pages: [
      {
        id: "look",
        title: "Appearance",
        text: "Theme, density, text, messages",
        head: "Every change shows in the preview",
        words:
          "color font date corner width fold motion animation bubble line icon palette wallpaper picture background dark light black large small compact comfortable font clock hours contrast",
        icon: LookIcon,
      },
      {
        id: "chats",
        title: "Chats and messages",
        text: "Order, filters, sending",
        head: "The list, the composer and files",
        words:
          "enter key send hide preview list undo thread reply group read receipt typing link filter order archive draft spelling markdown video photo place voice speed tab emoji file save download camera roll language translate translation",
        icon: Draft,
      },
      {
        id: "notifications",
        title: "Notifications",
        text: "Sounds, quiet hours, keywords",
        head: "",
        words: "banner words mute pause night weekend alert badge phone watch summary bundle dot button",
        icon: Bell,
      },
      {
        id: "people",
        title: "People",
        text: "Merge the chats of one person",
        words: "contacts same person split undo suggestion",
        icon: Group,
      },
      {
        id: "assistant",
        title: "Assistant",
        text: "Model, permissions and limits",
        words:
          "ai llm claude openai local calendar busy endpoint model api key permission level stop topic sort",
        icon: Bot,
      },
      {
        id: "privacy",
        title: "Privacy and data",
        text: "Lock, storage, export",
        head: "",
        words:
          "hide hidden unlock password passphrase passkey face finger touch id screenshot blur keep delete space clean export backup zip",
        icon: Hide,
      },
    ],
  },
  {
    title: "For experts",
    pages: [
      {
        id: "rules",
        title: "Rules by network",
        text: "Different values for each network",
        head: "Give a network or a person its own values",
        words: "language person undo quiet assistant",
        icon: Fork,
      },
      {
        id: "gestures",
        title: "Gestures",
        text: "Swipe, tap, trackpad",
        head: "A gesture never sends a message to a person. It opens the composer.",
        words:
          "pin archive hide mute reply answer copy topic network forward remind react call preview long hold middle click mouse drag drop merge vibrate undo left hand finger pull back previous page",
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
        id: "advanced",
        title: "Advanced",
        text: "All the options as text",
        head: "",
        words: "configuration json file copy",
        icon: SettingsIcon,
      },
      {
        id: "version",
        title: "Version",
        text: "The version of the app, updates",
        head: "",
        words: "about update upgrade latest new release build number reload refresh",
        icon: Refresh,
      },
    ],
  },
];
const pages = groups.flatMap((g) => g.pages);

/** For example "8 networks, 2 need you". */
function networksText(connected: OneNetwork[]): string {
  if (connected.length === 0) return "";
  const count = `${connected.length} ${connected.length === 1 ? "network" : "networks"}`;
  const broken = connected.filter(needsYou).length;
  return broken > 0 ? `${count}, ${broken} ${broken === 1 ? "needs" : "need"} you` : count;
}

/** The list of the pages. It takes the place of the chat list. */
export function SettingsMenu(props: {
  settings: Settings;
  wide: boolean;
  tab?: Tab;
  commands: number;
  onTab: (tab: Tab) => void;
}) {
  const t = useTheme();
  const changes = countChanges(props.settings);
  const { networks } = useAccounts();
  const { found: newest } = useLastLook();
  // On a large screen, only these have a second line, so the complete list is visible.
  const states: Partial<Record<Tab, string>> = {
    networks: networksText(networks.filter((n) => n.accounts.length > 0)),
    version: newest?.isNew ? `${thisVersion().name}, a newer one is ready` : thisVersion().name,
  };
  const textOf = (p: PageInfo) => states[p.id] || (p.id === "keys" ? `${props.commands} commands` : p.text);
  const [search, setSearch] = useState("");
  const words = search.toLowerCase().split(/\s+/).filter(Boolean);
  const matches = (p: PageInfo) => {
    const all = `${p.title} ${p.text} ${p.words}`.toLowerCase();
    return words.every((w) => all.includes(w));
  };
  const found = groups
    .map((g) => ({ ...g, pages: g.pages.filter(matches) }))
    .filter((g) => g.pages.length > 0);
  const titleOf = (tab: Tab) => pages.find((p) => p.id === tab)?.title ?? "";
  const options =
    words.length === 0
      ? []
      : allOptions.filter((o) => {
          const all = `${o.words} ${titleOf(o.tab)}`.toLowerCase();
          return words.every((w) => all.includes(w));
        });
  return (
    <View style={{ flex: 1, minHeight: 0 }}>
      <View
        style={{
          minHeight: 64,
          flexDirection: "row",
          alignItems: "center",
          justifyContent: "space-between",
          paddingHorizontal: 20,
          paddingTop: props.wide ? 14 : 18,
          paddingBottom: 6,
        }}
      >
        <T bold size={props.wide ? 20 : 26} heading>
          Settings
        </T>
        {changes > 0 && (
          <T size={14} weight="medium">
            {props.wide ? `Changed by you, ${changes}` : `Changed, ${changes}`}
          </T>
        )}
      </View>
      <View style={{ paddingHorizontal: 16, paddingBottom: 6 }}>
        <Field
          label="Search the settings"
          hideLabel
          icon={Search}
          placeholder={`Search ${allOptions.length} settings`}
          value={search}
          onChangeText={setSearch}
        />
      </View>
      <ScrollView
        contentContainerStyle={{
          paddingHorizontal: props.wide ? 8 : 16,
          paddingBottom: props.wide ? 0 : 16,
          gap: props.wide ? 0 : 14,
        }}
      >
        {found.map((g) => (
          <Fragment key={g.title}>
            {g.title !== "" && (
              <T
                size={13}
                weight="medium"
                muted
                style={{
                  paddingHorizontal: 14,
                  paddingTop: props.wide ? 2 : 12,
                  paddingBottom: props.wide ? 2 : 4,
                }}
              >
                {g.title}
              </T>
            )}
            {props.wide ? (
              g.pages.map((p) => (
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
                    minHeight: 48,
                    paddingHorizontal: 14,
                    paddingVertical: 3,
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
                    {states[p.id] && (
                      <T size={13} muted lines={1}>
                        {textOf(p)}
                      </T>
                    )}
                  </View>
                </Pressable>
              ))
            ) : (
              <Card>
                {g.pages.map((p) => (
                  <ListRow
                    key={p.id}
                    opens
                    icon={p.icon}
                    title={p.title}
                    subtitle={textOf(p)}
                    onPress={() => props.onTab(p.id)}
                  />
                ))}
              </Card>
            )}
          </Fragment>
        ))}
        {options.length > 0 && (
          <View role="list" aria-label="Options" style={{ gap: 2, paddingTop: 10 }}>
            <T size={13} muted style={{ paddingHorizontal: 14 }}>
              Options
            </T>
            {options.map((o) => (
              <View key={`${o.tab}/${o.title}`} role="listitem">
                <MenuRow
                  label={o.title}
                  detail={titleOf(o.tab)}
                  hint={`${o.title}, in ${titleOf(o.tab)}`}
                  onPress={() => {
                    props.onTab(o.tab);
                    showOption(o.title, t.ink);
                  }}
                />
              </View>
            ))}
          </View>
        )}
        {found.length + options.length === 0 && (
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
  networks: { networkOrder: [] },
  spaces: { closedSpace: ClosedSpace.UNSPECIFIED, hideEverything: false },
  look: {
    theme: Theme.UNSPECIFIED,
    textSize: TextSize.UNSPECIFIED,
    textPx: 0,
    corners: undefined,
    listWidth: 0,
    hideFoldedChats: false,
    autoFold: false,
    lineWidth: 0,
    messageLines: false,
    networkOnChange: false,
    networkIcons: NetworkIcons.UNSPECIFIED,
    networkIconsOneColor: false,
    initialsOnly: false,
    networkNames: false,
    groupMinutes: undefined,
    noMotion: false,
    dates: DateStyle.UNSPECIFIED,
    density: Density.UNSPECIFIED,
    clock: Clock.CLOCK_UNSPECIFIED,
    contrast: Contrast.UNSPECIFIED,
    highContrast: false,
    font: Font.UNSPECIFIED,
    background: undefined,
    colors: undefined,
  },
  // The filters stay, because the user wrote them.
  chats: {
    enterIsSend: true,
    hidePreviews: false,
    longPreviews: false,
    undoSendSeconds: 0,
    repliesInChat: false,
    textEmoji: false,
    openLastChat: false,
    openActivity: false,
    chatOrder: ChatOrder.UNSPECIFIED,
    sectionOrders: {},
    noVipFirst: false,
    keepOrder: false,
    followThreads: FollowThreads.UNSPECIFIED,
    hideDrafts: false,
    archiveAfterDays: 0,
    askFirst: false,
    mailReply: 0,
    warnPeople: 0,
    noSpelling: false,
    alwaysSpelling: false,
    plainText: false,
    forwardSilent: false,
    askForward: false,
    keepPhotoPlace: false,
    replyByLastUsed: false,
    replyBy: ReplyBy.UNSPECIFIED,
    quietPinned: false,
    newEmail: false,
    autoplay: false,
    readReceipts: false,
    typingSignal: false,
    quickReactions: [],
    hideLinkPreviews: false,
    noVoiceText: false,
    voiceTextOnDevice: false,
    saveFiles: SaveFiles.UNSPECIFIED,
    cameraRoll: false,
    language: "",
    languages: [],
    autoTranslate: false,
    translateInto: "",
    translateOnDevice: false,
  },
  notifications: {
    notifications: undefined,
    activityHidden: [],
    activityDotByLine: false,
    activityDotByAnswer: false,
  },
  rules: { networkRules: {}, replyLanguage: "" },
  gestures: {
    chatSwipeRight: ChatAction.UNSPECIFIED,
    chatSwipeLeft: ChatAction.UNSPECIFIED,
    messageSwipe: MessageAction.UNSPECIFIED,
    messageDoubleTap: MessageAction.UNSPECIFIED,
    composerSwipe: false,
    chatLongRight: ChatAction.UNSPECIFIED,
    chatLongLeft: ChatAction.UNSPECIFIED,
    chatDoubleTap: ChatAction.UNSPECIFIED,
    chatHold: ChatAction.UNSPECIFIED,
    twoFingersUp: ChatAction.UNSPECIFIED,
    middleClick: ChatAction.UNSPECIFIED,
    messageLongRight: MessageAction.UNSPECIFIED,
    messageSwipeLeft: MessageAction.UNSPECIFIED,
    messageLongLeft: MessageAction.UNSPECIFIED,
    messageHold: MessageAction.UNSPECIFIED,
    messageTwoFingers: MessageAction.UNSPECIFIED,
    swipeDistance: 0,
    longSwipe: 0,
    noVibration: false,
    tapSpeed: TapSpeed.UNSPECIFIED,
    gestureUndoSeconds: undefined,
    swapSides: false,
    noTrackpadSwipe: false,
    noDragMerge: false,
    dragMakesTeam: false,
    noDropFiles: false,
    askOnDrop: false,
    noHoverActions: false,
    noHoldSend: false,
    noPageSwipe: false,
    pullDown: PullAction.UNSPECIFIED,
  },
  keys: { shortcuts: {} },
  privacy: {
    autoLockMinutes: 5,
    lockMinutes: 0,
    lockPassphraseOnly: false,
    showInSwitcher: false,
    blockScreenshots: false,
    hiddenApart: false,
    hiddenForward: HiddenForward.UNSPECIFIED,
    hiddenSilent: false,
    hiddenNameOnly: false,
    hiddenNotInSearch: false,
    assistantReadsHidden: false,
    hiddenCameraRoll: false,
    keepDays: 0,
    keepTimed: false,
  },
};

const none = create(NotificationSettingsSchema);

/** The options of a page that differ from their default. */
function changedOf(s: Settings, start: Change): string[] {
  return Object.entries(start).flatMap(([name, value]) => {
    const now = s[name as keyof Settings];
    if (name === "notifications")
      return now && !equals(NotificationSettingsSchema, s.notifications ?? none, none) ? [name] : [];
    if (Array.isArray(now)) return now.length > 0 ? [name] : [];
    // Each network, each shortcut, and each section is a choice.
    if (name === "networkRules" || name === "shortcuts" || name === "sectionOrders")
      return Object.keys(now ?? {});
    return now !== value ? [name] : [];
  });
}
/** The number of the options that differ from their default. */
const countChanges = (s: Settings) =>
  Object.values(defaults).reduce((n, start) => n + changedOf(s, start).length, 0);

/** What "Reset this page" does. The rules of a network belong to more than one page. */
const resets: Partial<Record<Tab, { isChanged: (s: Settings) => boolean; clear: (s: Settings) => Change }>> =
  {
    ...Object.fromEntries(
      Object.entries(defaults).map(([tab, start]) => [
        tab,
        { isChanged: (s: Settings) => changedOf(s, start).length > 0, clear: () => start },
      ]),
    ),
    rules: { isChanged: hasRules, clear: clearRules },
    assistant: { isChanged: hasAssistant, clear: clearAssistant },
  };

export function SettingsPage(props: {
  tab: Tab;
  current: GetSettingsResponse;
  actions: ActionInfo[];
  networks: Network[];
  chats: Chat[];
  onTab: (tab: Tab) => void;
  /** The network that is open on its page. */
  network?: string;
  onNetwork: (id?: string) => void;
  onBack?: () => void;
}) {
  const { tab } = props;
  const { run, error } = useAction();
  const [sheet, setSheet] = useState<Chat>();
  const [loss, setLoss] = useState<GetStorageResponse>();
  const { width } = useWindowDimensions();
  const { scale } = useTheme();
  const phone = width < 600;
  const s = props.current.settings;
  const info = pages.find((p) => p.id === tab);
  if (!s || !info) return null;
  const set: SetOptions = (change) =>
    void run(() => changeSettings(typeof change === "function" ? change : () => change));
  if (tab === "networks")
    return (
      <NetworksPage
        open={props.network}
        onOpen={props.onNetwork}
        settings={s}
        set={set}
        known={props.networks}
        title={info.title}
        text={phone ? "" : info.text}
        error={error}
        onBack={props.onBack}
      />
    );
  const start = resets[tab];
  const commands = `${props.actions.length} commands`;
  const text =
    tab === "keys"
      ? phone
        ? commands
        : `${commands}. Any of them can have a shortcut.`
      : phone
        ? ""
        : (info.head ?? info.text);
  // Only a window with enough space has the list, the options, and the preview beside each other.
  const room = width - (props.onBack ? 0 : s.listWidth || 344) - (phone ? 32 : 56);
  const beside = room >= 780;
  const paused = tab === "notifications" && phone ? pausedUntil(s) : undefined;
  const pause = tab === "notifications" && <PauseButton settings={s} set={set} small={phone} />;
  const clear = () => start && set(start.clear);
  const reset = async () => {
    if (tab === "rules") {
      // The networks lose their time to keep messages, and this can delete some.
      const loss = await api.getStorage({ check: { resetNetworks: true } });
      if (loss.oldMessages > 0n) return setLoss(loss);
    }
    clear();
  };
  return (
    <View style={{ flex: 1 }}>
      <Header
        title={info.title}
        subtitle={text}
        foot={paused && `Paused until ${time(paused)}`}
        onBack={props.onBack}
        reset={
          start?.isChanged(s) && (
            <Button kind="quiet" label="Reset this page" onPress={() => void run(reset)} />
          )
        }
      >
        {pause}
      </Header>
      {loss && <KeepQuestion loss={loss} onClose={() => setLoss(undefined)} onAgree={clear} />}
      {tab === "look" && !beside && <SampleStrip settings={s} networks={props.networks} />}
      {/* The key puts each page at its top. */}
      <Page
        key={tab}
        max={
          tab === "rules"
            ? rulesWidth(props.networks.length, scale)
            : tab === "version"
              ? 560
              : tab === "people" || tab === "advanced"
                ? 720
                : 960
        }
        gap={28}
      >
        {tab === "chats" ? (
          <ChatsPage
            settings={s}
            set={set}
            chats={props.chats}
            networks={props.networks}
            error={error}
            freeTranslation={props.current.localTranslation}
            canTranscribe={props.current.canTranscribe}
          />
        ) : tab === "notifications" ? (
          <NotifyPage settings={s} set={set} chats={props.chats} networks={props.networks} error={error} />
        ) : tab === "spaces" ? (
          <SpacesPage settings={s} set={set} error={error} />
        ) : tab === "gestures" ? (
          <GesturesPage settings={s} set={set} error={error} />
        ) : tab === "privacy" ? (
          <PrivacyPage
            current={props.current}
            settings={s}
            set={set}
            chats={props.chats}
            error={error}
            onAssistant={() => props.onTab("assistant")}
          />
        ) : tab === "account" ? (
          <Account />
        ) : tab === "assistant" ? (
          <AssistantOptions
            settings={s}
            set={set}
            networks={props.networks}
            chats={props.chats}
            error={error}
          />
        ) : tab === "keys" ? (
          <Shortcuts settings={s} actions={props.actions} set={set} error={error} />
        ) : (
          <Column width={432} grow={1.35}>
            <ErrorText text={error} />
            {tab === "look" && <LookPage settings={s} set={set} />}
            {tab === "people" && <People />}
            {tab === "rules" && (
              <NetworkTable
                settings={s}
                set={set}
                networks={props.networks}
                chats={props.chats}
                onChat={setSheet}
              />
            )}
            {tab === "version" && <VersionPage />}
            {tab === "advanced" && <AsText settings={s} />}
          </Column>
        )}
        {tab === "look" && beside && (
          <Column width={320} stays>
            <Section title="Preview">
              <Sample settings={s} networks={props.networks} />
            </Section>
          </Column>
        )}
      </Page>
      {sheet && (
        <ChatOptionsSheet
          name={sheet.title}
          // The list has the newest options. The sheet keeps the chat of the click.
          chat={props.chats.find((c) => chatKey(c) === chatKey(sheet)) ?? sheet}
          networks={props.networks}
          onClose={() => setSheet(undefined)}
        />
      )}
    </View>
  );
}

/** The commands of each card. Each other command is in "Move around", or has a network. */
const commandGroups: Record<string, string[]> = {
  Chats: [
    ...["call", "more", "person", "pin", "mute", "archive", "hide", "new-chat", "new-contact", "new-team"],
    ...["unlock", "lock"],
  ],
  "Write and send": ["write", "next-target", "attach", "send-later"],
  Assistant: ["draft", "analyze", "assistant"],
};
const groupOf = (a: ActionInfo) =>
  a.network
    ? "Networks"
    : (Object.entries(commandGroups).find(([, ids]) => ids.includes(a.id))?.[0] ?? "Move around");

function Shortcuts(props: { settings: Settings; actions: ActionInfo[]; set: SetOptions; error: string }) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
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
  const line = (a: ActionInfo) => {
    const keys = keysOf(a, shortcuts);
    const waits = recording === a.id;
    return (
      <Pressable
        key={a.id}
        role="button"
        aria-label={`Change the keys of ${a.label}`}
        aria-pressed={waits}
        // A second press keeps the keys, as Escape does.
        onPress={() => setRecording(waits ? undefined : a.id)}
        style={({ pressed, hovered }: Press) => ({
          flexDirection: "row",
          alignItems: "center",
          gap: 12,
          minHeight: 60,
          paddingLeft: 16,
          paddingRight: phone ? 16 : 26,
          paddingVertical: 8,
          backgroundColor: pressed ? t.pressed : hovered ? t.soft : "transparent",
        })}
      >
        {a.network && <Net network={a.network} />}
        <View style={{ flex: 1, minWidth: 0 }}>
          <T weight="medium" lines={waits ? 1 : 2}>
            {a.label}
          </T>
        </View>
        {waits ? (
          <View
            style={{
              minHeight: 40,
              justifyContent: "center",
              paddingHorizontal: 12,
              borderRadius: 12,
              borderWidth: 2,
              borderColor: t.ink,
              backgroundColor: t.surface,
            }}
          >
            <T size={14}>Press the new keys</T>
          </View>
        ) : keys ? (
          <Keys keys={keys} />
        ) : (
          <T size={13} muted>
            None
          </T>
        )}
        {!phone && (
          <T weight="medium" style={{ paddingLeft: 10 }}>
            {waits ? "Cancel" : "Change"}
          </T>
        )}
      </Pressable>
    );
  };
  const card = (title: string) => (
    <Section title={title}>
      <Card>{actions.filter((a) => groupOf(a) === title).map(line)}</Card>
    </Section>
  );
  return (
    <>
      <View style={{ width: "100%", gap: 8 }}>
        <T size={14} muted>
          {phone ? "For a keyboard connected to this phone. " : ""}
          Select a line, then press the new keys. Press Backspace to remove them, or Escape to keep them.
        </T>
        <ErrorText text={problem || props.error} />
      </View>
      <Column width={400}>
        {card("Move around")}
        {card("Chats")}
      </Column>
      <Column width={400}>
        {card("Write and send")}
        {card("Assistant")}
        {actions.some((a) => a.network) && card("Networks")}
      </Column>
    </>
  );
}

/** Reads the text of the options. The error tells what is wrong in it. */
function readText(text: string): { settings: Settings } | { error: string } {
  try {
    return { settings: fromJsonString(SettingsSchema, text) };
  } catch (e) {
    return { error: errorText(e) };
  }
}

/** All the options as text, to copy to another computer or to keep in a file. */
function AsText(props: { settings: Settings }) {
  const saved = toJsonString(SettingsSchema, props.settings, { prettySpaces: 2, alwaysEmitImplicit: true });
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const [text, setText] = useState<string>();
  /** The text that the hub refused. Its error goes away with the next change. */
  const [refused, setRefused] = useState<string>();
  const [focus, setFocus] = useState(false);
  const { run, error, busy } = useAction();
  const changed = text !== undefined && text !== saved;
  const now = changed ? readText(text) : { settings: props.settings };
  const problem = "error" in now ? now.error : text === refused ? error : "";
  const count = "settings" in now ? countChanges(now.settings) : 0;
  const size = (phone ? 13 : 14) * t.scale;
  const lineHeight = Math.round(size * 1.55);
  return (
    <Section
      title="Configuration as text"
      note="These are all the options, without the passphrase and the API key."
    >
      <View
        style={{
          borderRadius: t.radius,
          borderWidth: 1,
          borderColor: focus ? t.ink : t.edge,
          boxShadow: focus ? `0 0 0 1px ${t.ink}` : undefined,
          backgroundColor: t.surface,
          overflow: "hidden",
        }}
      >
        <View
          style={{
            minHeight: 56,
            flexDirection: "row",
            alignItems: "center",
            gap: 8,
            paddingVertical: 6,
            paddingLeft: 16,
            paddingRight: 8,
            borderBottomWidth: 1,
            borderColor: t.line,
            backgroundColor: t.panel,
          }}
        >
          <T size={14} weight="medium" lines={1} style={{ flex: 1 }}>
            Configuration
          </T>
          {changed && <Button kind="quiet" label="Cancel" onPress={() => setText(undefined)} />}
          <Button
            kind="solid"
            label="Apply"
            disabled={busy || !changed}
            onPress={() =>
              void run(async () => {
                const settings = fromJsonString(SettingsSchema, text ?? saved);
                await api.updateSettings({ settings: settings });
              }).then((ok) => (ok ? setText(undefined) : setRefused(text)))
            }
          />
        </View>
        <TextInput
          aria-label="Configuration"
          multiline
          spellCheck={false}
          autoCapitalize="none"
          value={text ?? saved}
          onChangeText={setText}
          onFocus={() => setFocus(true)}
          onBlur={() => setFocus(false)}
          style={{
            // 22 lines, and the space around them.
            height: lineHeight * 22 + 32,
            padding: 16,
            fontFamily: mono,
            fontSize: size,
            lineHeight,
            color: t.ink,
          }}
        />
        <View
          style={{
            flexDirection: "row",
            alignItems: "center",
            gap: 8,
            paddingHorizontal: 16,
            paddingVertical: 12,
            borderTopWidth: 1,
            borderColor: t.line,
          }}
        >
          {problem ? (
            <View style={{ flex: 1, minWidth: 0 }}>
              <ErrorText text={problem} />
            </View>
          ) : (
            <>
              <Check size={16} color={t.muted} />
              <T size={13} muted style={{ flex: 1 }}>
                {`No errors. ${count} ${count === 1 ? "option differs" : "options differ"} from the default.`}
              </T>
            </>
          )}
        </View>
      </View>
    </Section>
  );
}
