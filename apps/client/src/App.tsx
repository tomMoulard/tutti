import { create } from "@bufbuild/protobuf";
import { InstrumentSans_400Regular } from "@expo-google-fonts/instrument-sans/400Regular";
import { InstrumentSans_500Medium } from "@expo-google-fonts/instrument-sans/500Medium";
import { InstrumentSans_600SemiBold } from "@expo-google-fonts/instrument-sans/600SemiBold";
import { InstrumentSans_700Bold } from "@expo-google-fonts/instrument-sans/700Bold";
import { useFonts } from "expo-font";
import { StatusBar } from "expo-status-bar";
import { type ComponentRef, useEffect, useMemo, useRef, useState } from "react";
import {
  Pressable,
  ScrollView,
  type TextInput,
  useColorScheme,
  useWindowDimensions,
  View,
} from "react-native";
import { actionList, useActions, useShortcuts } from "./actions";
import { api, setUnlockToken, startEvents, useAction, useLive } from "./api";
import { CallBar } from "./CallBar";
import { PersonChat, TeamChat } from "./ChatScreen";
import {
  ChangeKind,
  type Chat,
  ChatAction,
  type Network,
  SettingsSchema,
  TextSize,
  Theme,
} from "./gen/tutti/v1/tutti_pb";
import { Archive, Back, Hide, NewGroup, Pin, Quick, Search, Settings as SettingsIcon } from "./icons";
import { NewTeamSheet } from "./NewTeam";
import { Palette } from "./Palette";
import { flagOf, PrefsContext, toggleFlag, usePrefs } from "./prefs";
import { SettingsSheet } from "./Settings";
import { justSwiped, Swipe, type SwipeSide } from "./Swipe";
import { fonts, installWebStyles, makeTheme, ThemeContext, useTheme } from "./theme";
import { whenShort } from "./time";
import { Avatar, Button, ErrorText, Field, Glyph, IconButton, ListRow, Mark, Row, T } from "./ui";

const noSettings = create(SettingsSchema);

export function App() {
  const { data: settings, error } = useLive("settings", [ChangeKind.DIRECTORY], () => api.getSettings({}));
  const device = useColorScheme();
  const wanted = settings?.settings?.theme ?? Theme.UNSPECIFIED;
  const isDark = wanted === Theme.UNSPECIFIED ? device === "dark" : wanted === Theme.DARK;
  const theme = makeTheme(isDark, settings?.settings?.textSize ?? TextSize.UNSPECIFIED);
  const unlocked = settings?.unlocked ?? false;
  const [fontsReady, fontError] = useFonts({
    [fonts.regular]: InstrumentSans_400Regular,
    [fonts.medium]: InstrumentSans_500Medium,
    [fonts.semibold]: InstrumentSans_600SemiBold,
    [fonts.bold]: InstrumentSans_700Bold,
  });
  useEffect(startEvents, []);
  useEffect(() => installWebStyles(theme));
  useAutoLock(unlocked, settings?.settings?.autoLockMinutes ?? 5);
  return (
    <ThemeContext value={theme}>
      <PrefsContext value={settings?.settings ?? noSettings}>
        <StatusBar style={isDark ? "light" : "dark"} />
        <View style={{ flex: 1, backgroundColor: theme.canvas }}>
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
      <View style={{ paddingBottom: 14 }}>
        <Mark size={72} />
      </View>
      <T weight="bold" size={20}>
        {props.title}
      </T>
      <T muted style={{ textAlign: "center" }}>
        {props.text}
      </T>
    </View>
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
  const [sheet, setSheet] = useState<"team" | "settings" | "palette">();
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
    onBack: wide ? undefined : () => setSelected(undefined),
  };
  const actions = useMemo(() => actionList(networks?.networks ?? []), [networks]);
  useShortcuts(actions, settings.settings?.shortcuts ?? {});
  const visible = (chats?.chats ?? []).filter((c) => c.lastAt && !c.flags?.archived);
  const step = (by: number) => {
    const at = visible.findIndex((c) => chat && chatKey(c) === chatKey(chat));
    const to = at < 0 ? (by > 0 ? 0 : visible.length - 1) : (at + by + visible.length) % visible.length;
    if (visible[to]) setSelected(visible[to].target);
  };
  useActions([
    { id: "palette", run: () => setSheet("palette") },
    { id: "next-chat", run: () => step(1) },
    { id: "previous-chat", run: () => step(-1) },
    { id: "new-team", run: () => setSheet("team") },
    { id: "settings", run: () => setSheet("settings") },
    ...(settings.unlocked
      ? [
          {
            id: "lock",
            run: () =>
              void api.lock({}).then(
                () => setUnlockToken(""),
                () => setUnlockToken(""),
              ),
          },
        ]
      : []),
  ]);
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
            onPalette={() => setSheet("palette")}
          />
        )}
        {(wide || open) && (
          <View style={{ flex: 1 }}>
            {open?.case === "personId" && (
              <PersonChat key={key} personId={open.value} topics={topics?.topics ?? []} {...common} />
            )}
            {open?.case === "teamId" && <TeamChat key={key} teamId={open.value} {...common} />}
            {!open && (
              <Welcome
                title="Select a chat"
                text="Each ring shows the networks that you share with a person."
              />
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
      {sheet === "settings" && (
        <SettingsSheet current={settings} actions={actions} onClose={() => setSheet(undefined)} />
      )}
      {sheet === "palette" && (
        <Palette
          chats={chats?.chats ?? []}
          networks={nets}
          actions={actions}
          onChat={(c) => setSelected(c.target)}
          onClose={() => setSheet(undefined)}
        />
      )}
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
  onPalette: () => void;
}) {
  const t = useTheme();
  const [search, setSearch] = useState("");
  const [archived, setArchived] = useState(false);
  const field = useRef<ComponentRef<typeof TextInput>>(null);
  const { run, error } = useAction();
  useActions([{ id: "search", run: () => field.current?.focus() }]);
  const text = search.trim().toLowerCase();
  const hasArchive = props.chats.some((c) => c.flags?.archived);
  // A person without messages is not a chat yet, but a search finds them.
  const shown = props.chats.filter((c) =>
    text ? c.title.toLowerCase().includes(text) : c.lastAt && (c.flags?.archived ?? false) === archived,
  );
  return (
    <View
      style={{
        width: props.wide ? 348 : "100%",
        borderRightWidth: props.wide ? 1 : 0,
        borderColor: t.line,
        backgroundColor: t.surface,
      }}
    >
      <View style={{ paddingHorizontal: 16, paddingTop: 14, paddingBottom: 10, gap: 12 }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: 10 }}>
          <Mark size={24} />
          <View style={{ flex: 1 }}>
            <T weight="bold" size={22} heading>
              Tutti
            </T>
          </View>
          <IconButton label="Quick access" icon={Quick} onPress={props.onPalette} />
          <IconButton label="New team" icon={NewGroup} onPress={props.onNewTeam} />
          <IconButton label="Settings" icon={SettingsIcon} onPress={props.onSettings} />
        </View>
        <Field
          ref={field}
          label="Find a chat"
          hideLabel
          icon={Search}
          placeholder="Find a chat"
          value={search}
          onChangeText={setSearch}
        />
        {props.unlocked && (
          <T size={13} muted>
            Hidden chats are visible.
          </T>
        )}
        <ErrorText text={props.error ?? error} />
      </View>
      <ScrollView contentContainerStyle={{ paddingHorizontal: 8, paddingBottom: 16 }}>
        <Suggestions />
        {(hasArchive || archived) && !text && (
          <ListRow
            icon={archived ? Back : Archive}
            title={archived ? "Back to all chats" : "Archived chats"}
            onPress={() => setArchived(!archived)}
          />
        )}
        <View role="list" aria-label="Chats">
          {shown.map((c) => (
            <ChatRow
              key={chatKey(c)}
              chat={c}
              selected={props.selected === chatKey(c)}
              networks={props.networks}
              onPress={() => props.onSelect(c)}
              onFlag={(flag) => void run(() => toggleFlag(c, flag))}
            />
          ))}
        </View>
        {shown.length === 0 && (
          <View style={{ padding: 24, alignItems: "center" }}>
            <T muted>{text ? "No chat has this name." : "No chats here."}</T>
          </View>
        )}
      </ScrollView>
    </View>
  );
}

const swipes = {
  [ChatAction.PIN]: { on: "Unpin", off: "Pin", icon: Pin },
  [ChatAction.ARCHIVE]: { on: "Unarchive", off: "Archive", icon: Archive },
  [ChatAction.HIDE]: { on: "Show", off: "Hide", icon: Hide },
} as const;

function ChatRow(props: {
  chat: Chat;
  selected: boolean;
  networks: Network[];
  onPress: () => void;
  onFlag: (flag: "pinned" | "archived" | "hidden") => void;
}) {
  const t = useTheme();
  const { chat: c } = props;
  const labels = c.networks.map((n) => props.networks.find((x) => x.id === n)?.label ?? n);
  const { compact, hidePreviews, swipeRight, swipeLeft } = usePrefs();
  const preview = hidePreviews ? "" : c.lastBody;
  const side = (action: ChatAction): SwipeSide | undefined => {
    const flag = flagOf[action];
    const look = swipes[action as keyof typeof swipes];
    if (!flag || !look) return undefined;
    return { label: c.flags?.[flag] ? look.on : look.off, icon: look.icon, run: () => props.onFlag(flag) };
  };
  return (
    <View role="listitem">
      <Swipe right={side(swipeRight)} left={side(swipeLeft)}>
        <Pressable
          role="button"
          aria-label={`${c.title}, ${labels.join(" and ")}`}
          onPress={() => !justSwiped() && props.onPress()}
          style={({ pressed, hovered }: { pressed: boolean; hovered?: boolean }) => ({
            flexDirection: "row",
            alignItems: "center",
            gap: 12,
            paddingHorizontal: 8,
            paddingVertical: compact ? 4 : 9,
            borderRadius: 14,
            backgroundColor: props.selected ? t.raised : hovered ? t.hover : t.surface,
            opacity: pressed ? 0.7 : 1,
          })}
        >
          <Avatar
            name={c.title}
            networks={c.networks}
            group={c.target.case === "teamId"}
            size={compact ? 32 : 46}
          />
          <View style={{ flex: 1, minWidth: 0, gap: 1 }}>
            <View style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
              <View style={{ flex: 1, minWidth: 0 }}>
                <T bold lines={1}>
                  {c.title}
                </T>
              </View>
              {c.flags?.pinned && <Pin size={12} color={t.muted} strokeWidth={2.25} />}
              <T size={12} muted>
                {whenShort(c.lastAt)}
              </T>
            </View>
            <View style={{ flexDirection: "row", alignItems: "center", gap: 5 }}>
              {preview !== "" && <Glyph network={c.lastNetwork} size={13} />}
              <T size={compact ? 13 : 14} muted lines={1} style={{ flex: 1 }}>
                {preview || labels.join(", ")}
              </T>
            </View>
          </View>
        </Pressable>
      </Swipe>
    </View>
  );
}

function Suggestions() {
  const t = useTheme();
  const { data } = useLive("suggestions", [ChangeKind.CHAT, ChangeKind.DIRECTORY], () =>
    api.listMergeSuggestions({}),
  );
  const { run, error, busy } = useAction();
  const s = data?.suggestions[0];
  if (!s?.keep || !s.merge) return null;
  const [keep, merge] = [s.keep, s.merge];
  const networks = (p: typeof keep) => [...new Set(p.identities.map((i) => i.network))];
  return (
    <View
      role="region"
      aria-label="Same person?"
      style={{ margin: 8, marginTop: 2, padding: 14, gap: 12, borderRadius: 18, backgroundColor: t.canvas }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: 12 }}>
        <View style={{ flexDirection: "row" }}>
          <Avatar name={keep.name} networks={networks(keep)} size={38} />
          <View style={{ marginLeft: -10, borderRadius: 19, backgroundColor: t.canvas }}>
            <Avatar name={merge.name} networks={networks(merge)} size={38} />
          </View>
        </View>
        <View style={{ flex: 1, minWidth: 0 }}>
          <T bold size={14}>
            Same person?
          </T>
          <T size={13} muted>
            {keep.name === merge.name ? keep.name : `${keep.name} and ${merge.name}`}, {s.reason}
          </T>
        </View>
      </View>
      <Row>
        <Button
          small
          kind="solid"
          label="Merge"
          disabled={busy}
          onPress={() => void run(() => api.mergePersons({ keepPersonId: keep.id, mergePersonId: merge.id }))}
        />
        <Button
          small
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
