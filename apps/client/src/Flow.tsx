import type { ReactNode } from "react";
import { Pressable, View } from "react-native";
import { StepKind } from "./gen/tutti/v1/tutti_pb";
import { Minus, Plus, Redo } from "./icons";
import { kindOf, titleOf } from "./StepForm";
import { type Branch, type Place, place, type Step } from "./steps";
import { useTheme } from "./theme";
import { IconButton, type Press, T } from "./ui";

/** The size of the box of a step. */
export type Size = { width: number; height: number };
export const large: Size = { width: 260, height: 66 };
export const small: Size = { width: 230, height: 56 };
/** The space between a question and its "no" branch. */
const gap = 40;
/** The space that the steps need, with or without a branch at their side. */
export const spread = (size: Size, branches: boolean) =>
  size.width * (branches ? 2 : 1) + (branches ? gap : 0);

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
  return steps.map((s, i) => {
    const at = place(list, i);
    return (
      // The place is the only name of a step.
      <View key={at} style={{ alignItems: "flex-start" }}>
        {!(first && i === 0) && <Arrow size={props.size} />}
        <One {...shared} step={s} at={at} />
      </View>
    );
  });
}

function One(props: Shared & { step: Step; at: Place }) {
  const { step: s, at, selected, onSelect } = props;
  const id = `step:${at}`;
  if (s.kind === StepKind.CONDITION) return <Condition {...props} />;
  if (s.kind === StepKind.REPEAT) return <Repeat {...props} />;
  return (
    <Node
      size={props.size}
      group={kindOf(s.kind)?.group ?? ""}
      title={titleOf(s)}
      empty={s.kind !== StepKind.CALENDAR && s.kind !== StepKind.WAIT && !s.text.trim()}
      selected={selected === id}
      onPress={() => onSelect(id)}
    />
  );
}

function AddHere(props: Shared & { list: Place; name: string }) {
  const t = useTheme();
  const id = `add:${props.list}`;
  const on = props.selected === id;
  return (
    <Pressable
      role="button"
      aria-label={`Add a step to ${props.name}`}
      aria-pressed={on}
      onPress={() => props.onSelect(id)}
      style={({ pressed, hovered }: Press) => ({
        minHeight: 44,
        width: props.size.width,
        flexDirection: "row",
        alignItems: "center",
        gap: 8,
        paddingHorizontal: 14,
        borderRadius: 14,
        borderWidth: on ? 2 : 1,
        borderStyle: "dashed",
        borderColor: on ? t.ink : t.line,
        backgroundColor: pressed ? t.pressed : hovered ? t.hover : "transparent",
      })}
    >
      <Plus size={16} color={t.ink} />
      <T size={14} weight="medium">
        Add here
      </T>
    </Pressable>
  );
}

/** The steps of one branch, and the button that adds a step to it. */
function Steps(props: Shared & { step: Step; at: Place; branch: Branch; name: string; first?: boolean }) {
  const { step, at, branch, name, first, ...shared } = props;
  const list = place(at, branch);
  const steps = step[branch];
  return (
    <>
      <Flow {...shared} steps={steps} list={list} first={first} />
      {(!first || steps.length > 0) && <Line size={props.size} height={12} />}
      <AddHere {...shared} list={list} name={name} />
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
function afterNo(s: Step): [group: string, title: string] {
  if (s.goOn) return ["Next", "Go on"];
  return s.otherwise ? ["AI", s.otherwise] : ["End", "Stop"];
}

/** A question. "No" goes to the side, "yes" goes down, and the two join again. */
function Condition(props: Shared & { step: Step; at: Place }) {
  const t = useTheme();
  const { step: s, at, size, selected, onSelect } = props;
  const id = `step:${at}`;
  const on = selected === id;
  const height = 94;
  // The diamond is less wide than the boxes when they have enough space.
  const width = Math.min(size.width, 220);
  const line = { position: "absolute", height: thick, backgroundColor: t.muted } as const;
  const across = { ...line, top: (height - thick) / 2 };
  // Without steps, "no" can end the run, or go to the last message.
  const joins = s.no.length > 0 || s.goOn;
  const [group, title] = afterNo(s);
  return (
    <View style={{ flexDirection: "row", alignItems: "stretch" }}>
      <View style={{ alignItems: "flex-start" }}>
        <Pressable
          role="button"
          aria-label={`Question: ${titleOf(s)}`}
          aria-pressed={on}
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
        </Pressable>
        <View style={[across, { left: (size.width + width) / 2, right: 0 }]} />
        <Arrow size={size} label="yes" />
        <View role="group" aria-label={`Then: ${titleOf(s)}`} style={{ alignItems: "flex-start" }}>
          <Steps {...props} branch="yes" name="Then" first />
        </View>
        <Line size={size} grow />
        {joins && <View style={[line, { left: middle(size), right: 0, bottom: 0 }]} />}
      </View>
      <View style={{ width: gap }}>
        <View style={{ height, flexDirection: "row", alignItems: "center" }}>
          <T
            size={13}
            muted
            style={{ position: "absolute", left: 0, right: 0, bottom: height / 2 + 6, textAlign: "center" }}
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
            <View style={[boxOf(size), { borderColor: t.edge, backgroundColor: t.surface }]}>
              <BoxText group={group} title={title} />
            </View>
            <Line size={size} height={12} hidden />
          </>
        )}
        <Steps {...props} branch="no" name="Else" first />
        {joins && <Line size={size} grow />}
        {joins && <View style={[line, { left: 0, width: middle(size) + thick, bottom: 0 }]} />}
      </View>
    </View>
  );
}

function Repeat(props: Shared & { step: Step; at: Place }) {
  const t = useTheme();
  const { step: s, at, selected, onSelect, onChange } = props;
  const id = `step:${at}`;
  const times = (by: number) => onChange(at, { times: s.times + by });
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
      <Pressable
        role="button"
        aria-label={titleOf(s)}
        aria-pressed={selected === id}
        onPress={() => onSelect(id)}
        style={({ hovered }: Press) => ({
          minHeight: 44,
          maxWidth: props.size.width,
          flexDirection: "row",
          alignItems: "center",
          gap: 10,
          paddingHorizontal: 6,
          borderRadius: 12,
          backgroundColor: hovered ? t.hover : "transparent",
        })}
      >
        <Redo size={18} color={t.ink} />
        <T size={14} weight="medium" lines={2} style={{ flex: 1 }}>
          {titleOf(s)}
        </T>
      </Pressable>
      <View style={{ alignItems: "flex-start" }}>
        <Steps {...props} branch="again" name="Repeat" first />
      </View>
      <View style={{ flexDirection: "row", alignItems: "center", width: props.size.width, paddingLeft: 6 }}>
        <T size={14} style={{ flex: 1 }}>
          At most
        </T>
        <IconButton
          label="Fewer times"
          icon={Minus}
          size={38}
          disabled={s.times <= 1}
          onPress={() => times(-1)}
        />
        <T size={14} weight="medium">
          {s.times === 1 ? "1 time" : `${s.times} times`}
        </T>
        <IconButton
          label="More times"
          icon={Plus}
          size={38}
          disabled={s.times >= 20}
          onPress={() => times(1)}
        />
      </View>
      <T size={13} muted style={{ paddingLeft: 6, maxWidth: props.size.width }}>
        {s.goOn ? "Still no: go on" : "Still no: stop and tell me"}
      </T>
    </View>
  );
}

function Line(props: { size: Size; height?: number; grow?: boolean; hidden?: boolean }) {
  const t = useTheme();
  return (
    <View
      style={{
        width: thick,
        height: props.height,
        minHeight: props.grow ? 12 : undefined,
        flexGrow: props.grow ? 1 : 0,
        marginLeft: middle(props.size),
        backgroundColor: props.hidden ? "transparent" : t.muted,
      }}
    />
  );
}

/** The line from one box to the next one. Its head touches the box. */
export function Arrow(props: { size: Size; label?: string }) {
  const t = useTheme();
  return (
    <View style={{ width: props.size.width, alignItems: "center" }}>
      <View style={{ width: thick, height: 39, backgroundColor: t.muted }} />
      <Head />
      {props.label && (
        <T size={13} muted style={{ position: "absolute", left: props.size.width / 2 + 12, top: 12 }}>
          {props.label}
        </T>
      )}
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

/** The shape of a box. */
const boxOf = (size: Size) =>
  ({
    width: size.width,
    minHeight: size.height,
    flexDirection: "row",
    alignItems: "center",
    gap: 10,
    paddingHorizontal: 14,
    paddingVertical: 8,
    borderRadius: 14,
    borderWidth: 1,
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
  const t = useTheme();
  return (
    <Pressable
      role="button"
      aria-label={`${props.group}: ${props.title}`}
      aria-pressed={props.selected}
      onPress={props.onPress}
      style={({ hovered }: Press) => ({
        ...boxOf(props.size),
        // The text does not move when the border changes.
        paddingHorizontal: props.selected ? 13 : 14,
        borderWidth: props.selected ? 2 : 1,
        borderStyle: props.empty ? "dashed" : "solid",
        borderColor: props.selected ? t.ink : t.edge,
        backgroundColor: hovered ? t.soft : t.surface,
      })}
    >
      {props.left}
      <BoxText group={props.group} title={props.title} />
    </Pressable>
  );
}
