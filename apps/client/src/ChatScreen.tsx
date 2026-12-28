import { type ReactNode, useState } from "react";
import { Linking, ScrollView, View } from "react-native";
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
import { Analyze, Archive, Back, Hide, More, Next, Person, Phone, Pin, Repeat, Tag } from "./icons";
import { MessageList } from "./Messages";
import { PersonSheet } from "./PersonSheet";
import { toggleFlag } from "./prefs";
import { useTheme } from "./theme";
import { Avatar, Card, Chip, ErrorText, Glyph, IconButton, ListRow, Section, Sheet, T } from "./ui";
import { WorkflowSheet } from "./Workflows";

type Common = { networks: Network[]; chat?: Chat; onBack?: () => void };

function toggle(list: string[], id: string): string[] {
  return list.includes(id) ? list.filter((x) => x !== id) : [...list, id];
}

function Header(props: {
  title: string;
  subtitle: string;
  networks: string[];
  group?: boolean;
  onBack?: () => void;
  /** The buttons on the right side. */
  actions: ReactNode;
  /** The filters. They have their own line. */
  children?: ReactNode;
}) {
  const t = useTheme();
  return (
    <View style={{ backgroundColor: t.surface, borderBottomWidth: 1, borderColor: t.line }}>
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: 12,
          paddingLeft: props.onBack ? 4 : 16,
          paddingRight: 12,
          paddingVertical: 10,
        }}
      >
        {props.onBack && <IconButton label="Back" icon={Back} onPress={props.onBack} />}
        <Avatar name={props.title} networks={props.networks} size={42} group={props.group} />
        <View style={{ flex: 1, minWidth: 0 }}>
          <T weight="bold" size={17} lines={1} heading>
            {props.title}
          </T>
          <T size={13} muted lines={1}>
            {props.subtitle}
          </T>
        </View>
        {props.actions}
      </View>
      {props.children}
    </View>
  );
}

/** The filters scroll to the side, so that the header keeps its height. */
function Filters(props: { children: ReactNode }) {
  return (
    <ScrollView
      horizontal
      showsHorizontalScrollIndicator={false}
      style={{ flexGrow: 0 }}
      contentContainerStyle={{ gap: 6, paddingHorizontal: 16, paddingBottom: 10 }}
    >
      <View role="group" aria-label="Show" style={{ flexDirection: "row", gap: 6 }}>
        {props.children}
      </View>
    </ScrollView>
  );
}

/** Pin, archive, and hide. */
function FlagRows(props: { chat?: Chat }) {
  const { run, error } = useAction();
  const { chat } = props;
  if (!chat) return null;
  const f = chat.flags;
  return (
    <Section>
      <Card>
        <ListRow
          icon={Pin}
          title={f?.pinned ? "Unpin" : "Pin"}
          onPress={() => void run(() => toggleFlag(chat, "pinned"))}
        />
        <ListRow
          icon={Archive}
          title={f?.archived ? "Unarchive" : "Archive"}
          onPress={() => void run(() => toggleFlag(chat, "archived"))}
        />
        <ListRow
          icon={Hide}
          title={f?.hidden ? "Do not hide" : "Hide"}
          onPress={() => void run(() => toggleFlag(chat, "hidden"))}
        />
      </Card>
      <ErrorText text={error} />
    </Section>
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

const next = <Next size={18} color="#8A919C" />;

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
  const [quote, setQuote] = useState<Quoted>();
  const clear = () => {
    setNetworks([]);
    setTopicId("");
  };
  useActions([
    ...(data && data.callOptions.length > 0 ? [{ id: "call", run: () => setSheet("call") }] : []),
    { id: "more", run: () => setSheet("more") },
    { id: "person", run: () => setSheet("person") },
    { id: "analyze", run: () => setSheet("analyze") },
    { id: "workflows", run: () => setSheet("workflows") },
    ...(filterKey === "/" ? [] : [{ id: "clear-filters", run: clear }]),
    ...(known.length > 1
      ? known.map((n) => ({ id: `show:${n.id}`, run: () => setNetworks(toggle(networks, n.id)) }))
      : []),
    ...flagActions(props.chat, run),
  ]);

  return (
    <View style={{ flex: 1 }}>
      <Header
        title={props.chat?.title ?? data?.person?.name ?? ""}
        subtitle={known.map((n) => n.label).join(" and ")}
        networks={known.map((n) => n.id)}
        onBack={props.onBack}
        actions={
          <>
            <IconButton
              label="Call"
              icon={Phone}
              disabled={!data || data.callOptions.length === 0}
              onPress={() => setSheet("call")}
            />
            <IconButton label="More" icon={More} onPress={() => setSheet("more")} />
          </>
        }
      >
        {(known.length > 1 || topics.length > 0) && (
          <Filters>
            {known.length > 1 &&
              known.map((n) => (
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
        {(error ?? callError) && (
          <View style={{ paddingHorizontal: 16, paddingBottom: 10 }}>
            <ErrorText text={error ?? callError} />
          </View>
        )}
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
            onQuote={(text) => setQuote({ text })}
          />
        )}
      </View>
      <Composer
        targets={known.map((n) => ({ id: n.id, label: n.label, network: n.id }))}
        defaultTarget={data?.defaultNetwork}
        filterKey={filterKey}
        quote={quote}
        onSend={({ target, ...m }) => api.sendMessage({ personId, network: target, topicId, ...m })}
      />
      {sheet === "call" && data && (
        <Sheet title="Call with" onClose={() => setSheet(undefined)}>
          <Card>
            {data.callOptions.map((o) => (
              <ListRow
                key={o.network}
                left={<Glyph network={o.network} size={20} />}
                title={o.label}
                hint={`Call with ${o.label}`}
                subtitle={o.inApp ? "Call inside Tutti" : `The call continues in ${o.label}`}
                right={next}
                onPress={() => {
                  setSheet(undefined);
                  void run(() => (o.inApp ? startCall(personId, o) : Linking.openURL(o.handoffUrl)));
                }}
              />
            ))}
          </Card>
        </Sheet>
      )}
      {sheet === "more" && (
        <Sheet title="Chat options" onClose={() => setSheet(undefined)}>
          <Card>
            <ListRow
              icon={Analyze}
              title="Analyze with AI"
              right={next}
              onPress={() => setSheet("analyze")}
            />
            <ListRow icon={Repeat} title="Workflows" right={next} onPress={() => setSheet("workflows")} />
            <ListRow
              icon={Person}
              title="Person and topics"
              right={next}
              onPress={() => setSheet("person")}
            />
          </Card>
          <FlagRows chat={props.chat} />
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
  const [quote, setQuote] = useState<Quoted>();
  const { run, error: flagError } = useAction();
  useActions([
    { id: "more", run: () => setSheet("more") },
    { id: "analyze", run: () => setSheet("analyze") },
    { id: "workflows", run: () => setSheet("workflows") },
    ...(only.length > 0 ? [{ id: "clear-filters", run: () => setOnly([]) }] : []),
    ...flagActions(props.chat, run),
  ]);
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
      <Header
        group
        title={props.chat?.title ?? data?.title ?? ""}
        subtitle={members}
        networks={[...new Set(teams.flatMap((x) => x.members.map((m) => m.network)))]}
        onBack={props.onBack}
        actions={<IconButton label="More" icon={More} onPress={() => setSheet("more")} />}
      >
        {targets.length > 1 && (
          <Filters>
            {targets.map((x) => (
              <Chip
                key={x.id}
                label={x.label}
                hint={`Show only ${x.label}`}
                network={x.network}
                selected={only.includes(x.id)}
                onPress={() => setOnly(toggle(only, x.id))}
              />
            ))}
          </Filters>
        )}
        {(error ?? flagError) && (
          <View style={{ paddingHorizontal: 16, paddingBottom: 10 }}>
            <ErrorText text={error ?? flagError} />
          </View>
        )}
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
            onQuote={(text) => setQuote({ text })}
          />
        )}
      </View>
      <Composer
        targets={targets}
        defaultTarget={data?.defaultTeamId}
        filterKey={filterKey}
        quote={quote}
        onSend={({ target, ...m }) => api.sendTeamMessage({ teamId: target, ...m })}
      />
      {sheet === "more" && (
        <Sheet title="Chat options" onClose={() => setSheet(undefined)}>
          <Card>
            <ListRow
              icon={Analyze}
              title="Analyze with AI"
              right={next}
              onPress={() => setSheet("analyze")}
            />
            <ListRow icon={Repeat} title="Workflows" right={next} onPress={() => setSheet("workflows")} />
          </Card>
          <FlagRows chat={props.chat} />
          {teams
            .filter((x) => x.mode === TeamMode.RELAY)
            .map((x) => (
              <T key={x.id} size={13} muted>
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
