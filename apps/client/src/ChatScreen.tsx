import { useState } from "react";
import { Linking, View } from "react-native";
import { AnalyzeSheet } from "./Analyze";
import { api, useAction, useLive } from "./api";
import { Composer } from "./Composer";
import {
  ChangeKind,
  type Chat,
  type ChatFlags,
  type Message,
  type Network,
  TeamMode,
  type Topic,
} from "./gen/tutti/v1/tutti_pb";
import { MessageList } from "./Messages";
import { PersonSheet } from "./PersonSheet";
import { networkColor, useTheme } from "./theme";
import { Button, ErrorText, Row, Sheet, T } from "./ui";
import { WorkflowSheet } from "./Workflows";

type Common = { networks: Network[]; enterIsSend: boolean; chat?: Chat; onBack?: () => void };

function toggle(list: string[], id: string): string[] {
  return list.includes(id) ? list.filter((x) => x !== id) : [...list, id];
}

function Header(props: { title: string; subtitle?: string; onBack?: () => void; children: React.ReactNode }) {
  const t = useTheme();
  return (
    <View
      style={{ backgroundColor: t.surface, borderBottomWidth: 1, borderColor: t.line, padding: 12, gap: 10 }}
    >
      <Row>
        {props.onBack && <Button label="Back" onPress={props.onBack} />}
        <View style={{ flexGrow: 1, flexShrink: 1 }}>
          <T bold size={19} lines={1} heading>
            {props.title}
          </T>
          {props.subtitle && (
            <T size={13} muted lines={2}>
              {props.subtitle}
            </T>
          )}
        </View>
      </Row>
      {props.children}
    </View>
  );
}

/** Pin, archive, and hide. */
function FlagButtons(props: { chat?: Chat }) {
  const { run, error } = useAction();
  const { chat } = props;
  if (!chat) return null;
  const set = (change: Partial<Pick<ChatFlags, "pinned" | "archived" | "hidden">>) => {
    const { pinned = false, archived = false, hidden = false } = chat.flags ?? {};
    void run(() =>
      api.setChatFlags({
        target: chat.target as { case: "personId"; value: string },
        flags: { pinned, archived, hidden, ...change },
      }),
    );
  };
  const f = chat.flags;
  return (
    <>
      <Button label={f?.pinned ? "Unpin" : "Pin"} onPress={() => set({ pinned: !f?.pinned })} />
      <Button label={f?.archived ? "Unarchive" : "Archive"} onPress={() => set({ archived: !f?.archived })} />
      <Button label={f?.hidden ? "Do not hide" : "Hide"} onPress={() => set({ hidden: !f?.hidden })} />
      <ErrorText text={error} />
    </>
  );
}

export function PersonChat(props: Common & { personId: string; topics: Topic[] }) {
  const { personId, topics } = props;
  const t = useTheme();
  const [networks, setNetworks] = useState<string[]>([]);
  const [topicId, setTopicId] = useState("");
  const [limit, setLimit] = useState(200);
  const [sheet, setSheet] = useState<"call" | "more" | "analyze" | "person" | "workflows">();
  const filterKey = `${networks.join()}/${topicId}`;
  const { data, error } = useLive(
    `${personId}/${filterKey}/${limit}`,
    [ChangeKind.CHAT, ChangeKind.DIRECTORY],
    () => api.getPersonChat({ personId, networks, topicId, limit }),
  );
  const { run, error: callError } = useAction();
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  const mine = props.networks.filter((n) => data?.person?.identities.some((i) => i.network === n.id));
  // The filter buttons stay on the screen while a filter loads.
  const [known, setKnown] = useState(mine);
  if (data && known.map((n) => n.id).join() !== mine.map((n) => n.id).join()) setKnown(mine);

  return (
    <View style={{ flex: 1 }}>
      <Header title={props.chat?.title ?? data?.person?.name ?? ""} onBack={props.onBack}>
        <Row>
          <View role="group" aria-label="Show">
            <Row>
              {known.length > 1 &&
                known.map((n) => (
                  <Button
                    key={n.id}
                    label={n.label}
                    hint={`Show only ${n.label}`}
                    color={networkColor(t, n.id)}
                    selected={networks.includes(n.id)}
                    onPress={() => setNetworks(toggle(networks, n.id))}
                  />
                ))}
              {topics.map((x) => (
                <Button
                  key={x.id}
                  label={x.name}
                  hint={`Show only the topic ${x.name}`}
                  selected={topicId === x.id}
                  onPress={() => setTopicId(topicId === x.id ? "" : x.id)}
                />
              ))}
            </Row>
          </View>
          <View style={{ flexGrow: 1 }} />
          <Button
            label="Call"
            disabled={!data || data.callOptions.length === 0}
            onPress={() => setSheet("call")}
          />
          <Button label="More" onPress={() => setSheet("more")} />
        </Row>
        <ErrorText text={error ?? callError} />
      </Header>
      <View style={{ flex: 1 }}>
        {data && (
          <MessageList
            messages={data.messages}
            scheduled={data.scheduled}
            hasMore={data.hasMore}
            onMore={() => setLimit(limit + 400)}
            networks={props.networks}
            topics={topics}
          />
        )}
      </View>
      <Composer
        targets={known.map((n) => ({ id: n.id, label: n.label, network: n.id }))}
        defaultTarget={data?.defaultNetwork}
        filterKey={filterKey}
        enterIsSend={props.enterIsSend}
        onSend={({ target, ...m }) => api.sendMessage({ personId, network: target, topicId, ...m })}
      />
      {sheet === "call" && data && (
        <Sheet title="Call with" onClose={() => setSheet(undefined)}>
          {data.callOptions.map((o) => (
            <Row key={o.network}>
              <Button
                label={o.inApp ? o.label : `Open ${o.label}`}
                hint={`Call with ${o.label}`}
                color={networkColor(t, o.network)}
                onPress={() => {
                  setSheet(undefined);
                  void run(() =>
                    o.inApp ? api.startCall({ personId, network: o.network }) : Linking.openURL(o.handoffUrl),
                  );
                }}
              />
              <T size={13} muted>
                {o.inApp ? "Call inside Tutti" : "The call continues in the other app"}
              </T>
            </Row>
          ))}
        </Sheet>
      )}
      {sheet === "more" && (
        <Sheet title="Chat options" onClose={() => setSheet(undefined)}>
          <Row>
            <Button label="Analyze with AI" onPress={() => setSheet("analyze")} />
            <Button label="Workflows" onPress={() => setSheet("workflows")} />
            <Button label="Person and topics" onPress={() => setSheet("person")} />
          </Row>
          <Row>
            <FlagButtons chat={props.chat} />
          </Row>
        </Sheet>
      )}
      {sheet === "analyze" && (
        <AnalyzeSheet
          scope={[...networks.map(label), ...topics.filter((x) => x.id === topicId).map((x) => x.name)].join(
            ", ",
          )}
          ask={(question) =>
            api.analyzeChat({ target: { case: "personId", value: personId }, networks, topicId, question })
          }
          onClose={() => setSheet(undefined)}
        />
      )}
      {sheet === "person" && data && (
        <PersonSheet
          chat={data}
          networks={props.networks}
          topics={topics}
          onClose={() => setSheet(undefined)}
        />
      )}
      {sheet === "workflows" && (
        <WorkflowSheet
          target={{ case: "personId", value: personId }}
          networks={known}
          onClose={() => setSheet(undefined)}
        />
      )}
    </View>
  );
}

export function TeamChat(props: Common & { teamId: string }) {
  const { teamId } = props;
  const t = useTheme();
  const [only, setOnly] = useState<string[]>([]);
  const [limit, setLimit] = useState(200);
  const [sheet, setSheet] = useState<"more" | "analyze" | "workflows">();
  const filterKey = only.join();
  const { data, error } = useLive(
    `${teamId}/${filterKey}/${limit}`,
    [ChangeKind.CHAT, ChangeKind.DIRECTORY],
    () => api.getTeamChat({ teamId, onlyTeamIds: only, limit }),
  );
  const [teams, setTeams] = useState(data?.teams ?? []);
  if (data && teams !== data.teams) setTeams(data.teams);
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  const targets = teams.map((x) => {
    const relay = x.mode === TeamMode.RELAY;
    const network = relay ? "" : (x.members[0]?.network ?? "");
    return { id: x.id, network, label: `${relay ? "All networks" : label(network)}: ${x.name}` };
  });
  const members = [...new Set(teams.flatMap((x) => x.members.map((m) => m.name)))].join(", ");
  const placeOf = (m: Message) =>
    m.network ? label(m.network) : (targets.find((x) => x.id === m.teamId)?.label ?? "");

  return (
    <View style={{ flex: 1 }}>
      <Header title={props.chat?.title ?? data?.title ?? ""} subtitle={members} onBack={props.onBack}>
        <Row>
          <View role="group" aria-label="Show">
            <Row>
              {targets.length > 1 &&
                targets.map((x) => (
                  <Button
                    key={x.id}
                    label={x.label}
                    hint={`Show only ${x.label}`}
                    color={networkColor(t, x.network)}
                    selected={only.includes(x.id)}
                    onPress={() => setOnly(toggle(only, x.id))}
                  />
                ))}
            </Row>
          </View>
          <View style={{ flexGrow: 1 }} />
          <Button label="More" onPress={() => setSheet("more")} />
        </Row>
        <ErrorText text={error} />
      </Header>
      <View style={{ flex: 1 }}>
        {data && (
          <MessageList
            messages={data.messages}
            scheduled={data.scheduled}
            hasMore={data.hasMore}
            onMore={() => setLimit(limit + 400)}
            networks={props.networks}
            placeOf={placeOf}
            showSender
          />
        )}
      </View>
      <Composer
        targets={targets}
        defaultTarget={data?.defaultTeamId}
        filterKey={filterKey}
        enterIsSend={props.enterIsSend}
        onSend={({ target, ...m }) => api.sendTeamMessage({ teamId: target, ...m })}
      />
      {sheet === "more" && (
        <Sheet title="Chat options" onClose={() => setSheet(undefined)}>
          <Row>
            <Button label="Analyze with AI" onPress={() => setSheet("analyze")} />
            <Button label="Workflows" onPress={() => setSheet("workflows")} />
          </Row>
          <Row>
            <FlagButtons chat={props.chat} />
          </Row>
          {teams
            .filter((x) => x.mode === TeamMode.RELAY)
            .map((x) => (
              <T key={x.id} size={14} muted>
                {x.name}: members on SMS or email start a message with #{x.tag} to write to the team. Their
                other messages stay private.
              </T>
            ))}
        </Sheet>
      )}
      {sheet === "analyze" && (
        <AnalyzeSheet
          scope={targets
            .filter((x) => only.includes(x.id))
            .map((x) => x.label)
            .join(", ")}
          ask={(question) =>
            api.analyzeChat({ target: { case: "teamId", value: teamId }, onlyTeamIds: only, question })
          }
          onClose={() => setSheet(undefined)}
        />
      )}
      {sheet === "workflows" && (
        <WorkflowSheet
          target={{ case: "teamId", value: teamId }}
          networks={[]}
          onClose={() => setSheet(undefined)}
        />
      )}
    </View>
  );
}
