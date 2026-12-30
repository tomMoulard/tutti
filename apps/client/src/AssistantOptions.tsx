import { create } from "@bufbuild/protobuf";
import type { ReactNode } from "react";
import { Pressable, useWindowDimensions, View } from "react-native";
import { api, useAction } from "./api";
import { Calendars } from "./Calendars";
import { everywhere, levels } from "./ChatOptions";
import {
  AssistantLevel,
  type AssistantSettings,
  AssistantSettingsSchema,
  type Chat,
  ChatOptionsSchema,
  type Network,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import { Check, Stop } from "./icons";
import { Models } from "./Models";
import { chatKey } from "./prefs";
import { AddChat, withRule } from "./Rules";
import { useTheme } from "./theme";
import {
  Avatar,
  Button,
  Card,
  Column,
  ErrorText,
  ListRow,
  Net,
  OptionRow,
  type Press,
  Row,
  Section,
  Segments,
  Select,
  SwitchRow,
  T,
} from "./ui";

/** What the assistant can do: everywhere, for each network, and for each person. */
export function AssistantOptions(props: {
  settings: Settings;
  set: (change: Partial<Omit<Settings, "$typeName" | "$unknown">>) => void;
  networks: Network[];
  chats: Chat[];
  error: string;
}) {
  const t = useTheme();
  const { settings: s, networks } = props;
  const { run, error } = useAction();
  const a = s.assistant ?? create(AssistantSettingsSchema);
  const set = (change: Partial<AssistantSettings>) =>
    props.set({ assistant: { ...a, ...change } as AssistantSettings });
  const own = props.chats.filter((c) => c.options?.assistant);
  const setChat = (c: Chat, assistant: AssistantLevel) =>
    void run(() =>
      api.setChatOptions({
        target: c.target as { case: "personId"; value: string },
        options: { ...(c.options ?? create(ChatOptionsSchema)), assistant },
      }),
    );
  const reads = (
    <>
      <Models />
      <Calendars read={a.readCalendar} onRead={(readCalendar) => set({ readCalendar })} />
    </>
  );
  if (a.level === AssistantLevel.OFF) {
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
                  onPress={() => set({ level: AssistantLevel.UNSPECIFIED })}
                />
              </Row>
            </Card>
          </>
        }
        right={reads}
      />
    );
  }
  const same = { label: "Same", value: AssistantLevel.UNSPECIFIED };
  const limit = a.maxMessagesADay || 20;
  return (
    <Columns
      left={
        <>
          <Section
            title="What it can do"
            note="Draft: you send. Ask me: you approve. On its own: it sends and tells you."
          >
            <ErrorText text={props.error || error} />
            <Card>
              <LevelRow
                title="Everywhere"
                name="Assistant everywhere"
                value={a.level}
                onChange={(level) => set({ level })}
                options={everywhere}
              />
              {networks.map((n) => (
                <LevelRow
                  key={n.id}
                  left={<Net network={n.id} />}
                  title={n.label}
                  name={`Assistant for ${n.label}`}
                  value={s.networkRules[n.id]?.assistant ?? AssistantLevel.UNSPECIFIED}
                  onChange={(assistant) => props.set(withRule(s, n.id, { assistant }))}
                  options={[same, ...levels]}
                />
              ))}
            </Card>
          </Section>
          <Section title="Topics">
            <Card>
              <SwitchRow
                title="Sort messages by topic"
                subtitle="Only in the chats of a person where it is not off. Your model gets the new messages every few minutes."
                on={!a.noTopicSort}
                onChange={(on) => set({ noTopicSort: !on })}
              />
            </Card>
          </Section>
          <Section title="Exceptions for people">
            {own.length > 0 && (
              <Card>
                {own.map((c) => (
                  <LevelRow
                    key={chatKey(c)}
                    left={
                      <Avatar name={c.title} of={c.target} group={c.target.case === "teamId"} size={40} />
                    }
                    title={c.title}
                    name={`Assistant for ${c.title}`}
                    value={c.options?.assistant ?? AssistantLevel.UNSPECIFIED}
                    onChange={(v) => setChat(c, v)}
                    onRemove={() => setChat(c, AssistantLevel.UNSPECIFIED)}
                    options={levels.filter(
                      (l) => c.target.case === "personId" || l.value <= AssistantLevel.DRAFT,
                    )}
                  />
                ))}
              </Card>
            )}
            <AddChat
              chats={props.chats.filter((c) => !own.includes(c))}
              onChat={(c) => setChat(c, AssistantLevel.OFF)}
            />
          </Section>
        </>
      }
      right={
        <>
          <Section title="It always asks you before it">
            <Card>
              <ListRow title="Writes about a code or a password" right={<Check color={t.ink} />} />
              <ListRow title="Writes about money" right={<Check color={t.ink} />} />
              <SwitchRow
                title="Writes to someone new"
                subtitle="A person that you did not write to before"
                on={!a.allowNewPeople}
                onChange={(on) => set({ allowNewPeople: !on })}
              />
              <OptionRow title="Sends more messages in a day than">
                <Select
                  label="Messages in a day"
                  value={limit}
                  onChange={(maxMessagesADay) => set({ maxMessagesADay })}
                  options={[...new Set([5, 10, 20, 50, 100, limit])]
                    .toSorted((x, y) => x - y)
                    .map((n) => ({ label: String(n), value: n }))}
                />
              </OptionRow>
            </Card>
          </Section>
          {reads}
          <View style={{ alignItems: "flex-start" }}>
            <Button
              kind="danger"
              icon={Stop}
              label="Stop the assistant"
              onPress={() => set({ level: AssistantLevel.OFF })}
            />
          </View>
        </>
      }
    />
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

/** What the assistant can do in one place, with all its levels on the screen. */
function LevelRow(props: {
  title: string;
  /** Read by a screen reader before each level. */
  name: string;
  left?: ReactNode;
  value: AssistantLevel;
  options: { label: string; value: AssistantLevel }[];
  onChange: (level: AssistantLevel) => void;
  onRemove?: () => void;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const { onRemove } = props;
  const remove = onRemove && (
    <Pressable
      role="button"
      aria-label={`Remove the exception for ${props.title}`}
      onPress={onRemove}
      hitSlop={8}
      style={({ pressed, hovered }: Press) => ({
        alignSelf: phone ? "center" : "flex-start",
        paddingHorizontal: 6,
        marginHorizontal: -6,
        borderRadius: 8,
        backgroundColor: pressed ? t.pressed : hovered ? t.soft : "transparent",
      })}
    >
      <T size={14} muted>
        Remove
      </T>
    </Pressable>
  );
  return (
    <View
      role="group"
      aria-label={props.name}
      style={{
        flexDirection: phone ? "column" : "row",
        flexWrap: phone ? "nowrap" : "wrap",
        alignItems: phone ? "stretch" : "center",
        gap: phone ? 10 : 12,
        paddingHorizontal: 16,
        paddingVertical: 10,
      }}
    >
      <View
        style={{
          flexGrow: 1,
          flexShrink: 1,
          // A larger text puts the levels below the name, before it cuts the name.
          flexBasis: phone ? "auto" : 146 * t.scale,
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
          {!phone && remove}
        </View>
        {phone && remove}
      </View>
      <View style={{ alignSelf: phone ? "flex-start" : "center", maxWidth: "100%" }}>
        <Segments
          // Five levels have less space, so that they fit in one row of a phone.
          side={props.options.length < 5 ? 13 : phone ? 8 : 10}
          value={props.value}
          onChange={props.onChange}
          options={props.options.map((o) => ({ ...o, hint: `${props.name}: ${o.label}` }))}
        />
      </View>
    </View>
  );
}
