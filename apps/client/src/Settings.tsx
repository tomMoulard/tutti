import { create, equals, fromJsonString, toJsonString } from "@bufbuild/protobuf";
import { useContext, useEffect, useState } from "react";
import { Pressable, ScrollView, View } from "react-native";
import { Account } from "./Account";
import { AssistantOptions } from "./AssistantOptions";
import { type ActionInfo, keysOf, keysOfEvent, pauseShortcuts } from "./actions";
import { api, inOrder, useAction } from "./api";
import { Calendars } from "./Calendars";
import { ChatOptionsSheet } from "./ChatOptions";
import { ChatsPage } from "./ChatsPage";
import { GesturesPage } from "./GesturesPage";
import {
  AssistantSettingsSchema,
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
  NotificationSettingsSchema,
  PullAction,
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
  Download,
  Draft,
  Gesture,
  Grid,
  Hide,
  type Icon,
  Keyboard,
  Look as LookIcon,
  Move,
  Person,
  Search,
  Settings as SettingsIcon,
} from "./icons";
import { KeepQuestion } from "./Keep";
import { LookPage, Sample } from "./LookPage";
import { Models } from "./Models";
import { NetworksPage, needsYou, type OneNetwork, useAccounts } from "./NetworksPage";
import { NotifyPage, PauseButton } from "./NotifyPage";
import { allOptions, showOption, type Tab } from "./options";
import { Keys } from "./Palette";
import { People } from "./People";
import { PrivacyPage } from "./PrivacyPage";
import { chatKey, PrefsContext } from "./prefs";
import { clearRules, hasRules, NetworkTable } from "./Rules";
import { SpacesPage } from "./SpacesPage";
import { useTheme } from "./theme";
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
  Row,
  Section,
  T,
} from "./ui";
import { thisVersion, useLastLook } from "./update";
import { VersionPage } from "./Version";

export type { Tab };
export type Change = Partial<Omit<Settings, "$typeName" | "$unknown">>;
/** A function gets the newest values, for a change of a part of an option. */
export type SetOptions = (change: Change | ((now: Settings) => Change)) => void;

/** The pages, with more words for the search. */
const pages: { id: Tab; title: string; text: string; words: string; icon: Icon }[] = [
  {
    id: "account",
    title: "Your account",
    text: "Password, devices, people, log out",
    words: "login logout sign out up session user add remove family name join server lost phone",
    icon: Person,
  },
  {
    id: "networks",
    title: "Networks",
    text: "Connect, order and tune each network",
    words:
      "login account order signature import history older composer receipts typing file save photo quality camera roll name email whatsapp signal sms imessage slack telegram teams linkedin instagram messenger facebook zulip irc disconnect",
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
    id: "look",
    title: "Appearance",
    text: "Theme, density, text, messages",
    words:
      "color font date corner width fold motion animation bubble line icon palette wallpaper picture background dark light black large small compact comfortable font clock hours contrast",
    icon: LookIcon,
  },
  {
    id: "chats",
    title: "Chats and messages",
    text: "Order, filters, sending",
    words:
      "enter key send hide preview list undo thread reply group read receipt typing link filter order archive draft spelling markdown video photo place voice speed tab emoji file save download camera roll language translate translation",
    icon: Draft,
  },
  {
    id: "notifications",
    title: "Notifications",
    text: "Sounds, quiet hours, keywords",
    words: "banner words mute pause night weekend alert badge phone watch summary bundle dot button",
    icon: Bell,
  },
  {
    id: "gestures",
    title: "Gestures",
    text: "Swipe, tap, trackpad",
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
    text: "Lock, storage, export",
    words:
      "hide hidden unlock password passphrase passkey face finger touch id screenshot blur keep delete space clean export backup zip",
    icon: Hide,
  },
  {
    id: "advanced",
    title: "Advanced",
    text: "All the options as text",
    words: "configuration json file copy",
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

/** For example "8 networks, 2 need you". */
function networksText(connected: OneNetwork[]): string {
  if (connected.length === 0) return "";
  const count = `${connected.length} ${connected.length === 1 ? "network" : "networks"}`;
  const broken = connected.filter(needsYou).length;
  return broken > 0 ? `${count}, ${broken} ${broken === 1 ? "needs" : "need"} you` : count;
}

/** The list of the pages. It takes the place of the chat list. */
export function SettingsMenu(props: {
  wide: boolean;
  tab?: Tab;
  commands: number;
  onTab: (tab: Tab) => void;
}) {
  const t = useTheme();
  const s = useContext(PrefsContext);
  const changes = Object.values(defaults).reduce((n, start) => n + changedOf(s, start).length, 0);
  const { networks } = useAccounts();
  const { found: newest } = useLastLook();
  const live: Partial<Record<Tab, string>> = {
    keys: `${props.commands} commands`,
    networks: networksText(networks.filter((n) => n.accounts.length > 0)),
    version: newest?.isNew ? `${thisVersion().name}, a newer one is ready` : thisVersion().name,
  };
  const textOf = (p: { id: Tab; text: string }) => live[p.id] || p.text;
  const [search, setSearch] = useState("");
  const words = search.toLowerCase().split(/\s+/).filter(Boolean);
  const found = pages.filter((p) => {
    const all = `${p.title} ${p.text} ${p.words}`.toLowerCase();
    return words.every((w) => all.includes(w));
  });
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
      <View style={{ paddingHorizontal: 16, paddingBottom: 10 }}>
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
        contentContainerStyle={{ paddingHorizontal: props.wide ? 8 : 16, paddingBottom: 16, gap: 2 }}
      >
        {props.wide
          ? found.map((p) => (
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
                    {textOf(p)}
                  </T>
                </View>
              </Pressable>
            ))
          : found.length > 0 && (
              <Card>
                {found.map((p) => (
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
    chatOrder: ChatOrder.UNSPECIFIED,
    keepOrder: false,
    followThreads: FollowThreads.UNSPECIFIED,
    hideDrafts: false,
    archiveAfterDays: 0,
    askFirst: false,
    mailReply: 0,
    warnPeople: 0,
    noSpelling: false,
    plainText: false,
    forwardSilent: false,
    keepPhotoPlace: false,
    replyByLastUsed: false,
    quietPinned: false,
    newEmail: false,
    autoplay: false,
    readReceipts: false,
    typingSignal: false,
    quickReactions: [],
    hideLinkPreviews: false,
    noVoiceText: false,
    saveFiles: SaveFiles.UNSPECIFIED,
    cameraRoll: false,
    language: "",
    languages: [],
    autoTranslate: false,
    translateInto: "",
  },
  notifications: { notifications: undefined, activityHidden: [], activityDotByLine: false },
  rules: { networkRules: {} },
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
    noDropFiles: false,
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
    hiddenNotInSearch: false,
    assistantReadsHidden: false,
    hiddenCameraRoll: false,
    keepDays: 0,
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
    // Each network and each shortcut is a choice.
    if (name === "networkRules" || name === "shortcuts") return Object.keys(now ?? {});
    return now !== value ? [name] : [];
  });
}
const isChanged = (s: Settings, start: Change) => changedOf(s, start).length > 0;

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
  const s = props.current.settings;
  const info = pages.find((p) => p.id === tab);
  if (!s || !info) return null;
  const set: SetOptions = (change) =>
    void run(() =>
      inOrder(async () => {
        // The values on the screen can be older than the last save.
        const now = (await api.getSettings({})).settings ?? s;
        const values = typeof change === "function" ? change(now) : change;
        await api.updateSettings({ settings: { ...now, ...values } });
      }),
    );
  if (tab === "networks")
    return (
      <NetworksPage
        open={props.network}
        onOpen={props.onNetwork}
        settings={s}
        set={set}
        known={props.networks}
        title={info.title}
        text={info.text}
        error={error}
        onBack={props.onBack}
      />
    );
  const start = defaults[tab];
  const changed = start && (tab === "rules" ? hasRules(s) : isChanged(s, start));
  const clear = () => start && set(tab === "rules" ? clearRules : start);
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
      <Header title={info.title} subtitle={info.text} onBack={props.onBack}>
        {tab === "notifications" && <PauseButton settings={s} set={set} />}
        {changed && <Button kind="quiet" label="Reset this page" onPress={() => void run(reset)} />}
      </Header>
      {loss && <KeepQuestion loss={loss} onClose={() => setLoss(undefined)} onAgree={clear} />}
      {/* The key puts each page at its top. */}
      <Page
        key={tab}
        max={
          tab === "account" ||
          tab === "spaces" ||
          tab === "look" ||
          tab === "rules" ||
          tab === "chats" ||
          tab === "gestures" ||
          tab === "privacy" ||
          tab === "notifications"
            ? 1120
            : 720
        }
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
        ) : (
          <Column>
            <ErrorText text={error} />
            {tab === "look" && <LookPage settings={s} set={set} />}
            {tab === "keys" && <Shortcuts settings={s} actions={props.actions} set={set} />}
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
            {tab === "version" && <VersionPage />}
            {tab === "advanced" && <AsText settings={s} />}
          </Column>
        )}
        {tab === "look" && (
          <Column>
            <Section title="Preview">
              <Sample settings={s} networks={props.networks} />
            </Section>
          </Column>
        )}
      </Page>
      {sheet && (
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

function Shortcuts(props: { settings: Settings; actions: ActionInfo[]; set: SetOptions }) {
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
