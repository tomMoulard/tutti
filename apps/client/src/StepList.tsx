import type { ReactNode } from "react";
import { View } from "react-native";
import { afterNo, Times } from "./Flow";
import { type Network, StepKind } from "./gen/tutti/v1/tutti_pb";
import { Plus, Repeat as RepeatIcon } from "./icons";
import { Button, Card, ListRow, T, Tap } from "./kit";
import { factOf } from "./question";
import { afterLast, titleOf } from "./StepForm";
import { type Branch, type Place, place, type Step } from "./steps";
import { sizes, useTheme } from "./theme";
import { endLines, type Form, type Line, type Selected, stepLine, whenLine, writeTitle } from "./workflow";

type Shared = {
  model: string;
  onSelect: (to: Selected) => void;
  onChange: (at: Place, what: Partial<Step>) => void;
};

/** The steps of a workflow as a list with numbers, for a phone. */
export function StepList(props: Shared & { form: Form; who: string; networks: Network[] }) {
  const { form, who, networks, onSelect } = props;
  const { ask, send } = endLines(form, who, networks, "me");
  const last = form.steps.length + 2;
  const part = (n: number, id: Selected, line: Line) => (
    <LineRow key={id} left={<Num n={n} />} line={line} onPress={() => onSelect(id)} />
  );
  return (
    <Card>
      {part(1, "when", whenLine(form, who, networks))}
      {form.steps.map((s, i) => (
        <StepRow
          {...props}
          key={place("", i)}
          left={<Num n={i + 2} />}
          step={s}
          at={place("", i)}
          next={`Go on to step ${i + 3}`}
        />
      ))}
      {part(last, "write", { title: writeTitle(form), text: ai(props.model) })}
      {ask && part(last + 1, "ask", ask)}
      {part(last + (ask ? 2 : 1), "send", send)}
    </Card>
  );
}

/** The number of a step. The titles start at one edge. */
const Num = (props: { n: number }) => (
  <T size={14} muted style={{ width: 24, textAlign: "center" }}>
    {String(props.n)}
  </T>
);

const ai = (model: string) => `AI, ${model}`;

/** A row without a number is inside another step. */
const LineRow = (props: { left?: ReactNode; line: Line; onPress: () => void }) => (
  <ListRow
    inner={!props.left}
    left={props.left}
    title={props.line.title}
    subtitle={props.line.text}
    opens
    onPress={props.onPress}
  />
);

/** next: where the workflow goes after a branch without steps. */
function StepRow(props: Shared & { left?: ReactNode; step: Step; at: Place; next: string }) {
  const { left, step: s, at, onSelect } = props;
  const open = () => onSelect(`step:${at}`);
  if (s.kind === StepKind.REPEAT) return <Repeat {...props} onOpen={open} />;
  if (s.kind !== StepKind.CONDITION) {
    return <LineRow left={left} line={stepLine(s, ai(props.model))} onPress={open} />;
  }
  return (
    <View>
      <LineRow left={left} line={{ title: questionTitle(s), text: "" }} onPress={open} />
      <Branches>
        <BranchSteps {...props} branch="yes" title="Then" otherwise={props.next} />
        <BranchSteps {...props} branch="no" title="Else" otherwise={s.goOn ? props.next : afterNo(s)[1]} />
      </Branches>
    </View>
  );
}

/** For example "If there is a date". */
function questionTitle(s: Step): string {
  const fact = factOf(s.text);
  return fact ? `If ${fact}` : titleOf(s);
}

/** The line at the left shows that the steps belong to the question above them. */
function Branches(props: { children: ReactNode }) {
  const t = useTheme();
  return (
    <View
      style={{
        marginLeft: 27,
        marginRight: 12,
        // The line below it is not a part of the next row.
        marginBottom: 13,
        paddingLeft: 12,
        gap: 6,
        borderLeftWidth: 2,
        borderColor: t.line,
      }}
    >
      {props.children}
    </View>
  );
}

function BranchSteps(
  props: Shared & { step: Step; at: Place; branch: Branch; title: string; otherwise: string },
) {
  const { step, at, branch, title, otherwise, onSelect } = props;
  return (
    <View role="group" aria-label={`${title}: ${titleOf(step)}`} style={{ gap: 6 }}>
      <T size={13} weight="semibold" muted>
        {title}
      </T>
      {step[branch].length === 0 && (
        <InnerCard>
          <ListRow inner title={otherwise} opens onPress={() => onSelect(`step:${at}`)} />
        </InnerCard>
      )}
      <Inside {...props} list={place(at, branch)} steps={step[branch]} />
      <AddHere list={place(at, branch)} name={title} onSelect={onSelect} />
    </View>
  );
}

/** A card inside another one, with less round corners. */
function InnerCard(props: { children: ReactNode }) {
  const t = useTheme();
  return <Card style={{ borderRadius: Math.max(t.radius - 4, 0) }}>{props.children}</Card>;
}

/** The steps that share a card. A repeat has its own frame, so it stands between two cards. */
function groups(steps: Step[]): { from: number; repeats: boolean; steps: Step[] }[] {
  const all: ReturnType<typeof groups> = [];
  steps.forEach((s, from) => {
    const repeats = s.kind === StepKind.REPEAT;
    const last = all.at(-1);
    if (last && !last.repeats && !repeats) last.steps.push(s);
    else all.push({ from, repeats, steps: [s] });
  });
  return all;
}

/** The steps in a branch or in a repeat. */
function Inside(props: Shared & { steps: Step[]; list: Place }) {
  const { steps, list } = props;
  const row = (s: Step, i: number) => (
    <StepRow
      key={place(list, i)}
      model={props.model}
      onSelect={props.onSelect}
      onChange={props.onChange}
      step={s}
      at={place(list, i)}
      next="Go on"
    />
  );
  return groups(steps).map((g) =>
    g.repeats ? (
      g.steps.map((s) => row(s, g.from))
    ) : (
      <InnerCard key={g.from}>{g.steps.map((s, i) => row(s, g.from + i))}</InnerCard>
    ),
  );
}

const AddHere = (props: { list: Place; name: string; onSelect: (to: Selected) => void }) => (
  <View style={{ alignItems: "flex-start" }}>
    <Button
      kind="quiet"
      small
      flush
      icon={Plus}
      label="Add here"
      hint={`Add a step to ${props.name}`}
      onPress={() => props.onSelect(`add:${props.list}`)}
    />
  </View>
);

/** A repeat in a branch has a frame. One with a number is a part of the list. */
function Repeat(props: Shared & { left?: ReactNode; step: Step; at: Place; onOpen: () => void }) {
  const { left, step: s, at, onChange, onOpen } = props;
  const t = useTheme();
  const list = place(at, "again");
  const sign = <RepeatIcon color={t.ink} />;
  // The options of the repeat add the next steps.
  const steps = (
    <>
      <Inside {...props} list={list} steps={s.again} />
      {s.again.length === 0 && <AddHere list={list} name="Repeat" onSelect={props.onSelect} />}
      <Times large value={s.times} onChange={(times) => onChange(at, { times })} />
    </>
  );
  const last = (
    <InnerCard>
      <ListRow inner title={afterLast(s)} opens onPress={onOpen} />
    </InnerCard>
  );
  if (left) {
    return (
      <View role="group" aria-label={titleOf(s)}>
        <ListRow
          left={
            <>
              {left}
              {sign}
            </>
          }
          title={titleOf(s)}
          onPress={onOpen}
        />
        <Branches>
          {steps}
          {last}
        </Branches>
      </View>
    );
  }
  return (
    <View role="group" aria-label={titleOf(s)} style={{ gap: 6 }}>
      <View
        style={{
          gap: 6,
          paddingTop: 4,
          paddingHorizontal: 8,
          paddingBottom: 8,
          borderWidth: 1,
          borderColor: t.edge,
          borderRadius: Math.max(t.radius - 2, 0),
          backgroundColor: t.surface,
        }}
      >
        <Tap
          label={titleOf(s)}
          corner="control"
          onPress={onOpen}
          style={{
            minHeight: sizes.touch,
            flexDirection: "row",
            alignItems: "center",
            gap: 8,
            paddingHorizontal: 4,
          }}
        >
          {sign}
          <T weight="medium" style={{ flex: 1 }}>
            {titleOf(s)}
          </T>
        </Tap>
        {steps}
      </View>
      {last}
    </View>
  );
}
