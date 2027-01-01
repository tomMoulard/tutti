import { create } from "@bufbuild/protobuf";
import { StatusBar } from "expo-status-bar";
import { lazy, type ReactNode, Suspense, useEffect, useMemo, useReducer, useRef, useState } from "react";
import { useColorScheme, useWindowDimensions, View } from "react-native";
import { ActivityPage } from "./Activity";
import { AnalysisPage } from "./Analyze";
import { AppLock, lockApp, useCover } from "./AppLock";
import { useNewFailures, useWorkflows, waitingRuns } from "./Approval";
import { AssistantPage } from "./Assistant";
import { actionList, keysOf, runSoon, useActions, useShortcuts } from "./actions";
import { useContactUpdates } from "./addressBook";
import {
  afterReconnect,
  api,
  isUnlocked,
  setUnlockToken,
  startEvents,
  useAction,
  useLive,
  useSame,
} from "./api";
import { BackSwipe, goBack } from "./back";
import { CallBar } from "./CallBar";
import { CallsPage, useMissedNumber } from "./Calls";
import { ChatList, ChatRail, NavBar, type Place } from "./ChatList";
import { type Focus, PersonChat, TeamChat } from "./ChatScreen";
import { ContactPage } from "./ContactPage";
import { StarredSheet } from "./change";
import { hasLeft, useHighContrast } from "./device";
import { isHiddenChat, waitingDraftsAre, workflowDraftsAre } from "./drafts";
import { FirstSteps } from "./FirstSteps";
import { useFont } from "./fonts";
import {
  AssistantLevel,
  BannerButton,
  ChangeKind,
  type Chat,
  ChatAction,
  type Contact,
  type FoundMessage,
  GetSettingsResponseSchema,
  SettingsSchema,
  type Workflow,
} from "./gen/tutti/v1/tutti_pb";
import { targetOfWindow, useChatGestures } from "./gestures";
import { HasGifs } from "./gifs";
import { lockNow, UnlockSheet } from "./Hidden";
import { ImportPage, useImports } from "./Import";
import { More, Star } from "./icons";
import { NetworkNames } from "./kit";
import { Gate, Welcome } from "./Login";
import { isStopped, withLevel } from "./levels";
import { LiveBar, LiveShares } from "./live";
import { Page } from "./look";
import { NewChatPage } from "./NewChat";
import { NewTeamPage } from "./NewTeam";
import { countBadge, readTarget, showCount, startNotifications } from "./notify";
import { OfflineBar } from "./OfflineBar";
import { Palette } from "./Palette";
import { PhotosContext, usePhotoIds } from "./photos";
import { ChatsContext, changeSettings, chatKey, PrefsContext, TopEmojiContext, useKept } from "./prefs";
import { keepPress } from "./presses";
import { startPush } from "./push";
import { SearchPage } from "./SearchPage";
import { useGroups, useSections } from "./Sections";
import { SettingsMenu, SettingsPage, type Tab } from "./Settings";
import { ShareSheet } from "./Share";
import { everything, Spaces, SwitchBar, useSpaces } from "./Spaces";
import { useCameraRoll } from "./saving";
import { hasGlobalKeys, useGlobalKeys, useShared, useShell } from "./shell";
import { possibleVoice } from "./speech";
import { ThreadPanel, ThreadsPage } from "./Threads";
import { installOwnCSS, installWebStyles, makeTheme, ThemeContext, useTheme } from "./theme";
import { deviceZone, setClock } from "./time";
import { offerUndo } from "./undo";
import { update } from "./update";
import { needsFiles } from "./viewRule";
import { WorkflowsPage } from "./Workflows";
import { WholeWindowContext } from "./whole";
import { startsByAnyone } from "./workflow";

const noSettings = create(SettingsSchema);

/** The page that shows the parts of the kit. Only a hub with simulated networks has its address. */
const Gallery = lazy(() => import("./kit/Gallery"));
const inGallery = typeof location !== "undefined" && location.pathname === "/kit";

export function App() {
  if (inGallery)
    return (
      <Suspense>
        <Gallery />
      </Suspense>
    );
  return (
    <Gate>
      <Signed />
    </Gate>
  );
}

function Signed() {
  const { data: loaded, error } = useLive("settings", [ChangeKind.DIRECTORY], (hub) => hub.getSettings({}));
  // The hub sends the options again after each change of a chat or a person.
  // The same options must not draw the complete app again.
  const settings = useSame(GetSettingsResponseSchema, loaded);
  const device = useColorScheme();
  const high = useHighContrast();
  const s = settings?.settings ?? noSettings;
  const hubWrites = settings?.canTranscribe ?? false;
  const prefs = useMemo(() => possibleVoice(s, hubWrites), [s, hubWrites]);
  const theme = useMemo(() => makeTheme(s, { dark: device === "dark", high }), [s, device, high]);
  setClock(s);
  // The options of the device can be older than a lock without a connection.
  const unlocked = (settings?.unlocked ?? false) && isUnlocked();
  const fontReady = useFont(s.font);
  // A new font replaces the old one when it is ready.
  const [started, setStarted] = useState(false);
  if (settings && fontReady && !started) setStarted(true);
  useEffect(() => {
    afterReconnect(() => {
      void update();
      // The first start of the notifications can fail without a connection.
      void startPush();
    });
    startEvents();
  }, []);
  useEffect(() => installWebStyles(theme, s.noMotion), [theme, s.noMotion]);
  useEffect(() => installOwnCSS(s.css), [s.css]);
  useCover(s.showInSwitcher, s.blockScreenshots);
  useAutoLock(unlocked, settings?.settings?.autoLockMinutes ?? 5);
  return (
    <ThemeContext value={theme}>
      <PrefsContext value={prefs}>
        <TopEmojiContext value={settings?.topEmoji || "👍"}>
          <StatusBar style={theme.dark ? "light" : "dark"} />
          {error && !settings ? (
            <Page plain>
              <Welcome title="Tutti cannot reach the hub" text="It tries again every second." />
            </Page>
          ) : settings && started ? (
            <AppLock settings={settings}>
              {(target) => (
                <Photos>
                  <Spaces unlocked={unlocked} minutes={s.autoLockMinutes}>
                    <HasGifs value={settings.hasGifs}>
                      <Main settings={settings} target={target} />
                    </HasGifs>
                  </Spaces>
                </Photos>
              )}
            </AppLock>
          ) : (
            <Page />
          )}
        </TopEmojiContext>
      </PrefsContext>
    </ThemeContext>
  );
}

const Photos = (props: { children: ReactNode }) => (
  <PhotosContext value={usePhotoIds()}>{props.children}</PhotosContext>
);

/**
 * Locks the hidden chats after a time without a touch or a key. 0 minutes lock
 * them when the user leaves, and -1 never.
 */
function useAutoLock(unlocked: boolean, minutes: number) {
  useEffect(() => {
    if (!unlocked || minutes < 0 || typeof document === "undefined") return;
    if (minutes === 0) {
      const onLeave = () => hasLeft() && setUnlockToken("");
      document.addEventListener("visibilitychange", onLeave);
      return () => document.removeEventListener("visibilitychange", onLeave);
    }
    let timer: ReturnType<typeof setTimeout>;
    const restart = () => {
      clearTimeout(timer);
      timer = setTimeout(() => setUnlockToken(""), minutes * 60_000);
    };
    restart();
    document.addEventListener("pointerdown", restart);
    document.addEventListener("keydown", restart);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("pointerdown", restart);
      document.removeEventListener("keydown", restart);
    };
  }, [unlocked, minutes]);
}

function Main(props: {
  settings: Awaited<ReturnType<typeof api.getSettings>>;
  /** What to open first. */
  target: string;
}) {
  const { settings } = props;
  const t = useTheme();
  const { width } = useWindowDimensions();
  const wide = width >= 820;
  const spaces = useSpaces();
  const { data: networks } = useLive("networks", [ChangeKind.ACCOUNT], (hub) => hub.listNetworks({}));
  const { data: topics } = useLive("topics", [ChangeKind.DIRECTORY], (hub) => hub.listTopics({}));
  const files = settings.settings?.views.some((v) => needsFiles(v.query));
  const {
    data: loaded,
    error,
    reload: loadChats,
  } = useLive("chats", [ChangeKind.CHAT, ChangeKind.DIRECTORY], (hub) => hub.listChats({ files }));
  const loadedFiles = useRef(files);
  useEffect(() => {
    if (loadedFiles.current === files) return;
    loadedFiles.current = files;
    void loadChats();
  }, [files, loadChats]);
  const { imports, bytes } = useImports();
  const { data: workflows } = useWorkflows();
  const { data: activity } = useLive(
    "activity-count",
    [ChangeKind.ACTIVITY, ChangeKind.CHAT, ChangeKind.DIRECTORY],
    (hub) => hub.listActivity({}),
  );
  const sections = useSections();
  const [selected, setSelected] = useState<Chat["target"]>();
  const [place, setPlace] = useState<Place>("chats");
  // The people that a new team starts with.
  const [teamOf, setTeamOf] = useState<string[]>([]);
  // What to show first in the chat. The number makes the same place new again.
  const [focus, setFocus] = useState<Focus & { n: number }>({ n: 0 });
  // The thread beside the threads and the activity.
  const [thread, setThread] = useState<string>();
  const [edit, setEdit] = useState<string>();
  // Undefined on a phone means the list of the settings.
  // It stays while the user is elsewhere, so that the settings open where they were.
  const [tab, setTabOnly] = useState<Tab>();
  const [network, setNetwork] = useState<string>();
  const setTab = (to?: Tab) => {
    setTabOnly(to);
    setNetwork(undefined);
  };
  const [sheet, setSheet] = useState<"palette" | "unlock" | "starred">();
  const [byHand, setByHand] = useKept("folded", false);
  // In a narrow window the list folds by itself, until the user opens it.
  const narrow = wide && width < 1100 && (settings.settings?.autoFold ?? false);
  const [opened, setOpened] = useState(false);
  const folded = byHand || (narrow && !opened);
  const setFolded = (to: boolean) => {
    setOpened(!to);
    if (!narrow || !to) setByHand(to);
  };
  // True until the list that opens now shows the menu of the spaces.
  const spaceMenu = useRef(false);
  // It also stays after a new start of the page, until the user opens Tutti.
  const [first, setFirst] = useKept<"" | "alone" | "beside the chats">("first-steps", "");
  const hasNoNetwork = networks?.networks.length === 0 && !networks.hasClosed;
  if (hasNoNetwork && loaded && !first) setFirst(loaded.chats.length === 0 ? "alone" : "beside the chats");
  // The user connected a network in the settings.
  if (first && !hasNoNetwork && place !== "chats") setFirst("");

  const nets = networks?.networks ?? [];
  const names = useMemo(
    () => Object.fromEntries((networks?.networks ?? []).map((n) => [n.id, n.label])),
    [networks],
  );
  const options = settings.settings ?? noSettings;
  const [looks, setLooks] = useState(false);
  const chats = loaded?.chats ?? [];
  useEffect(() => waitingDraftsAre((workflows?.waiting ?? []).map((r) => r.target.value ?? "")), [workflows]);
  const waiting = waitingRuns(workflows).length;
  const failedRuns = useNewFailures(workflows, place === "workflows");
  useEffect(() => workflowDraftsAre((workflows?.drafts ?? []).map((r) => r.target.value ?? "")), [workflows]);
  const news = activity?.dot ?? 0;
  const newCalls = useMissedNumber(activity?.unreadCalls ?? 0, place === "calls");
  const chat = chats.find((c) => c.target.case === selected?.case && c.target.value === selected?.value);
  // A locked chat leaves the list. Its screen must leave too. A team can have
  // a new representative ID after a merge, so it stays open.
  const hiddenPerson = selected?.case === "personId" && loaded && !chat;
  // The same after a lock that the hub did not hear of.
  const unlocked = settings.unlocked && isUnlocked();
  const locked = !unlocked && isHiddenChat(selected?.value ?? "");
  const open = hiddenPerson || locked ? undefined : selected;
  const [query, setQuery] = useState("");
  // The words that the search gives to the assistant.
  const [question, setQuestion] = useState("");
  // True when the open chat came from the search, so the way back goes there.
  const [fromSearch, setFromSearch] = useState(false);
  // A chat leaves the screen with its space.
  const space = useRef(loaded?.spaceId);
  useEffect(() => {
    if (space.current !== undefined && space.current !== loaded?.spaceId && !chat) setSelected(undefined);
    space.current = loaded?.spaceId;
  }, [loaded?.spaceId]);
  const go = (to: Place) => {
    setPlace(to);
    setTeamOf([]);
    setQuestion("");
    setThread(undefined);
    setEdit(undefined);
  };
  const openSearch = (text = "") => {
    setQuery(text);
    go("search");
  };
  const [number, setNumber] = useState("");
  // The contact of the form, or the contact that the user just saved.
  const [contact, setContact] = useState<Contact>();
  const newChat = (phone: string, saved?: Contact) => {
    setNumber(phone);
    setContact(saved);
    go("new");
  };
  // The page that the form of a contact goes back to.
  const [formFrom, setFormFrom] = useState<Place>("chats");
  const editContact = (contact?: Contact, text = "") => {
    setFormFrom(place === "new" ? "new" : "chats");
    setNumber(text);
    setContact(contact);
    go("contact");
  };
  const openChat = (target: Chat["target"], at: Focus = {}) => {
    setFocus({ ...at, n: focus.n + 1 });
    setSelected(target);
    setFirst("");
    setFromSearch(place === "search");
    go("chats");
  };
  const closeChat = () => {
    setSelected(undefined);
    if (fromSearch) go("search");
  };
  // The last chat of this device. A hidden chat leaves no trace here.
  const [lastChat, setLastChat] = useKept("last-chat", "");
  const key0 = chat && !chat.flags?.hidden ? chatKey(chat) : "";
  useEffect(() => {
    if (key0) setLastChat(key0);
  }, [key0]);
  const started = useRef(false);
  // The drafts of notifications that the user asked for before the chats came.
  const waits = useRef<string[]>([]);
  const lastTarget = chats.find((c) => chatKey(c) === lastChat)?.target;
  useEffect(() => {
    if (!loaded || started.current) return;
    started.current = true;
    const asked = props.target || targetOfWindow();
    for (const text of waits.current.splice(0)) openTarget(text);
    if (asked) openTarget(asked);
    else if (settings.settings?.openActivity) go("activity");
    else if (settings.settings?.openLastChat && lastTarget && !selected) setSelected(lastTarget);
  }, [loaded]);
  // Each new list also comes after the hub was away, so a press that waits gets
  // its next try here.
  useEffect(() => gestures.presses(), [loaded]);
  const { keySet, enterIsSend } = options;
  const actions = useMemo(
    () => actionList(networks?.networks ?? [], { keySet, enterIsSend, wide, computer: hasGlobalKeys() }),
    [networks, keySet, enterIsSend, wide],
  );
  useGlobalKeys(actions, options.shortcuts, () => setSheet("palette"));
  useShortcuts(actions, settings.settings?.shortcuts ?? {});
  const groups = useGroups(chats, sections, open && chat, options.keepOrder && looks);
  const visible = groups.filter((g) => g.id !== "archived").flatMap((g) => g.chats);
  const unread = countBadge(options.notifications, chats, activity?.items ?? [], waiting, failedRuns);
  useEffect(() => showCount(unread), [unread]);
  // The hub needs the time zone for the quiet hours.
  const zone = deviceZone();
  const otherZone = !options.ownTimeZone && options.timeZone !== zone;
  useEffect(() => {
    if (otherZone) void api.setTimeZone({ timeZone: zone }).catch(() => undefined);
  }, [otherZone, zone]);
  const step = (by: number) => {
    const at = visible.findIndex((c) => chat && chatKey(c) === chatKey(chat));
    const to = at < 0 ? (by > 0 ? 0 : visible.length - 1) : (at + by + visible.length) % visible.length;
    if (visible[to]) openChat(visible[to].target);
  };
  useActions([
    { id: "palette", run: () => setSheet("palette") },
    { id: "search-all", run: () => openSearch() },
    // The field of the chat list is not on the screen.
    ...(wide && !folded && place !== "settings" ? [] : [{ id: "search", run: () => openSearch() }]),
    { id: "next-chat", run: () => step(1) },
    { id: "previous-chat", run: () => step(-1) },
    { id: "new-chat", run: () => newChat("") },
    { id: "new-contact", run: () => editContact() },
    { id: "new-team", run: () => go("team") },
    { id: "chats", run: () => go("chats") },
    // An open chat has its own analysis and workflows, and it wins.
    { id: "analyze", run: () => go("analysis") },
    { id: "workflows", run: () => go("workflows") },
    { id: "settings", run: () => go("settings") },
    { id: "activity", run: () => go("activity") },
    { id: "calls", run: () => go("calls") },
    { id: "threads", run: () => go("threads") },
    { id: "starred", run: () => setSheet("starred") },
    { id: "assistant", run: () => go("assistant") },
    ...(wide ? [{ id: "fold", run: () => setFolded(!folded) }] : []),
    ...(settings.hasPassphrase ? [{ id: "unlock", run: unlocked ? lockNow : () => setSheet("unlock") }] : []),
    ...(options && !isStopped(options) ? [{ id: "stop-assistant", run: () => void stopAssistant() }] : []),
    { id: "next-unread", run: () => gestures.act(ChatAction.NEXT_UNREAD, chat) },
    ...(settings.hasPassphrase ? [{ id: "lock-app", run: lockApp }] : []),
  ]);
  const { run, error: problem } = useAction();
  const stopAssistant = () =>
    run(async () => {
      const before = options.assistant?.level ?? AssistantLevel.UNSPECIFIED;
      await changeSettings(withLevel(AssistantLevel.OFF));
      const back = () => changeSettings(withLevel(before));
      offerUndo({
        text: "The assistant is stopped",
        label: "Start the assistant again",
        run: back,
        always: true,
      });
    });
  const runWorkflow = (w: Workflow) =>
    run(async () => {
      offerUndo(undefined); // A problem needs the place of the last text.
      await api.runWorkflow({ workflowId: w.id });
      offerUndo({ text: `${w.name} runs now`, always: true });
    });
  const gestures = useChatGestures({
    chats: visible,
    selected: chat && chatKey(chat),
    onOpen: openChat,
    problem,
  });
  /** A click on a notification, or on one of its buttons. */
  const openTarget = (text: string) => {
    const { kind, value, space, button } = readTarget(text);
    if (kind === "activity") return go("activity");
    if (space !== undefined && space !== (spaces.open?.id ?? everything))
      return spaces.go(space, () => openTarget(text.replace(/\/[^/#]*(?=#|$)/, "")));
    // The hub does it, also when this page has no list or an old one.
    if (keepPress(text)) return gestures.presses();
    // A draft needs its chat. At the start of the app, the chats are not here yet.
    if (button !== undefined && !loaded) return void waits.current.push(text);
    const target = { case: kind as "personId" | "teamId", value };
    const chat = chats.find((c) => c.target.case === target.case && c.target.value === value);
    if (button === BannerButton.DRAFT) return gestures.act(ChatAction.DRAFT, chat);
    openChat(target);
    if (button === BannerButton.REPLY) runSoon("write");
  };
  const latest = useRef({ openTarget, options });
  latest.current = { openTarget, options };
  useEffect(
    () =>
      startNotifications(
        () => latest.current.options.notifications,
        (target) => latest.current.openTarget(target),
      ),
    [],
  );
  const onMessage = (m: FoundMessage) =>
    openChat(m.chat as Chat["target"], {
      messageId: m.message?.id,
      // The chat does not show each reply, but its thread does.
      threadId: m.message?.threadId || undefined,
    });
  const list = {
    chats,
    groups,
    sections,
    news,
    newLines: activity?.unread ?? 0,
    newCalls,
    newThreads: activity?.unreadThreads ?? 0,
    onSearch: openSearch,
    networks: nets,
    imports,
    place,
    waiting,
    selected: place === "chats" && chat ? chatKey(chat) : undefined,
    lock: unlocked ? ("open" as const) : settings.hasPassphrase ? ("closed" as const) : undefined,
    minutes: settings.settings?.autoLockMinutes ?? 5,
    onSelect: (c: Chat) => {
      gestures.opened(c);
      openChat(c.target);
    },
    onAction: gestures.act,
    onFiles: (c: Chat, files: File[]) => openChat(c.target, { files }),
    onTeam: (people: Chat[]) => {
      go("team");
      setTeamOf(people.map((c) => c.target.value ?? ""));
    },
    onPlace: (to: Place) => (to === "new" ? newChat("") : to === "contact" ? editContact() : go(to)),
    onNumber: (phone: string) => newChat(phone),
    onFold: wide ? () => setFolded(!folded) : undefined,
    onUnlock: () => setSheet("unlock"),
    onSpaces: () => {
      go("settings");
      setTab("spaces");
    },
    spaceMenu,
    onSpaceMenu: () => {
      spaceMenu.current = true;
      setFolded(false);
    },
    onPalette: () => setSheet("palette"),
    paletteKeys: actions
      .filter((a) => a.id === "palette")
      .map((a) => keysOf(a, options.shortcuts))
      .join(),
    onLook: setLooks,
  };
  const phoneCommands = [
    { label: "Command palette", icon: More, run: list.onPalette },
    { label: "Starred messages", icon: Star, run: () => setSheet("starred") },
  ];
  const common = {
    networks: nets,
    chat,
    focus,
    onChat: (target: Chat["target"]) => openChat(target),
    onBack: wide ? undefined : closeChat,
  };
  // A new key on lock and unlock removes the messages from the screen.
  const key = `${open?.case}/${open?.value}/${unlocked}/${focus.n}`;
  const shownTab = tab ?? (wide ? "everyday" : undefined);
  const firstNetwork = first && place === "chats" && !open;
  const alone = firstNetwork && first === "alone";
  // On a phone, a chat, a new team, and a page of the settings use the
  // complete screen. They have a back button in place of the navigation.
  const showsChat = place === "chats" && open !== undefined;
  const deep =
    showsChat ||
    place === "team" ||
    place === "new" ||
    place === "contact" ||
    place === "import" ||
    place === "search" ||
    place === "assistant" ||
    place === "threads" ||
    place === "calls" ||
    (place === "activity" && thread !== undefined) ||
    (place === "settings" && tab !== undefined);

  useShell(() => {
    if (thread) setThread(undefined);
    // A page inside a chat closes before the chat, as with the button on the screen.
    else if (goBack()) return true;
    else if (wide) return false;
    else if (place === "settings" && tab !== undefined) setTab(tab === "fonts" ? "look" : undefined);
    else if (place !== "chats") go("chats");
    else if (open) closeChat();
    else return false;
    return true;
  }, openTarget);

  const [shared, forgetShared] = useShared();
  useCameraRoll();
  useContactUpdates(!options.noContactUpdates);

  // A page such as the editor of a workflow needs the complete window.
  const [wholePages, countWhole] = useReducer((n: number, change: 1 | -1) => n + change, 0);
  const whole = wholePages > 0 || alone;

  const both = width >= 1180; // The thread is beside the list, and not in its place.
  const panel = thread && (
    <ThreadPanel
      key={thread}
      messageId={thread}
      networks={nets}
      onChat={openChat}
      onClose={() => setThread(undefined)}
    />
  );
  const beside = (content: ReactNode) =>
    panel && !both ? (
      panel
    ) : (
      <View style={{ flex: 1, flexDirection: "row" }}>
        <View style={{ flex: 1, minWidth: 0 }}>{content}</View>
        {panel && <View style={{ width: 440, borderLeftWidth: 1, borderColor: t.line }}>{panel}</View>}
      </View>
    );
  const backToChats = wide ? undefined : () => go("chats");

  const page = (
    <View style={{ flex: 1, minWidth: 0 }}>
      {place === "chats" && open?.case === "personId" && (
        <PersonChat key={key} personId={open.value} topics={topics?.topics ?? []} {...common} />
      )}
      {place === "chats" && open?.case === "teamId" && <TeamChat key={key} teamId={open.value} {...common} />}
      {firstNetwork && (
        <FirstSteps
          networks={nets}
          onDone={() => {
            setFirst("");
            // A phone shows the same in its chat list.
            if (wide && imports.length > 0) go("import");
          }}
        />
      )}
      {place === "import" && (
        <ImportPage imports={imports} bytes={bytes} settings={options} onBack={backToChats} />
      )}
      {place === "chats" && !open && !firstNetwork && (
        <Welcome title="Select a chat" text="Each chat holds one person, on all the networks." />
      )}
      {place === "new" && (
        <NewChatPage
          key={`${number}/${contact?.id}`}
          networks={nets}
          number={number}
          contactId={contact?.id}
          onContact={editContact}
          onImport={() => {
            go("settings");
            setTab("people");
          }}
          onBack={() => go("chats")}
          onOpen={(value, target) => openChat({ case: "personId", value }, { target })}
        />
      )}
      {place === "contact" && (
        <ContactPage
          key={contact?.id}
          contact={contact}
          text={number}
          onBack={() => (formFrom === "new" ? newChat(number, contact) : go(formFrom))}
          onSaved={(saved) => newChat("", saved)}
        />
      )}
      {place === "team" && (
        <NewTeamPage
          key={teamOf.join()}
          networks={nets}
          people={teamOf}
          onBack={() => go("chats")}
          onCreated={(value) => openChat({ case: "teamId", value })}
        />
      )}
      {place === "search" && (
        <SearchPage
          wide={wide}
          chats={chats}
          networks={nets}
          query={query}
          onQuery={setQuery}
          onChat={list.onSelect}
          onMessage={onMessage}
          onNumber={list.onNumber}
          onAssistant={(words) => {
            go("assistant");
            setQuestion(words);
          }}
          commands={wide ? undefined : phoneCommands}
          onClose={() => go("chats")}
        />
      )}
      {place === "assistant" && (
        <AssistantPage
          start={question}
          chats={chats}
          networks={nets}
          onBack={backToChats}
          onOpen={openChat}
          onSettings={() => {
            go("settings");
            setTab("assistant");
          }}
          onEdit={(id) => {
            go("workflows");
            setEdit(id);
          }}
        />
      )}
      {place === "threads" &&
        beside(<ThreadsPage networks={nets} onThread={setThread} onChat={openChat} onBack={backToChats} />)}
      {place === "calls" && (
        <CallsPage onOpen={(value) => openChat({ case: "personId", value })} onBack={backToChats} />
      )}
      {place === "activity" &&
        beside(
          <ActivityPage
            large={!wide}
            networks={nets}
            settings={options}
            thread={thread}
            onBack={backToChats}
            onAssistant={() => go("assistant")}
            onSettings={() => {
              go("settings");
              setTab("notifications");
            }}
            onOpen={(target, threadId) => (threadId ? setThread(threadId) : openChat(target))}
          />,
        )}
      {place === "workflows" && <WorkflowsPage key={edit} edit={edit} large={!wide} />}
      {place === "analysis" && (
        <AnalysisPage
          large={!wide}
          networks={nets}
          topics={topics?.topics ?? []}
          onOpen={openChat}
          onAnswer={(action, target, at) =>
            gestures.act(
              action,
              chats.find((c) => c.target.case === target.case && c.target.value === target.value),
              at,
            )
          }
        />
      )}
      {place === "settings" && shownTab && (
        <SettingsPage
          tab={shownTab}
          current={settings}
          actions={actions}
          networks={nets}
          chats={chats}
          onTab={setTab}
          network={network}
          onNetwork={setNetwork}
          onBack={wide ? undefined : () => setTab(undefined)}
        />
      )}
    </View>
  );
  const content = (
    <WholeWindowContext value={countWhole}>
      <ChatsContext value={chats}>{page}</ChatsContext>
    </WholeWindowContext>
  );
  const side =
    place === "settings" ? (
      <SettingsMenu settings={options} wide={wide} tab={shownTab} actions={actions} onTab={setTab} />
    ) : wide && folded ? null : (
      <ChatList {...list} wide={wide} error={error} />
    );
  const screen = (
    <View style={{ flex: 1 }}>
      {/* A chat has these bars below its own header. */}
      {!showsChat && <OfflineBar />}
      <CallBar networks={nets} />
      {!showsChat && <LiveBar />}
      {wide ? (
        <View style={{ flex: 1, flexDirection: "row" }}>
          {whole ? null : side ? (
            <View
              style={{
                width: options.listWidth || 344,
                borderRightWidth: 1,
                borderColor: t.line,
                backgroundColor: t.panel,
              }}
            >
              {side}
              <NavBar place={place} news={news} onPlace={go} />
            </View>
          ) : (
            <ChatRail {...list} />
          )}
          {content}
        </View>
      ) : (
        <>
          {deep || firstNetwork || ["workflows", "analysis", "activity"].includes(place) ? content : side}
          {!deep && !whole && <NavBar phone place={place} news={news} onPlace={go} />}
        </>
      )}
      {wide && folded && (
        <View style={{ position: "absolute", left: 12, bottom: 76, width: 320 }}>
          <SwitchBar />
        </View>
      )}
      {gestures.view}
      <BackSwipe />
      {shared && (
        <ShareSheet
          key={shared.id}
          shared={shared}
          chats={chats}
          networks={nets}
          onOpen={(target, files) => {
            openChat(target, { files, text: shared.text });
            forgetShared();
          }}
          onClose={forgetShared}
        />
      )}
      {sheet === "unlock" && <UnlockSheet minutes={list.minutes} onClose={() => setSheet(undefined)} />}
      {sheet === "starred" && (
        <StarredSheet
          onOpen={(m) => {
            setSheet(undefined);
            onMessage(m);
          }}
          onClose={() => setSheet(undefined)}
        />
      )}
      {sheet === "palette" && (
        <Palette
          chats={chats}
          networks={nets}
          actions={actions}
          workflows={(workflows?.workflows ?? []).filter((w) => !startsByAnyone(w))}
          onChat={(c, target) => openChat(c.target, { target })}
          onAction={gestures.act}
          onRun={(w) => void runWorkflow(w)}
          onClose={() => setSheet(undefined)}
        />
      )}
    </View>
  );
  return (
    <NetworkNames value={names}>
      <LiveShares onChat={openChat}>{screen}</LiveShares>
    </NetworkNames>
  );
}
