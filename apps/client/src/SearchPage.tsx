import { create } from "@bufbuild/protobuf";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { type ComponentRef, type ReactNode, useContext, useEffect, useRef, useState } from "react";
import { ScrollView, View } from "react-native";
import { Album } from "./Album";
import { useActions } from "./actions";
import { type ChatId, idOf, isUnlocked, useLive } from "./api";
import { useBack } from "./back";
import { named } from "./ChatList";
import { wordsWithoutText } from "./cards";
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
import { BackSmall, Close, type Icon, Paper, Plus, Search } from "./icons";
import { Button, ErrorText, Field, IconButton, Net, Segments, T, Tap } from "./kit";
import { belowSubject, ChatAvatar } from "./mail";
import { hasWords, Marked, nearMatch, startsWords, wordsOf } from "./match";
import { isNumber } from "./NewChat";
import { senderOf } from "./names";
import { chatKey, usePrefs } from "./prefs";
import { everything, useSpaces } from "./Spaces";
import { sizes, useTheme } from "./theme";
import { whenShort } from "./time";
import { useView, ViewChips } from "./Views";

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
const noChats: Chat[] = [];
/** How many rows of each kind the tab "All" shows. */
const few = { people: 5, messages: 10, files: 10 };

/** Finds people, messages, and files in all the chats, or messages and files in one of them. */
export function SearchPage(props: {
  wide: boolean;
  /** The only chat to search. */
  only?: ChatId;
  /** The people that it finds. */
  chats?: Chat[];
  networks: Network[];
  query: string;
  onQuery: (query: string) => void;
  onChat?: (chat: Chat) => void;
  onMessage: (m: FoundMessage) => void;
  onNumber?: (phone: string) => void;
  /** Opens the assistant with the words in its field. Nothing leaves. */
  onAssistant?: (words: string) => void;
  /** What a phone finds by its name, because it has no other place for it. */
  commands?: { label: string; icon: Icon; run: () => void }[];
  onClose: () => void;
}) {
  const t = useTheme();
  const { wide, only, chats: onScreen = noChats, onNumber, onAssistant, commands = [] } = props;
  const { findHidden, views } = usePrefs();
  const [view, setView] = useView();
  const query = props.query.trim();
  const field = useRef<ComponentRef<typeof Field>>(null);
  const [tab, setTab] = useState<Tab>("all");
  const [limit, setLimit] = useState(step);
  useBack(wide ? undefined : props.onClose);
  useActions([{ id: "search", run: () => field.current?.focus() }]);
  const { open, spaces, go, unlock } = useSpaces();
  // A search is in the open space, until the user selects a different one.
  const [selected, setSelected] = useState<string>();
  const where = selected ?? open?.id ?? everything;
  const isOpen = where === (open?.id ?? everything);
  const chats = useChatsOf(where, isOpen || Boolean(only), onScreen);
  const allChats = useChatsOf(everything, !open || Boolean(only), onScreen);
  const other = !only && spaces.length === 2 ? spaces.find((s) => s.id !== where) : undefined;
  const { found, inAll, inOther, asked, error } = useFound(query, limit, where, other?.id, only);
  const words = wordsOf(query);
  // A filter is about messages, so it finds no people.
  const plain = !found || found.words.length === wordsOf(asked).length;
  const peopleIn = (list: Chat[]) =>
    query && plain ? list.filter((c) => hasWords(named(c), words) && (findHidden || !c.flags?.hidden)) : [];
  const people = peopleIn(chats);
  const messages = found?.messages ?? [];
  const files = found?.files ?? [];
  const totals = {
    people: people.length,
    messages: found?.messagesTotal ?? 0,
    files: found?.filesTotal ?? 0,
  };
  const all = totals.people + totals.messages + totals.files;
  const more = inAll ? peopleIn(allChats).length + inAll.messagesTotal + inAll.filesTotal - all : 0;
  // An account can be in none of the spaces.
  const isAllInOther =
    inAll &&
    inOther &&
    peopleIn(allChats).every((c) => c.spaceId) &&
    inAll.messagesTotal <= totals.messages + inOther.messagesTotal &&
    inAll.filesTotal <= totals.files + inOther.filesTotal;
  const openChat = (c: Chat) => {
    const isOnScreen = where === everything && onScreen.some((x) => chatKey(x) === chatKey(c));
    if (isOpen || isOnScreen) props.onChat?.(c);
    else go(where || c.spaceId, () => props.onChat?.(c));
  };
  const accountOf = (m: FoundMessage) => m.message?.accountId ?? "";
  const isHere = (m: FoundMessage) => !open || open.accountIds.includes(accountOf(m));
  const openMessage = (m: FoundMessage) => {
    if (isHere(m)) return props.onMessage(m);
    const space = spaces.find((s) => s.accountIds.includes(accountOf(m)));
    go(where || (space?.id ?? everything), () => props.onMessage(m));
  };
  // The hub gives no file of a closed space, so the viewer cannot show it.
  const filesHere = files.filter((f) => f.found && isHere(f.found));
  const byNumber = onNumber && isNumber(query) && props.networks.some((n) => n.canFindNumbers);
  const foundCommands = query && tab === "all" ? commands.filter((c) => startsWords(c.label, words)) : [];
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
    ...(only ? [] : [{ id: "people", label: "People", count: totals.people } as const]),
    { id: "messages", label: "Messages", count: totals.messages },
    { id: "files", label: "Files", count: totals.files },
  ] as const;
  const title = only ? "Search in this chat" : "Search everything";
  const none =
    query !== "" && found && asked === query && all === 0 && !byNumber && foundCommands.length === 0;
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
            {!wide && <IconButton label="Back" icon={BackSmall} onPress={props.onClose} />}
            <Field
              ref={field}
              large
              label={title}
              hideLabel
              icon={Search}
              placeholder={title}
              // On a phone, the keyboard hides the results when the user comes back to them.
              autoFocus={wide || query === ""}
              maxLength={200}
              value={props.query}
              onChangeText={change}
              onKeyPress={(e) => e.nativeEvent.key === "Escape" && props.onClose()}
              right={
                <IconButton label="Clear" icon={Close} size={40} corner="inner" mark={18} onPress={clear} />
              }
            />
            {wide && (
              <IconButton
                label="Close the search"
                icon={Close}
                size={48}
                corner="bar"
                onPress={props.onClose}
              />
            )}
          </View>
          <View
            style={{
              flexDirection: "row",
              flexWrap: "wrap",
              justifyContent: "space-between",
              rowGap: 8,
              columnGap: 12,
              marginLeft: wide ? 0 : 12,
            }}
          >
            <ScrollView horizontal showsHorizontalScrollIndicator={false} style={{ flexGrow: 0 }}>
              <View role="group" aria-label="What to show" style={{ flexDirection: "row", gap: 6 }}>
                {tabs.map((x) => (
                  <Button
                    key={x.id}
                    small
                    space="narrow"
                    kind={tab === x.id ? "solid" : "soft"}
                    label={`${x.label} ${x.count}`}
                    open={tab === x.id}
                    onPress={() => setTab(x.id)}
                  />
                ))}
              </View>
            </ScrollView>
            {!only && spaces.length > 0 && (
              <View role="group" aria-label="Where to search">
                <Segments
                  side={14}
                  options={[
                    ...spaces.map((s) => ({ label: s.name, value: s.id })),
                    { label: spaces.length === 2 ? "Both" : "All", value: everything },
                  ]}
                  value={where}
                  onChange={(id) => unlock(id, () => setSelected(id))}
                />
              </View>
            )}
          </View>
        </View>
      </View>
      <ScrollView
        style={{ flex: 1 }}
        keyboardShouldPersistTaps="handled"
        contentContainerStyle={{ paddingVertical: wide ? 24 : 16, paddingHorizontal: wide ? 28 : 4 }}
      >
        <View style={{ width: "100%", maxWidth: 760, alignSelf: "center", gap: wide ? 22 : 20 }}>
          <ErrorText text={error} />
          {query === "" && !wide && !only && views.length > 0 && (
            <View style={{ paddingHorizontal: 14 }}>
              <ViewChips
                view={view}
                onView={(v) => {
                  setView(v);
                  props.onClose();
                }}
              />
            </View>
          )}
          {query === "" && (
            <View style={{ gap: 4, paddingVertical: 8 }}>
              <T size={13} weight="medium" muted style={{ paddingHorizontal: 14, paddingBottom: 6 }}>
                You can also write
              </T>
              {help.map(([filter, text]) => (
                <View
                  key={filter}
                  style={{ flexDirection: "row", gap: 12, paddingVertical: 6, paddingHorizontal: 14 }}
                >
                  <T code size={14} style={{ width: 128 }}>
                    {filter}
                  </T>
                  <T size={14} muted style={{ flex: 1 }}>
                    {text}
                  </T>
                </View>
              ))}
            </View>
          )}
          {byNumber && (
            <Result
              label={`Write to ${query}`}
              left={<Plus color={t.ink} />}
              title={<T weight="medium">{`Write to ${query}`}</T>}
              onPress={() => onNumber(query)}
            />
          )}
          {group(
            "people",
            "People",
            cut("people", people).map((c) => (
              <View key={chatKey(c)} role="listitem">
                <Result
                  label={c.title}
                  left={<ChatAvatar chat={c} size={40} />}
                  title={<Marked text={c.title} words={words} />}
                  text={aboutChat(c, label)}
                  onPress={() => openChat(c)}
                />
              </View>
            )),
          )}
          {foundCommands.map(({ label, icon: Mark, run }) => (
            <Result key={label} label={label} left={<Mark color={t.ink} />} title={label} onPress={run} />
          ))}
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
          <Album
            messages={messagesOf(filesHere)}
            onShow={(m) => {
              const file = filesHere.find((f) => f.found?.message?.id === m.id);
              if (file?.found) openMessage(file.found);
            }}
          >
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
          {more > 0 && (
            <View style={{ flexDirection: "row", alignItems: "center", gap: 6, paddingHorizontal: 14 }}>
              <T size={14} muted>
                {`${more} more ${isAllInOther ? `in ${other?.name}` : "elsewhere"}`}
              </T>
              <Button
                kind="quiet"
                small
                space="tight"
                label={spaces.length === 2 ? "Show both" : "Show all"}
                onPress={() => setSelected(everything)}
              />
            </View>
          )}
          {none && (
            <View style={{ alignItems: "flex-start", gap: 12, paddingVertical: 24, paddingHorizontal: 14 }}>
              <T size={17} bold>{`Nothing has “${query}”`}</T>
              <T muted>{whereItLooked(found, label)}</T>
              <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
                <Button space="snug" label="Clear the search" onPress={clear} />
                {onAssistant && (
                  <Button
                    kind="quiet"
                    space="snug"
                    label="Ask the assistant"
                    onPress={() => onAssistant(query)}
                  />
                )}
              </View>
            </View>
          )}
        </View>
      </ScrollView>
    </View>
  );
}

/**
 * Asks the hub a moment after the last key. The last answer stays until the next one.
 * In one space, `inAll` has the totals of all of them, and `inOther` the ones of the other space.
 */
function useFound(query: string, limit: number, spaceId: string, otherId?: string, only?: ChatId) {
  const [asked, setAsked] = useState(query);
  useEffect(() => {
    const timer = setTimeout(() => setAsked(query), 200);
    return () => clearTimeout(timer);
  }, [query]);
  const { data, error } = useLive(
    `search/${limit}/${spaceId}/${otherId}/${only && idOf(only)}/${asked}`,
    [ChangeKind.CHAT, ChangeKind.DIRECTORY],
    async (hub) => {
      const open = isUnlocked();
      const ask = (request: { limit: number; spaceId?: string; allSpaces?: boolean }) =>
        asked
          ? hub.searchMessages({ query: asked, ...only, ...request })
          : create(SearchMessagesResponseSchema);
      const isPart = !only && spaceId !== everything;
      const [found, inAll, inOther] = await Promise.all([
        ask({ limit, spaceId, allSpaces: spaceId === everything }),
        isPart ? ask({ limit: 1, allSpaces: true }) : undefined,
        isPart && otherId ? ask({ limit: 1, spaceId: otherId }) : undefined,
      ]);
      return { found, inAll, inOther, open };
    },
  );
  const last = useRef<{
    found: SearchMessagesResponse;
    inAll?: SearchMessagesResponse;
    inOther?: SearchMessagesResponse;
    asked: string;
    open: boolean;
  }>(undefined);
  if (data) last.current = { ...data, asked };
  // An answer from before the lock can have a hidden chat. `data` can still be
  // this answer, when the hub is slow or away.
  if (last.current?.open && !isUnlocked()) last.current = undefined;
  const kept = query ? last.current : undefined;
  return {
    found: kept?.found,
    inAll: kept?.inAll,
    inOther: kept?.inOther,
    asked: kept?.asked ?? "",
    error,
  };
}

/** The chats of a space. The ones of the open space are on the screen already. */
function useChatsOf(spaceId: string, isOpen: boolean, onScreen: Chat[]): Chat[] {
  const { data } = useLive(`chats-of/${isOpen || spaceId}`, [], async (hub) =>
    isOpen ? undefined : hub.listChats({ spaceId, allSpaces: spaceId === everything }),
  );
  return isOpen ? onScreen : (data?.chats ?? []);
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
  const who = senderOf(m);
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
    belowSubject(m) ||
    wordsWithoutText(m) ||
    m.attachments.map((a) => (a.voice ? "Voice message" : a.name)).join(", ");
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
            <Paper color={t.ink} />
          </View>
        }
        title={<Marked text={file.name} words={props.words} />}
        text={<Marked text={about} words={props.words} />}
        when={whenShort(m.sentAt)}
        // The viewer has no sounds. Their player is in the chat.
        onPress={() => (props.viewable && !isSound(file) ? album?.open(file.id) : props.onMessage(found))}
      />
    </View>
  );
}
