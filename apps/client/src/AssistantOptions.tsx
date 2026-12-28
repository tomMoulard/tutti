import { create } from "@bufbuild/protobuf";
import { View } from "react-native";
import { api, useAction } from "./api";
import { levels } from "./ChatOptions";
import {
  AssistantLevel,
  type AssistantSettings,
  AssistantSettingsSchema,
  type Chat,
  type Network,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import { Check, Stop } from "./icons";
import { chatKey } from "./prefs";
import { AddChat, withRule } from "./Rules";
import { useTheme } from "./theme";
import {
  Avatar,
  Button,
  Card,
  ErrorText,
  ListRow,
  Net,
  OptionRow,
  Row,
  Section,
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
        options: {
          replyBy: c.options?.replyBy ?? "",
          alwaysNotify: c.options?.alwaysNotify ?? false,
          assistant,
        },
      }),
    );
  if (a.level === AssistantLevel.OFF) {
    return (
      <Card padded>
        <T bold>You stopped the assistant</T>
        <T muted>
          It reads nothing and writes nothing, for all networks and people. Your choices are still there.
        </T>
        <Row>
          <Button
            kind="solid"
            label="Start it again"
            onPress={() => set({ level: AssistantLevel.UNSPECIFIED })}
          />
        </Row>
      </Card>
    );
  }
  // "Off" for everywhere permits exceptions. Only the red button stops all.
  const everywhere = levels.map((l) =>
    l.value === AssistantLevel.OFF ? { ...l, value: AssistantLevel.UNSPECIFIED } : l,
  );
  const same = { label: "Same", value: AssistantLevel.UNSPECIFIED };
  const limit = a.maxMessagesADay || 20;
  return (
    <>
      <Section
        title="What it can do"
        note="Draft: it writes when you ask, and you send. Ask me: it answers each message, and you approve. On its own: it sends, and tells you."
      >
        <ErrorText text={error} />
        <Card>
          <OptionRow title="Everywhere">
            <Select
              label="Assistant everywhere"
              value={a.level}
              onChange={(level) => set({ level })}
              options={everywhere}
            />
          </OptionRow>
          {networks.map((n) => (
            <ListRow
              key={n.id}
              left={<Net network={n.id} />}
              title={n.label}
              right={
                <Select
                  label={`Assistant for ${n.label}`}
                  value={s.networkRules[n.id]?.assistant ?? AssistantLevel.UNSPECIFIED}
                  onChange={(assistant) => props.set(withRule(s, n.id, { assistant }))}
                  options={[same, ...levels]}
                />
              }
            />
          ))}
        </Card>
      </Section>
      <Section title="Exceptions for people">
        {own.length > 0 && (
          <Card>
            {own.map((c) => (
              <ListRow
                key={chatKey(c)}
                left={<Avatar name={c.title} group={c.target.case === "teamId"} size={36} />}
                title={c.title}
                right={
                  <Select
                    label={`Assistant for ${c.title}`}
                    value={c.options?.assistant ?? AssistantLevel.UNSPECIFIED}
                    onChange={(v) => setChat(c, v)}
                    options={[
                      { label: "Remove", value: AssistantLevel.UNSPECIFIED },
                      ...levels.filter(
                        (l) => c.target.case === "personId" || l.value <= AssistantLevel.DRAFT,
                      ),
                    ]}
                  />
                }
              />
            ))}
          </Card>
        )}
        <AddChat
          chats={props.chats.filter((c) => !own.includes(c))}
          onChat={(c) => setChat(c, AssistantLevel.OFF)}
        />
      </Section>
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
      <View style={{ alignItems: "flex-start" }}>
        <Button
          kind="danger"
          icon={Stop}
          label="Stop the assistant"
          onPress={() => set({ level: AssistantLevel.OFF })}
        />
      </View>
    </>
  );
}
