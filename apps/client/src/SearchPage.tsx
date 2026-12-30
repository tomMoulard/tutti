import { create } from "@bufbuild/protobuf";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { type ComponentRef, type ReactNode, useContext, useEffect, useRef, useState } from "react";
import { ScrollView, View } from "react-native";
import { Album } from "./Album";
import { useActions } from "./actions";
import { isUnlocked, useLive } from "./api";
import { useBack } from "./back";
import { ChatAvatar, named } from "./ChatList";
import { AlbumContext, isSound, sizeText } from "./files";
import {
  ChangeKind,
  type Chat,
  type FoundFile,
  type FoundMessage,
  type Message,
  type Network,
  type SearchMessagesResponse,
  SearchMessagesResponseSchema,
} from "./gen/tutti/v1/tutti_pb";
import { Back, Close, File, More, Plus, Search } from "./icons";
import { Button, Chip, ErrorText, Field, IconButton, Net, T, Tap } from "./kit";
import { mono } from "./markdown";
import { hasWords, Marked, nearMatch, wordsOf } from "./match";
import { isNumber } from "./NewChat";
import { placeWords } from "./place";
import { chatKey, usePrefs } from "./prefs";
import { everything, useSpaces } from "./Spaces";
import { sizes, useTheme } from "./theme";
import { whenShort } from "./time";

type Tab = "all" | "people" | "messages" | "files";

const help = [
  ["from:ines", "What Inès wrote"],
  ["network:slack", "Only Slack"],
  ["has:file", "With a file"],
  ["since:monday", "From a day on"],
] as const;

const step = 50;
/** The hub gives no more messages and files than this. */
const most = 1000;
/** How many rows of each kind the tab "All" shows. */
const few = { people: 5, messages: 10, files: 10 };

/** Finds people, messages, and files in all the chats. */
export function SearchPage(props: {
  wide: boolean;
  chats: Chat[];
  networks: Network[];
  query: string;
  onQuery: (query: string) => void;
  onChat: (chat: Chat) => void;
  onMessage: (m: FoundMessage) => void;
  onNumber: (phone: string) => void;
  /** Opens the assistant with the words in its field. Nothing leaves. */
  onAssistant: (words: string) => void;
  onPalette: () => void;
  onClose: () => void;
}) {
  const t = useTheme();
  const { wide } = props;
  const { findHidden } = usePrefs();
  const query = props.query.trim();
  const field = useRef<ComponentRef<typeof Field>>(null);
  const [tab, setTab] = useState<Tab>("all");
  const [limit, setLimit] = useState(step);
  useBack(wide ? undefined : props.onClose);
  useActions([{ id: "search", run: () => field.current?.focus() }]);
  const { open, spaces, go } = useSpaces();
  // A search is in the open space, until the user asks for all of them.
  const [everywhere, setEverywhere] = useState(false);
  const widen = spaces.length === 2 ? "Search both spaces" : "Search all the spaces";
  const { found, asked, error } = useFound(query, limit, everywhere);
  const elsewhere = useOtherChats(everywhere, props.chats);
  const words = wordsOf(query);
  // A filter is about messages, so it finds no people.
  const plain = !found || found.words.length === wordsOf(asked).length;
  const people =
    query && plain
      ? [...props.chats, ...elsewhere].filter(
          (c) => hasWords(named(c), words) && (findHidden || !c.flags?.hidden),
        )
      : [];
  const messages = found?.messages ?? [];
  const files = found?.files ?? [];
  const totals = {
    people: people.length,
    messages: found?.messagesTotal ?? 0,
    files: found?.filesTotal ?? 0,
  };
  const all = totals.people + totals.messages + totals.files;
  const openChat = (c: Chat) => {
    if (elsewhere.includes(c)) go(c.spaceId, () => props.onChat(c));
    else props.onChat(c);
  };
  const accountOf = (m: FoundMessage) => m.message?.accountId ?? "";
  const isHere = (m: FoundMessage) => !everywhere || !open || open.accountIds.includes(accountOf(m));
  const openMessage = (m: FoundMessage) => {
    if (isHere(m)) return props.onMessage(m);
    const space = spaces.find((s) => s.accountIds.includes(accountOf(m)));
    go(space?.id ?? everything, () => props.onMessage(m));
  };
  // The hub gives no file of a closed space, so the viewer cannot show it.
  const filesHere = files.filter((f) => f.found && isHere(f.found));
  const byNumber = isNumber(query) && props.networks.some((n) => n.canFindNumbers);
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  const change = (to: string) => {
    setLimit(step);
    props.onQuery(to);
  };
  const clear = () => {
    change("");
    setTab("all");
    field.current?.focus();
  };
  const cut = <R,>(kind: keyof typeof few, rows: R[]) => (tab === "all" ? rows.slice(0, few[kind]) : rows);
  /** One kind of result. Undefined when the tab hides it. */
  const group = (kind: keyof typeof few, title: string, rows: ReactNode[]) =>
    rows.length > 0 &&
    (tab === "all" || tab === kind) && (
      <View style={{ gap: 2 }}>
        <T size={13} weight="medium" muted heading style={{ paddingHorizontal: 14, paddingBottom: 4 }}>
          {title}
        </T>
        <View role="list" aria-label={title} style={{ gap: 2 }}>
          {rows}
        </View>
        {totals[kind] > rows.length && (
          <View style={{ alignItems: "flex-start" }}>
            {tab === "all" ? (
              <Button
                kind="quiet"
                label={`Show all ${totals[kind]}`}
                hint={`Show all ${totals[kind]} ${kind}`}
                onPress={() => setTab(kind)}
              />
            ) : limit < most ? (
              <Button
                kind="quiet"
                label="Show more"
                onPress={() => setLimit(Math.min(limit + 4 * step, most))}
              />
            ) : (
              <T size={14} muted style={{ paddingVertical: 8, paddingHorizontal: 14 }}>
                {`These are the ${most} newest results. Add a word or a filter to find an older one.`}
              </T>
            )}
          </View>
        )}
      </View>
    );
  const tabs = [
    { id: "all", label: "All", count: all },
    { id: "people", label: "People", count: totals.people },
    { id: "messages", label: "Messages", count: totals.messages },
    { id: "files", label: "Files", count: totals.files },
  ] as const;
  const none = query !== "" && found && asked === query && all === 0 && !byNumber;
  return (
    <View style={{ flex: 1, backgroundColor: t.surface }}>
      <View
        style={{
          borderBottomWidth: 1,
          borderColor: t.line,
          paddingTop: wide ? 20 : 10,
          paddingBottom: wide ? 12 : 10,
          paddingLeft: wide ? 28 : 4,
          paddingRight: wide ? 28 : 16,
        }}
      >
        <View style={{ width: "100%", maxWidth: 760, alignSelf: "center", gap: wide ? 12 : 10 }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: wide ? 8 : 2 }}>
            {!wide && <IconButton label="Back" icon={Back} onPress={props.onClose} />}
            <Field
              ref={field}
              large
              label="Search everything"
              hideLabel
              icon={Search}
              placeholder="Search everything"
              // On a phone, the keyboard hides the results when the user comes back to them.
              autoFocus={wide || query === ""}
              maxLength={200}
              value={props.query}
              onChangeText={change}
              onKeyPress={(e) => e.nativeEvent.key === "Escape" && props.onClose()}
              right={
                props.query !== "" && <IconButton label="Clear" icon={Close} size={40} onPress={clear} />
              }
            />
            {wide && <IconButton label="Close the search" icon={Close} size={48} onPress={props.onClose} />}
          </View>
          <ScrollView
            horizontal
            showsHorizontalScrollIndicator={false}
            style={{ flexGrow: 0, marginLeft: wide ? 0 : 12 }}
          >
            <View role="group" aria-label="What to show" style={{ flexDirection: "row", gap: 6 }}>
              {tabs.map((x) => (
                <Chip
                  key={x.id}
                  label={`${x.label} ${x.count}`}
                  selected={tab === x.id}
                  onPress={() => setTab(x.id)}
                />
              ))}
            </View>
          </ScrollView>
        </View>
      </View>
      <ScrollView
        style={{ flex: 1 }}
        keyboardShouldPersistTaps="handled"
        contentContainerStyle={{ paddingVertical: wide ? 24 : 16, paddingHorizontal: wide ? 28 : 4 }}
      >
        <View style={{ width: "100%", maxWidth: 760, alignSelf: "center", gap: wide ? 22 : 20 }}>
          <ErrorText text={error} />
          {query === "" && (
            <View style={{ gap: 4 }}>
              <T size={13} weight="medium" muted style={{ paddingHorizontal: 14, paddingBottom: 6 }}>
                You can also write
              </T>
              {help.map(([filter, text]) => (
                <View
                  key={filter}
                  style={{ flexDirection: "row", gap: 12, paddingVertical: 6, paddingHorizontal: 14 }}
                >
                  <T size={14} style={{ width: 128, fontFamily: mono }}>
                    {filter}
                  </T>
                  <T size={14} muted style={{ flex: 1 }}>
                    {text}
                  </T>
                </View>
              ))}
              {/* On a computer, it is in the field of the chat list. */}
              {!wide && (
                <Result
                  label="Quick access"
                  left={<More color={t.ink} />}
                  title={<T weight="medium">Quick access</T>}
                  text="Find a person or an action"
                  onPress={props.onPalette}
                />
              )}
            </View>
          )}
          {byNumber && (
            <Result
              label={`Write to ${query}`}
              left={<Plus color={t.ink} />}
              title={<T weight="medium">{`Write to ${query}`}</T>}
              onPress={() => props.onNumber(query)}
            />
          )}
          {group(
            "people",
            "People",
            cut("people", people).map((c) => (
              <View key={chatKey(c)} role="listitem">
                <Result
                  label={c.title}
                  left={<ChatAvatar chat={c} size={40} selected={false} />}
                  title={<Marked text={c.title} words={words} />}
                  text={aboutChat(c, label)}
                  onPress={() => openChat(c)}
                />
              </View>
            )),
          )}
          {group(
            "messages",
            "Messages",
            cut("messages", messages).map((m) => (
              <MessageRow
                key={m.message?.id}
                found={m}
                words={found?.words ?? []}
                onPress={() => openMessage(m)}
              />
            )),
          )}
          <Album messages={messagesOf(filesHere)}>
            {group(
              "files",
              "Files",
              cut("files", files).map((f) => (
                <FileRow
                  key={f.fileId}
                  file={f}
                  words={found?.words ?? []}
                  viewable={filesHere.includes(f)}
                  onMessage={openMessage}
                />
              )),
            )}
          </Album>
          {none && (
            <View style={{ alignItems: "flex-start", gap: 12, paddingVertical: 24, paddingHorizontal: 14 }}>
              <T size={17} bold>{`Nothing has “${query}”`}</T>
              <T muted>{whereItLooked(found, label)}</T>
              <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
                <Button label="Clear the search" onPress={clear} />
                <Button
                  kind="quiet"
                  label="Ask the assistant"
                  onPress={() => props.onAssistant(props.query.trim())}
                />
              </View>
            </View>
          )}
          {query !== "" && open && !everywhere && (
            <Result
              label={widen}
              left={<Search color={t.ink} />}
              title={widen}
              onPress={() => setEverywhere(true)}
            />
          )}
        </View>
      </ScrollView>
    </View>
  );
}

/** Asks the hub a moment after the last key. The last answer stays until the next one. */
function useFound(query: string, limit: number, allSpaces: boolean) {
  const [asked, setAsked] = useState(query);
  useEffect(() => {
    const timer = setTimeout(() => setAsked(query), 200);
    return () => clearTimeout(timer);
  }, [query]);
  const { data, error } = useLive(
    `search/${limit}/${allSpaces}/${asked}`,
    [ChangeKind.CHAT, ChangeKind.DIRECTORY],
    async (hub) => {
      const open = isUnlocked();
      const found = asked
        ? await hub.searchMessages({ query: asked, limit, allSpaces })
        : create(SearchMessagesResponseSchema);
      return { found, open };
    },
  );
  const last = useRef<{ found: SearchMessagesResponse; asked: string; open: boolean }>(undefined);
  if (data) last.current = { ...data, asked };
  // An answer from before the lock can have a hidden chat. `data` can still be
  // this answer, when the hub is slow or away.
  if (last.current?.open && !isUnlocked()) last.current = undefined;
  const kept = query ? last.current : undefined;
  return { found: kept?.found, asked: kept?.asked ?? "", error };
}

/** The chats that the open space does not show, when the user asks for them. */
function useOtherChats(wanted: boolean, chats: Chat[]): Chat[] {
  const { data } = useLive(`chats-of-all/${wanted}`, [], async (hub) =>
    wanted ? hub.listChats({ allSpaces: true }) : undefined,
  );
  const here = new Set(chats.map(chatKey));
  return (data?.chats ?? []).filter((c) => !here.has(chatKey(c)));
}

/** For example "WhatsApp, SMS, email", or "4 people". */
function aboutChat(c: Chat, label: (network: string) => string): string {
  const members = c.people.length || c.members;
  if (c.subject) return c.subject;
  if (members > 0) return members === 1 ? "1 person" : `${members} people`;
  return c.networks.map((n, i) => (i > 0 && n === "email" ? "email" : label(n))).join(", ");
}

/** The place of a message: a person, or a person in a team. */
function placeOf(title: string, m: Message): string {
  const who = m.fromMe ? "You" : m.senderName;
  if (m.subject) return `${m.teamId ? who : title}, ${m.subject}`;
  return m.teamId ? `${who} in ${title}` : title;
}

function whereItLooked(r: SearchMessagesResponse, label: (network: string) => string): string {
  const back = r.oldest ? `, back to ${timestampDate(r.oldest).getFullYear()}` : "";
  const names = r.importing.map(label);
  const last = names.pop();
  const coming = names.length > 0 ? `${names.join(", ")} and ${last} are` : `${last} is`;
  return `Tutti searched the messages on your server${back}.${last ? ` ${coming} still coming in.` : ""}`;
}

/** The messages of the files, each one only once. */
function messagesOf(files: FoundFile[]): Message[] {
  const byId = new Map<string, Message>();
  for (const { found } of files) if (found?.message) byId.set(found.message.id, found.message);
  return [...byId.values()];
}

function Result(props: {
  label: string;
  left: ReactNode;
  title: ReactNode;
  text?: ReactNode;
  when?: string;
  onPress: () => void;
}) {
  return (
    <Tap
      label={props.label}
      corner="bar"
      onPress={props.onPress}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 14,
        minHeight: sizes.row,
        paddingVertical: 8,
        paddingHorizontal: 14,
      }}
    >
      {props.left}
      <View style={{ flex: 1, minWidth: 0, gap: 1 }}>
        <View style={{ flexDirection: "row", gap: 10 }}>
          <T weight="medium" lines={1} style={{ flex: 1 }}>
            {props.title}
          </T>
          {props.when && (
            <T size={13} muted>
              {props.when}
            </T>
          )}
        </View>
        {props.text && (
          <T size={14} muted lines={2}>
            {props.text}
          </T>
        )}
      </View>
    </Tap>
  );
}

function MessageRow(props: { found: FoundMessage; words: string[]; onPress: () => void }) {
  const { message: m, title } = props.found;
  if (!m) return null;
  // A message with only files has no text.
  const text =
    m.body || placeWords(m) || m.attachments.map((a) => (a.voice ? "Voice message" : a.name)).join(", ");
  return (
    <View role="listitem">
      <Result
        label={`${title}: ${text}`}
        left={m.network ? <Net network={m.network} /> : <View style={{ width: 21 }} />}
        title={<Marked text={placeOf(title, m)} words={props.words} />}
        text={
          <>
            {m.fromMe && "You: "}
            <Marked text={nearMatch(text, props.words)} words={props.words} />
          </>
        }
        when={whenShort(m.sentAt)}
        onPress={props.onPress}
      />
    </View>
  );
}

function FileRow(props: {
  file: FoundFile;
  words: string[];
  viewable: boolean;
  onMessage: (m: FoundMessage) => void;
}) {
  const t = useTheme();
  const album = useContext(AlbumContext);
  const { found, fileId } = props.file;
  const m = found?.message;
  const file = m?.attachments.find((a) => a.id === fileId);
  if (!found || !m || !file) return null;
  const about = [placeOf(found.title, m), file.size > 0n && sizeText(file.size)].filter(Boolean).join(", ");
  return (
    <View role="listitem">
      <Result
        label={`${file.name}, ${about}`}
        left={
          <View
            style={{
              width: 40,
              height: 40,
              borderRadius: 10,
              alignItems: "center",
              justifyContent: "center",
              backgroundColor: t.soft,
            }}
          >
            <File color={t.ink} />
          </View>
        }
        title={<Marked text={file.name} words={props.words} />}
        text={about}
        when={whenShort(m.sentAt)}
        // The viewer has no sounds. Their player is in the chat.
        onPress={() => (props.viewable && !isSound(file) ? album?.open(file.id) : props.onMessage(found))}
      />
    </View>
  );
}
