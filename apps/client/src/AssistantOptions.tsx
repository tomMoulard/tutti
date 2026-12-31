import { create } from "@bufbuild/protobuf";
import { type ReactNode, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { api, useAction } from "./api";
import { Calendars } from "./Calendars";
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
import { Check, Stop, Trash } from "./icons";
import {
  Avatar,
  Button,
  Card,
  Column,
  ErrorText,
  Field,
  ListRow,
  Net,
  OptionRow,
  Row,
  Section,
  Segments,
  Select,
  Sheet,
  Switch,
  SwitchRow,
  T,
  Tap,
} from "./kit";
import {
  everywhere,
  isStopped,
  levelEverywhere,
  levelIn,
  levels,
  readsByItself,
  readsNote,
  shownLevel,
  withAssistant,
  withDrafts,
  withLevel,
} from "./levels";
import { Models } from "./Models";
import { chatKey } from "./prefs";
import { AddChat, withRule } from "./Rules";
import type { SetOptions } from "./Settings";
import { useTalk } from "./talk";
import { useTheme } from "./theme";

function ClearTalk() {
  const { data } = useTalk();
  const { run, error, busy } = useAction();
  return (
    <Section title="Your conversation with the assistant">
      <ErrorText text={error} />
      <Row>
        <Button
          icon={Trash}
          label="Clear the conversation"
          disabled={busy || !data?.messages.length}
          onPress={() => void run(() => api.clearAssistantMessages({}))}
        />
      </Row>
    </Section>
  );
}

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
  const models = <Models onDrafts={a.level ? undefined : (on) => set(withDrafts(on))} />;
  const rest = (
    <>
      <Calendars read={a.readCalendar} onRead={(readCalendar) => change({ readCalendar })} />
      <ClearTalk />
    </>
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
                  kind="solid"
                  label="Start it again"
                  onPress={() => set(withLevel(AssistantLevel.UNSPECIFIED))}
                />
              </Row>
            </Card>
          </>
        }
        right={
          <>
            {models}
            {rest}
          </>
        }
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
            <Card>
              <LevelRow title="Everywhere" name="Assistant everywhere" note={readsNote(a.level)}>
                <Levels
                  name="Assistant everywhere"
                  value={levelEverywhere(s)}
                  onChange={(level) => set(withLevel(level))}
                  options={everywhere}
                />
              </LevelRow>
              {networks.map((n) => (
                <NetworkLevel key={n.id} network={n} settings={s} set={set} />
              ))}
            </Card>
          </Section>
          <Section title="Topics">
            <Card>
              <SwitchRow
                title="Sort messages by topic"
                subtitle="Only in the chats of a person that it can read by itself. Your model gets the new messages every few minutes."
                on={!a.noTopicSort}
                onChange={(on) => change({ noTopicSort: !on })}
              />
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
              kind="danger"
              icon={Stop}
              label="Stop the assistant"
              onPress={() => set(withLevel(AssistantLevel.OFF))}
            />
          </View>
          {rest}
        </>
      }
    />
  );
}

function NetworkLevel(props: { network: Network; settings: Settings; set: SetOptions }) {
  const { network: n, settings: s } = props;
  const name = `Assistant for ${n.label}`;
  const setLevel = (assistant: AssistantLevel) => props.set((now) => withRule(now, n.id, { assistant }));
  return (
    <LevelRow
      left={<Net network={n.id} />}
      title={n.label}
      name={name}
      note={readsNote(s.networkRules[n.id]?.assistant)}
      below={
        s.networkRules[n.id]?.assistant
          ? {
              text: "As everywhere",
              hint: `${name}: as everywhere`,
              onPress: () => setLevel(AssistantLevel.UNSPECIFIED),
            }
          : undefined
      }
    >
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
    <Section
      title="Exceptions for people"
      note={own.length > 0 ? "“Reset this page” does not change them." : undefined}
    >
      <ErrorText text={error} />
      {own.length > 0 && (
        <Card>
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
                note={isTeam ? undefined : readsNote(c.options?.assistant)}
                below={{
                  text: c.options?.assistantLimit || (isTeam ? "Reads it by itself" : "Limit or remove"),
                  hint: `Exception for ${c.title}`,
                  onPress: () => setEdited(c),
                }}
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
      <AddChat
        chats={props.chats.filter((c) => !own.includes(c))}
        onChat={(c) => void change(c, { assistant: AssistantLevel.OFF })}
      />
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
  const limit = a.maxMessagesADay || 20;
  return (
    <Section title="It always asks you before it">
      <Card>
        <ListRow title="Shares a code or a password" right={<Check color={t.ink} />} />
        <ListRow title="Talks about money" right={<Check color={t.ink} />} />
        <SwitchRow
          title="Writes to someone new"
          on={!a.allowNewPeople}
          onChange={(on) => change({ allowNewPeople: !on })}
        />
        <OptionRow title={`Sends more than ${limit} messages a day`} name="Sends more messages a day">
          <Row wrap={false}>
            {!a.allowManyMessages && (
              <Select
                label="Messages in a day"
                value={limit}
                onChange={(maxMessagesADay) => change({ maxMessagesADay })}
                options={[...new Set([5, 10, 20, 50, 100, limit])]
                  .toSorted((x, y) => x - y)
                  .map((n) => ({ label: String(n), value: n }))}
              />
            )}
            <Switch
              label="Sends more messages a day"
              on={!a.allowManyMessages}
              onChange={(on) => change({ allowManyMessages: !on })}
            />
          </Row>
        </OptionRow>
      </Card>
    </Section>
  );
}

/** Two columns, or one below the other when the page is narrow. */
const Columns = (props: { left: ReactNode; right: ReactNode }) => (
  <>
    <Column width={448} grow={1.4} gap={28}>
      {props.left}
    </Column>
    <Column width={320} gap={28}>
      {props.right}
    </Column>
  </>
);

function Levels(props: {
  /** Read by a screen reader before each level. */
  name: string;
  value: AssistantLevel;
  options: { label: string; value: AssistantLevel }[];
  onChange: (level: AssistantLevel) => void;
}) {
  // On a phone, the three levels fit in one row, whatever font the phone draws.
  const narrow = useWindowDimensions().width < 600;
  return (
    <Segments
      side={narrow ? 6 : 13}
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
  /** A small button below the title. */
  below?: { text: string; hint: string; onPress: () => void };
  /** The control stays beside the name on a phone. */
  small?: boolean;
  children: ReactNode;
}) {
  const t = useTheme();
  const narrow = useWindowDimensions().width < 600 && !props.small;
  const { below } = props;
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
          <T weight="medium" lines={1}>
            {props.title}
          </T>
          {props.note && (
            <T size={14} muted>
              {props.note}
            </T>
          )}
          {below && (
            <Tap
              corner="inner"
              label={below.hint}
              onPress={below.onPress}
              hitSlop={8}
              style={{ alignSelf: "flex-start", paddingHorizontal: 6, marginHorizontal: -6 }}
            >
              <T size={14} muted>
                {below.text}
              </T>
            </Tap>
          )}
        </View>
      </View>
      <View style={{ alignSelf: narrow ? "flex-start" : "center", maxWidth: "100%" }}>{props.children}</View>
    </View>
  );
}
