import { create } from "@bufbuild/protobuf";
import { type ComponentRef, useEffect, useRef, useState } from "react";
import { ScrollView, useWindowDimensions, View } from "react-native";
import { api, useAction } from "./api";
import {
  AssistantMessageSchema,
  type Chat,
  type Network,
  type Workflow,
  WorkflowResult,
  WorkflowSchema,
} from "./gen/tutti/v1/tutti_pb";
import { Button, Card, ErrorText, Header, ListRow, Row, Section, Sheet, SheetButtons, T } from "./kit";
import { TestSheet } from "./TestSheet";
import { AssistantBar, Lines, Said } from "./talk";
import { useWholeWindow } from "./whole";
import { canTest, chatName, type Form, newForm, resultOf, summary, toForm, toWorkflow } from "./workflow";

const ideas = [
  { title: "Answer couriers", text: "When a courier writes, say where to leave it" },
  { title: "Say happy birthday", text: "On the day, write a message for me to check" },
  { title: "Catch up on a team chat", text: "Every Friday, write me what I missed" },
];

/** wrote: the first draft came with this answer. The draft on the screen says more than it. */
type Turn = { body: string; fromMe: boolean; wrote?: boolean };

/** A new workflow is off until the user turns it on. */
const toDraft = (f: Form) => create(WorkflowSchema, toWorkflow({ ...f, enabled: f.id !== "" && f.enabled }));

type Props = {
  /** The workflow that changes. */
  start?: Form;
  /** The chat of the page. A new workflow is for it, when the user names no other one. */
  chat?: Chat;
  chats: Chat[];
  networks: Network[];
  /** Opens the editor, without steps when the user builds the workflow alone. */
  onEdit: (f?: Form) => void;
  onSaved: () => void;
  onBack: () => void;
};

/** The assistant writes a workflow, or changes one. Nothing is saved before the user says it. */
export function NewWorkflow(props: Props) {
  const [round, setRound] = useState(0);
  // The way back to the ideas keeps the model, so no text goes to a different company.
  const [model, setModel] = useState("");
  return (
    <Conversation
      key={round}
      {...props}
      model={model}
      onModel={setModel}
      onAgain={() => setRound(round + 1)}
    />
  );
}

function Conversation(
  props: Props & {
    /** Empty for the model in use. */
    model: string;
    onModel: (id: string) => void;
    /** The way back from a new workflow to the ideas. */
    onAgain: () => void;
  },
) {
  const { start } = props;
  const phone = useWindowDimensions().width < 600;
  const [talk, setTalk] = useState<Turn[]>([]);
  const [first] = useState(start && toDraft(start));
  const [draft, setDraft] = useState(first);
  const [leaves, setLeaves] = useState(false);
  const [text, setText] = useState("");
  const { run, error, busy } = useAction();
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  useEffect(() => {
    if (talk.length === 0) return;
    const timer = setTimeout(() => scroll.current?.scrollToEnd({ animated: false }), 0);
    return () => clearTimeout(timer);
  }, [talk.length]);
  const ofChat = props.chat && toDraft(newForm(props.chat));
  const ask = (body: string) => {
    const asked = [...talk, { body: body.trim(), fromMe: true }];
    setTalk(asked);
    setText("");
    void run(async () => {
      const { answer, workflow } = await api.draftWorkflow({
        talk: asked.map((x) => create(AssistantMessageSchema, { body: x.body, fromMe: x.fromMe })),
        workflow: draft ?? ofChat,
        modelId: props.model,
      });
      setTalk([...asked, { body: answer, fromMe: false, wrote: !draft && workflow !== undefined }]);
      if (workflow) setDraft(workflow);
    }).then((ok) => {
      if (ok) return;
      setTalk(talk);
      setText((now) => now || body); // The user does not write it again.
    });
  };
  // On a computer, the chats stay beside this conversation.
  useWholeWindow(phone);
  const empty = talk.length === 0 && !draft;
  const back = () => {
    if (!start && !empty) props.onAgain();
    else if (draft !== first) setLeaves(true);
    else props.onBack();
  };
  return (
    <View style={{ flex: 1 }}>
      <Header title={start?.name || "New workflow"} subtitle={stateOf(draft)} onBack={back} />
      <ScrollView
        ref={scroll}
        style={{ flex: 1 }}
        contentContainerStyle={{ padding: phone ? 16 : 28, gap: 14 }}
      >
        <View role="log" aria-label="Conversation about the workflow" style={{ gap: 14 }}>
          {talk.length === 0 && (
            <Said
              fromMe={false}
              body={
                start
                  ? "What do you want to change? Say it in your own words."
                  : "What should happen, and when? Say it in your own words. I will ask what is missing and write the steps."
              }
            />
          )}
          {talk.map((m, i) => !m.wrote && <Said key={i} body={m.body} fromMe={m.fromMe} />)}
          {busy && <Said body="I write the steps." fromMe={false} />}
        </View>
        {empty && (
          <View style={{ width: "100%", maxWidth: 520, gap: 14, paddingTop: 6 }}>
            <Section title="Or start from an idea">
              <Card>
                {ideas.map((i) => (
                  <ListRow
                    key={i.title}
                    title={i.title}
                    subtitle={i.text}
                    opens
                    onPress={() => ask(`${i.title}. ${i.text}.`)}
                  />
                ))}
              </Card>
            </Section>
            <Row>
              <Button space="roomy" label="Build it myself" onPress={() => props.onEdit()} />
            </Row>
          </View>
        )}
        {draft && !busy && <Draft {...props} workflow={draft} onChange={setDraft} />}
      </ScrollView>
      <AssistantBar
        text={text}
        onText={setText}
        placeholder={draft ? "Tell me what to change" : "Describe what you want"}
        busy={busy}
        error={error}
        model={{ id: props.model, onSelect: props.onModel }}
        onAsk={ask}
      />
      {leaves && <LeaveSheet onLeave={props.onBack} onClose={() => setLeaves(false)} />}
    </View>
  );
}

export function LeaveSheet(props: { onLeave: () => void; onClose: () => void }) {
  return (
    <Sheet title="Leave without saving?" width={440} onClose={props.onClose}>
      <T>The changes in this workflow are not saved.</T>
      <SheetButtons>
        <Button space="roomy" label="Stay" onPress={props.onClose} />
        <Button space="roomy" kind="danger" label="Leave" onPress={props.onLeave} />
      </SheetButtons>
    </Sheet>
  );
}

function stateOf(draft?: Workflow): string {
  if (!draft) return "The assistant helps you build it";
  return draft.id ? "Your changes are not saved yet" : "Draft. Off until you turn it on.";
}

/** The workflow until now, and what the user can do with it. */
function Draft(props: {
  workflow: Workflow;
  chats: Chat[];
  networks: Network[];
  onChange: (w: Workflow) => void;
  onEdit: (f: Form) => void;
  onSaved: () => void;
}) {
  const { workflow: w, networks } = props;
  const { run, error, busy } = useAction();
  const [test, setTest] = useState(false);
  const form = toForm(w);
  const chat = chatName(form, props.chats);
  const choose = (autoSend: boolean) => props.onChange({ ...w, autoSend });
  const save = () =>
    void run(() => api.saveWorkflow({ workflow: { ...w, enabled: w.id ? w.enabled : true } })).then(
      (ok) => ok && props.onSaved(),
    );
  return (
    <>
      {resultOf(form) === WorkflowResult.UNSPECIFIED && (
        <>
          <Said fromMe={false} body="Should I ask you before each answer, or send it on my own?" />
          <View role="group" aria-label="Before each answer" style={{ paddingLeft: 29 }}>
            <Row>
              <Button
                space="roomy"
                kind={w.autoSend ? "soft" : "solid"}
                label="Ask me"
                open={!w.autoSend}
                onPress={() => choose(false)}
              />
              <Button
                space="roomy"
                kind={w.autoSend ? "solid" : "soft"}
                label="Send on its own"
                open={w.autoSend}
                onPress={() => choose(true)}
              />
            </Row>
          </View>
        </>
      )}
      <View role="region" aria-label={`Workflow ${w.name}`} style={{ width: "100%", maxWidth: 520 }}>
        <Card padded style={{ paddingVertical: 14, gap: 10 }}>
          <T bold>{w.name}</T>
          <Lines of={summary(form, chat, networks)} />
          <View style={{ paddingTop: 4 }}>
            <Row>
              <Button
                space="roomy"
                kind="solid"
                label={w.id ? "Save" : "Turn it on"}
                disabled={busy}
                onPress={save}
              />
              {canTest(form) && <Button space="roomy" label="Test" onPress={() => setTest(true)} />}
              <Button space="roomy" label="Edit steps" onPress={() => props.onEdit(form)} />
            </Row>
          </View>
          <ErrorText text={error} />
        </Card>
      </View>
      {test && <TestSheet workflow={w} onClose={() => setTest(false)} />}
    </>
  );
}
