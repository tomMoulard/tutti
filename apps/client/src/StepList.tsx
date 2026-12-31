import type { ReactNode } from "react";
import { View } from "react-native";
import { afterLast, afterNo, Times } from "./Flow";
import { type Network, StepKind } from "./gen/tutti/v1/tutti_pb";
import { Plus, Redo } from "./icons";
import { Button, Card, ListRow, T } from "./kit";
import { factOf } from "./question";
import { titleOf } from "./StepForm";
import { type Branch, type Place, place, type Step } from "./steps";
import { useTheme } from "./theme";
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
        marginLeft: 28,
        marginRight: 12,
        marginBottom: 12,
        paddingLeft: 12,
        gap: 10,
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
        <Card>
          <ListRow inner title={otherwise} opens onPress={() => onSelect(`step:${at}`)} />
        </Card>
      )}
      <Inside {...props} list={place(at, branch)} name={title} steps={step[branch]} />
    </View>
  );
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

/** The steps in a branch, and the button that adds one. */
function Inside(props: Shared & { steps: Step[]; list: Place; name: string }) {
  const { steps, list, name, onSelect } = props;
  const row = (s: Step, i: number) => (
    <StepRow
      key={place(list, i)}
      model={props.model}
      onSelect={onSelect}
      onChange={props.onChange}
      step={s}
      at={place(list, i)}
      next="Go on"
    />
  );
  return (
    <>
      {groups(steps).map((g) =>
        g.repeats ? (
          g.steps.map((s) => row(s, g.from))
        ) : (
          <Card key={g.from}>{g.steps.map((s, i) => row(s, g.from + i))}</Card>
        ),
      )}
      <View style={{ alignItems: "flex-start" }}>
        <Button
          kind="quiet"
          small
          icon={Plus}
          label="Add here"
          hint={`Add a step to ${name}`}
          onPress={() => onSelect(`add:${list}`)}
        />
      </View>
    </>
  );
}

/** A repeat in a branch has a frame. One with a number is a part of the list. */
function Repeat(props: Shared & { left?: ReactNode; step: Step; at: Place; onOpen: () => void }) {
  const { left, step: s, at, onChange, onOpen } = props;
  const t = useTheme();
  const title = (
    <ListRow
      inner={!left}
      left={
        <>
          {left}
          <Redo size={18} color={t.ink} />
        </>
      }
      title={titleOf(s)}
      onPress={onOpen}
    />
  );
  const steps = (
    <>
      <Inside {...props} list={place(at, "again")} name="Repeat" steps={s.again} />
      <Times large value={s.times} onChange={(times) => onChange(at, { times })} />
    </>
  );
  const last = (
    <Card>
      <ListRow inner title={afterLast(s)} opens onPress={onOpen} />
    </Card>
  );
  if (left) {
    return (
      <View role="group" aria-label={titleOf(s)}>
        {title}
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
        style={{ borderWidth: 1, borderColor: t.edge, borderRadius: t.radius, backgroundColor: t.surface }}
      >
        {title}
        <View style={{ paddingHorizontal: 8, paddingBottom: 8, gap: 6 }}>{steps}</View>
      </View>
      {last}
    </View>
  );
}
