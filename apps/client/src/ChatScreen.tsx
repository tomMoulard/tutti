import { type ReactNode, useState } from "react";
import { Linking, Pressable, ScrollView, View } from "react-native";
import { AnalyzeSheet } from "./Analyze";
import { useActions } from "./actions";
import { api, useAction, useLive } from "./api";
import { Composer, type Quoted } from "./Composer";
import {
  type CallOption,
  CallState,
  ChangeKind,
  type Chat,
  type Message,
  type Network,
  TeamMode,
  type Topic,
} from "./gen/tutti/v1/tutti_pb";
import { Analysis, Archive, Hide, type Icon, More, Person, Phone, Pin, Tag, Workflow } from "./icons";
import { MessageList } from "./Messages";
import { PersonPage } from "./PersonPage";
import { chatKey, toggleFlag } from "./prefs";
import { useTheme } from "./theme";
import {
  Button,
  Card,
  Chip,
  ErrorText,
  Header,
  IconButton,
  ListRow,
  Net,
  type Press,
  Row,
  Sheet,
  T,
} from "./ui";
import { WorkflowsPage } from "./Workflows";

type Common = { networks: Network[]; chat?: Chat; onBack?: () => void };

function toggle(list: string[], id: string): string[] {
  return list.includes(id) ? list.filter((x) => x !== id) : [...list, id];
}

/** The filters scroll to the side, so that the header keeps its height. */
function Filters(props: { children: ReactNode }) {
  const t = useTheme();
  return (
    <ScrollView
      horizontal
      showsHorizontalScrollIndicator={false}
      style={{ flexGrow: 0, flexShrink: 0, borderBottomWidth: 1, borderColor: t.line }}
      contentContainerStyle={{ paddingHorizontal: 20, paddingVertical: 8 }}
    >
      <View role="group" aria-label="Show" style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
        {props.children}
      </View>
    </ScrollView>
  );
}

function Problem(props: { text?: string }) {
  return props.text ? (
    <View style={{ paddingHorizontal: 28, paddingVertical: 10 }}>
      <ErrorText text={props.text} />
    </View>
  ) : null;
}

/** Pin, archive, and hide, as three large buttons. */
function FlagTiles(props: { chat?: Chat }) {
  const t = useTheme();
  const { run, error } = useAction();
  const { chat } = props;
  if (!chat) return null;
  const f = chat.flags;
  const tile = (Icon: Icon, label: string, flag: "pinned" | "archived" | "hidden") => (
    <Pressable
      role="button"
      aria-label={label}
      onPress={() => void run(() => toggleFlag(chat, flag))}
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
    <View style={{ gap: 8 }}>
      <View style={{ flexDirection: "row", gap: 8 }}>
        {tile(Pin, f?.pinned ? "Unpin" : "Pin", "pinned")}
        {tile(Archive, f?.archived ? "Unarchive" : "Archive", "archived")}
        {tile(Hide, f?.hidden ? "Do not hide" : "Hide", "hidden")}
      </View>
      <ErrorText text={error} />
    </View>
  );
}

/** The actions of an open chat, for the keyboard and for quick access. */
function flagActions(chat: Chat | undefined, run: (f: () => Promise<unknown>) => unknown) {
  if (!chat) return [];
  return [
    { id: "pin", run: () => void run(() => toggleFlag(chat, "pinned")) },
    { id: "archive", run: () => void run(() => toggleFlag(chat, "archived")) },
    { id: "hide", run: () => void run(() => toggleFlag(chat, "hidden")) },
  ];
}

/** The hub returns a call that failed at once, with the reason. */
async function startCall(personId: string, option: CallOption) {
  const { call } = await api.startCall({ personId, network: option.network });
  if (call?.state === CallState.FAILED) throw new Error(`No call by ${option.label}: ${call.error}`);
}

export function PersonChat(props: Common & { personId: string; topics: Topic[] }) {
  const { personId, topics } = props;
  const [networks, setNetworks] = useState<string[]>([]);
  const [topicId, setTopicId] = useState("");
  const [limit, setLimit] = useState(200);
  const [sheet, setSheet] = useState<"call" | "more" | "analyze">();
  const [page, setPage] = useState<"person" | "workflows">();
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
  const [known, setKnown] = useState({ networks: mine, person: data?.person });
  if (data && data.person !== known.person) setKnown({ networks: mine, person: data.person });
  const [quote, setQuote] = useState<Quoted>();
  const clear = () => {
    setNetworks([]);
    setTopicId("");
  };
  const openPage = (to: typeof page) => {
    setSheet(undefined);
    setPage(to);
  };
  useActions([
    ...(data && data.callOptions.length > 0 ? [{ id: "call", run: () => setSheet("call") }] : []),
    { id: "more", run: () => setSheet("more") },
    { id: "person", run: () => openPage("person") },
    { id: "analyze", run: () => setSheet("analyze") },
    { id: "workflows", run: () => openPage("workflows") },
    ...(filterKey === "/" ? [] : [{ id: "clear-filters", run: clear }]),
    ...(known.networks.length > 1
      ? known.networks.map((n) => ({
          id: `show:${n.id}`,
          run: () => setNetworks(toggle(networks, n.id)),
        }))
      : []),
    ...flagActions(props.chat, run),
  ]);
  const name = props.chat?.title ?? known.person?.name ?? "";
  const address = (network: string) => {
    const all = known.person?.identities.filter((i) => i.network === network) ?? [];
    return all.length > 1 ? "The address with the latest message" : (all[0]?.address ?? "");
  };

  if (page === "person" && data) {
    return (
      <PersonPage chat={data} networks={props.networks} topics={topics} onBack={() => setPage(undefined)} />
    );
  }
  if (page === "workflows") {
    return <WorkflowsPage only={`personId/${personId}`} onBack={() => setPage(undefined)} />;
  }
  return (
    <View style={{ flex: 1 }}>
      <Header
        title={name}
        onBack={props.onBack}
        onTitle={() => openPage("person")}
        below={
          <Row gap={4} wrap={false}>
            {known.networks.map((n) => (
              <Net key={n.id} network={n.id} />
            ))}
          </Row>
        }
      >
        <IconButton
          label="Call"
          icon={Phone}
          disabled={!data || data.callOptions.length === 0}
          onPress={() => setSheet("call")}
        />
        <IconButton label="More" icon={More} onPress={() => setSheet("more")} />
      </Header>
      {(known.networks.length > 1 || topics.length > 0) && (
        <Filters>
          {known.networks.length > 1 &&
            known.networks.map((n) => (
              <Chip
                key={n.id}
                label={n.label}
                hint={`Show only ${n.label}`}
                network={n.id}
                selected={networks.includes(n.id)}
                onPress={() => setNetworks(toggle(networks, n.id))}
              />
            ))}
          {topics.map((x) => (
            <Chip
              key={x.id}
              label={x.name}
              hint={`Show only the topic ${x.name}`}
              icon={Tag}
              selected={topicId === x.id}
              onPress={() => setTopicId(topicId === x.id ? "" : x.id)}
            />
          ))}
        </Filters>
      )}
      <Problem text={error ?? callError} />
      <View style={{ flex: 1 }}>
        {data && (
          <MessageList
            messages={data.messages}
            scheduled={data.scheduled}
            hasMore={data.hasMore}
            onMore={() => setLimit(limit + 400)}
            networks={props.networks}
            topics={topics}
            onQuote={(text) => setQuote({ text })}
          />
        )}
      </View>
      <Composer
        draftKey={personId}
        to={name}
        targets={known.networks.map((n) => ({
          id: n.id,
          label: n.label,
          network: n.id,
          detail: address(n.id),
        }))}
        defaultTarget={data?.defaultNetwork}
        filterKey={filterKey}
        quote={quote}
        onSend={({ target, ...m }) => api.sendMessage({ personId, network: target, topicId, ...m })}
      />
      {sheet === "call" && data && (
        <Sheet title={`Call ${name}`} onClose={() => setSheet(undefined)}>
          <Card>
            {data.callOptions.map((o, i) => (
              <ListRow
                key={o.network}
                // The phone uses the address of the SMS network.
                left={<Net network={o.label === "Phone" ? "phone" : o.network} />}
                title={o.label}
                subtitle={o.inApp ? "In Tutti" : `The call continues in ${o.label}`}
                right={
                  <Button
                    label="Call"
                    kind={i === 0 ? "solid" : "soft"}
                    hint={`Call with ${o.label}`}
                    onPress={() => {
                      setSheet(undefined);
                      void run(() => (o.inApp ? startCall(personId, o) : Linking.openURL(o.handoffUrl)));
                    }}
                  />
                }
              />
            ))}
          </Card>
        </Sheet>
      )}
      {sheet === "more" && (
        <Sheet title={name} onClose={() => setSheet(undefined)}>
          <FlagTiles chat={props.chat} />
          <Card>
            <ListRow opens icon={Person} title="Person and topics" onPress={() => openPage("person")} />
            <ListRow opens icon={Analysis} title="Analyze with AI" onPress={() => setSheet("analyze")} />
            <ListRow opens icon={Workflow} title="Workflows" onPress={() => openPage("workflows")} />
          </Card>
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
    </View>
  );
}

export function TeamChat(props: Common & { teamId: string }) {
  const { teamId } = props;
  const [only, setOnly] = useState<string[]>([]);
  const [limit, setLimit] = useState(200);
  const [sheet, setSheet] = useState<"more" | "analyze">();
  const [workflows, setWorkflows] = useState(false);
  const filterKey = only.join();
  const { data, error } = useLive(
    `${teamId}/${filterKey}/${limit}`,
    [ChangeKind.CHAT, ChangeKind.DIRECTORY],
    () => api.getTeamChat({ teamId, onlyTeamIds: only, limit }),
  );
  const [teams, setTeams] = useState(data?.teams ?? []);
  if (data && teams !== data.teams) setTeams(data.teams);
  const [quote, setQuote] = useState<Quoted>();
  const { run, error: flagError } = useAction();
  const openWorkflows = () => {
    setSheet(undefined);
    setWorkflows(true);
  };
  useActions([
    { id: "more", run: () => setSheet("more") },
    { id: "analyze", run: () => setSheet("analyze") },
    { id: "workflows", run: openWorkflows },
    ...(only.length > 0 ? [{ id: "clear-filters", run: () => setOnly([]) }] : []),
    ...flagActions(props.chat, run),
  ]);
  const label = (id: string) => props.networks.find((n) => n.id === id)?.label ?? id;
  const targets = teams.map((x) => {
    const relay = x.mode === TeamMode.RELAY;
    const network = relay ? "" : (x.members[0]?.network ?? "");
    return {
      id: x.id,
      network,
      label: `${relay ? "All networks" : label(network)}: ${x.name}`,
      detail: relay ? "Everyone, each on their own network" : `The group ${x.name}`,
      people: relay ? x.members.length : undefined,
    };
  });
  const members = [...new Set(teams.flatMap((x) => x.members.map((m) => m.name)))].join(", ");
  const placeOf = (m: Message) =>
    m.network ? label(m.network) : (targets.find((x) => x.id === m.teamId)?.label ?? "");
  const name = props.chat?.title ?? data?.title ?? "";
  const relays = teams.filter((x) => x.mode === TeamMode.RELAY);

  if (workflows) {
    const only = props.chat ? chatKey(props.chat) : `teamId/${teamId}`;
    return <WorkflowsPage only={only} onBack={() => setWorkflows(false)} />;
  }
  return (
    <View style={{ flex: 1 }}>
      <Header title={name} subtitle={members} onBack={props.onBack}>
        <IconButton label="More" icon={More} onPress={() => setSheet("more")} />
      </Header>
      {targets.length > 1 && (
        <Filters>
          {targets.map((x) => (
            <Chip
              key={x.id}
              label={x.label}
              hint={`Show only ${x.label}`}
              network={x.network || undefined}
              selected={only.includes(x.id)}
              onPress={() => setOnly(toggle(only, x.id))}
            />
          ))}
        </Filters>
      )}
      <Problem text={error ?? flagError} />
      <View style={{ flex: 1 }}>
        {data && (
          <MessageList
            messages={data.messages}
            scheduled={data.scheduled}
            hasMore={data.hasMore}
            onMore={() => setLimit(limit + 400)}
            networks={props.networks}
            placeOf={targets.length > 1 ? placeOf : undefined}
            showSender
            onQuote={(text) => setQuote({ text })}
          />
        )}
      </View>
      <Composer
        draftKey={teamId}
        to="the team"
        targets={targets}
        defaultTarget={data?.defaultTeamId}
        filterKey={filterKey}
        quote={quote}
        onSend={({ target, ...m }) => api.sendTeamMessage({ teamId: target, ...m })}
      />
      {sheet === "more" && (
        <Sheet title={name} onClose={() => setSheet(undefined)}>
          <FlagTiles chat={props.chat} />
          <Card>
            <ListRow opens icon={Analysis} title="Analyze with AI" onPress={() => setSheet("analyze")} />
            <ListRow opens icon={Workflow} title="Workflows" onPress={openWorkflows} />
          </Card>
          {relays.map((x) => (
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
    </View>
  );
}
