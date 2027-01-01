import { type ComponentRef, useEffect, useRef, useState } from "react";
import { useWindowDimensions, View, type ViewStyle } from "react-native";
import {
  type ActionInfo,
  type Group,
  isFieldKey,
  isGlobal,
  keptKeys,
  keyLabels,
  keysOf,
  keysOfEvent,
  moreKeysOf,
  pauseShortcuts,
  sharesKeys,
} from "./actions";
import { KeySet, type Settings } from "./gen/tutti/v1/tutti_pb";
import { Button, Card, Column, ErrorText, Net, Row, Section, Select, T, Tap, useTip } from "./kit";
import { useLineHeight } from "./kit/lined";
import { Keys } from "./Palette";
import { sendKey } from "./prefs";
import type { SetOptions } from "./Settings";
import { useGlobalKeyChoice } from "./shell";
import { corners, sizes, spaces, useTheme } from "./theme";

const keySets = [
  { label: "Tutti keys", value: KeySet.UNSPECIFIED },
  { label: "Slack keys", value: KeySet.SLACK },
  { label: "Gmail keys", value: KeySet.GMAIL },
  { label: "No keys", value: KeySet.NONE },
];

/** The keys to start from, and the switch for the commands that few people use. */
export function KeyControls(props: {
  settings: Settings;
  set: SetOptions;
  count: number;
  all: boolean;
  onAll: (all: boolean) => void;
}) {
  return (
    <Row gap={10}>
      <Select
        label="Key set"
        value={props.settings.keySet}
        onChange={(keySet) => props.set({ keySet })}
        options={keySets}
      />
      <Button
        space="roomy"
        label={`All ${props.count}`}
        open={props.all}
        onPress={() => props.onAll(!props.all)}
      />
    </Row>
  );
}

/**
 * True when the Mac app can take these keys from all the apps. Each app then loses them, so a
 * letter alone is not enough. For the app, "mod" is Command and never Control.
 */
const canBeGlobal = (e: KeyboardEvent, keys: string) =>
  /^(mod|alt)\+(.*\+)?([^+]|space|arrow\w+)$/.test(keys) &&
  !e.ctrlKey &&
  e.shiftKey === keys.includes("shift+");

/** True when a command can have the pressed keys. */
function canHave(a: ActionInfo, e: KeyboardEvent, keys: string) {
  if (isFieldKey(a.id, keys)) return true;
  // These three operate the control that has the focus.
  if (/^(shift\+)?(enter|space|tab)$/.test(keys)) return false;
  if (a.id === "filter") return /\+[1-9]$/.test(keys);
  return !isGlobal(a) || canBeGlobal(e, keys);
}

/** The space between two parts of the page on a phone. */
export const phoneGap = 24;

/** The page "Shortcuts". */
export function ShortcutsPage(props: {
  settings: Settings;
  actions: ActionInfo[];
  /** Also shows the commands that few people use. */
  all: boolean;
  set: SetOptions;
  error: string;
}) {
  const phone = useWindowDimensions().width < 600;
  const gap = phone ? phoneGap : undefined;
  const { actions, set } = props;
  const { shortcuts } = props.settings;
  const [waiting, setWaiting] = useState<ActionInfo>();
  const refused = useGlobalKeyChoice(waiting !== undefined);
  const save = (a: ActionInfo, keys: string) => {
    const { [a.id]: _, ...others } = shortcuts;
    if (isFieldKey(a.id, keys)) return set({ [sendKey()]: keys === "enter", shortcuts: others });
    const own = keptKeys(a.id, keys);
    // Nothing takes the key of the message field away, because each message needs it.
    const isDefault = own === a.keys || (a.id === "send" && !own);
    set({ shortcuts: isDefault ? others : { ...others, [a.id]: own } });
  };
  useEffect(() => {
    if (!waiting) return;
    pauseShortcuts(true);
    const onKey = (e: KeyboardEvent) => {
      e.preventDefault();
      e.stopPropagation();
      const keys = keysOfEvent(e);
      if (keys === "backspace" || keys === "delete") save(waiting, "");
      else if (keys && keys !== "escape") {
        if (!canHave(waiting, e, keys)) return;
        save(waiting, keys);
      }
      if (keys) setWaiting(undefined);
    };
    document.addEventListener("keydown", onKey, true);
    return () => {
      pauseShortcuts(false);
      document.removeEventListener("keydown", onKey, true);
    };
  });
  const card = (group: Group) => {
    const shown = actions.filter((a) => a.group === group && (props.all || !a.rare));
    return (
      shown.length > 0 && (
        <Section title={group}>
          <Card>
            {shown.map((a) => (
              <Line
                key={a.id}
                action={a}
                keys={keysOf(a, shortcuts)}
                more={moreKeysOf(a, shortcuts)}
                shares={sharesKeys(a, actions, shortcuts)}
                refused={refused.includes(a.id)}
                waits={waiting?.id === a.id}
                // A second press keeps the keys, as Escape does.
                onPress={() => setWaiting(waiting?.id === a.id ? undefined : a)}
              />
            ))}
          </Card>
        </Section>
      )
    );
  };
  return (
    <>
      {(phone || props.error !== "") && (
        <View style={{ width: "100%", gap: 8 }}>
          {phone && (
            <T size={sizes.text.second} muted>
              For a keyboard connected to this phone. Tap a line to change its keys.
            </T>
          )}
          <ErrorText text={props.error} />
        </View>
      )}
      <Column width={400} gap={gap}>
        {card("Move around")}
        {card("Chats")}
      </Column>
      <Column width={400} gap={gap}>
        {card("Write and send")}
        {card("Assistant")}
        {card("Everywhere on this computer")}
        {card("Networks")}
      </Column>
    </>
  );
}

function Line(props: {
  action: ActionInfo;
  keys: string;
  /** The keys that do the same. */
  more: string;
  /** The next command with the same keys. */
  shares?: ActionInfo;
  /** The Mac does not give the keys to the app. */
  refused: boolean;
  waits: boolean;
  onPress: () => void;
}) {
  const phone = useWindowDimensions().width < 600;
  const { action: a, keys, more, shares, waits, onPress } = props;
  const note = shares
    ? `${keyLabels(keys).join(" ")} is also ${shares.label}. Pick another key.`
    : props.refused && "This Mac does not give these keys to Tutti. Pick another key.";
  const row: ViewStyle = {
    flexDirection: "row",
    alignItems: "center",
    gap: spaces.near,
    minHeight: sizes.row,
    paddingHorizontal: spaces.side,
    paddingTop: spaces.gap + useLineHeight(),
    paddingBottom: spaces.gap,
  };
  const content = (
    <>
      {a.network && <Net network={a.network} />}
      <View style={{ flex: 1, minWidth: 0 }}>
        <T weight="medium" lines={waits ? 1 : 2}>
          {a.label}
        </T>
        {note && !waits && (
          <T size={sizes.text.second} muted>
            {note}
          </T>
        )}
      </View>
      {waits ? <NewKeys /> : <OwnKeys keys={keys} more={more} />}
    </>
  );
  const change = `Change the keys of ${a.label}`;
  if (phone)
    return (
      <Tap label={change} aria-pressed={waits} onPress={onPress} style={row}>
        {content}
        {waits && <T weight="medium">Cancel</T>}
      </Tap>
    );
  return (
    <View role="group" aria-label={a.label} style={row}>
      {content}
      <Button
        kind="quiet"
        space="near"
        label={waits ? "Cancel" : "Change"}
        hint={waits ? `Cancel the new keys of ${a.label}` : change}
        onPress={onPress}
      />
    </View>
  );
}

/** The place of the keys while the page waits for new ones. */
function NewKeys() {
  const t = useTheme();
  return (
    <View
      style={{
        minHeight: sizes.touch,
        justifyContent: "center",
        paddingHorizontal: 12,
        borderRadius: corners.control,
        borderWidth: 2,
        borderColor: t.ink,
        backgroundColor: t.surface,
      }}
    >
      <T size={14}>Press the new keys</T>
    </View>
  );
}

/** The keys of a command. The mouse tells the ones that do the same. */
function OwnKeys(props: { keys: string; more: string }) {
  const box = useRef<ComponentRef<typeof View>>(null);
  useTip(box, props.more && `${keyLabels(props.more).join(" ")} does the same.`);
  if (!props.keys)
    return (
      <T size={13} muted>
        None
      </T>
    );
  return (
    <View ref={box}>
      <Keys keys={props.keys} />
    </View>
  );
}
