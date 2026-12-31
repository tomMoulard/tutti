import { create } from "@bufbuild/protobuf";
import { type ComponentRef, type ReactNode, useContext, useLayoutEffect, useRef, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { useAction } from "./api";
import { keepTitle } from "./Deletion";
import { ChatFontRow } from "./FontsPage";
import {
  AssistantLevel,
  type Chat,
  ChatOptionsSchema,
  type Network,
  ReplyBy,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import { Archive, Bell, Hide, type Icon, Mute, Pin } from "./icons";
import {
  Card,
  ErrorText,
  ListRow,
  OptionRow,
  Section,
  Segments,
  Select,
  Sheet,
  SwitchRow,
  T,
  TileButton,
} from "./kit";
import { LanguageSelect } from "./LanguageSheet";
import { noTranslation, ownName } from "./languages";
import { isStopped, levelIn, levels, readsByItself, readsNote, shownLevel } from "./levels";
import { type ChatValues, MoreOptionsSheet } from "./MoreOptions";
import { firstName } from "./names";
import {
  type Change,
  type Flag,
  PrefsContext,
  replaceChatOptions,
  restoreFlags,
  toggleFlag,
  usePrefs,
} from "./prefs";
import { SectionRow } from "./Sections";
import { hasRollChoice } from "./saving";
import { useTheme } from "./theme";
import { offerUndo } from "./undo";
import { VipCard } from "./Vip";

/** The options of one chat, and the ways to its other pages. */
export function ChatOptionsSheet(props: {
  /** The name of the chat, when the page behind does not show it. */
  name?: string;
  chat?: Chat;
  networks: Network[];
  onClose: () => void;
  /** The row that opens the page about the chat. */
  about?: ReactNode;
  /** The rows that open a different page. Each one needs a key. */
  pages?: ReactNode[];
  /** The rows of the pages that the user rarely needs. */
  rarePages?: ReactNode[];
  children?: ReactNode;
}) {
  const { chat, rarePages } = props;
  const { run, error } = useAction();
  const [more, setMore] = useState(false);
  return (
    <Sheet title="Chat options" onClose={props.onClose}>
      {props.name && (
        <T weight="medium" lines={1}>
          {props.name}
        </T>
      )}
      {chat && <FlagTiles chat={chat} run={run} />}
      <ErrorText text={error} />
      {chat && (
        <Options chat={chat} networks={props.networks} run={run}>
          {(values) =>
            more && (
              <MoreOptionsSheet {...values} error={error} onClose={() => setMore(false)}>
                {rarePages && <Card>{rarePages}</Card>}
              </MoreOptionsSheet>
            )
          }
        </Options>
      )}
      <Card>
        {props.about}
        {chat && <SectionRow chat={chat} run={run} />}
        {props.pages}
        {chat ? (
          <ListRow
            opens
            title="More"
            subtitle="Notifications, text size, files, background"
            onPress={() => setMore(true)}
          />
        ) : (
          rarePages
        )}
      </Card>
      {props.children}
    </Sheet>
  );
}

/** Tells which network a chat without its own choice uses. */
function usualReply(s: Settings): string {
  if (s.replyBy === ReplyBy.ASK) return "Tutti asks for the network of each message, as in the settings.";
  if (s.replyBy === ReplyBy.MOST_USED) return "As in settings means the network that you use most.";
  return `Last used means the network ${s.replyByLastUsed ? "that you used last" : "of the newest message"}.`;
}

type Run = (f: () => Promise<unknown>) => unknown;
type Values = NonNullable<Chat["options"]>;

const rollNote = (saves?: boolean) =>
  saves === undefined
    ? "Default: as in the settings."
    : saves
      ? "Save: the Android app saves each new photo on the phone."
      : "Do not save: the photos stay in Tutti. You can still save one by hand.";

function Options(props: {
  chat: Chat;
  networks: Network[];
  run: Run;
  /** What else changes the same values. */
  children: (values: ChatValues) => ReactNode;
}) {
  const { chat, run } = props;
  const app = useContext(PrefsContext);
  const person = chat.target.case === "personId";
  // Show the choice immediately. The list loads again a moment later.
  const [now, setNow] = useState<Values>(chat.options ?? create(ChatOptionsSchema));
  const save = (options: Values) => {
    setNow(options);
    return replaceChatOptions(chat, options);
  };
  const set = (change: Change<Values>) =>
    void run(async () => {
      await save({ ...now, ...change });
      offerUndo({ text: `Changed for ${chat.title}`, always: true, run: () => save(now) });
    });
  const keepFor = (keepDays?: number) =>
    void run(async () => {
      offerUndo(undefined); // The way back of an older change also has the old time.
      await save({ ...now, keepDays });
    });
  const mine = props.networks.filter((n) => chat.networks.includes(n.id));
  const { autoTranslate, translateInto, assistantReadsHidden } = usePrefs();
  const usual = autoTranslate ? ownName(translateInto) : "off";
  const into = now.translateInto;
  const translates = into === "" ? autoTranslate : into !== noTranslation;
  const isLeftOut = translates && chat.flags?.hidden && !assistantReadsHidden;
  const by = mine.find((n) => n.id === now.replyBy);
  return (
    <>
      {person && <VipCard on={now.vip} onChange={(vip) => set({ vip })} />}
      {person && mine.length > 1 && (
        <Choice
          title="Reply by"
          note={by ? `A new message goes by ${by.label}.` : usualReply(app)}
          value={now.replyBy}
          onChange={(replyBy) => set({ replyBy })}
          options={[
            { label: app.replyBy ? "As in settings" : "Last used", value: "" },
            ...mine.map((n) => ({ label: n.label, value: n.id, network: n.id })),
          ]}
        />
      )}
      {person && <Arrival chat={chat} own={now.assistant} set={(assistant) => set({ assistant })} />}
      {!person && (
        <Card>
          <SwitchRow
            title="The assistant can read it by itself"
            subtitle="For your questions and the summaries. It writes here only when you press its button."
            on={readsByItself(app, chat.lastNetwork, now)}
            onChange={(reads) => set({ assistant: reads ? AssistantLevel.DRAFT : AssistantLevel.OFF })}
          />
        </Card>
      )}
      <ChatFontRow value={now.font} onChange={(font) => set({ font })} />
      <OptionRow
        bare
        title="Translate messages into"
        subtitle={isLeftOut ? "A hidden chat has no automatic translation" : undefined}
      >
        <View style={{ maxWidth: 190 }}>
          <LanguageSelect
            label="Translate messages into"
            title="Translate into"
            text={
              into === ""
                ? `As in settings, ${usual}`
                : into === noTranslation
                  ? "Do not translate"
                  : ownName(into)
            }
            first={[
              { label: "As in settings", detail: autoTranslate ? usual : "Off", value: "" },
              { label: "Do not translate", value: noTranslation },
            ]}
            selected={[into]}
            onPick={(x) => set({ translateInto: x })}
          />
        </View>
      </OptionRow>
      <Card>
        <SwitchRow
          title={keepTitle(chat)}
          subtitle={`Only you see them. ${person ? `${firstName(chat.title)} is` : "They are"} not told.`}
          on={now.keepDeleted ?? app.keepDeleted}
          onChange={(keepDeleted) => set({ keepDeleted })}
        />
      </Card>
      {hasRollChoice(app, chat, mine) && (
        <Choice
          title="Photos in your camera roll"
          note={rollNote(now.cameraRoll)}
          value={now.cameraRoll}
          onChange={(cameraRoll) => set({ cameraRoll })}
          options={[
            { label: "Default", value: undefined as boolean | undefined },
            { label: "Save", value: true },
            { label: "Do not save", value: false },
          ]}
        />
      )}
      {props.children({ chat, networks: mine, now, set, keepFor })}
    </>
  );
}

/** What the assistant does in the chat of one person when a message arrives. */
function Arrival(props: { chat: Chat; own: AssistantLevel; set: (level: AssistantLevel) => void }) {
  const { chat, own } = props;
  const app = useContext(PrefsContext);
  const options = create(ChatOptionsSchema, { assistant: own });
  const level = levelIn(app, chat.lastNetwork, options);
  const reads = readsNote(level);
  const choice = own ? "A draft waits here until you send it." : "As in the settings.";
  const note = isStopped(app)
    ? "You stopped the assistant. Start it again in the settings."
    : `${reads ? `${reads}.` : choice} The assistant buttons always work.`;
  return (
    <Choice
      title="When a message arrives"
      note={note}
      value={shownLevel(level)}
      onChange={props.set}
      options={levels}
    />
  );
}

/** One option across the complete width. A menu takes its place when the choices do not fit on one line. */
function Choice<V>(props: {
  title: string;
  note: string;
  options: { label: string; hint?: string; value: V; network?: string }[];
  value: V;
  onChange: (v: V) => void;
}) {
  const { title, options, ...choice } = props;
  const t = useTheme();
  const { width } = useWindowDimensions();
  const line = useRef<ComponentRef<typeof View>>(null);
  // What the size of the texts depends on. A different one measures again.
  const look = [width, t.scale, t.font, options.length].join();
  const [long, setLong] = useState("");
  useLayoutEffect(() => {
    const box = line.current as unknown as HTMLElement | null;
    if (box && box.scrollWidth > box.clientWidth) setLong(look);
  }, [look]);
  return (
    <View role="group" aria-label={title}>
      <Section title={title} note={props.note}>
        {options.length > 5 || long === look ? (
          <Select
            {...choice}
            wide
            label={title}
            options={options.map((o) => ({ ...o, label: o.hint ?? o.label }))}
          />
        ) : (
          <View ref={line}>
            <Segments {...choice} fill options={options} />
          </View>
        )}
      </Section>
    </View>
  );
}

/** Pin, mute, archive, and hide, as four large buttons. */
function FlagTiles(props: { chat: Chat; run: Run }) {
  const { chat } = props;
  const f = chat.flags;
  const change = async (flag: Flag) => {
    await toggleFlag(chat, flag);
    // The bar stays after a chat is hidden, so it has no name.
    offerUndo({ text: "This chat is changed", always: true, run: () => restoreFlags(chat) });
  };
  const tile = (icon: Icon, label: string, flag: Flag) => (
    <TileButton icon={icon} label={label} onPress={() => void props.run(() => change(flag))} />
  );
  return (
    <View style={{ flexDirection: "row", gap: 8 }}>
      {tile(Pin, f?.pinned ? "Unpin" : "Pin", "pinned")}
      {tile(f?.muted ? Mute : Bell, f?.muted ? "Unmute" : "Mute", "muted")}
      {tile(Archive, f?.archived ? "Unarchive" : "Archive", "archived")}
      {tile(Hide, f?.hidden ? "Do not hide" : "Hide", "hidden")}
    </View>
  );
}
