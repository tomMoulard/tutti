import { create } from "@bufbuild/protobuf";
import { type ReactNode, useContext, useState } from "react";
import { Pressable, View } from "react-native";
import { api, inOrder, useAction } from "./api";
import {
  AssistantLevel,
  BackgroundSchema,
  type Chat,
  ChatOptionsSchema,
  type Network,
  SaveFiles,
} from "./gen/tutti/v1/tutti_pb";
import { Archive, Bell, Globe, Hide, type Icon, Mute, Pin } from "./icons";
import { KeepSelect } from "./Keep";
import { LanguageSelect } from "./LanguageSheet";
import { languages, noTranslation, ownName } from "./languages";
import { BackgroundRow, FontRow } from "./look";
import { type Flag, PrefsContext, toggleFlag, usePrefs } from "./prefs";
import { undoOptions } from "./Rules";
import { SectionRow } from "./Sections";
import { fileChoices, hasRollChoice } from "./saving";
import { useTheme } from "./theme";
import {
  Button,
  Card,
  ErrorText,
  MenuRow,
  OptionRow,
  Popover,
  type Press,
  Section,
  Segments,
  Select,
  Sheet,
  SwitchRow,
  T,
  useAnchor,
} from "./ui";

/** The levels of the assistant, from none to all. */
export const levels = [
  { label: "Off", value: AssistantLevel.OFF, text: "It does not read the chat." },
  { label: "Draft", value: AssistantLevel.DRAFT, text: "It writes a draft when you ask. You send it." },
  { label: "Ask me", value: AssistantLevel.ASK, text: "It answers each new message. You approve it first." },
  { label: "On its own", value: AssistantLevel.ALONE, text: "It answers in your name, and tells you." },
];

/** The levels for all the chats. "Off" permits exceptions, and is not a stop. */
export const everywhere = levels.map((l) =>
  l.value === AssistantLevel.OFF ? { ...l, value: AssistantLevel.UNSPECIFIED } : l,
);

/** The options of one chat, and the ways to its other pages. */
export function ChatOptionsSheet(props: {
  title: string;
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
    <Sheet title={props.title} onClose={props.onClose}>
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

type Run = (f: () => Promise<unknown>) => unknown;
type Values = NonNullable<Chat["options"]>;

function Options(props: { chat: Chat; networks: Network[]; run: Run }) {
  const { chat, run } = props;
  const app = useContext(PrefsContext);
  const person = chat.target.case === "personId";
  // Show the choice immediately. The list loads again a moment later.
  const [now, setNow] = useState<Values>(chat.options ?? create(ChatOptionsSchema));
  const set = (change: Partial<Omit<Values, "$typeName" | "$unknown">>) => {
    const options = { ...now, ...change };
    setNow(options);
    void run(() =>
      inOrder(() =>
        api.setChatOptions({ target: chat.target as { case: "personId"; value: string }, options }),
      ),
    );
  };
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
  const level = levels.find((l) => l.value === now.assistant);
  const wider = levels.find((l) => l.value === app.assistant?.level)?.label ?? "Off";
  const known = [...new Set([...languages.map((l) => l.name), ...now.replyLanguages])];
  return (
    <>
      <Card>
        {person && mine.length > 1 && (
          <OptionRow
            title="Reply by"
            subtitle={
              app.replyByLastUsed
                ? "“Last used” means the network that you used last."
                : "“Last used” means the network of the newest message."
            }
          >
            <Segments
              value={now.replyBy}
              onChange={(replyBy) => set({ replyBy })}
              options={[
                { label: "Last used", value: "" },
                ...mine.map((n) => ({
                  label: n.label,
                  hint: `Reply by ${n.label}`,
                  value: n.id,
                  network: n.id,
                })),
              ]}
            />
          </OptionRow>
        )}
        <OptionRow
          title="Assistant in this chat"
          subtitle={level?.text ?? `As in the settings. Everywhere: ${wider}.`}
        >
          <Segments
            value={now.assistant}
            onChange={(assistant) => set({ assistant })}
            // The assistant writes to a team only when you ask for a draft.
            options={levels.filter((l) => person || l.value <= AssistantLevel.DRAFT)}
          />
          {level && (
            <Button
              kind="quiet"
              label="As in the settings"
              onPress={() => set({ assistant: AssistantLevel.UNSPECIFIED })}
            />
          )}
        </OptionRow>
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
              onChange={(keepDays) => set({ keepDays })}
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
          <FontRow chat value={now.font} onChange={(font) => set({ font })} />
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
  return (
    <>
      <View ref={menu.ref}>
        <Button
          kind="light"
          label={value.join(" or ") || "Same"}
          hint={`Reply language in this chat: ${value.join(" or ") || "Same"}`}
          onPress={menu.open}
        />
      </View>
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

/** Pin, mute, archive, and hide, as four large buttons. */
function FlagTiles(props: { chat: Chat; run: Run }) {
  const t = useTheme();
  const { chat } = props;
  const f = chat.flags;
  const tile = (Icon: Icon, label: string, flag: Flag) => (
    <Pressable
      role="button"
      aria-label={label}
      onPress={() => void props.run(() => toggleFlag(chat, flag))}
      style={({ pressed, hovered }: Press) => ({
        flex: 1,
        minHeight: 72,
        alignItems: "center",
        justifyContent: "center",
        gap: 6,
        borderRadius: 14,
        backgroundColor: pressed ? t.pressed : hovered ? t.selected : t.soft,
      })}
    >
      <Icon color={t.ink} />
      <T size={13} weight="medium">
        {label}
      </T>
    </Pressable>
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
