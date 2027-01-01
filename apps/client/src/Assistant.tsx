import { timestampMs } from "@bufbuild/protobuf/wkt";
import { type ComponentRef, Fragment, useContext, useEffect, useRef, useState } from "react";
import { ScrollView, useWindowDimensions, View } from "react-native";
import { Approval, useWorkflows, type Waits, waitingRuns } from "./Approval";
import { MessagesToCheck, Summary } from "./AssistantCards";
import { api, useAction } from "./api";
import { pickFiles, uploadedId, useOneUpload } from "./files";
import type { AssistantMessage, Chat, Network, Workflow } from "./gen/tutti/v1/tutti_pb";
import { Settings as SettingsIcon } from "./icons";
import {
  Button,
  Card,
  Chip,
  ChipRow,
  ErrorText,
  Header,
  IconButton,
  Row,
  Separator,
  Sheet,
  SheetButtons,
  T,
} from "./kit";
import { usesChat } from "./levels";
import { useModels } from "./Models";
import { firstName, names } from "./names";
import { PrefsContext } from "./prefs";
import { AssistantBar, Lines, Said, useTalk } from "./talk";
import { day, time, withYourClock } from "./time";
import { idOf, WhichChats, WhichChatsButton } from "./WhichChats";
import { chatName, summary, toForm } from "./workflow";

/** Questions that the user asks with one press. The last one names some of the chats. */
function ideas(chats: Chat[]): string[] {
  const people = chats.filter(
    (c) =>
      c.target.case === "personId" &&
      c.lastAt &&
      /\p{L}/u.test(c.title) &&
      c.identities.some((i) => i.network === c.lastNetwork && !i.noReply && !i.blocked),
  );
  const late = names(people.slice(0, 3).map((c) => firstName(c.title)));
  return [
    "What did I miss?",
    "Draft replies to all unread messages",
    ...(late ? [`Tell ${late} I am 15 minutes late`] : []),
  ];
}

/** The messages, each with the approvals that came after it. An approval is below the notice of its own run. */
function withApprovals(messages: AssistantMessage[], waiting: Waits[]) {
  const madeAt = (w: Waits) => (w.run.createdAt ? timestampMs(w.run.createdAt) : 0);
  const rows = messages.map((message) => ({ message, waits: [] as Waits[] }));
  const first: Waits[] = [];
  for (const w of waiting.toSorted((a, b) => madeAt(a) - madeAt(b))) {
    const at = (r: (typeof rows)[number]) => (r.message.at ? timestampMs(r.message.at) : 0);
    const notice = (r: (typeof rows)[number]) =>
      r.message.hasTimes && r.message.workflowName === w.run.workflowName && at(r) >= madeAt(w);
    const row = rows.find(notice) ?? rows.findLast((r) => at(r) <= madeAt(w));
    (row?.waits ?? first).push(w);
  }
  return { first, rows };
}

/** The conversation with the assistant. Nobody else sees it. */
export function AssistantPage(props: {
  chats: Chat[];
  networks: Network[];
  onBack?: () => void;
  onSettings: () => void;
  onOpen: (target: Chat["target"]) => void;
  /** The first text of the field. The user sends it. */
  start?: string;
  /** Opens the editor of a workflow. */
  onEdit: (workflowId: string) => void;
}) {
  const phone = useWindowDimensions().width < 600;
  const settings = useContext(PrefsContext);
  const readable = props.chats.filter((c) => usesChat(settings, c));
  const [without, setWithout] = useState(new Set<string>());
  const [chooses, setChooses] = useState(false);
  const chosen = readable.filter((c) => !without.has(idOf(c)));
  const { data, error } = useTalk();
  const { inUse: ready } = useModels();
  const { data: workflows } = useWorkflows();
  const [text, setText] = useState(props.start ?? "");
  const { run, error: askError, busy } = useAction();
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  const messages = data?.messages ?? [];
  const waiting = waitingRuns(workflows);
  const { first, rows } = withApprovals(messages, waiting);
  const approvals = (list: Waits[]) =>
    list.map((w) => (
      <Card key={w.run.id} style={{ width: "100%", maxWidth: 520 }}>
        <Approval waits={w} networks={props.networks} />
      </Card>
    ));
  useEffect(() => {
    const timer = setTimeout(() => scroll.current?.scrollToEnd({ animated: false }), 0);
    return () => clearTimeout(timer);
  }, [messages.length, waiting.length, busy]);
  const picture = useOneUpload();
  const ask = (body: string) => {
    if (busy) return;
    setText("");
    setChooses(false);
    void run(async () => {
      const fileId = picture.file && (await uploadedId(picture.file));
      await api.askAssistant({
        body: body.trim(),
        fileId,
        chats: chosen.length < readable.length ? { chatIds: chosen.map(idOf) } : undefined,
      });
      picture.clear();
      const { messages } = await api.listAssistantMessages({});
      if (!messages.at(-1)?.asksWho) return;
      setText(body);
      setChooses(true);
    }).then((ok) => {
      if (!ok) setText((now) => now || body); // The user does not write it again.
    });
  };
  const draftReplies = (chatIds: string[]) =>
    void run(() => api.askAssistant({ draftReplies: true, chats: { chatIds } }));
  return (
    <View style={{ flex: 1 }}>
      <Header title="Assistant" subtitle="Reads your chats. Asks before it sends." onBack={props.onBack}>
        <IconButton label="Options of the assistant" icon={SettingsIcon} onPress={props.onSettings} />
      </Header>
      <ScrollView
        ref={scroll}
        style={{ flex: 1 }}
        contentContainerStyle={{ padding: phone ? 16 : 28, gap: 14, flexGrow: 1 }}
      >
        <ErrorText text={error} />
        {data && messages.length === 0 && (
          <View style={{ flex: 1, alignItems: "center", justifyContent: "center", gap: 14 }}>
            <T bold size={20}>
              Ask about your messages
            </T>
            {(!ready || readable.length === 0) && (
              <>
                <T muted style={{ textAlign: "center", maxWidth: 420 }}>
                  {ready
                    ? "The assistant answers from the chats where it writes a draft or sends a reply. Select them in the settings."
                    : "The assistant needs a model. Add one in the settings."}
                </T>
                <Button space="roomy" kind="solid" label="Open the settings" onPress={props.onSettings} />
              </>
            )}
          </View>
        )}
        <View role="log" aria-label="Conversation with the assistant" style={{ gap: 14 }}>
          {messages.length > 0 && <ClearTalk />}
          {approvals(first)}
          {rows.map(({ message: m, waits }, i) => (
            <Fragment key={m.id}>
              {day(messages[i - 1]?.at) !== day(m.at) && <Separator text={day(m.at)} />}
              <Said
                body={m.hasTimes ? withYourClock(m.body) : m.body}
                fromMe={m.fromMe}
                at={time(m.at)}
                // The card below the time names the workflow.
                by={m.hasTimes ? undefined : m.workflowName}
                picture={m.file}
              />
              {m.inShort && (
                <Summary
                  of={m.inShort}
                  chats={props.chats}
                  networks={props.networks}
                  busy={busy}
                  onOpen={props.onOpen}
                  onDraft={draftReplies}
                />
              )}
              {m.batch && (
                <MessagesToCheck message={m} batch={m.batch} chats={props.chats} networks={props.networks} />
              )}
              {m.workflowId !== "" && (
                <Proposal
                  workflow={workflows?.workflows.find((w) => w.id === m.workflowId)}
                  known={Boolean(workflows)}
                  chats={props.chats}
                  networks={props.networks}
                  onEdit={() => props.onEdit(m.workflowId)}
                />
              )}
              {approvals(waits)}
            </Fragment>
          ))}
          {busy && <Said body="I read your messages." fromMe={false} at="" />}
        </View>
      </ScrollView>
      <AssistantBar
        text={text}
        onText={setText}
        placeholder="Ask, draft replies, or write to several people"
        busy={busy}
        error={askError}
        picture={{
          file: picture.file,
          onSelect: () => pickFiles(picture.select, { only: "image/png,image/jpeg" }),
          onRemove: picture.clear,
          onRetry: picture.retry,
        }}
        above={
          <>
            {chooses && (
              <WhichChats
                chats={readable}
                without={without}
                onChange={setWithout}
                onClose={() => setChooses(false)}
              />
            )}
            <View role="group" aria-label="Ideas">
              <ChipRow one side={0}>
                {ideas(readable).map((i) => (
                  <Chip key={i} label={i} long onPress={() => ask(i)} />
                ))}
              </ChipRow>
            </View>
          </>
        }
        start={
          <WhichChatsButton
            count={chosen.length}
            all={chosen.length === readable.length}
            open={chooses}
            onPress={() => setChooses(!chooses)}
          />
        }
        onAsk={ask}
      />
    </View>
  );
}

/** Removes all the messages of the conversation, after a question. */
function ClearTalk() {
  const [asks, setAsks] = useState(false);
  const { run, error, busy } = useAction();
  return (
    <>
      <View style={{ alignItems: "center", marginTop: -14 }}>
        <Button kind="quiet" small label="Clear the conversation" onPress={() => setAsks(true)} />
      </View>
      {asks && (
        <Sheet title="Clear the conversation?" onClose={() => setAsks(false)}>
          <T>Your questions and the answers of the assistant go. Your chats stay as they are.</T>
          <ErrorText text={error} />
          <SheetButtons>
            <Button label="Cancel" onPress={() => setAsks(false)} />
            <Button
              kind="danger"
              label="Clear"
              disabled={busy}
              onPress={() =>
                void run(() => api.clearAssistantMessages({})).then((ok) => ok && setAsks(false))
              }
            />
          </SheetButtons>
        </Sheet>
      )}
    </>
  );
}

/** A workflow that the assistant made. */
function Proposal(props: {
  workflow?: Workflow;
  known: boolean;
  chats: Chat[];
  networks: Network[];
  onEdit: () => void;
}) {
  const { workflow: w } = props;
  const { run, error, busy } = useAction();
  if (!w) {
    return props.known ? (
      <T size={13} muted>
        This workflow does not exist now.
      </T>
    ) : null;
  }
  const turn = (enabled: boolean) => void run(() => api.saveWorkflow({ workflow: { ...w, enabled } }));
  const form = toForm(w);
  return (
    <View role="region" aria-label={`Workflow ${w.name}`} style={{ width: "100%", maxWidth: 480 }}>
      <Card padded>
        <View>
          <T bold>New workflow: {w.name}</T>
          <T size={14} muted>
            {w.enabled ? "It is on" : "Off until you turn it on"}
          </T>
        </View>
        <Lines of={summary(form, chatName(form, props.chats), props.networks)} />
        <Row>
          {w.enabled ? (
            <Button space="roomy" label="Turn it off" disabled={busy} onPress={() => turn(false)} />
          ) : (
            <Button
              space="roomy"
              kind="solid"
              label="Turn it on"
              disabled={busy}
              onPress={() => turn(true)}
            />
          )}
          <Button space="roomy" label="Change the steps" onPress={props.onEdit} />
        </Row>
        <ErrorText text={error} />
      </Card>
    </View>
  );
}
