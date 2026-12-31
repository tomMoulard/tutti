import { useEffect, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import {
  type ActionInfo,
  type Group,
  isFieldKey,
  isGlobal,
  keptKeys,
  keyLabels,
  keysOf,
  keysOfEvent,
  pauseShortcuts,
  sharesKeys,
} from "./actions";
import { KeySet, type Settings } from "./gen/tutti/v1/tutti_pb";
import { Button, Card, Column, ErrorText, Net, Row, Section, Select, T, Tap } from "./kit";
import { Keys } from "./Palette";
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
    <Row>
      <Select
        label="Key set"
        value={props.settings.keySet}
        onChange={(keySet) => props.set({ keySet })}
        options={keySets}
      />
      <Button label={`All ${props.count}`} open={props.all} onPress={() => props.onAll(!props.all)} />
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
  const { actions, set } = props;
  const { shortcuts } = props.settings;
  const [waiting, setWaiting] = useState<ActionInfo>();
  const refused = useGlobalKeyChoice(waiting !== undefined);
  const save = (a: ActionInfo, keys: string) => {
    const { [a.id]: _, ...others } = shortcuts;
    if (isFieldKey(a.id, keys)) return set({ enterIsSend: keys === "enter", shortcuts: others });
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
      <Column width={400}>
        {card("Move around")}
        {card("Chats")}
      </Column>
      <Column width={400}>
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
  /** The other command with the same keys. */
  shares?: ActionInfo;
  /** The Mac does not give the keys to the app. */
  refused: boolean;
  waits: boolean;
  onPress: () => void;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const { action: a, keys, shares, waits } = props;
  const note = waits
    ? "Backspace removes them. Escape keeps them."
    : shares
      ? `${keyLabels(keys).join(" ")} is also ${shares.label}. Pick another key.`
      : props.refused && "This Mac does not give these keys to Tutti. Pick another key.";
  return (
    <Tap
      label={`Change the keys of ${a.label}`}
      selected={waits}
      onPress={props.onPress}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 12,
        minHeight: sizes.row,
        paddingLeft: spaces.side,
        paddingRight: phone ? spaces.side : 26,
        paddingVertical: spaces.gap,
      }}
    >
      {a.network && <Net network={a.network} />}
      <View style={{ flex: 1, minWidth: 0 }}>
        <T weight="medium" lines={waits ? 1 : 2}>
          {a.label}
        </T>
        {note && (
          <T size={sizes.text.second} muted>
            {note}
          </T>
        )}
      </View>
      {waits ? (
        <View
          style={{
            minHeight: 40,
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
      ) : keys ? (
        <Keys keys={keys} />
      ) : (
        <T size={13} muted>
          None
        </T>
      )}
      {(waits || !phone) && (
        <T weight="medium" style={{ paddingLeft: phone ? 0 : 10 }}>
          {waits ? "Cancel" : "Change"}
        </T>
      )}
    </Tap>
  );
}
