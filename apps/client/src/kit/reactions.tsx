import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { useWindowDimensions, View } from "react-native";
import { Close } from "../icons";
import { names as listOf } from "../names";
import { corners, sizes, useTheme } from "../theme";
import { Avatar } from "./avatars";
import { Button, IconButton } from "./buttons";
import { type Anchor, Popover, useAnchor } from "./menus";
import { Touch } from "./press";
import { Sheet } from "./sheets";
import { T } from "./text";

/** Who put one emoji on a message. */
type Reacted = {
  emoji: string;
  /** The user is one of them. */
  mine: boolean;
  people: { personId: string; name: string }[];
  /** How many more people put it. The network does not say who they are. */
  unnamed: number;
};

const title = "Who reacted";

/** The people that the network only counts. */
function unnamedText({ unnamed, people, mine }: Reacted) {
  const other = people.length > 0 || mine ? "other " : "";
  return `${unnamed} ${other}${unnamed === 1 ? "person" : "people"}`;
}

/** For example "Theo Okafor, Jonas Weber and you". */
function namesOf(r: Reacted) {
  const you = r.people.length > 0 ? "you" : "You";
  return listOf([
    ...r.people.map((p) => p.name),
    ...(r.mine ? [you] : []),
    ...(r.unnamed > 0 ? [unnamedText(r)] : []),
  ]);
}

/** Runs when the page below moves, because a card and a label stay in their place. */
function useMoveBelow(run: () => void) {
  useEffect(() => {
    const move = (e: Event) => {
      if (!(e.target instanceof Element && e.target.closest('[role="dialog"][aria-label]'))) run();
    };
    document.addEventListener("wheel", move, true);
    document.addEventListener("scroll", move, true);
    return () => {
      document.removeEventListener("wheel", move, true);
      document.removeEventListener("scroll", move, true);
    };
  }, [run]);
}

/** A dark label above the thing that the pointer is on. It never leaves the screen. */
function Tip(props: { anchor: Anchor; children: string; onClose: () => void }) {
  const t = useTheme();
  const screen = useWindowDimensions();
  const [size, setSize] = useState({ width: 0, height: 0 });
  const { anchor: a } = props;
  useMoveBelow(props.onClose);
  const center = a.x + a.width / 2 - size.width / 2;
  const above = a.y - size.height - 6;
  return createPortal(
    <View
      aria-hidden
      onLayout={(e) => setSize(e.nativeEvent.layout)}
      style={{
        position: "absolute",
        zIndex: 10,
        left: Math.max(8, Math.min(center, screen.width - size.width - 8)),
        top: above < 8 ? a.y + a.height + 6 : above,
        maxWidth: 240,
        paddingHorizontal: 10,
        paddingVertical: 6,
        borderRadius: corners.inner,
        backgroundColor: t.ink,
        pointerEvents: "none",
        // Its place depends on its size.
        opacity: size.width > 0 ? 1 : 0,
      }}
    >
      <T size={sizes.text.small} weight="medium" color={t.onInk}>
        {props.children}
      </T>
    </View>,
    document.body,
  );
}

function PersonLine(props: {
  name: string;
  emoji: string;
  personId?: string;
  avatar?: string;
  short?: string;
}) {
  return (
    <View
      style={{
        minHeight: sizes.touch,
        flexDirection: "row",
        alignItems: "center",
        gap: 10,
        paddingHorizontal: 10,
      }}
    >
      <Avatar
        name={props.avatar ?? props.name}
        of={props.personId ? { case: "personId", value: props.personId } : undefined}
        short={props.short}
        size={32}
        letters={12}
      />
      <T weight="medium" lines={1} style={{ flex: 1, minWidth: 0 }}>
        {props.name}
      </T>
      <T size={18}>{props.emoji}</T>
    </View>
  );
}

/** Everybody who reacted, with the people of the first emoji at the top. */
function Everybody(props: { first: Reacted; all: Reacted[]; user: string; network: string }) {
  const { first, all, user, network } = props;
  return (
    <>
      {[first, ...all.filter((r) => r !== first)].map((r) => (
        <View key={r.emoji}>
          {r.people.map((p) => (
            <PersonLine key={p.personId} name={p.name} personId={p.personId} emoji={r.emoji} />
          ))}
          {r.mine && <PersonLine name="You" avatar={user} emoji={r.emoji} />}
          {r.unnamed > 0 && <PersonLine name={unnamedText(r)} short={`${r.unnamed}`} emoji={r.emoji} />}
        </View>
      ))}
      {all.some((r) => r.unnamed > 0) && (
        <T size={sizes.text.small} muted style={{ paddingHorizontal: 10, paddingVertical: 6 }}>
          {network} does not say who reacted.
        </T>
      )}
    </>
  );
}

/** A card beside the emoji, and a sheet from the bottom on a phone. */
function WhoReacted(props: {
  anchor: Anchor;
  first: Reacted;
  all: Reacted[];
  user: string;
  network: string;
  onToggle?: () => void;
  onClose: () => void;
}) {
  const phone = useWindowDimensions().width < 600;
  const { anchor, first, onToggle, onClose } = props;
  useMoveBelow(onClose);
  const people = (
    <>
      <Everybody {...props} />
      {onToggle && (
        <View style={{ paddingTop: 4 }}>
          <Button
            wide
            label={`${first.mine ? "Remove" : "Add"} your ${first.emoji}`}
            onPress={() => {
              onClose();
              onToggle();
            }}
          />
        </View>
      )}
    </>
  );
  if (phone)
    return (
      <Sheet title={title} onClose={onClose}>
        {/* The faces start below the title. */}
        <View style={{ marginHorizontal: -6 }}>{people}</View>
      </Sheet>
    );
  return (
    <Popover dialog anchor={anchor} label={title} width={270} height={340} radius={16} onClose={onClose}>
      <View style={{ flexDirection: "row", alignItems: "center", paddingLeft: 10 }}>
        <T bold heading style={{ flex: 1 }}>
          {title}
        </T>
        <IconButton label="Close" icon={Close} onPress={onClose} />
      </View>
      {people}
    </Popover>
  );
}

/** An emoji below a message, with the number of people. The pointer shows their names, and a press shows everybody. */
export function Reaction(props: {
  emoji: string;
  /** All the reactions of the message. */
  all: Reacted[];
  /** The name of the user, for the letters of the avatar. */
  user: string;
  /** Where the reactions come from. */
  network: string;
  /** Adds or removes the emoji of the user. Without it, the user cannot react. */
  onToggle?: () => void;
}) {
  const t = useTheme();
  const names = useAnchor();
  const everybody = useAnchor();
  const { emoji, all } = props;
  const reaction = all.find((r) => r.emoji === emoji);
  if (!reaction) return null;
  const { mine, people, unnamed } = reaction;
  const count = people.length + (mine ? 1 : 0) + unnamed;
  if (count === 0) return null; // The device keeps copies from before the names had a person.
  const who = namesOf(reaction);
  return (
    <View ref={names.ref}>
      <Touch
        ref={everybody.ref}
        role="button"
        aria-label={`${emoji}, ${who}. See who reacted`}
        aria-haspopup="dialog"
        onHoverIn={names.open}
        onHoverOut={names.close}
        onPress={everybody.open}
        style={({ pressed, hovered }) => ({
          flexDirection: "row",
          alignItems: "center",
          gap: 4,
          minHeight: 30,
          paddingHorizontal: 9,
          borderRadius: 15,
          borderWidth: 2,
          borderColor: mine ? t.ink : t.surface,
          backgroundColor: pressed ? t.pressed : hovered ? t.soft : t.tile,
        })}
      >
        <T size={sizes.text.small}>{emoji}</T>
        <T size={sizes.text.small} weight="medium">
          {count}
        </T>
      </Touch>
      {names.anchor && !everybody.anchor && (
        <Tip anchor={names.anchor} onClose={names.close}>
          {who}
        </Tip>
      )}
      {everybody.anchor && (
        <WhoReacted {...props} anchor={everybody.anchor} first={reaction} onClose={everybody.close} />
      )}
    </View>
  );
}
