import type { ReactNode } from "react";
import { View } from "react-native";
import { StepKind } from "./gen/tutti/v1/tutti_pb";
import { Minus, Plus, Repeat as RepeatIcon } from "./icons";
import { IconButton, T, Tap } from "./kit";
import { afterLast, kindOf, timesText, titleOf } from "./StepForm";
import { type Branch, isEmpty, type Place, place, type Step } from "./steps";
import { corners, sizes, useTheme } from "./theme";

/** The size of the box of a step. */
export type Size = { width: number; height: number };
export const large: Size = { width: 260, height: 66 };
export const small: Size = { width: 230, height: 56 };
/** The boxes of a "no" branch are less wide than the ones beside them. */
const beside = (size: Size): Size => ({ ...size, width: size.width - 20 });
/** A diamond is less wide than the boxes when they have enough space. */
const diamondWidth = (size: Size) => Math.min(size.width, 220);
/** The length of the line from a question to its "no" branch, and the part of it beside the boxes. */
const across = 40;
const gapOf = (size: Size) => across - (size.width - diamondWidth(size)) / 2;
/** The space that the steps need, with or without a branch at their side. */
export const spread = (size: Size, branches: boolean) =>
  size.width + (branches ? gapOf(size) + beside(size).width : 0);

/** The line to the next box starts beside the end of a "yes" without steps, so the two are one line. */
const overlap = 28;

/** The lines between the steps. */
const thick = 2;
/** The left edge of a line in the middle of a box. */
const middle = (size: Size) => (size.width - thick) / 2;

type Shared = {
  size: Size;
  selected: string;
  onSelect: (id: string) => void;
  onChange: (at: Place, what: Partial<Step>) => void;
};

/** A list of steps, one below the other. Each step starts at the same left edge. */
export function Flow(props: Shared & { steps: Step[]; list?: Place; first?: boolean }) {
  const { steps, list = "", first, ...shared } = props;
  const question = steps.findIndex((s) => s.kind === StepKind.CONDITION);
  return steps.map((s, i) => {
    const at = place(list, i);
    return (
      // The place is the only name of a step.
      <View key={at} style={{ alignItems: "flex-start" }}>
        {!(first && i === 0) && <Arrow size={props.size} long={i <= question} />}
        {/* After the last step of a branch, no arrow comes. */}
        <One {...shared} step={s} at={at} arrow={!list || i < steps.length - 1} />
      </View>
    );
  });
}

/** arrow: a line to the next box comes after this step. */
type OneStep = Shared & { step: Step; at: Place; arrow: boolean };

function One(props: OneStep) {
  const { step: s, at, selected, onSelect } = props;
  const id = `step:${at}`;
  if (s.kind === StepKind.CONDITION) return <Condition {...props} />;
  if (s.kind === StepKind.REPEAT) return <Repeat {...props} />;
  return (
    <Node
      size={props.size}
      group={kindOf(s.kind)?.group ?? ""}
      title={titleOf(s)}
      empty={isEmpty(s)}
      selected={selected === id}
      onPress={() => onSelect(id)}
    />
  );
}

function AddHere(props: Shared & { list: Place; name: string }) {
  const t = useTheme();
  const id = `add:${props.list}`;
  return (
    <Tap
      kind="card"
      corner="bar"
      edge="dashed"
      label={`Add a step to ${props.name}`}
      selected={props.selected === id}
      onPress={() => props.onSelect(id)}
      style={{
        minHeight: sizes.touch,
        width: props.size.width,
        flexDirection: "row",
        alignItems: "center",
        gap: 8,
        paddingHorizontal: 14,
      }}
    >
      <Plus size={16} color={t.ink} />
      <T size={14} weight="medium">
        Add here
      </T>
    </Tap>
  );
}

/** True when the user works on a step, or on something in it. */
const isOpen = (selected: string, at: Place) =>
  selected === `step:${at}` || selected.startsWith(`step:${at}/`) || selected.startsWith(`add:${at}/`);

/** The steps of one branch. While the user works on them, a button adds a step. */
function Steps(props: Shared & { step: Step; at: Place; branch: Branch; name: string; first?: boolean }) {
  const { step, at, branch, name, first, ...shared } = props;
  const list = place(at, branch);
  const steps = step[branch];
  return (
    <>
      <Flow {...shared} steps={steps} list={list} first={first} />
      {isOpen(props.selected, at) && (
        <>
          {(!first || steps.length > 0) && <Line size={props.size} height={12} />}
          <AddHere {...shared} list={list} name={name} />
        </>
      )}
    </>
  );
}

/** inset: the space to the edge of the complete shape, the same at each side. */
function Diamond(props: { width: number; height: number; color: string; inset?: number }) {
  const { width, height, color, inset = 0 } = props;
  const middleToSide = (width * height) / (2 * Math.hypot(width, height));
  // A square on its corner has this side.
  const square = height / Math.SQRT2;
  return (
    <View
      style={{
        position: "absolute",
        width: square,
        height: square,
        transform: [{ scale: 1 - inset / middleToSide }, { scaleX: width / height }, { rotate: "45deg" }],
        backgroundColor: color,
      }}
    />
  );
}

/** What the workflow does after a "no" without steps. */
export function afterNo(s: Step): [group: string, title: string] {
  if (s.goOn) return ["Next", "Go on"];
  return s.otherwise ? ["AI", s.otherwise] : ["End", "Stop"];
}

/** A question. "No" goes to the side, "yes" goes down, and the two join again. */
function Condition(props: OneStep) {
  const t = useTheme();
  const { step: s, at, size, selected, onSelect } = props;
  const id = `step:${at}`;
  const on = selected === id;
  const height = 94;
  const width = diamondWidth(size);
  const gap = gapOf(size);
  const noSize = beside(size);
  const line = { position: "absolute", height: thick, backgroundColor: t.muted } as const;
  // Without steps, "no" can end the run, or go to the last message.
  const joins = s.no.length > 0 || s.goOn;
  const straight = s.yes.length === 0 && !isOpen(selected, at);
  const [group, title] = afterNo(s);
  return (
    <View
      style={{
        flexDirection: "row",
        alignItems: "stretch",
        marginBottom: straight && props.arrow ? -overlap : 0,
      }}
    >
      <View style={{ minWidth: size.width, alignItems: "flex-start" }}>
        <Tap
          kind="bare"
          label={`Question: ${titleOf(s)}`}
          selected={on}
          onPress={() => onSelect(id)}
          style={{
            width,
            height,
            marginLeft: (size.width - width) / 2,
            alignItems: "center",
            justifyContent: "center",
          }}
        >
          {on && <Diamond width={width} height={height} color={t.ink} />}
          <Diamond width={width} height={height} color={t.tile} inset={on ? 2 : 0} />
          <T weight="medium" lines={2} style={{ maxWidth: width * 0.62, textAlign: "center" }}>
            {titleOf(s)}
          </T>
        </Tap>
        {straight ? (
          <Line size={size} height={overlap + 8} grow label="yes" />
        ) : (
          <>
            <Arrow size={size} label="yes" />
            <View role="group" aria-label={`Then: ${titleOf(s)}`} style={{ alignItems: "flex-start" }}>
              <Steps {...props} branch="yes" name="Then" first />
            </View>
            <Line size={size} grow />
          </>
        )}
        {joins && <View style={[line, { left: middle(size), right: 0, bottom: 0 }]} />}
      </View>
      <View style={{ width: gap }}>
        {/* The line starts at the corner of the diamond, before the edge of the boxes. */}
        <View
          style={{
            height,
            width: across,
            marginLeft: gap - across,
            flexDirection: "row",
            alignItems: "center",
          }}
        >
          <T
            size={13}
            muted
            style={{ position: "absolute", left: 0, right: 0, bottom: height / 2 + 10, textAlign: "center" }}
          >
            no
          </T>
          <View style={{ flex: 1, height: thick, backgroundColor: t.muted }} />
          <Head right />
        </View>
        {joins && <View style={[line, { left: 0, right: 0, bottom: 0 }]} />}
      </View>
      <View
        role="group"
        aria-label={`Else: ${titleOf(s)}`}
        style={{ alignItems: "flex-start", paddingTop: (height - size.height) / 2 }}
      >
        {s.no.length === 0 && (
          <>
            <View
              style={{
                ...boxOf(noSize),
                borderRadius: corners.bar,
                borderWidth: 1,
                borderColor: t.edge,
                backgroundColor: t.surface,
              }}
            >
              <BoxText group={group} title={title} />
            </View>
            {on && <Line size={noSize} height={12} hidden />}
          </>
        )}
        <Steps {...props} size={noSize} branch="no" name="Else" first />
        {joins && <Line size={noSize} grow />}
        {joins && <View style={[line, { left: 0, width: middle(noSize) + thick, bottom: 0 }]} />}
      </View>
    </View>
  );
}

/** One box, which opens when the user works on it. */
function Repeat(props: Shared & { step: Step; at: Place }) {
  const t = useTheme();
  const { step: s, at, selected, onSelect, onChange } = props;
  const id = `step:${at}`;
  const [first] = s.again;
  if (first && !isOpen(selected, at)) {
    const group = [kindOf(first.kind)?.group, `${timesText(s.times)} at most`].join(", ");
    return (
      <Node
        size={props.size}
        group={group}
        title={titleOf(first)}
        selected={false}
        onPress={() => onSelect(id)}
      />
    );
  }
  return (
    <View
      role="group"
      aria-label={titleOf(s)}
      style={{
        padding: 10,
        gap: 10,
        borderRadius: 18,
        borderWidth: selected === id ? 2 : 1,
        borderStyle: s.text.trim() ? "solid" : "dashed",
        borderColor: selected === id ? t.ink : t.edge,
        backgroundColor: t.surface,
      }}
    >
      <Tap
        corner="control"
        label={titleOf(s)}
        aria-pressed={selected === id}
        onPress={() => onSelect(id)}
        style={{
          minHeight: sizes.touch,
          maxWidth: props.size.width,
          flexDirection: "row",
          alignItems: "center",
          gap: 10,
          paddingHorizontal: 6,
        }}
      >
        <RepeatIcon color={t.ink} />
        <T size={14} weight="medium" lines={2} style={{ flex: 1 }}>
          {titleOf(s)}
        </T>
      </Tap>
      <View style={{ alignItems: "flex-start" }}>
        <Steps {...props} branch="again" name="Repeat" first />
      </View>
      <View style={{ width: props.size.width, paddingLeft: 6 }}>
        <Times value={s.times} onChange={(times) => onChange(at, { times })} />
      </View>
      <T size={13} muted style={{ paddingLeft: 6, maxWidth: props.size.width }}>
        {afterLast(s)}
      </T>
    </View>
  );
}

/** How many times a repeat does its steps. */
export function Times(props: { value: number; large?: boolean; onChange: (times: number) => void }) {
  const { value, large, onChange } = props;
  const text = large ? sizes.text.normal : sizes.text.second;
  const button = large ? sizes.touch : 38;
  return (
    <View style={{ flexDirection: "row", alignItems: "center", paddingLeft: large ? 4 : 0 }}>
      <T size={text} style={{ flex: 1 }}>
        At most
      </T>
      <IconButton
        label="Fewer times"
        icon={Minus}
        size={button}
        disabled={value <= 1}
        onPress={() => onChange(value - 1)}
      />
      {/* The buttons stay at their place when the number changes. */}
      <T size={text} weight="medium" style={{ minWidth: 58, textAlign: "center" }}>
        {timesText(value)}
      </T>
      <IconButton
        label="More times"
        icon={Plus}
        size={button}
        disabled={value >= 20}
        onPress={() => onChange(value + 1)}
      />
    </View>
  );
}

/** grow: it is longer when the branch at its side is longer. */
function Line(props: { size: Size; height?: number; grow?: boolean; hidden?: boolean; label?: string }) {
  const t = useTheme();
  const { height = 12 } = props;
  return (
    <View
      style={{
        width: thick,
        minHeight: height,
        flexGrow: props.grow ? 1 : 0,
        marginLeft: middle(props.size),
        backgroundColor: props.hidden ? "transparent" : t.muted,
      }}
    >
      {props.label && <LineLabel text={props.label} />}
    </View>
  );
}

/** A word at the right of a line that goes down. */
const LineLabel = (props: { text: string }) => (
  <T size={13} muted style={{ position: "absolute", left: thick / 2 + 16, top: 14 }}>
    {props.text}
  </T>
);

/** The line from one box to the next one. Its head touches the box. On the way to a question, it is longer. */
export function Arrow(props: { size: Size; long?: boolean; label?: string }) {
  const t = useTheme();
  return (
    <View style={{ width: props.size.width, alignItems: "center" }}>
      <View style={{ width: thick, height: props.long ? 41 : 39, backgroundColor: t.muted }}>
        {props.label && <LineLabel text={props.label} />}
      </View>
      <Head />
    </View>
  );
}

function Head(props: { right?: boolean }) {
  const t = useTheme();
  return (
    <View
      style={{
        width: 0,
        height: 0,
        borderLeftWidth: 4.5,
        borderRightWidth: 4.5,
        borderTopWidth: 7,
        borderLeftColor: "transparent",
        borderRightColor: "transparent",
        borderTopColor: t.muted,
        // The turn is around the middle, so the shape moves by half of the difference.
        ...(props.right && { marginHorizontal: -1, transform: [{ rotate: "-90deg" }] }),
      }}
    />
  );
}

/** The two lines of text of a box: what kind of step it is, and what it does. */
function BoxText(props: { group: string; title: string }) {
  return (
    <View style={{ flex: 1, minWidth: 0 }}>
      <T size={13} muted lines={1}>
        {props.group}
      </T>
      <T weight="medium" lines={2}>
        {props.title}
      </T>
    </View>
  );
}

/** The shape of a box, without its border. */
const boxOf = (size: Size) =>
  ({
    width: size.width,
    minHeight: size.height,
    flexDirection: "row",
    alignItems: "center",
    gap: 10,
    paddingHorizontal: 14,
    paddingVertical: 8,
  }) as const;

export function Node(props: {
  size: Size;
  group: string;
  title: string;
  left?: ReactNode;
  empty?: boolean;
  selected: boolean;
  onPress: () => void;
}) {
  return (
    <Tap
      kind="card"
      corner="bar"
      edge={props.empty ? "dashed" : undefined}
      label={`${props.group}: ${props.title}`}
      selected={props.selected}
      onPress={props.onPress}
      style={boxOf(props.size)}
    >
      {props.left}
      <BoxText group={props.group} title={props.title} />
    </Tap>
  );
}
