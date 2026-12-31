import { create } from "@bufbuild/protobuf";
import type { ReactNode } from "react";
import {
  AssistantLevel,
  BackgroundSchema,
  type Chat,
  type ChatOptions,
  type Network,
  SaveFiles,
} from "./gen/tutti/v1/tutti_pb";
import { Globe } from "./icons";
import { KeepSelect } from "./Keep";
import {
  Card,
  ErrorText,
  ListRow,
  MenuRow,
  OptionRow,
  Picker,
  Popover,
  Section,
  Select,
  Sheet,
  SwitchRow,
  useAnchor,
} from "./kit";
import { languages } from "./languages";
import { BackgroundRow } from "./look";
import { type Change, inOneHour, isLater } from "./prefs";
import { undoOptions } from "./Rules";
import { fileChoices } from "./saving";
import { useTheme } from "./theme";
import { time } from "./time";

/** The options of a chat, and how to change them. */
export type ChatValues = {
  chat: Chat;
  /** The networks of the chat. */
  networks: Network[];
  now: ChatOptions;
  set: (change: Change<ChatOptions>) => void;
  /** Without a number of days, the time of the settings counts. */
  keepFor: (keepDays?: number) => void;
};

/** The options of a chat that the user rarely changes. */
export function MoreOptionsSheet(
  props: ChatValues & { error: string; onClose: () => void; children?: ReactNode },
) {
  const { chat, now, set } = props;
  const mutes = isLater(now.mutedUntil);
  return (
    <Sheet title="More" onClose={props.onClose}>
      <ErrorText text={props.error} />
      <Card>
        <SwitchRow
          title="Always tell me"
          subtitle="Also in the quiet hours"
          on={now.alwaysNotify}
          onChange={(alwaysNotify) => set({ alwaysNotify })}
        />
        <SwitchRow
          title="Mute for 1 hour"
          subtitle={mutes ? `Until ${time(now.mutedUntil)}` : undefined}
          on={mutes}
          onChange={(on) => set({ mutedUntil: on ? inOneHour() : undefined })}
        />
        {now.assistant !== AssistantLevel.UNSPECIFIED && (
          <ListRow
            title="Use the assistant as in the settings"
            subtitle="Now this chat has its own choice"
            onPress={() => set({ assistant: AssistantLevel.UNSPECIFIED })}
          />
        )}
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
            <ReplyLanguages
              value={now.replyLanguages}
              onChange={(replyLanguages) => set({ replyLanguages })}
            />
          </OptionRow>
          <OptionRow title="Keep messages">
            <KeepSelect
              label="Keep messages in this chat"
              same="Same"
              scope={{ [chat.target.case === "personId" ? "personId" : "teamId"]: chat.target.value }}
              value={now.keepDays}
              onChange={props.keepFor}
            />
          </OptionRow>
          {props.networks.some((n) => n.canSendFiles) && (
            <OptionRow title="Save files by itself" subtitle="Up to 10 MB">
              <Select
                label="Save files by itself"
                value={now.saveFiles}
                onChange={(saveFiles) => set({ saveFiles })}
                options={[{ label: "Same", value: SaveFiles.UNSPECIFIED }, ...fileChoices]}
              />
            </OptionRow>
          )}
          <BackgroundRow
            chat
            value={now.background}
            onChange={(background) => set({ background: background && create(BackgroundSchema, background) })}
          />
        </Card>
      </Section>
      {props.children}
    </Sheet>
  );
}

const sizes = [13, 15, 16, 18, 20, 22];

/** A menu where more than one language can be on. */
function ReplyLanguages(props: { value: string[]; onChange: (v: string[]) => void }) {
  const t = useTheme();
  const menu = useAnchor();
  const { value } = props;
  const text = value.join(" or ") || "Same";
  const known = [...new Set([...languages.map((l) => l.name), ...value])];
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
          {known.map((l) => {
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

/** The rows for the assistant and the workflows, the same for a person and for a team. */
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
