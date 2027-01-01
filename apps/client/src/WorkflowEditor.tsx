import { useState } from "react";
import { ScrollView, View } from "react-native";
import { AddSheet, type Group, type Item, Palette } from "./AddStep";
import { api, useAction } from "./api";
import { Arrow, Flow, large, Node, type Size, small, spread } from "./Flow";
import { type Chat, type Network, StepKind, TriggerKind, WorkflowResult } from "./gen/tutti/v1/tutti_pb";
import { Play, Plus, SendUp, Yes } from "./icons";
import { Button, ErrorText, Header, Net, NextMark, Row, Sheet, SheetButtons, T } from "./kit";
import { useModels } from "./Models";
import { NewWorkflow } from "./NewWorkflow";
import { PartOptions, results, titleOfPart, triggers } from "./PartOptions";
import { chatKey } from "./prefs";
import { kindsOf } from "./StepForm";
import { StepList } from "./StepList";
import * as tree from "./steps";
import { TestSheet } from "./TestSheet";
import { mix, useTheme } from "./theme";
import { useWholeWindow } from "./whole";
import {
  answersThere,
  canTest,
  capital,
  chatName,
  endLines,
  type Form,
  missingIn,
  resultOf,
  resultText,
  type Selected,
  toWorkflow,
  whenText,
  writesOnlyToMe,
  writeTitle,
} from "./workflow";

/** Where a new step goes: after the selected one, and always before the last message. */
function placeForNew(steps: tree.Step[], selected: Selected): [tree.Place, number] {
  if (selected.startsWith("add:")) {
    const list = selected.slice(4);
    return [list, tree.listAt(steps, list).length];
  }
  if (selected.startsWith("step:")) return tree.after(selected.slice(5));
  return ["", selected === "when" ? 0 : steps.length];
}

/** Few workflows need these steps, so a phone shows them one press later. */
const isRare = (k: StepKind) => [StepKind.WAIT, StepKind.WEB, StepKind.CODE, StepKind.CALL].includes(k);
const isUsual = (k: StepKind) => !isRare(k);

/** Shows the steps of a workflow: a drawing on a large screen, and a list on a phone. A press on a step opens its options. */
export function WorkflowEditor(props: {
  start: Form;
  chats: Chat[];
  networks: Network[];
  /** True when the page belongs to one chat. */
  fixed?: boolean;
  onClose: () => void;
}) {
  const t = useTheme();
  const [form, setForm] = useState(props.start);
  const [saved, setSaved] = useState(props.start);
  const [selected, setSelected] = useState<Selected>("when");
  const [sheet, setSheet] = useState<"options" | "add" | "more" | "send" | "test" | "leave">();
  const [talks, setTalks] = useState(false);
  const [width, setWidth] = useState(0);
  // The hint shows only after a click on "Save".
  const [tried, setTried] = useState(false);
  const { run, error, busy } = useAction();
  const { models, inUse } = useModels();
  const wide = width >= 860;
  const roomy = width >= 1000;
  const [aside, options] = roomy ? [200, 360] : [160, 310];
  // Two quick changes must not lose one of them.
  const set = (change: Partial<Form>) => setForm((old) => ({ ...old, ...change }));
  const select = (to: Selected) => {
    setSelected(to);
    setSheet(to.startsWith("add:") ? "add" : "options");
  };
  const closeSheet = () => setSheet(undefined);
  const who = chatName(form, props.chats);
  const onlyMe = writesOnlyToMe(form);
  const result = resultOf(form);
  const sends = result === WorkflowResult.UNSPECIFIED;
  const changed = JSON.stringify(form) !== JSON.stringify(saved);
  const missing = missingIn(form);
  useWholeWindow();
  const isDraft = !form.id && !form.enabled;
  const ifComplete = (act: () => void) => () => {
    setTried(true);
    if (missing) select(missing[0]);
    else act();
  };
  const save = ifComplete(() => {
    // Each save stops the runs that wait.
    if (form.id && !changed) return;
    void run(async () => {
      await api.saveWorkflow({ workflow: toWorkflow({ ...form, enabled: form.enabled || isDraft }) });
      if (!form.id) return props.onClose();
      setSaved(form);
    });
  });
  const [list, at] = placeForNew(form.steps, selected);
  const add = (k: StepKind) => {
    set({ steps: tree.withList(form.steps, list, (old) => old.toSpliced(at, 0, tree.newStep(k))) });
    select(`step:${tree.place(list, at)}`);
  };
  const full = tree.count(form.steps) >= 20;
  const off = (k: StepKind) =>
    full ||
    (tree.writesToChat(k) && !sends) ||
    (k === StepKind.CALL && form.chat.startsWith("teamId")) ||
    (k === StepKind.WAIT && onlyMe) ||
    ((k === StepKind.CONDITION || k === StepKind.REPEAT) && tree.depth(list) >= 2);
  const stepsOf = (group: string, has = (_: StepKind) => true): Item[] =>
    kindsOf(group)
      .filter((k) => has(k.kind))
      .map((k) => ({
        label: k.add,
        about: k.about,
        icon: k.icon,
        off: off(k.kind),
        run: () => add(k.kind),
      }));
  const end = (what: Partial<Form>, to: Selected) => {
    set(what);
    select(to);
  };
  const askMe: Item = {
    label: "Ask me",
    about: "It waits for your yes",
    icon: Yes,
    off: !sends,
    run: () => end({ auto: false }, "ask"),
  };
  const [message, draft, me] = results.map(
    (x): Item => ({
      label: x.label,
      about: x.about,
      icon: x.icon,
      off: onlyMe && x.value !== WorkflowResult.ME,
      run: () => end({ result: x.value }, "send"),
    }),
  ) as [Item, Item, Item];
  const ways = [message, draft, ...stepsOf("Send")];
  // The options of "When" and of "Send" have the choices that are not here.
  const starts: Item[] = triggers
    .filter((x) => x.value !== TriggerKind.UNSPECIFIED)
    .map((x) => ({ label: x.label, run: () => end({ trigger: x.value }, "when") }));
  const palette: Group[] = [
    { title: "When", items: starts },
    ...["AI", "Logic", "Tool"].map((title) => ({ title, items: stepsOf(title, (k) => k !== StepKind.WAIT) })),
    { title: "You", items: [askMe] },
    { title: "Send", items: ways },
    { title: "Call", items: stepsOf("Call") },
  ];
  const isStep = selected.startsWith("step:") || selected.startsWith("add:");
  const canWait = wide && isStep && !off(StepKind.WAIT);
  const rare = ["Logic", "Tool", "Call"].flatMap((group) => stepsOf(group, isRare));
  const parts: Group[] = [
    { title: "Logic", items: stepsOf("Logic", isUsual) },
    { title: "AI", items: stepsOf("AI") },
    {
      title: "Tools and people",
      items: [
        ...stepsOf("Tool", isUsual),
        askMe,
        {
          label: "Send",
          about: "Message, draft, picture, video or voice",
          icon: SendUp,
          run: () => setSheet("send"),
        },
      ],
    },
  ];
  const optionsOfPart = (
    <PartOptions
      form={form}
      set={set}
      chats={props.chats}
      networks={props.networks}
      fixed={props.fixed}
      addsInside={!wide}
      onWait={canWait ? () => add(StepKind.WAIT) : undefined}
      onTalk={wide ? () => setTalks(true) : undefined}
      selected={selected}
      onSelect={select}
      onRemoved={() => {
        setSelected("write");
        closeSheet();
      }}
    />
  );
  const shared = {
    form,
    who,
    networks: props.networks,
    selected,
    onSelect: select,
    onChange: (where: tree.Place, what: Partial<tree.Step>) =>
      set({ steps: tree.change(form.steps, where, what) }),
  };
  const model = models.find((m) => m.id === form.model) ?? inUse;
  const problem = error || (tried && missing?.[1]) || "";
  const title = titleOfPart(selected, form);
  // A draft of the assistant is not saved yet.
  const unsaved = changed || isDraft;
  if (talks) {
    return (
      <NewWorkflow
        start={form.id || unsaved ? form : undefined}
        chat={props.chats.find((c) => chatKey(c) === form.chat)}
        chats={props.chats}
        networks={props.networks}
        onEdit={(f) => {
          if (f) setForm(f);
          setTalks(false);
        }}
        onSaved={props.onClose}
        onBack={() => setTalks(false)}
      />
    );
  }
  return (
    <View style={{ flex: 1 }} onLayout={(e) => setWidth(e.nativeEvent.layout.width)}>
      <Header
        title={form.name || "New workflow"}
        subtitle={`${form.enabled ? "On" : "Off"}. ${resultText(form, props.networks)}`}
        onBack={unsaved ? () => setSheet("leave") : props.onClose}
      >
        {canTest(form) && (
          <Button space="roomy"
            icon={wide ? Play : undefined}
            label={wide ? "Test with an old message" : "Test"}
            onPress={ifComplete(() => setSheet("test"))}
          />
        )}
        {(wide || changed || !form.id) && (
          <Button space="roomy" kind="solid" label={isDraft ? "Turn it on" : "Save"} disabled={busy} onPress={save} />
        )}
      </Header>
      {problem !== "" && (
        <View style={{ paddingHorizontal: 20, paddingVertical: 8 }}>
          <ErrorText text={problem} />
        </View>
      )}
      {/* A page for the wrong width would lose a field that the user fills in now. */}
      {width > 0 && wide && (
        <View style={{ flex: 1, flexDirection: "row" }}>
          <ScrollView
            style={{
              flexGrow: 0,
              width: aside,
              borderRightWidth: 1,
              borderColor: t.line,
              backgroundColor: t.panel,
            }}
          >
            <Palette roomy={roomy} groups={palette} />
          </ScrollView>
          <ScrollView style={{ flex: 1, backgroundColor: mix(t.surface, t.panel, 0.5) }}>
            <Drawing {...shared} space={width - aside - options - 2} />
          </ScrollView>
          <ScrollView style={{ flexGrow: 0, width: options, borderLeftWidth: 1, borderColor: t.line }}>
            <View
              role="region"
              aria-label="Step"
              style={
                roomy ? { paddingVertical: 22, paddingHorizontal: 20, gap: 18 } : { padding: 20, gap: 16 }
              }
            >
              {title && (
                <T bold size={17} heading>
                  {title}
                </T>
              )}
              {optionsOfPart}
            </View>
          </ScrollView>
        </View>
      )}
      {width > 0 && !wide && (
        <ScrollView style={{ flex: 1 }} contentContainerStyle={{ padding: 16, paddingBottom: 48, gap: 14 }}>
          <StepList {...shared} model={model?.name ?? "the model in use"} />
          <Row>
            <Button space="roomy"
              icon={Plus}
              label="Add a step"
              onPress={() => {
                setSelected("write");
                setSheet("add");
              }}
            />
            <Button space="roomy" label="Tell the assistant" onPress={() => setTalks(true)} />
          </Row>
        </ScrollView>
      )}
      {!wide && sheet === "options" && (
        <Sheet title={title ?? "Step"} onClose={closeSheet}>
          <ErrorText text={problem} />
          {optionsOfPart}
        </Sheet>
      )}
      {!wide && sheet === "add" && (
        <AddSheet title="Add a step" groups={parts} onMore={() => setSheet("more")} onClose={closeSheet} />
      )}
      {!wide && sheet === "more" && (
        <AddSheet title="More steps" groups={[{ title: "", items: rare }]} onClose={closeSheet} />
      )}
      {!wide && sheet === "send" && (
        <AddSheet title="Send" groups={[{ title: "", items: [...ways, me] }]} onClose={closeSheet} />
      )}
      {sheet === "leave" && <LeaveSheet onLeave={props.onClose} onClose={closeSheet} />}
      {sheet === "test" && <TestSheet workflow={toWorkflow(form)} onClose={closeSheet} />}
    </View>
  );
}

function LeaveSheet(props: { onLeave: () => void; onClose: () => void }) {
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

/** The steps as boxes with lines between them. */
function Drawing(props: {
  form: Form;
  who: string;
  networks: Network[];
  selected: Selected;
  onSelect: (to: Selected) => void;
  onChange: (at: tree.Place, what: Partial<tree.Step>) => void;
  /** The width of its place. */
  space: number;
}) {
  const { form, selected, onSelect } = props;
  const branches = form.steps.some((s) => s.kind === StepKind.CONDITION);
  const size: Size = spread(large, branches) <= props.space - 12 ? large : small;
  const { ask, send } = endLines(form, props.who, props.networks, "me");
  const goesTo = answersThere(form) ? (
    <NextMark />
  ) : (
    form.network !== "" && <Net network={form.network} next />
  );
  const part = (id: Selected) => ({ size, selected: selected === id, onPress: () => onSelect(id) });
  return (
    // Two branches can need more space than the screen has.
    <ScrollView horizontal contentContainerStyle={{ flexGrow: 1, justifyContent: "center" }}>
      <View style={{ paddingTop: 48, paddingBottom: 40, paddingHorizontal: 6, alignItems: "flex-start" }}>
        <Node {...part("when")} group="When" title={capital(whenText(form, props.who))} />
        <Flow
          size={size}
          steps={form.steps}
          selected={selected}
          onSelect={onSelect}
          onChange={props.onChange}
        />
        <Arrow size={size} />
        <Node {...part("write")} group="AI" title={writeTitle(form)} empty={!form.instructions.trim()} />
        <Arrow size={size} />
        {ask && (
          <>
            <Node {...part("ask")} group="You" title={ask.title} />
            <Arrow size={size} />
          </>
        )}
        <Node
          {...part("send")}
          group="Send"
          title={capital(send.title.replace(/^Send /, ""))}
          left={ask && goesTo}
        />
      </View>
    </ScrollView>
  );
}
