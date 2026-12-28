import { create } from "@bufbuild/protobuf";
import { Geist_400Regular } from "@expo-google-fonts/geist/400Regular";
import { Geist_500Medium } from "@expo-google-fonts/geist/500Medium";
import { Geist_600SemiBold } from "@expo-google-fonts/geist/600SemiBold";
import { useFonts } from "expo-font";
import { StatusBar } from "expo-status-bar";
import { useEffect, useMemo, useState } from "react";
import { ScrollView, useColorScheme, useWindowDimensions, View } from "react-native";
import { Accounts } from "./Accounts";
import { AnalysisPage } from "./Analyze";
import { actionList, useActions, useShortcuts } from "./actions";
import { api, setUnlockToken, startEvents, useLive } from "./api";
import { CallBar } from "./CallBar";
import { ChatList, ChatRail, NavBar, type Place } from "./ChatList";
import { PersonChat, TeamChat } from "./ChatScreen";
import { ChangeKind, type Chat, RunStatus, SettingsSchema, TextSize, Theme } from "./gen/tutti/v1/tutti_pb";
import { lockNow, UnlockSheet } from "./Hidden";
import { NewTeamPage } from "./NewTeam";
import { Palette } from "./Palette";
import { chatKey, PrefsContext, useKept } from "./prefs";
import { SettingsMenu, SettingsPage, type Tab } from "./Settings";
import { fonts, installWebStyles, makeTheme, ThemeContext, useTheme } from "./theme";
import { Button, T } from "./ui";
import { WorkflowsPage } from "./Workflows";

const noSettings = create(SettingsSchema);

export function App() {
  const { data: settings, error } = useLive("settings", [ChangeKind.DIRECTORY], () => api.getSettings({}));
  const device = useColorScheme();
  const wanted = settings?.settings?.theme ?? Theme.UNSPECIFIED;
  const isDark = wanted === Theme.UNSPECIFIED ? device === "dark" : wanted === Theme.DARK;
  const theme = makeTheme(isDark, settings?.settings?.textSize ?? TextSize.UNSPECIFIED);
  const unlocked = settings?.unlocked ?? false;
  const [fontsReady, fontError] = useFonts({
    [fonts.regular]: Geist_400Regular,
    [fonts.medium]: Geist_500Medium,
    [fonts.semibold]: Geist_600SemiBold,
  });
  useEffect(startEvents, []);
  useEffect(() => installWebStyles(theme));
  useAutoLock(unlocked, settings?.settings?.autoLockMinutes ?? 5);
  return (
    <ThemeContext value={theme}>
      <PrefsContext value={settings?.settings ?? noSettings}>
        <StatusBar style={isDark ? "light" : "dark"} />
        <View style={{ flex: 1, backgroundColor: theme.surface }}>
          {error && !settings ? (
            <Welcome title="Tutti cannot reach the hub" text="It tries again every second." />
          ) : (
            settings && (fontsReady || fontError) && <Main settings={settings} />
          )}
        </View>
      </PrefsContext>
    </ThemeContext>
  );
}

function Welcome(props: { title: string; text: string }) {
  return (
    <View style={{ flex: 1, alignItems: "center", justifyContent: "center", gap: 6, padding: 24 }}>
      <T bold size={20}>
        {props.title}
      </T>
      <T muted style={{ textAlign: "center" }}>
        {props.text}
      </T>
    </View>
  );
}

/** The first screen, before a network is connected. */
function FirstNetwork(props: { connected: boolean; onDone: () => void }) {
  const phone = useWindowDimensions().width < 600;
  return (
    <ScrollView
      style={{ flex: 1 }}
      contentContainerStyle={{ flexGrow: 1, justifyContent: "center", padding: phone ? 20 : 28 }}
    >
      <View style={{ width: "100%", maxWidth: 560, alignSelf: "center", gap: 24 }}>
        <View style={{ gap: 8 }}>
          <T bold size={30} heading>
            {props.connected ? "Your network is connected" : "Connect your first network"}
          </T>
          <T muted>
            {props.connected
              ? "Tutti reads your messages now. You can connect more networks at any time in the settings."
              : "Tutti puts each person in one chat, on all the networks that you connect."}
          </T>
        </View>
        {props.connected && <Button kind="solid" label="Open your chats" onPress={props.onDone} />}
        <Accounts bare />
      </View>
    </ScrollView>
  );
}

/** Locks the hidden chats after a time without a touch or a key. */
function useAutoLock(unlocked: boolean, minutes: number) {
  useEffect(() => {
    if (!unlocked || typeof document === "undefined") return;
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

function Main(props: { settings: Awaited<ReturnType<typeof api.getSettings>> }) {
  const { settings } = props;
  const t = useTheme();
  const wide = useWindowDimensions().width >= 820;
  const { data: networks } = useLive("networks", [ChangeKind.ACCOUNT], () => api.listNetworks({}));
  const { data: topics } = useLive("topics", [ChangeKind.DIRECTORY], () => api.listTopics({}));
  const { data: loaded, error } = useLive("chats", [ChangeKind.CHAT, ChangeKind.DIRECTORY], () =>
    api.listChats({}),
  );
  const { data: workflows } = useLive("workflows", [ChangeKind.WORKFLOW, ChangeKind.DIRECTORY], () =>
    api.listWorkflows({}),
  );
  const [selected, setSelected] = useState<Chat["target"]>();
  const [place, setPlace] = useState<Place>("chats");
  // Undefined on a phone means the list of the settings.
  const [tab, setTab] = useState<Tab>();
  const [sheet, setSheet] = useState<"palette" | "unlock">();
  const [folded, setFolded] = useKept("folded", false);
  const [first, setFirst] = useState(false);
  if (networks?.networks.length === 0 && !first) setFirst(true);

  const nets = networks?.networks ?? [];
  const chats = loaded?.chats ?? [];
  const waiting = (workflows?.workflows ?? [])
    .flatMap((w) => w.recentRuns)
    .filter((r) => r.status === RunStatus.WAITING).length;
  const chat = chats.find((c) => c.target.case === selected?.case && c.target.value === selected?.value);
  // A locked chat leaves the list. Its screen must leave too. A team can have
  // a new representative ID after a merge, so it stays open.
  const hiddenPerson = selected?.case === "personId" && loaded && !chat;
  const open = hiddenPerson ? undefined : selected;
  const go = (to: Place) => {
    setPlace(to);
    setTab(undefined);
  };
  const openChat = (target: Chat["target"]) => {
    setSelected(target);
    setFirst(false);
    go("chats");
  };
  const actions = useMemo(() => actionList(networks?.networks ?? []), [networks]);
  useShortcuts(actions, settings.settings?.shortcuts ?? {});
  const visible = chats.filter((c) => c.lastAt && !c.flags?.archived);
  const step = (by: number) => {
    const at = visible.findIndex((c) => chat && chatKey(c) === chatKey(chat));
    const to = at < 0 ? (by > 0 ? 0 : visible.length - 1) : (at + by + visible.length) % visible.length;
    if (visible[to]) openChat(visible[to].target);
  };
  useActions([
    { id: "palette", run: () => setSheet("palette") },
    { id: "next-chat", run: () => step(1) },
    { id: "previous-chat", run: () => step(-1) },
    { id: "new-team", run: () => go("team") },
    { id: "chats", run: () => go("chats") },
    // An open chat has its own analysis and workflows, and it wins.
    { id: "analyze", run: () => go("analysis") },
    { id: "workflows", run: () => go("workflows") },
    { id: "settings", run: () => go("settings") },
    ...(wide ? [{ id: "fold", run: () => setFolded(!folded) }] : []),
    ...(settings.unlocked
      ? [{ id: "lock", run: lockNow }]
      : settings.hasPassphrase
        ? [{ id: "unlock", run: () => setSheet("unlock") }]
        : []),
  ]);
  const list = {
    chats,
    networks: nets,
    place,
    waiting,
    selected: place === "chats" && chat ? chatKey(chat) : undefined,
    lock: settings.unlocked ? ("open" as const) : settings.hasPassphrase ? ("closed" as const) : undefined,
    minutes: settings.settings?.autoLockMinutes ?? 5,
    onSelect: (c: Chat) => openChat(c.target),
    onPlace: go,
    onFold: wide ? () => setFolded(!folded) : undefined,
    onUnlock: () => setSheet("unlock"),
    onPalette: () => setSheet("palette"),
  };
  const common = {
    networks: nets,
    chat,
    onBack: wide ? undefined : () => setSelected(undefined),
  };
  // A new key on lock and unlock removes the messages from the screen.
  const key = `${open?.case}/${open?.value}/${settings.unlocked}`;
  const shownTab = tab ?? (wide ? "look" : undefined);
  const firstNetwork = first && place === "chats" && !open;
  // On a phone, a chat, a new team, and a page of the settings use the
  // complete screen. They have a back button in place of the navigation.
  const deep =
    (place === "chats" && open !== undefined) ||
    place === "team" ||
    (place === "settings" && tab !== undefined);

  const page = (
    <View style={{ flex: 1, minWidth: 0 }}>
      {place === "chats" && open?.case === "personId" && (
        <PersonChat key={key} personId={open.value} topics={topics?.topics ?? []} {...common} />
      )}
      {place === "chats" && open?.case === "teamId" && <TeamChat key={key} teamId={open.value} {...common} />}
      {firstNetwork && <FirstNetwork connected={nets.length > 0} onDone={() => setFirst(false)} />}
      {place === "chats" && !open && !firstNetwork && (
        <Welcome title="Select a chat" text="Each chat holds one person, on all the networks." />
      )}
      {place === "team" && (
        <NewTeamPage
          networks={nets}
          onBack={() => go("chats")}
          onCreated={(value) => openChat({ case: "teamId", value })}
        />
      )}
      {place === "workflows" && <WorkflowsPage large={!wide} />}
      {place === "analysis" && <AnalysisPage large={!wide} networks={nets} />}
      {place === "settings" && shownTab && (
        <SettingsPage
          tab={shownTab}
          current={settings}
          actions={actions}
          onBack={wide ? undefined : () => setTab(undefined)}
        />
      )}
    </View>
  );
  const side =
    place === "settings" ? (
      <SettingsMenu wide={wide} tab={shownTab} onTab={setTab} />
    ) : wide && folded ? null : (
      <ChatList {...list} wide={wide} error={error} />
    );
  return (
    <View style={{ flex: 1 }}>
      <CallBar networks={nets} />
      {wide ? (
        <View style={{ flex: 1, flexDirection: "row" }}>
          {side ? (
            <View style={{ width: 344, borderRightWidth: 1, borderColor: t.line, backgroundColor: t.panel }}>
              {side}
              <NavBar place={place} waiting={waiting} onPlace={go} />
            </View>
          ) : (
            <ChatRail {...list} />
          )}
          {page}
        </View>
      ) : (
        <>
          {deep || firstNetwork || place === "workflows" || place === "analysis" ? page : side}
          {!deep && <NavBar place={place} waiting={waiting} onPlace={go} />}
        </>
      )}
      {sheet === "unlock" && <UnlockSheet minutes={list.minutes} onClose={() => setSheet(undefined)} />}
      {sheet === "palette" && (
        <Palette
          chats={chats}
          networks={nets}
          actions={actions}
          onChat={(c) => openChat(c.target)}
          onClose={() => setSheet(undefined)}
        />
      )}
    </View>
  );
}
