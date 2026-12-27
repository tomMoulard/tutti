import { StatusBar } from "expo-status-bar";
import { useEffect, useState } from "react";
import { Pressable, ScrollView, useColorScheme, useWindowDimensions, View } from "react-native";
import { api, setUnlockToken, startEvents, useAction, useLive } from "./api";
import { CallBar } from "./CallBar";
import { PersonChat, TeamChat } from "./ChatScreen";
import { ChangeKind, type Chat, type Network, TextSize, Theme } from "./gen/tutti/v1/tutti_pb";
import { NewTeamSheet } from "./NewTeam";
import { SettingsSheet } from "./Settings";
import { makeTheme, networkColor, ThemeContext, useTheme } from "./theme";
import { when } from "./time";
import { Button, ErrorText, Field, Row, T } from "./ui";

export function App() {
  const { data: settings, error } = useLive("settings", [ChangeKind.DIRECTORY], () => api.getSettings({}));
  const device = useColorScheme();
  const wanted = settings?.settings?.theme ?? Theme.UNSPECIFIED;
  const isDark = wanted === Theme.UNSPECIFIED ? device === "dark" : wanted === Theme.DARK;
  const theme = makeTheme(isDark, settings?.settings?.textSize ?? TextSize.UNSPECIFIED);
  const unlocked = settings?.unlocked ?? false;
  useEffect(startEvents, []);
  useAutoLock(unlocked, settings?.settings?.autoLockMinutes ?? 5);
  return (
    <ThemeContext value={theme}>
      <StatusBar style={isDark ? "light" : "dark"} />
      <View style={{ flex: 1, backgroundColor: theme.page }}>
        {error && !settings ? (
          <View style={{ padding: 24 }}>
            <T>Tutti cannot reach the hub. It tries again every second.</T>
          </View>
        ) : (
          settings && <Main settings={settings} />
        )}
      </View>
    </ThemeContext>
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

const chatKey = (c: Chat) => `${c.target.case}/${c.target.value}`;

function Main(props: { settings: Awaited<ReturnType<typeof api.getSettings>> }) {
  const { settings } = props;
  const wide = useWindowDimensions().width >= 820;
  const { data: networks } = useLive("networks", [], () => api.listNetworks({}));
  const { data: topics } = useLive("topics", [ChangeKind.DIRECTORY], () => api.listTopics({}));
  const { data: chats, error } = useLive("chats", [ChangeKind.CHAT, ChangeKind.DIRECTORY], () =>
    api.listChats({}),
  );
  const [selected, setSelected] = useState<Chat["target"]>();
  const [sheet, setSheet] = useState<"team" | "settings">();
  const nets = networks?.networks ?? [];
  const chat = chats?.chats.find(
    (c) => c.target.case === selected?.case && c.target.value === selected?.value,
  );
  // A locked chat leaves the list. Its screen must leave too. A team can have
  // a new representative ID after a merge, so it stays open.
  const hiddenPerson = selected?.case === "personId" && chats && !chat;
  const open = hiddenPerson ? undefined : selected;
  const common = {
    networks: nets,
    chat,
    enterIsSend: settings.settings?.enterIsSend ?? true,
    onBack: wide ? undefined : () => setSelected(undefined),
  };
  // A new key on lock and unlock removes the messages from the screen.
  const key = `${open?.case}/${open?.value}/${settings.unlocked}`;
  return (
    <View style={{ flex: 1 }}>
      <CallBar networks={nets} />
      <View style={{ flex: 1, flexDirection: "row" }}>
        {(wide || !open) && (
          <ChatList
            wide={wide}
            chats={chats?.chats ?? []}
            networks={nets}
            selected={chat && chatKey(chat)}
            unlocked={settings.unlocked}
            error={error}
            onSelect={(c) => setSelected(c.target)}
            onNewTeam={() => setSheet("team")}
            onSettings={() => setSheet("settings")}
          />
        )}
        {(wide || open) && (
          <View style={{ flex: 1 }}>
            {open?.case === "personId" && (
              <PersonChat key={key} personId={open.value} topics={topics?.topics ?? []} {...common} />
            )}
            {open?.case === "teamId" && <TeamChat key={key} teamId={open.value} {...common} />}
            {!open && (
              <View style={{ flex: 1, alignItems: "center", justifyContent: "center" }}>
                <T muted>Select a chat.</T>
              </View>
            )}
          </View>
        )}
      </View>
      {sheet === "team" && (
        <NewTeamSheet
          networks={nets}
          onClose={() => setSheet(undefined)}
          onCreated={(value) => {
            setSelected({ case: "teamId", value });
            setSheet(undefined);
          }}
        />
      )}
      {sheet === "settings" && <SettingsSheet current={settings} onClose={() => setSheet(undefined)} />}
    </View>
  );
}

function ChatList(props: {
  wide: boolean;
  chats: Chat[];
  networks: Network[];
  selected?: string;
  unlocked: boolean;
  error?: string;
  onSelect: (c: Chat) => void;
  onNewTeam: () => void;
  onSettings: () => void;
}) {
  const t = useTheme();
  const [search, setSearch] = useState("");
  const [archived, setArchived] = useState(false);
  const text = search.trim().toLowerCase();
  const hasArchive = props.chats.some((c) => c.flags?.archived);
  // A person without messages is not a chat yet, but a search finds them.
  const shown = props.chats.filter((c) =>
    text ? c.title.toLowerCase().includes(text) : c.lastAt && (c.flags?.archived ?? false) === archived,
  );
  return (
    <View
      style={{
        width: props.wide ? 340 : "100%",
        borderRightWidth: 1,
        borderColor: t.line,
        backgroundColor: t.sunken,
      }}
    >
      <View style={{ padding: 12, gap: 10 }}>
        <Row>
          <View style={{ flexGrow: 1 }}>
            <T bold size={20} heading>
              Tutti
            </T>
          </View>
          <Button label="New team" onPress={props.onNewTeam} />
          <Button label="Settings" onPress={props.onSettings} />
        </Row>
        {props.unlocked && <T size={13}>Hidden chats are visible.</T>}
        <Field
          label="Find a chat"
          hideLabel
          placeholder="Find a chat"
          value={search}
          onChangeText={setSearch}
        />
        {(hasArchive || archived) && !text && (
          <Button
            label={archived ? "Back to all chats" : "Archived chats"}
            selected={archived}
            onPress={() => setArchived(!archived)}
          />
        )}
        <ErrorText text={props.error} />
      </View>
      <ScrollView>
        <Suggestions networks={props.networks} />
        <View role="list" aria-label="Chats">
          {shown.map((c) => (
            <ChatRow
              key={chatKey(c)}
              chat={c}
              selected={props.selected === chatKey(c)}
              networks={props.networks}
              onPress={() => props.onSelect(c)}
            />
          ))}
        </View>
        {shown.length === 0 && (
          <View style={{ padding: 12 }}>
            <T muted>{text ? "No chat has this name." : "No chats here."}</T>
          </View>
        )}
      </ScrollView>
    </View>
  );
}

function ChatRow(props: { chat: Chat; selected: boolean; networks: Network[]; onPress: () => void }) {
  const t = useTheme();
  const { chat: c } = props;
  const labels = c.networks.map((n) => props.networks.find((x) => x.id === n)?.label ?? n);
  return (
    <View role="listitem">
      <Pressable
        role="button"
        aria-label={`${c.title}, ${labels.join(" and ")}`}
        onPress={props.onPress}
        style={({ pressed }) => ({
          flexDirection: "row",
          gap: 10,
          paddingHorizontal: 12,
          paddingVertical: 10,
          backgroundColor: props.selected ? t.surface : "transparent",
          opacity: pressed ? 0.7 : 1,
        })}
      >
        {/* One band for each network where this chat lives. */}
        <View style={{ width: 5, borderRadius: 3, overflow: "hidden" }}>
          {c.networks.map((n) => (
            <View key={n} style={{ flex: 1, backgroundColor: networkColor(t, n) }} />
          ))}
        </View>
        <View style={{ flex: 1 }}>
          <View style={{ flexDirection: "row", justifyContent: "space-between", gap: 8 }}>
            <T bold lines={1} style={{ flexShrink: 1 }}>
              {c.title}
            </T>
            <T size={12} muted>
              {c.flags?.pinned ? "Pinned · " : ""}
              {when(c.lastAt)}
            </T>
          </View>
          <T size={13} muted lines={1}>
            {c.lastBody || labels.join(", ")}
          </T>
        </View>
      </Pressable>
    </View>
  );
}

function Suggestions(props: { networks: Network[] }) {
  const t = useTheme();
  const { data } = useLive("suggestions", [ChangeKind.CHAT, ChangeKind.DIRECTORY], () =>
    api.listMergeSuggestions({}),
  );
  const { run, error, busy } = useAction();
  const s = data?.suggestions[0];
  if (!s?.keep || !s.merge) return null;
  const [keep, merge] = [s.keep, s.merge];
  const label = (p: typeof keep) =>
    p.identities.map((i) => props.networks.find((n) => n.id === i.network)?.label ?? i.network).join(", ");
  return (
    <View
      role="region"
      aria-label="Same person?"
      style={{
        margin: 12,
        marginTop: 0,
        padding: 12,
        gap: 8,
        borderRadius: 10,
        backgroundColor: t.surface,
        borderWidth: 1,
        borderColor: t.line,
      }}
    >
      <T bold size={14}>
        Same person?
      </T>
      <T size={14}>
        {keep.name} ({label(keep)}) and {merge.name} ({label(merge)}): {s.reason}
      </T>
      <Row>
        <Button
          label="Merge"
          disabled={busy}
          onPress={() => void run(() => api.mergePersons({ keepPersonId: keep.id, mergePersonId: merge.id }))}
        />
        <Button
          label="Not the same"
          disabled={busy}
          onPress={() =>
            void run(() => api.dismissMergeSuggestion({ personId: keep.id, otherPersonId: merge.id }))
          }
        />
      </Row>
      <ErrorText text={error} />
    </View>
  );
}
