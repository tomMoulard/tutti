import type { ReactNode } from "react";
import { View } from "react-native";
import { afterNo, Times } from "./Flow";
import { type Network, StepKind } from "./gen/tutti/v1/tutti_pb";
import { Plus, Redo } from "./icons";
import { Button, Card, ListRow, T } from "./kit";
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
  <T muted style={{ width: 24, textAlign: "center" }}>
    {String(props.n)}
  </T>
);

const ai = (model: string) => `AI, ${model}`;

const LineRow = (props: { left?: ReactNode; line: Line; onPress: () => void }) => (
  <ListRow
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
      <LineRow left={left} line={{ title: titleOf(s), text: "" }} onPress={open} />
      <Branches>
        <BranchSteps {...props} branch="yes" title="Then" otherwise={props.next} />
        <BranchSteps {...props} branch="no" title="Else" otherwise={s.goOn ? props.next : afterNo(s)[1]} />
      </Branches>
    </View>
  );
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
      <T size={13} weight="medium" muted>
        {title}
      </T>
      {step[branch].length === 0 && (
        <Card>
          <ListRow title={otherwise} opens onPress={() => onSelect(`step:${at}`)} />
        </Card>
      )}
      <Inside {...props} list={place(at, branch)} name={title} steps={step[branch]} />
    </View>
  );
}

/** The steps in a branch, and the button that adds one. */
function Inside(props: Shared & { steps: Step[]; list: Place; name: string }) {
  const { steps, list, name, model, onSelect, onChange } = props;
  return (
    <>
      {steps.length > 0 && (
        <Card>
          {steps.map((s, i) => (
            <StepRow
              key={place(list, i)}
              model={model}
              onSelect={onSelect}
              onChange={onChange}
              step={s}
              at={place(list, i)}
              next="Go on"
            />
          ))}
        </Card>
      )}
      <View style={{ alignItems: "flex-start" }}>
        <Button
          kind="quiet"
          icon={Plus}
          label="Add here"
          hint={`Add a step to ${name}`}
          onPress={() => onSelect(`add:${list}`)}
        />
      </View>
    </>
  );
}

function Repeat(props: Shared & { left?: ReactNode; step: Step; at: Place; onOpen: () => void }) {
  const { step: s, at, onChange, onOpen } = props;
  const t = useTheme();
  return (
    <View role="group" aria-label={titleOf(s)}>
      <ListRow
        left={
          <>
            {props.left}
            <Redo size={18} color={t.ink} />
          </>
        }
        title={titleOf(s)}
        opens
        onPress={onOpen}
      />
      <View style={{ paddingHorizontal: 10, paddingBottom: 10, gap: 6 }}>
        <Inside {...props} list={place(at, "again")} name="Repeat" steps={s.again} />
        <Times value={s.times} onChange={(times) => onChange(at, { times })} />
        <T size={13} muted>
          {s.goOn ? "Still no: go on" : "Still no: stop and tell me"}
        </T>
      </View>
    </View>
  );
}
