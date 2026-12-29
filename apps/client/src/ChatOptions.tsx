import { type ReactNode, useState } from "react";
import { Pressable, View } from "react-native";
import { api, inOrder, useAction } from "./api";
import { AssistantLevel, type Background, type Chat, Font, type Network } from "./gen/tutti/v1/tutti_pb";
import { Archive, Bell, Hide, type Icon, Mute, Pin } from "./icons";
import { LanguageSelect } from "./LanguageSheet";
import { noTranslation, ownName } from "./languages";
import { BackgroundRow, FontRow } from "./look";
import { type Flag, toggleFlag, usePrefs } from "./prefs";
import { SectionSelect } from "./Sections";
import { useTheme } from "./theme";
import { Card, ErrorText, OptionRow, type Press, Section, Select, Sheet, SwitchRow, T } from "./ui";

/** The levels of the assistant, from none to all. */
export const levels = [
  { label: "Off", value: AssistantLevel.OFF, text: "It does not read the chat." },
  { label: "Draft", value: AssistantLevel.DRAFT, text: "It writes a draft when you ask. You send it." },
  { label: "Ask me", value: AssistantLevel.ASK, text: "It answers each new message. You approve it first." },
  { label: "On its own", value: AssistantLevel.ALONE, text: "It answers in your name, and tells you." },
];

/** The options of one chat, and the ways to its other pages. */
export function ChatOptionsSheet(props: {
  title: string;
  chat?: Chat;
  networks: Network[];
  onClose: () => void;
  /** The rows that open a different page. */
  children?: ReactNode;
}) {
  const { chat } = props;
  const { run, error } = useAction();
  return (
    <Sheet title={props.title} onClose={props.onClose}>
      {chat && <FlagTiles chat={chat} run={run} />}
      <ErrorText text={error} />
      {chat && <Options chat={chat} networks={props.networks} run={run} />}
      {props.children}
    </Sheet>
  );
}

type Run = (f: () => Promise<unknown>) => unknown;

function Options(props: { chat: Chat; networks: Network[]; run: Run }) {
  const { chat, run } = props;
  const person = chat.target.case === "personId";
  const o = chat.options;
  // Show the choice immediately. The list loads again a moment later.
  const [now, setNow] = useState({
    replyBy: o?.replyBy ?? "",
    assistant: o?.assistant ?? AssistantLevel.UNSPECIFIED,
    alwaysNotify: o?.alwaysNotify ?? false,
    font: o?.font ?? Font.UNSPECIFIED,
    translateInto: o?.translateInto ?? "",
    background: o?.background as Pick<Background, "pictureId" | "fade"> | undefined,
  });
  const set = (change: Partial<typeof now>) => {
    const options = { ...now, ...change };
    setNow(options);
    void run(() =>
      inOrder(() =>
        api.setChatOptions({ target: chat.target as { case: "personId"; value: string }, options }),
      ),
    );
  };
  const mine = props.networks.filter((n) => chat.networks.includes(n.id));
  const { autoTranslate, translateInto, languages, assistantReadsHidden } = usePrefs();
  const usual = autoTranslate ? ownName(translateInto) : "off";
  const into = now.translateInto;
  // The reason why a message can stay as it is.
  const untranslated =
    into === noTranslation || (into === "" && !autoTranslate)
      ? undefined
      : chat.flags?.hidden && !assistantReadsHidden
        ? "A hidden chat has no automatic translation"
        : `Tutti does not translate ${languages.map(ownName).join(", ")}`;
  return (
    <Section>
      <Card>
        {person && mine.length > 1 && (
          <OptionRow title="Reply by" subtitle="Where a new message goes">
            <Select
              label="Reply by"
              value={now.replyBy}
              onChange={(replyBy) => set({ replyBy })}
              options={[
                { label: "The last network", value: "" },
                ...mine.map((n) => ({ label: n.label, value: n.id, network: n.id })),
              ]}
            />
          </OptionRow>
        )}
        <OptionRow
          title="Assistant in this chat"
          subtitle={levels.find((l) => l.value === now.assistant)?.text}
        >
          <Select
            label="Assistant in this chat"
            value={now.assistant}
            onChange={(assistant) => set({ assistant })}
            options={[
              { label: "As in the settings", value: AssistantLevel.UNSPECIFIED },
              // The assistant writes to a team only when you ask for a draft.
              ...levels.filter((l) => person || l.value <= AssistantLevel.DRAFT),
            ]}
          />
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
        <OptionRow title="Section">
          <SectionSelect chat={chat} run={run} />
        </OptionRow>
        <FontRow chat value={now.font} onChange={(font) => set({ font })} />
        <BackgroundRow chat value={now.background} onChange={(background) => set({ background })} />
      </Card>
    </Section>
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
