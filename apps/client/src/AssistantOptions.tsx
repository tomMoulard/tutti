import { create } from "@bufbuild/protobuf";
import { type ReactNode, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { api, useAction } from "./api";
import {
  AssistantLevel,
  type AssistantSettings,
  AssistantSettingsSchema,
  type Chat,
  type ChatOptions,
  ChatOptionsSchema,
  type Network,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import { Check, Stop } from "./icons";
import {
  Avatar,
  Button,
  Card,
  Column,
  ErrorText,
  Field,
  ListRow,
  Net,
  Row,
  Section,
  Segments,
  Sheet,
  Switch,
  SwitchRow,
  T,
  Tap,
} from "./kit";
import {
  dailyLimit,
  everywhere,
  isStopped,
  levelEverywhere,
  levelIn,
  levels,
  readsByItself,
  shownLevel,
  withAssistant,
  withDrafts,
  withLevel,
} from "./levels";
import { Models } from "./Models";
import { chatKey } from "./prefs";
import { withRule } from "./Rules";
import type { SetOptions } from "./Settings";
import { sizes, useTheme } from "./theme";

/** What the assistant does when a message arrives: everywhere, for each network, and for each person. */
export function AssistantOptions(props: {
  settings: Settings;
  set: SetOptions;
  networks: Network[];
  chats: Chat[];
  error: string;
}) {
  const { settings: s, networks, set } = props;
  const a = s.assistant ?? create(AssistantSettingsSchema);
  const change = (value: Partial<AssistantSettings>) => set((now) => withAssistant(now, value));
  const models = (
    <Models
      drafts={isStopped(s) ? undefined : levelEverywhere(s) !== AssistantLevel.UNSPECIFIED}
      onDrafts={(on) => set(withDrafts(on))}
    />
  );
  if (isStopped(s)) {
    return (
      <Columns
        left={
          <>
            <ErrorText text={props.error} />
            <Card padded>
              <T bold>You stopped the assistant</T>
              <T muted>
                It reads nothing and writes nothing, for all networks and people. Your choices are still
                there.
              </T>
              <Row>
                <Button
                  space="roomy"
                  kind="solid"
                  label="Start it again"
                  onPress={() => set(withLevel(AssistantLevel.UNSPECIFIED))}
                />
              </Row>
            </Card>
          </>
        }
        right={models}
      />
    );
  }
  return (
    <Columns
      left={
        <>
          <Section
            title="When a message arrives"
            note="A draft waits in the chat until you send it. A reply is sent for you, and the assistant tells you. Its buttons work in every chat, whatever you choose here."
          >
            <ErrorText text={props.error} />
            <Card lineRoom>
              <LevelRow title="Everywhere" name="Assistant everywhere">
                <Levels
                  name="Assistant everywhere"
                  value={levelEverywhere(s)}
                  onChange={(level) => set(withLevel(level))}
                  options={everywhere}
                />
              </LevelRow>
              {inOrder(networks, s.networkOrder).map((n) => (
                <NetworkLevel key={n.id} network={n} settings={s} set={set} />
              ))}
            </Card>
          </Section>
          <Exceptions settings={s} chats={props.chats} />
        </>
      }
      right={
        <>
          <Limits assistant={a} change={change} />
          {models}
          <View style={{ alignItems: "flex-start" }}>
            <Button
              space="roomy"
              kind="danger"
              icon={Stop}
              label="Stop the assistant"
              onPress={() => set(withLevel(AssistantLevel.OFF))}
            />
          </View>
        </>
      }
    />
  );
}

/** Slack comes after SMS on this page, until the user makes an own order. */
function inOrder(networks: Network[], own: string[]): Network[] {
  if (own.length > 0) return networks;
  const first = ["whatsapp", "sms", "slack"];
  return networks.toSorted((a, b) => Number(first.includes(b.id)) - Number(first.includes(a.id)));
}

function NetworkLevel(props: { network: Network; settings: Settings; set: SetOptions }) {
  const { network: n, settings: s } = props;
  const name = `Assistant for ${n.label}`;
  const setLevel = (assistant: AssistantLevel) => props.set((now) => withRule(now, n.id, { assistant }));
  return (
    <LevelRow left={<Net network={n.id} />} title={n.label} name={name}>
      <Levels name={name} value={shownLevel(levelIn(s, n.id))} onChange={setLevel} options={levels} />
    </LevelRow>
  );
}

function Exceptions(props: { settings: Settings; chats: Chat[] }) {
  const { run, error } = useAction();
  const [edited, setEdited] = useState<Chat>();
  const own = props.chats.filter((c) => c.options?.assistant || c.options?.assistantLimit);
  const change = (c: Chat, value: Partial<ChatOptions>) =>
    run(() =>
      api.setChatOptions({
        target: c.target as { case: "personId"; value: string },
        options: { ...(c.options ?? create(ChatOptionsSchema)), ...value },
      }),
    );
  return (
    <Section title="Exceptions for people">
      <ErrorText text={error} />
      {own.length === 0 ? (
        <T size={14} muted>
          Add one from the options of a chat.
        </T>
      ) : (
        <Card lineRoom>
          {own.map((c) => {
            const name = `Assistant for ${c.title}`;
            const isTeam = c.target.case === "teamId";
            return (
              <LevelRow
                key={chatKey(c)}
                left={<Avatar name={c.title} of={c.target} group={isTeam} size={40} />}
                title={c.title}
                name={name}
                small={isTeam}
                note={c.options?.assistantLimit}
                onTitle={{ hint: `Exception for ${c.title}`, press: () => setEdited(c) }}
              >
                {isTeam ? (
                  <Switch
                    label={`${name}: read it by itself`}
                    on={readsByItself(props.settings, c.lastNetwork, c.options)}
                    onChange={(on) =>
                      void change(c, { assistant: on ? AssistantLevel.DRAFT : AssistantLevel.OFF })
                    }
                  />
                ) : (
                  <Levels
                    name={name}
                    value={shownLevel(levelIn(props.settings, c.lastNetwork, c.options))}
                    onChange={(assistant) => void change(c, { assistant })}
                    options={levels}
                  />
                )}
              </LevelRow>
            );
          })}
        </Card>
      )}
      {edited && (
        <ExceptionSheet
          chat={edited}
          onChange={(value) => change(edited, value)}
          error={error}
          onClose={() => setEdited(undefined)}
        />
      )}
    </Section>
  );
}

/** The limit in words of one exception, and the way to remove it. */
function ExceptionSheet(props: {
  chat: Chat;
  error: string;
  onChange: (value: Partial<ChatOptions>) => Promise<boolean>;
  onClose: () => void;
}) {
  const { chat, onClose } = props;
  const [limit, setLimit] = useState(chat.options?.assistantLimit ?? "");
  const change = (value: Partial<ChatOptions>) => void props.onChange(value).then((ok) => ok && onClose());
  const isPerson = chat.target.case === "personId";
  return (
    <Sheet title={`Exception for ${chat.title}`} onClose={onClose}>
      {isPerson && (
        <>
          <Field
            label="What it may say"
            placeholder="For example: may say you will call"
            maxLength={200}
            value={limit}
            onChangeText={setLimit}
          />
          <T size={14} muted>
            The assistant says nothing outside of this limit when it writes by itself.
          </T>
        </>
      )}
      <ErrorText text={props.error} />
      <Row>
        {isPerson && (
          <Button kind="solid" label="Save the limit" onPress={() => change({ assistantLimit: limit })} />
        )}
        <Button
          label="Remove the exception"
          onPress={() => change({ assistant: AssistantLevel.UNSPECIFIED, assistantLimit: "" })}
        />
      </Row>
    </Sheet>
  );
}

function Limits(props: {
  assistant: AssistantSettings;
  change: (value: Partial<AssistantSettings>) => void;
}) {
  const t = useTheme();
  const { assistant: a, change } = props;
  const low = sizes.row - 1; // The line of the card is a part of the row.
  return (
    <Section title="It always asks you before it">
      <Card lineRoom>
        <ListRow height={low} title="Shares a code or a password" right={<Check color={t.ink} />} />
        <ListRow height={low} title="Talks about money" right={<Check color={t.ink} />} />
        <SwitchRow
          title="Writes to someone new"
          on={!a.allowNewPeople}
          onChange={(on) => change({ allowNewPeople: !on })}
        />
        <SwitchRow
          title={`Sends more than ${dailyLimit(a)} messages a day`}
          on={!a.allowManyMessages}
          onChange={(on) => change({ allowManyMessages: !on })}
        />
      </Card>
    </Section>
  );
}

/** The space between two sections of this page. */
export const assistantGap = (phone: boolean) => (phone ? 20 : 28);

/** Two columns, or one below the other when the page is narrow. */
function Columns(props: { left: ReactNode; right: ReactNode }) {
  const gap = assistantGap(useWindowDimensions().width < 600);
  return (
    <>
      <Column width={448} grow={1.4} gap={gap}>
        {props.left}
      </Column>
      <Column width={320} gap={gap}>
        {props.right}
      </Column>
    </>
  );
}

function Levels(props: {
  /** Read by a screen reader before each level. */
  name: string;
  value: AssistantLevel;
  options: { label: string; value: AssistantLevel }[];
  onChange: (level: AssistantLevel) => void;
}) {
  // On a phone, the levels share the complete row, and no device writes them on two lines.
  const narrow = useWindowDimensions().width < 600;
  return (
    <Segments
      high="button"
      side={narrow ? 10 : 13}
      value={props.value}
      onChange={props.onChange}
      options={props.options.map((o) => ({ ...o, hint: `${props.name}: ${o.label}` }))}
    />
  );
}

/** One place of the assistant. On a phone, its control is below the name. */
function LevelRow(props: {
  title: string;
  /** Read by a screen reader. */
  name: string;
  left?: ReactNode;
  note?: string;
  /** Makes the name a button. */
  onTitle?: { hint: string; press: () => void };
  /** The control stays beside the name on a phone. */
  small?: boolean;
  children: ReactNode;
}) {
  const t = useTheme();
  const narrow = useWindowDimensions().width < 600 && !props.small;
  const { onTitle } = props;
  const name = (
    <>
      <T weight="medium" lines={1}>
        {props.title}
      </T>
      {props.note ? (
        <T size={14} muted>
          {props.note}
        </T>
      ) : null}
    </>
  );
  return (
    <View
      role="group"
      aria-label={props.name}
      style={{
        flexDirection: narrow ? "column" : "row",
        flexWrap: narrow ? "nowrap" : "wrap",
        alignItems: narrow ? "stretch" : "center",
        gap: narrow ? 10 : 12,
        paddingHorizontal: 16,
        paddingVertical: 10,
      }}
    >
      <View
        style={{
          flexGrow: 1,
          flexShrink: 1,
          // A larger text puts the levels below the name, before it cuts the name.
          flexBasis: narrow ? "auto" : 146 * t.scale,
          minWidth: 0,
          flexDirection: "row",
          alignItems: "center",
          gap: 12,
        }}
      >
        {props.left}
        <View style={{ flex: 1, minWidth: 0 }}>
          {onTitle ? (
            <Tap
              corner="inner"
              label={onTitle.hint}
              onPress={onTitle.press}
              style={{ paddingHorizontal: 6, marginHorizontal: -6 }}
            >
              {name}
            </Tap>
          ) : (
            name
          )}
        </View>
      </View>
      <View style={{ alignSelf: narrow ? "flex-start" : "center", maxWidth: "100%" }}>{props.children}</View>
    </View>
  );
}
