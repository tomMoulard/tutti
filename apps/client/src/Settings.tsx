import { create, equals } from "@bufbuild/protobuf";
import { Fragment, useState } from "react";
import { ScrollView, useWindowDimensions, View } from "react-native";
import { Account } from "./Account";
import { AdvancedPage } from "./Advanced";
import { AssistantOptions, assistantGap } from "./AssistantOptions";
import { type ActionInfo, actionList } from "./actions";
import { api, useAction } from "./api";
import { ChangesSheet, type OneChange } from "./Changes";
import { ChatOptionsSheet } from "./ChatOptions";
import { ChatsPage } from "./ChatsPage";
import { isAnyChanged, ResetAll } from "./ConfigEditor";
import { startSettings } from "./configFile";
import { onlyTouch } from "./device";
import { EverydayPage } from "./EverydayPage";
import { FontsPage, fontsInUse } from "./FontsPage";
import { GesturesPage, gestureNote } from "./GesturesPage";
import {
  type Chat,
  ChatAction,
  ChatOrder,
  Clock,
  ClosedSpace,
  ColorSet,
  Contrast,
  DateStyle,
  Density,
  FollowThreads,
  type GetSettingsResponse,
  type GetStorageResponse,
  HiddenForward,
  KeySet,
  MessageAction,
  type Network,
  NetworkIcons,
  NotificationSettingsSchema,
  PhotosInChats,
  PullAction,
  ReplyBy,
  SaveFiles,
  type Settings,
  TapSpeed,
  TextSize,
  Theme,
  ViewerAction,
  WeekStart,
} from "./gen/tutti/v1/tutti_pb";
import {
  Account as AccountIcon,
  Again,
  Bell,
  Chats,
  Draft,
  Everyday,
  Gesture,
  Grid,
  Group,
  Hide,
  type Icon,
  Join,
  Look as LookIcon,
  Refresh,
  Search,
  Settings as SettingsIcon,
  Workflow,
} from "./icons";
import { KeepQuestion } from "./Keep";
import {
  Button,
  Card,
  Column,
  ErrorText,
  Field,
  Header,
  ListRow,
  MenuRow,
  Page,
  Section,
  T,
  Tap,
} from "./kit";
import { LookPage, Sample, SampleStrip } from "./LookPage";
import { NetworksPage, needsYou, type OneNetwork, useAccounts } from "./NetworksPage";
import { NotifyPage, PauseButton, pausedUntil } from "./NotifyPage";
import { optionsOn, showOption, type Tab } from "./options";
import { firstOnes } from "./order";
import { People } from "./People";
import { PrivacyPage } from "./PrivacyPage";
import { changeSettings, chatKey } from "./prefs";
import {
  clearAssistant,
  clearDetails,
  clearRules,
  hasAssistant,
  hasDetails,
  hasRules,
  NetworkTable,
  rulesWidth,
} from "./Rules";
import { allGroups, useSections } from "./Sections";
import { KeyControls, phoneGap, ShortcutsPage } from "./ShortcutsPage";
import { useSpaces } from "./Spaces";
import { SpacesPage } from "./SpacesPage";
import { useTheme } from "./theme";
import { time } from "./time";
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

/** A page of the page "Appearance". */
const fontsInfo = { title: "Fonts", text: "", head: "" };

/** The pages in their groups, with more words for the search. */
const groups: { title: string; pages: PageInfo[] }[] = [
  {
    title: "",
    pages: [
      {
        id: "everyday",
        title: "Everyday settings",
        text: "The 20 that most people change",
        head: "",
        words: "",
        icon: Everyday,
      },
      {
        id: "networks",
        title: "Networks",
        text: "Connect, order and tune each network",
        words:
          "login account order signature import history older composer receipts typing file save photo quality camera roll name email whatsapp signal sms imessage slack telegram teams linkedin instagram messenger facebook google voice gvoice x twitter google chat discord zulip irc bluesky disconnect",
        icon: Chats,
      },
      {
        id: "spaces",
        title: "Spaces",
        text: "Work and private, apart",
        head: "",
        words:
          "work private account separate everything passkey lock dot number switch hours days weekdays reach",
        icon: Grid,
      },
      {
        id: "account",
        title: "Account",
        text: "Password, users, log out",
        head: "",
        words: "login logout sign out up session user add remove family name join server lost phone",
        icon: AccountIcon,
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
        text: "Model, permissions, limits",
        words:
          "ai llm claude openai local calendar busy endpoint model api key permission level stop topic sort",
        icon: Workflow,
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
        icon: Join,
      },
      {
        id: "gestures",
        title: "Gestures",
        text: "Swipe, tap, trackpad",
        head: gestureNote,
        words:
          "pin archive hide mute reply answer copy topic network forward remind react call preview long hold middle click mouse drag drop merge vibrate undo left hand finger pull back previous page",
        icon: Gesture,
      },
      {
        id: "keys",
        title: "Shortcuts",
        text: "The keys of each action",
        words: "keyboard quick access",
        icon: Again,
      },
      {
        id: "advanced",
        title: "Advanced",
        text: "Config file, profiles, API",
        head: "",
        words:
          "configuration toml text import export compare history profile holidays webhook signature agent token developer",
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

/** Saves a change. `run` shows its problem. */
const setWith =
  (run: ReturnType<typeof useAction>["run"]): SetOptions =>
  (change) =>
    void run(() => changeSettings(typeof change === "function" ? change : () => change));

/** The list of the pages. It takes the place of the chat list. */
export function SettingsMenu(props: {
  settings: Settings;
  wide: boolean;
  tab?: Tab;
  actions: ActionInfo[];
  onTab: (tab: Tab) => void;
}) {
  const t = useTheme();
  const changes = changesOf(props.settings);
  const [listed, setListed] = useState(false);
  const allOptions = optionsOn(useWindowDimensions().width < 600, onlyTouch());
  const { run, error } = useAction();
  const { networks } = useAccounts();
  const { found: newest } = useLastLook();
  const { spaces } = useSpaces();
  const sections = useSections();
  // The user can change an entry on a different device, so these are also the commands of the other ones.
  const entryNames = new Map([
    ...networks.map((n) => [n.id, n.label] as const),
    ...allGroups([], sections).map((g) => [g.id, g.title] as const),
    ...actionList(networks, { wide: true, computer: true }).map((a) => [a.id, a.label] as const),
  ]);
  // On a large screen, only these have a second line, so the complete list is visible.
  const states: Partial<Record<Tab, string>> = {
    networks: networksText(networks.filter((n) => n.accounts.length > 0)),
    version: newest?.isNew ? `${thisVersion().name}, a newer one is ready` : thisVersion().name,
  };
  const details: Partial<Record<Tab, string>> = {
    spaces: spaces.map((x) => x.name).join(", "),
    keys: `${props.actions.length} commands`,
  };
  const textOf = (p: PageInfo) => states[p.id] || details[p.id] || p.text;
  const [search, setSearch] = useState("");
  // A phone has a finger more often than a keyboard with many networks beside it.
  const inOrder = (list: PageInfo[]) =>
    props.wide ? list : firstOnes(list, (p) => p.id === "gestures" || p.id === "keys");
  const words = search.toLowerCase().split(/\s+/).filter(Boolean);
  const matches = (p: PageInfo) => {
    const all = `${p.title} ${p.text} ${p.words}`.toLowerCase();
    return words.every((w) => all.includes(w));
  };
  const found = groups
    .map((g) => ({ ...g, pages: inOrder(g.pages.filter(matches)) }))
    .filter((g) => g.pages.length > 0);
  const open = props.tab === "fonts" ? "look" : props.tab;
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
          paddingLeft: 20,
          // The text of the button ends above the end of the search field.
          paddingRight: props.wide ? 9 : 6,
          paddingTop: props.wide ? 14 : 18,
          paddingBottom: 6,
        }}
      >
        <T bold size={props.wide ? 20 : 26} heading>
          Settings
        </T>
        {changes.length > 0 && (
          <Button
            kind="quiet"
            small
            label={`${props.wide ? "Changed by you" : "Changed"}, ${changes.length}`}
            onPress={() => setListed(true)}
          />
        )}
        {listed && (
          <ChangesSheet
            changes={changes}
            set={setWith(run)}
            error={error}
            pageName={titleOf}
            entryName={(id) => entryNames.get(id) ?? id}
            onTab={props.onTab}
            onClose={() => setListed(false)}
          />
        )}
      </View>
      <View style={{ paddingHorizontal: 16, paddingBottom: props.wide ? 6 : 14 }}>
        <Field
          label="Search the settings"
          hideLabel
          pale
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
          gap: props.wide ? 2 : 14,
          paddingTop: props.wide ? 5 : 0,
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
                  paddingTop: props.wide ? 9 : 12,
                  paddingBottom: props.wide ? 6 : 4,
                }}
              >
                {g.title}
              </T>
            )}
            {props.wide ? (
              g.pages.map((p) => (
                <Tap
                  key={p.id}
                  label={p.title}
                  kind="list"
                  corner="bar"
                  aria-current={p.id === open ? "page" : undefined}
                  onPress={() => props.onTab(p.id)}
                  style={{
                    flexDirection: "row",
                    alignItems: "center",
                    gap: 14,
                    minHeight: states[p.id] ? 53 : 48,
                    paddingHorizontal: 14,
                    paddingVertical: 3,
                  }}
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
                </Tap>
              ))
            ) : (
              <Card>
                {g.pages.map((p) => (
                  <ListRow
                    key={p.id}
                    opens
                    height={59}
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

const advanced: Change = { noApi: false, noCommandLine: false, mcp: false, css: "" };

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
    foldedNames: false,
    autoFold: startSettings.autoFold,
    lineWidth: 0,
    messageLines: false,
    compactMessages: false,
    photosInChats: PhotosInChats.UNSPECIFIED,
    fullSenderNames: false,
    shortMentions: false,
    networkOnChange: false,
    networkIcons: NetworkIcons.UNSPECIFIED,
    networkIconsOneColor: false,
    initialsOnly: false,
    networkNames: false,
    groupMinutes: undefined,
    noMotion: startSettings.noMotion,
    dates: DateStyle.UNSPECIFIED,
    weekStart: WeekStart.UNSPECIFIED,
    ownTimeZone: false,
    density: Density.UNSPECIFIED,
    clock: Clock.CLOCK_UNSPECIFIED,
    contrast: Contrast.UNSPECIFIED,
    highContrast: false,
    font: "",
    messageFont: "",
    emailFont: "",
    codeFont: "",
    background: undefined,
    colors: undefined,
    colorSet: ColorSet.UNSPECIFIED,
  },
  // The filters stay, because the user wrote them.
  chats: {
    enterIsSend: startSettings.enterIsSend,
    phoneEnterSends: false,
    hidePreviews: false,
    longPreviews: false,
    undoSendSeconds: startSettings.undoSendSeconds,
    sendTries: 0,
    repliesInChat: false,
    quotesInChat: false,
    textEmoji: false,
    openLastChat: startSettings.openLastChat,
    openActivity: false,
    newLineStays: false,
    threadsFull: false,
    emptySections: [],
    chatOrder: ChatOrder.UNSPECIFIED,
    sectionOrders: {},
    noVipFirst: false,
    keepOrder: startSettings.keepOrder,
    followThreads: FollowThreads.UNSPECIFIED,
    hideDrafts: false,
    archiveAfterDays: startSettings.archiveAfterDays,
    askFirst: startSettings.askFirst,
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
    autoplayOnWifi: false,
    readReceipts: false,
    typingSignal: false,
    quickReactions: [],
    hideLinkPreviews: false,
    noVoiceText: false,
    voiceTextOnDevice: false,
    saveFiles: SaveFiles.UNSPECIFIED,
    cameraRoll: false,
    cameraRollAfterDays: 0,
    askSavePlace: false,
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
  people: { noContactUpdates: false, noMergeSuggestions: false },
  gestures: {
    chatSwipeRight: ChatAction.UNSPECIFIED,
    chatSwipeLeft: ChatAction.UNSPECIFIED,
    messageSwipe: MessageAction.UNSPECIFIED,
    messageDoubleTap: MessageAction.UNSPECIFIED,
    composerSwipe: startSettings.composerSwipe,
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
    viewerTap: ViewerAction.UNSPECIFIED,
    viewerDoubleTap: ViewerAction.UNSPECIFIED,
    viewerDoubleTapVideo: ViewerAction.UNSPECIFIED,
    noViewerSwipe: false,
    viewerSwipeDown: ViewerAction.UNSPECIFIED,
    noViewerZoom: false,
    viewerHold: ViewerAction.UNSPECIFIED,
    pullDown: PullAction.UNSPECIFIED,
  },
  keys: { shortcuts: {}, keySet: KeySet.UNSPECIFIED },
  privacy: {
    autoLockMinutes: startSettings.autoLockMinutes,
    lockMinutes: 0,
    lockOnLeave: false,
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
    keepDeleted: false,
  },
  advanced,
};

const none = create(NotificationSettingsSchema);

/** These options have one value for each network, each command, or each section. */
const withEntries = ["networkRules", "shortcuts", "sectionOrders"] as const;
type Entries = (typeof withEntries)[number];
const hasEntries = (name: string): name is Entries => (withEntries as readonly string[]).includes(name);

const without = (s: Settings, name: Entries, entry: string) => ({
  [name]: Object.fromEntries(Object.entries(s[name]).filter(([key]) => key !== entry)),
});

/** The options of a page that differ from their default. */
function changedOf(s: Settings, tab: Tab, start: Change): OneChange[] {
  return Object.entries(start).flatMap(([name, value]): OneChange[] => {
    if (hasEntries(name))
      return Object.keys(s[name]).map((entry) => ({
        tab,
        name,
        entry,
        // Without its rule, a network can lose old messages.
        back: name === "networkRules" ? undefined : (now: Settings) => without(now, name, entry),
      }));
    const now = s[name as keyof Settings];
    const same =
      name === "notifications"
        ? equals(NotificationSettingsSchema, s.notifications ?? none, none)
        : Array.isArray(now)
          ? now.length === 0
          : now === value;
    return same ? [] : [{ tab, name, back: () => ({ [name]: value }) }];
  });
}
/** All the options that differ from their default. */
const changesOf = (s: Settings) =>
  Object.entries(defaults).flatMap(([tab, start]) => changedOf(s, tab as Tab, start));

/** What "Reset this page" does. The rules of a network belong to more than one page. */
const resets: Partial<Record<Tab, { isChanged: (s: Settings) => boolean; clear: (s: Settings) => Change }>> =
  {
    ...Object.fromEntries(
      Object.entries(defaults).map(([tab, start]) => [
        tab,
        { isChanged: (s: Settings) => changedOf(s, tab as Tab, start).length > 0, clear: () => start },
      ]),
    ),
    rules: { isChanged: hasRules, clear: clearRules },
    assistant: { isChanged: hasAssistant, clear: clearAssistant },
    advanced: {
      isChanged: (s) => hasDetails(s) || changedOf(s, "advanced", advanced).length > 0,
      clear: (s) => ({ ...advanced, ...clearDetails(s) }),
    },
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
  const [resetsAll, setResetsAll] = useState(false);
  const [allKeys, setAllKeys] = useState(false);
  const { width } = useWindowDimensions();
  const { scale } = useTheme();
  const phone = width < 600;
  const s = props.current.settings;
  const info = tab === "fonts" ? fontsInfo : pages.find((p) => p.id === tab);
  if (!s || !info) return null;
  const set = setWith(run);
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
  // The page of the assistant has only its title on a phone, and a computer resets it.
  const changed = start?.isChanged(s) && !(phone && tab === "assistant");
  const all = tab === "advanced" && isAnyChanged(s);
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
  const toLook = () => props.onTab("look");
  const keyControls = tab === "keys" && (
    <KeyControls settings={s} set={set} count={props.actions.length} all={allKeys} onAll={setAllKeys} />
  );
  const resetAll = all && (
    <Button space="roomy" kind="quiet" label="Reset all settings" onPress={() => setResetsAll(true)} />
  );
  // On a phone, the page "Changed options" brings back each one.
  const resetsPage = changed && !phone;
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
        onBack={tab === "fonts" && phone ? toLook : props.onBack}
        reset={
          tab === "fonts" && !phone ? (
            <Button flat small space="narrow" kind="quiet" label="Back to Appearance" onPress={toLook} />
          ) : (
            (all || resetsPage) && (
              <>
                {!phone && resetAll}
                {resetsPage && (
                  <Button
                    space="roomy"
                    kind="quiet"
                    label="Reset this page"
                    onPress={() => void run(reset)}
                  />
                )}
              </>
            )
          )
        }
      >
        {pause}
        {!phone && keyControls}
      </Header>
      {loss && <KeepQuestion loss={loss} onClose={() => setLoss(undefined)} onAgree={clear} />}
      {resetsAll && <ResetAll onClose={() => setResetsAll(false)} />}
      {tab === "look" && !beside && <SampleStrip networks={props.networks} />}
      {/* The key puts each page at its top. */}
      <Page
        key={tab}
        max={
          tab === "rules"
            ? rulesWidth(props.networks.length, scale)
            : tab === "version"
              ? 560
              : tab === "people"
                ? 720
                : 960
        }
        gap={tab === "assistant" ? assistantGap(phone) : phone && tab === "keys" ? phoneGap : 28}
      >
        {tab === "everyday" ? (
          <EverydayPage
            current={props.current}
            settings={s}
            set={set}
            chats={props.chats}
            error={error}
            phone={phone}
            columns={room >= 828}
            onTab={props.onTab}
          />
        ) : tab === "chats" ? (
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
          <NotifyPage
            settings={s}
            set={set}
            chats={props.chats}
            networks={props.networks}
            error={error}
            onSpaces={() => props.onTab("spaces")}
          />
        ) : tab === "spaces" ? (
          <SpacesPage settings={s} set={set} error={error} />
        ) : tab === "fonts" ? (
          <FontsPage settings={s} set={set} chats={props.chats} networks={props.networks} error={error} />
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
        ) : tab === "advanced" ? (
          <AdvancedPage
            current={props.current}
            settings={s}
            set={set}
            chats={props.chats}
            error={error}
            reset={resetAll}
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
          <>
            <ShortcutsPage settings={s} actions={props.actions} all={allKeys} set={set} error={error} />
            {phone && keyControls}
          </>
        ) : (
          <Column width={432} grow={1.35}>
            <ErrorText text={error} />
            {tab === "look" && (
              <LookPage
                settings={s}
                set={set}
                fonts={fontsInUse(s, props.chats)}
                onFonts={() => props.onTab("fonts")}
              />
            )}
            {tab === "people" && <People settings={s} set={set} chats={props.chats} />}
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
