import { create } from "@bufbuild/protobuf";
import { type ComponentRef, type ReactNode, useContext, useLayoutEffect, useRef, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { useAction } from "./api";
import { keepTitle } from "./Deletion";
import { ChatFontRow } from "./FontsPage";
import {
  AssistantLevel,
  BackgroundSchema,
  type Chat,
  ChatOptionsSchema,
  type Network,
  ReplyBy,
  SaveFiles,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import { Archive, Bell, Globe, Hide, type Icon, Mute, Pin } from "./icons";
import { KeepSelect } from "./Keep";
import {
  Button,
  Card,
  ErrorText,
  ListRow,
  MenuRow,
  OptionRow,
  Picker,
  Popover,
  Row,
  Section,
  Segments,
  Select,
  Sheet,
  SwitchRow,
  T,
  TileButton,
  useAnchor,
} from "./kit";
import { LanguageSelect } from "./LanguageSheet";
import { languages, noTranslation, ownName } from "./languages";
import { isStopped, levelIn, levels, readsByItself, readsNote, shownLevel } from "./levels";
import { BackgroundRow } from "./look";
import { firstName } from "./names";
import {
  type Change,
  type Flag,
  inOneHour,
  isLater,
  PrefsContext,
  replaceChatOptions,
  restoreFlags,
  toggleFlag,
  usePrefs,
} from "./prefs";
import { undoOptions } from "./Rules";
import { SectionRow } from "./Sections";
import { fileChoices, hasRollChoice } from "./saving";
import { useTheme } from "./theme";
import { time } from "./time";
import { offerUndo } from "./undo";
import { VipCard } from "./Vip";

/** The options of one chat, and the ways to its other pages. */
export function ChatOptionsSheet(props: {
  /** The name of the chat, when the page behind does not show it. */
  name?: string;
  chat?: Chat;
  networks: Network[];
  onClose: () => void;
  /** The rows that open a different page. Each one needs a key. */
  pages?: ReactNode[];
  children?: ReactNode;
}) {
  const { chat } = props;
  const { run, error } = useAction();
  return (
    <Sheet title="Chat options" onClose={props.onClose}>
      {props.name && (
        <T weight="medium" lines={1}>
          {props.name}
        </T>
      )}
      {chat && <FlagTiles chat={chat} run={run} />}
      <ErrorText text={error} />
      {chat && <Options chat={chat} networks={props.networks} run={run} />}
      {(chat || props.pages) && (
        <Card>
          {chat && <SectionRow chat={chat} run={run} />}
          {props.pages}
        </Card>
      )}
      {props.children}
    </Sheet>
  );
}

/** Tells which network a chat without its own choice uses. */
function usualReply(s: Settings): string {
  if (s.replyBy === ReplyBy.ASK) return "Tutti asks for the network of each message, as in the settings.";
  if (s.replyBy === ReplyBy.MOST_USED) return "“As in settings” means the network that you use most.";
  return `“Last used” means the network ${s.replyByLastUsed ? "that you used last" : "of the newest message"}.`;
}

type Run = (f: () => Promise<unknown>) => unknown;
type Values = NonNullable<Chat["options"]>;

function Options(props: { chat: Chat; networks: Network[]; run: Run }) {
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
  const { autoTranslate, translateInto, languages: read, assistantReadsHidden } = usePrefs();
  const usual = autoTranslate ? ownName(translateInto) : "off";
  const into = now.translateInto;
  // The reason why a message can stay as it is.
  const untranslated =
    into === noTranslation || (into === "" && !autoTranslate)
      ? undefined
      : chat.flags?.hidden && !assistantReadsHidden
        ? "A hidden chat has no automatic translation"
        : `Tutti does not translate ${read.map(ownName).join(", ")}`;
  const by = mine.find((n) => n.id === now.replyBy);
  const known = [...new Set([...languages.map((l) => l.name), ...now.replyLanguages])];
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
      <Card>
        {!person && (
          <SwitchRow
            title="The assistant can read it by itself"
            subtitle="For your questions and the summaries. It writes here only when you press its button."
            on={readsByItself(app, chat.lastNetwork, now)}
            onChange={(reads) => set({ assistant: reads ? AssistantLevel.DRAFT : AssistantLevel.OFF })}
          />
        )}
        <OptionRow title="Translate messages into" subtitle={untranslated}>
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
        <SwitchRow
          title="Always tell me"
          subtitle="Also in the quiet hours"
          on={now.alwaysNotify}
          onChange={(alwaysNotify) => set({ alwaysNotify })}
        />
        <SwitchRow
          title="Mute for 1 hour"
          subtitle={isLater(now.mutedUntil) ? `Until ${time(now.mutedUntil)}` : undefined}
          on={isLater(now.mutedUntil)}
          onChange={(on) => set({ mutedUntil: on ? inOneHour() : undefined })}
        />
      </Card>
      <Card>
        <SwitchRow
          title={keepTitle(chat)}
          subtitle={`Only you see them. ${person ? `${firstName(chat.title)} is` : "They are"} not told.`}
          on={now.keepDeleted ?? app.keepDeleted}
          onChange={(keepDeleted) => set({ keepDeleted })}
        />
      </Card>
      <Section
        title="Values of this chat"
        note="A person wins over a network. A network wins over Everywhere."
      >
        <Card>
          <OptionRow title="Size of the text">
            <Select
              label="Size of the text"
              value={now.textPx}
              onChange={(textPx) => set({ textPx })}
              options={[
                { label: "Same", value: 0 },
                ...[...new Set([...sizes, now.textPx])]
                  .filter(Boolean)
                  .toSorted((a, b) => a - b)
                  .map((n) => ({ label: `${n} px`, value: n })),
              ]}
            />
          </OptionRow>
          <OptionRow title="Undo send" subtitle="Holds each message">
            <Select
              label="Undo send in this chat"
              value={now.undoSendSeconds}
              onChange={(undoSendSeconds) => set({ undoSendSeconds })}
              options={[
                { label: "Same", value: undefined as number | undefined },
                ...undoOptions(now.undoSendSeconds ?? 0),
              ]}
            />
          </OptionRow>
          <OptionRow title="Reply language" subtitle="What the assistant writes">
            <Languages
              known={known}
              value={now.replyLanguages}
              onChange={(replyLanguages) => set({ replyLanguages })}
            />
          </OptionRow>
          <OptionRow title="Keep messages">
            <KeepSelect
              label="Keep messages in this chat"
              same="Same"
              scope={{ [person ? "personId" : "teamId"]: chat.target.value }}
              value={now.keepDays}
              onChange={keepFor}
            />
          </OptionRow>
          {mine.some((n) => n.canSendFiles) && (
            <OptionRow title="Save files by itself" subtitle="Up to 10 MB">
              <Select
                label="Save files by itself"
                value={now.saveFiles}
                onChange={(saveFiles) => set({ saveFiles })}
                options={[{ label: "Same", value: SaveFiles.UNSPECIFIED }, ...fileChoices]}
              />
            </OptionRow>
          )}
          {hasRollChoice(app, chat, mine) && (
            <OptionRow
              title="Photos in your camera roll"
              subtitle={
                now.cameraRoll === undefined
                  ? "As in the settings"
                  : now.cameraRoll
                    ? "The Android app saves each new photo on the phone."
                    : "The photos stay in Tutti. You can still save one by hand."
              }
            >
              <Segments
                value={now.cameraRoll}
                onChange={(cameraRoll) => set({ cameraRoll })}
                options={[
                  { label: "Same", value: undefined as boolean | undefined },
                  { label: "Save", value: true },
                  { label: "Do not save", value: false },
                ]}
              />
            </OptionRow>
          )}
          <ChatFontRow value={now.font} onChange={(font) => set({ font })} />
          <BackgroundRow
            chat
            value={now.background}
            onChange={(background) => set({ background: background && create(BackgroundSchema, background) })}
          />
        </Card>
      </Section>
    </>
  );
}

const sizes = [13, 15, 16, 18, 20, 22];

/** A menu where more than one language can be on. */
function Languages(props: { known: string[]; value: string[]; onChange: (v: string[]) => void }) {
  const t = useTheme();
  const menu = useAnchor();
  const { value } = props;
  const text = value.join(" or ") || "Same";
  return (
    <>
      <Picker
        ref={menu.ref}
        label={`Reply language in this chat: ${text}`}
        text={text}
        opens="menu"
        onPress={menu.open}
      />
      {menu.anchor && (
        <Popover anchor={menu.anchor} label="Reply language in this chat" width={240} onClose={menu.close}>
          <MenuRow label="Same" selected={value.length === 0} onPress={() => props.onChange([])} />
          {props.known.map((l) => {
            const on = value.includes(l);
            return (
              <MenuRow
                key={l}
                label={l}
                left={<Globe size={18} color={t.ink} />}
                selected={on}
                onPress={() => props.onChange(on ? value.filter((x) => x !== l) : [...value, l])}
              />
            );
          })}
        </Popover>
      )}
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
    <View style={{ gap: 4 }}>
      <Choice
        title="When a message arrives"
        note={note}
        value={shownLevel(level)}
        onChange={props.set}
        options={levels}
      />
      {own !== AssistantLevel.UNSPECIFIED && (
        <Row>
          <Button
            kind="quiet"
            label="As in the settings"
            onPress={() => props.set(AssistantLevel.UNSPECIFIED)}
          />
        </Row>
      )}
    </View>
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

/** The last rows of the options, the same for a person and for a team. */
export const aiRows = (onAnalyze: () => void, onWorkflows: () => void) => [
  <ListRow
    key="analyze"
    opens
    title="Analyze with AI"
    subtitle="Ask a question about this chat"
    onPress={onAnalyze}
  />,
  <ListRow
    key="workflows"
    opens
    title="Workflows"
    subtitle="Messages that your LLM writes"
    onPress={onWorkflows}
  />,
];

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
      {tile(f?.muted ? Bell : Mute, f?.muted ? "Unmute" : "Mute", "muted")}
      {tile(Archive, f?.archived ? "Unarchive" : "Archive", "archived")}
      {tile(Hide, f?.hidden ? "Do not hide" : "Hide", "hidden")}
    </View>
  );
}
