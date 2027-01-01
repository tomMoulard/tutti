import { createContext, Fragment, useContext, useState } from "react";
import {
  type GestureResponderEvent,
  ScrollView,
  type TextInputKeyPressEvent,
  type TextStyle,
  View,
} from "react-native";
import type { NamePick } from "./drafts";
import type { Chat, Mention, Message, Network, Team } from "./gen/tutti/v1/tutti_pb";
import { Group } from "./icons";
import { type Anchor, Net, T, Tap } from "./kit";
import { firstName } from "./names";
import { usePrefs } from "./prefs";
import { useTheme } from "./theme";

/** Somebody that a message can name. */
export type Choice = {
  /** The name on the network, because it leaves in the text. */
  name: string;
  /** The name in Tutti. A search finds it, but it never leaves. */
  known?: string;
  /** Empty for everyone, and for a group. */
  identityId: string;
  /** A group of persons that the network has. */
  groupId?: string;
  network: string;
};

/** The members of a team, and "everyone" when a network of the team has it. */
export function choicesOf(team: Team | undefined, networks: Network[]): Choice[] {
  if (!team) return [];
  const all = team.members.map((m) => ({
    name: m.networkName || m.name,
    known: m.name,
    identityId: m.identityId,
    network: m.network,
  }));
  const canAll = networks.some((n) => n.canMentionEveryone && all.some((m) => m.network === n.id));
  return canAll ? [...all, { name: "everyone", identityId: "", network: "" }] : all;
}

/** The groups of the networks that the messages of a team name. The user can name them too. */
export function groupsIn(messages: Message[] | undefined, teamId: string): Choice[] {
  const found = new Map<string, Choice>();
  for (const m of messages ?? [])
    for (const x of m.teamId === teamId ? m.mentions : [])
      if (x.groupId)
        found.set(x.groupId, {
          name: m.body.slice(x.start + 1, x.start + x.length),
          identityId: "",
          groupId: x.groupId,
          network: m.network,
        });
  return [...found.values()];
}

type Naming = { start: number; length: number } & ReturnType<typeof meaning>;

/** Who a choice is, in the message that leaves. */
const meaning = (c: Choice) => ({
  identityId: c.identityId,
  groupId: c.groupId ?? "",
  everyone: !c.identityId && !c.groupId,
});

const plain = (s: string) => s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();
const letter = /[\p{L}\p{N}_]/u;

/**
 * Finds the names after an "@". Two members can have one name, so `picks` has
 * the member that the user selected for the name at each place.
 */
export function mentionsIn(text: string, choices: Choice[], picks: NamePick[]): Naming[] {
  const longest = [...choices].sort((a, b) => b.name.length - a.name.length);
  const out: Naming[] = [];
  for (let at = text.indexOf("@"); at >= 0; at = text.indexOf("@", at + 1)) {
    if (letter.test(text[at - 1] ?? "")) continue; // It is an email address.
    const has = (c: Choice) => {
      const end = at + 1 + c.name.length;
      return text.slice(at + 1, end).toLowerCase() === c.name.toLowerCase() && !letter.test(text[end] ?? "");
    };
    const found = longest.filter(has);
    const picked = picks.find((p) => p.at === at)?.id;
    const first = found.find((c) => c.identityId && c.identityId === picked) ?? found[0];
    if (!first) continue;
    out.push({ start: at, length: first.name.length + 1, ...meaning(first) });
  }
  return out;
}

/**
 * Moves the selected members with their names when the text changes. A name
 * inside the changed part loses its member.
 */
export function movePicks(picks: NamePick[], before: string, after: string): NamePick[] {
  if (picks.length === 0 || before === after) return picks;
  const short = Math.min(before.length, after.length);
  let same = 0;
  while (same < short && before[same] === after[same]) same++;
  let end = 0;
  while (end < short - same && before[before.length - 1 - end] === after[after.length - 1 - end]) end++;
  const by = after.length - before.length;
  return picks.flatMap((p) =>
    p.at < same ? [p] : p.at >= before.length - end ? [{ ...p, at: p.at + by }] : [],
  );
}

/** The list of names that opens after an "@" in the composer. */
export function useMentions(props: {
  choices: Choice[];
  text: string;
  /** The place of the cursor. */
  cursor: number;
  /** Puts the text in the field, with the cursor at a place. */
  onText: (text: string, cursor: number) => void;
  /** The members that the user selected. They live with the draft. */
  picks: NamePick[];
  onPicks: (picks: NamePick[]) => void;
}) {
  const { choices, text, cursor, picks } = props;
  const [seen, setSeen] = useState(text);
  if (seen !== text) {
    setSeen(text);
    const moved = movePicks(picks, seen, text);
    if (moved !== picks) props.onPicks(moved);
  }
  const [row, setRow] = useState({ query: "", at: 0 });
  const [closed, setClosed] = useState<number>();
  const written = /(?:^|[^\p{L}\p{N}_])@([^@\n]{0,40})$/u.exec(text.slice(0, cursor));
  const query = plain(written?.[1] ?? "");
  const start = cursor - (written?.[1]?.length ?? 0) - 1;
  if (closed !== undefined && !(written && closed === start)) setClosed(undefined);
  const found =
    written && closed !== start
      ? choices.filter(
          (c) =>
            [c.name, c.known ?? ""].some((n) => ` ${plain(n)}`.includes(` ${query}`)) &&
            !query.startsWith(" "),
        )
      : [];
  const at = row.query === query ? Math.min(row.at, found.length - 1) : 0;

  const pick = (c: Choice) => {
    const name = `@${c.name} `;
    const next = text.slice(0, start) + name + text.slice(cursor).replace(/^ /, "");
    const others = movePicks(picks, text, next).filter((p) => p.at !== start);
    props.onPicks(c.identityId ? [...others, { at: start, id: c.identityId }] : others);
    setSeen(next);
    props.onText(next, start + name.length);
  };
  return {
    found,
    at,
    pick,
    /**
     * The mentions of the text that leaves. It can differ from the text of the
     * field, for example by an emoji, so each name takes its member by its order.
     */
    mentions: (body: string) => {
      const own = mentionsIn(text, choices, picks);
      const out = mentionsIn(body, choices, []);
      if (out.length !== own.length) return out;
      return own.map((m, i) => ({ ...m, start: out[i]?.start ?? 0 }));
    },
    /** Uses a key for the list. It returns false when the key is for the text. */
    onKey: (e: TextInputKeyPressEvent) => {
      const choice = found[at];
      if (!choice) return false;
      const { key } = e.nativeEvent;
      const by = key === "ArrowDown" ? 1 : key === "ArrowUp" ? -1 : 0;
      if (by) setRow({ query, at: (at + by + found.length) % found.length });
      else if (key === "Enter" || key === "Tab") pick(choice);
      else if (key === "Escape") setClosed(start);
      else return false;
      e.preventDefault();
      return true;
    },
    /** Tells a screen reader which name is selected. */
    field: found.length > 0 && {
      "aria-autocomplete": "list",
      "aria-controls": "mentions",
      "aria-activedescendant": `mention-${at}`,
    },
  };
}

// React Native does not know this role, but the browser does.
const list = { role: "listbox" } as object;

export function MentionList(props: Pick<ReturnType<typeof useMentions>, "found" | "at" | "pick">) {
  const t = useTheme();
  if (props.found.length === 0) return null;
  // The field keeps the focus, so that the keyboard of a phone stays open.
  const keepFocus = { onMouseDown: (e: { preventDefault: () => void }) => e.preventDefault() };
  return (
    <View
      {...keepFocus}
      style={{
        position: "absolute",
        bottom: "100%",
        left: 0,
        right: 0,
        maxWidth: 360,
        marginBottom: 6,
        borderRadius: 16,
        borderWidth: 1,
        borderColor: t.edge,
        backgroundColor: t.surface,
        boxShadow: `0 6px 18px ${t.shadow}`,
      }}
    >
      <ScrollView keyboardShouldPersistTaps="always" style={{ maxHeight: 232 }}>
        <View id="mentions" {...list} aria-label="Members to name" style={{ padding: 6 }}>
          {props.found.map((c, i) => (
            <Tap
              key={c.identityId || c.groupId || c.name}
              id={`mention-${i}`}
              ref={(el) => {
                if (i === props.at)
                  (el as unknown as HTMLElement | null)?.scrollIntoView?.({ block: "nearest" });
              }}
              role="option"
              tabIndex={-1}
              label={c.name}
              selected={i === props.at}
              corner="control"
              onPress={() => props.pick(c)}
              style={{
                minHeight: 44,
                flexDirection: "row",
                alignItems: "center",
                gap: 10,
                paddingHorizontal: 10,
              }}
            >
              {c.network ? <Net network={c.network} /> : <Group color={t.ink} />}
              <T size={14} weight="medium" lines={1} style={{ flex: 1 }}>
                {c.name}
              </T>
              {(!c.identityId || (c.known && c.known !== c.name)) && (
                <T size={13} muted lines={1}>
                  {c.identityId ? c.known : c.groupId ? "Group" : "All the members"}
                </T>
              )}
            </Tap>
          ))}
        </View>
      </ScrollView>
    </View>
  );
}

// The marks of a text split it before they show. One character of the private
// area of Unicode takes the place of each name, so that no mark cuts a name.
const area = 0xe000;
const places = /([\ue000-\ue0ff])/;

/** `who` is `Mention.identityId`. */
export type Named = { text: string; me: boolean; who: string; start: number };

/** The chat of the member that a message names, or the one of the team for everyone else. */
export function chatOfName(teams: Team[], who: string, team: Chat["target"]): Chat["target"] {
  const member = teams.flatMap((x) => x.members).find((x) => x.identityId === who);
  return member ? { case: "personId", value: member.personId } : team;
}

/** A name that the user pressed, with its place on the screen. */
export type PressedName = { text: string; start: number; anchor: Anchor };

const Press = createContext<((name: PressedName) => void) | undefined>(undefined);
/** Makes each name below it open something. */
export const NamePress = Press.Provider;

/** Takes the names out of a text. `showNames` puts them back. */
export function takeNames(body: string, mentions: Mention[]): { text: string; names: Named[] } {
  if (places.test(body)) return { text: body, names: [] };
  const names: Named[] = [];
  let text = "";
  let from = 0;
  for (const m of mentions) {
    text += body.slice(from, m.start) + String.fromCharCode(area + names.length);
    from = m.start + m.length;
    names.push({
      text: body.slice(m.start, from),
      me: m.me || m.everyone,
      who: m.identityId,
      start: m.start,
    });
  }
  return { text: text + body.slice(from), names };
}

/** Puts the names back in a text without marks, such as code. */
export const withNames = (text: string, names: Named[]) =>
  text
    .split(places)
    .map((s) => names[s.charCodeAt(0) - area]?.text ?? s)
    .join("");

const underlined = { textDecorationLine: "underline", textUnderlineOffset: 3 } as TextStyle;

const placeOn = (e: GestureResponderEvent): Anchor => {
  const { x, y, width, height } = (e.currentTarget as unknown as HTMLElement).getBoundingClientRect();
  return { x, y, width, height };
};

/** A text with its names. The name of the user is stronger. */
export function ShowNames(props: {
  text: string;
  names: Named[];
  color: string;
  /** Makes each name a button. */
  onName?: (who: string) => void;
}) {
  const { shortMentions } = usePrefs();
  const { color, onName } = props;
  const press = useContext(Press);
  return props.text.split(places).map((s, i) => {
    const name = props.names[s.charCodeAt(0) - area];
    return (
      // The parts of one text keep their order.
      <Fragment key={i}>
        {name ? (
          <T
            bold
            color={color}
            onPress={
              onName
                ? () => onName(name.who)
                : press && ((e) => press({ text: name.text, start: name.start, anchor: placeOn(e) }))
            }
            style={
              onName
                ? underlined
                : {
                    borderRadius: 5,
                    backgroundColor: `${color}${name.me ? "3D" : "14"}`,
                    color,
                    textDecorationLine: "none",
                  }
            }
          >
            {shortMentions ? firstName(name.text) : name.text}
          </T>
        ) : (
          s
        )}
      </Fragment>
    );
  });
}
