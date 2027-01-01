import { createContext, type ReactNode, type RefObject, useContext, useEffect, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { useActions } from "./actions";
import { api, inOrder, useAction, useLive } from "./api";
import { useFocusSpace } from "./focus";
import {
  type Account,
  ChangeKind,
  type ChatElsewhere,
  ClosedSpace,
  type NotSent,
  type Space,
  type SpaceSwitch,
} from "./gen/tutti/v1/tutti_pb";
import { UnlockSheet } from "./Hidden";
import { menuTextOf } from "./Hours";
import { Down, Grid, Lock, Next } from "./icons";
import { keptName } from "./kept";
import {
  AnswerBar,
  Badge,
  Button,
  Card,
  ErrorText,
  IconButton,
  MenuLine,
  MenuRow,
  Net,
  Popover,
  Row,
  Segments,
  Sheet,
  T,
  Tap,
  useAnchor,
} from "./kit";
import { nameOf, useAccounts } from "./NetworksPage";
import { firstName } from "./names";
import { PrefsContext } from "./prefs";
import { sizes, useTheme } from "./theme";
import { minuteTime, soonTime, time } from "./time";

/** The view of all the accounts. */
export const everything = "";

type SpacesNow = {
  spaces: Space[];
  /** Undefined for "Everything". */
  open?: Space;
  notSent: NotSent[];
  error: string;
  /** True for a space that needs an unlock. */
  isLocked: (space?: Space) => boolean;
  /** Asks for the unlock that a space needs, then acts. */
  unlock: (spaceId: string, act: () => void) => void;
  /** Opens a space on all the devices, after the unlock that it needs. */
  go: (spaceId: string, then?: () => void) => void;
  /** Opens a space until the user changes it. Its hours do not close it. */
  stay: (spaceId: string) => void;
  /** Set until the user saw that the hours opened a different space. */
  switched?: SpaceSwitch;
  /** Changes the spaces, after the unlock that they need. */
  change: (run: () => Promise<unknown>, then?: () => void) => void;
};

const SpacesContext = createContext<SpacesNow>({
  spaces: [],
  notSent: [],
  error: "",
  isLocked: () => false,
  unlock: () => undefined,
  go: () => undefined,
  stay: () => undefined,
  change: () => undefined,
});
export const useSpaces = () => useContext(SpacesContext);

export function Spaces(props: { unlocked: boolean; minutes: number; children: ReactNode }) {
  const [some, setSome] = useState(false);
  const { data } = useLive("spaces", some ? [ChangeKind.CHAT, ChangeKind.ACCOUNT] : [], (hub) =>
    hub.listSpaces({}),
  );
  const spaces = data?.spaces ?? [];
  if (some !== spaces.length > 0) setSome(!some);
  const { run, error } = useAction();
  const [door, setDoor] = useState<{ title: string; act: () => void }>();
  const isLocked = (space?: Space) => (space?.askPasskey ?? false) && !props.unlocked;
  const behind = (title: string, locked: boolean, act: () => void) =>
    locked ? setDoor({ title, act }) : act();
  const unlock = (spaceId: string, act: () => void) => {
    const space = spaces.find((s) => s.id === spaceId);
    behind(`Open ${space?.name}`, isLocked(space), act);
  };
  const openSpace = (spaceId: string, stay: boolean, then?: () => void) =>
    unlock(spaceId, () => void run(() => api.openSpace({ spaceId, stay })).then((ok) => ok && then?.()));
  const now: SpacesNow = {
    spaces,
    open: spaces.find((s) => s.id === data?.openSpaceId),
    notSent: data?.notSent ?? [],
    error,
    isLocked,
    unlock,
    go: (spaceId, then) => openSpace(spaceId, false, then),
    stay: (spaceId) => openSpace(spaceId, true),
    switched: data?.switched,
    change: (save, then) =>
      behind(
        "Change your spaces",
        spaces.some(isLocked),
        () => void run(() => inOrder(save)).then((ok) => ok && then?.()),
      ),
  };
  useFocusSpace(spaces, data?.openSpaceId ?? everything, now.go);
  return (
    <SpacesContext value={now}>
      {props.children}
      {door && (
        <UnlockSheet
          minutes={props.minutes}
          title={door.title}
          note="This also shows your hidden chats."
          onDone={door.act}
          onClose={() => setDoor(undefined)}
        />
      )}
    </SpacesContext>
  );
}

/** Saves each space that the edit changes. */
export async function editSpaces(edit: (space: Space) => Space) {
  // The values on the screen can be older than the last save.
  const { spaces } = await api.listSpaces({});
  for (const old of spaces) {
    const space = edit(old);
    if (space !== old) await api.saveSpace({ space });
  }
}

/** Puts an account in some spaces, and in no other one. */
const putAccount = (id: string, isIn: (space: Space) => boolean) =>
  editSpaces((s) => {
    if (isIn(s) === s.accountIds.includes(id)) return s;
    return { ...s, accountIds: isIn(s) ? [...s.accountIds, id] : s.accountIds.filter((x) => x !== id) };
  });

/** The spaces of a new user. The first answer to "Which space?" makes them. */
export const startNames = ["Work", "Private"];

/** Puts accounts in the space with this name, and in no other one. */
export async function putInSpace(accounts: Account[], name: string) {
  const { spaces } = await api.listSpaces({});
  if (spaces.length === 0) for (const start of startNames) await api.saveSpace({ space: { name: start } });
  for (const { id } of accounts) await putAccount(id, (s) => s.name === name);
}

const together = (spaces: Space[]) => (spaces.length === 2 ? "Both together" : "All together");

/** What the user sees of the messages in a closed space: nothing, a dot, or a number. */
function ClosedMark(props: { unread: number }) {
  const t = useTheme();
  const { closedSpace } = useContext(PrefsContext);
  if (props.unread === 0 || closedSpace === ClosedSpace.UNSPECIFIED) return null;
  if (closedSpace === ClosedSpace.NUMBER) return <Badge value={props.unread} />;
  return (
    <View
      {...{ dataSet: { dot: "space" } }}
      style={{ width: 8, height: 8, borderRadius: 4, backgroundColor: t.ink }}
    />
  );
}

/** The name of the button that changes the space. */
const changeLabel = (open?: Space) => `Space: ${open?.name ?? "Everything"}. Change`;

/** The spaces in the folded list. Their menu needs the width of the open list. */
export function SpaceButton(props: { onPress: () => void }) {
  const { spaces, open } = useSpaces();
  const some = spaces.length > 0;
  useActions(some ? [{ id: "space", run: props.onPress }] : []);
  return some && <IconButton label={changeLabel(open)} icon={Grid} onPress={props.onPress} />;
}

/** The name on top of the chat list. With spaces, it opens their menu. */
export function SpaceTitle(props: {
  /** True when the menu opens together with the list, one time. */
  asked: RefObject<boolean>;
  onSettings: () => void;
}) {
  const t = useTheme();
  const { hideEverything } = useContext(PrefsContext);
  const { spaces, open, isLocked, go } = useSpaces();
  const { width } = useWindowDimensions();
  const size = width >= 820 ? 20 : 26;
  const menu = useAnchor();
  useActions(spaces.length > 0 ? [{ id: "space", run: menu.open }] : []);
  const { asked } = props;
  useEffect(() => {
    if (asked.current) menu.open();
    asked.current = false;
  });
  if (spaces.length === 0)
    return (
      <T bold size={size} heading style={{ flex: 1 }}>
        Tutti
      </T>
    );
  const then = (act: () => void) => () => {
    menu.close();
    act();
  };
  const phone = width < 600;
  const look = { weight: "semibold", height: phone ? 64 : 56 } as const;
  const rows = (
    <View style={{ gap: 2, marginHorizontal: phone ? -6 : 0 }}>
      {spaces.map((s) => (
        <MenuRow
          {...look}
          key={s.id}
          label={s.name}
          detail={menuTextOf(s, spaces)}
          selected={s === open}
          right={isLocked(s) ? <Lock color={t.muted} /> : <ClosedMark unread={s.unread} />}
          onPress={then(() => go(s.id))}
        />
      ))}
      {(!hideEverything || !open) && (
        <MenuRow
          {...look}
          label="Everything"
          detail={together(spaces)}
          selected={!open}
          onPress={then(() => go(everything))}
        />
      )}
      <MenuLine space={phone ? 6 : 4} />
      <MenuRow
        height={phone ? 48 : 44}
        label="Accounts and hours"
        right={phone && <Next color={t.ink} />}
        onPress={then(props.onSettings)}
      />
    </View>
  );
  return (
    <View ref={menu.ref} style={{ flex: 1, alignItems: "flex-start" }}>
      <Tap
        label={changeLabel(open)}
        aria-haspopup="menu"
        corner="control"
        onPress={menu.open}
        style={{
          maxWidth: "100%",
          minHeight: sizes.touch,
          flexDirection: "row",
          alignItems: "center",
          gap: 6,
          marginLeft: -8,
          paddingHorizontal: 8,
        }}
      >
        <T bold size={size} heading lines={1} style={{ flexShrink: 1 }}>
          {open?.name ?? "Everything"}
        </T>
        <Down size={phone ? 18 : 16} color={t.ink} />
        <ClosedMark unread={spaces.reduce((n, s) => n + s.unread, 0)} />
      </Tap>
      {menu.anchor &&
        (phone ? (
          <Sheet bare="list" title="Spaces" onClose={menu.close}>
            {rows}
          </Sheet>
        ) : (
          <Popover anchor={{ ...menu.anchor, x: 12 }} label="Spaces" gap={0} width={312} onClose={menu.close}>
            {rows}
          </Popover>
        ))}
    </View>
  );
}

/** Tells that the hours opened a different space, until the user answers. */
export function SwitchBar() {
  const { spaces, open, switched, go, stay } = useSpaces();
  const left = spaces.find((s) => s.id === switched?.fromSpaceId);
  if (!open || !switched || !left) return null;
  const ends = open.hours?.weekdays.length
    ? `${open.name} ends at ${minuteTime(open.hours.endMinute)}.`
    : undefined;
  return (
    <AnswerBar
      title={`${time(switched.at)}. You are in ${open.name} now.`}
      text={switched.quietUntil ? `${left.name} is quiet until ${soonTime(switched.quietUntil)}.` : ends}
      answers={[
        { label: `Stay in ${left.name}`, onPress: () => stay(left.id) },
        { label: "OK", onPress: () => go(open.id) },
      ]}
    />
  );
}

/** Takes the place of the chats while the open space waits for the passkey. */
export function LockedSpace() {
  const { open, go } = useSpaces();
  if (!open) return null;
  return (
    <View style={{ padding: 12, gap: 12, alignItems: "flex-start" }}>
      <T muted>{open.name} asks for your passkey.</T>
      <Button kind="solid" label={`Open ${open.name}`} onPress={() => go(open.id)} />
    </View>
  );
}

/** The spaces of an account, as one press for each. */
export function SpaceChoice(props: { account: Account }) {
  const { spaces, change } = useSpaces();
  const { id } = props.account;
  const chosen = spaces.filter((s) => s.accountIds.includes(id)).map((s) => s.id);
  return (
    <Segments
      edged
      high="row"
      options={spaces.map((s) => ({ label: s.name, value: s.id }))}
      values={chosen}
      onChange={(spaceId) => {
        // An account without a space is in none of the lists of its user.
        if (chosen.join() === spaceId) return;
        change(() => putAccount(id, (s) => s.accountIds.includes(id) !== (s.id === spaceId)));
      }}
    />
  );
}

const before = () => keptName("accounts-before");
/**
 * Remembers the accounts before the user adds one, to know which one is new. An
 * account that still waits for its space stays new.
 */
export function rememberAccounts(networks: { accounts: Account[] }[], spaces: Space[]) {
  const known = networks.flatMap((n) => n.accounts).filter((a) => !isNew(a) || hasSpace(a, spaces));
  localStorage.setItem(before(), JSON.stringify(known.map((a) => a.id)));
}
export const hasSpace = (a: Account, spaces: Space[]) => spaces.some((s) => s.accountIds.includes(a.id));
function isNew(a: Account): boolean {
  const known = localStorage.getItem(before());
  return known !== null && !(JSON.parse(known) as string[]).includes(a.id);
}

/** Asks for the space of an account that the user just added. */
export function SpaceQuestion() {
  return useSpaces().spaces.length > 0 && <Question />;
}

function Question() {
  const { spaces, change } = useSpaces();
  const { networks } = useAccounts();
  const account = networks.flatMap((n) => n.accounts).find((a) => isNew(a) && !hasSpace(a, spaces));
  if (!account) return null;
  const put = (isIn: (space: Space) => boolean) => () => change(() => putAccount(account.id, isIn));
  return (
    <SpaceCard title="Where does this account go?">
      <T bold>Where does this account go?</T>
      <NetText network={account.network}>
        <T size={14}>
          {account.label}, {nameOf(account)}
        </T>
      </NetText>
      <Row>
        {spaces.map((s, i) => (
          <Button
            key={s.id}
            kind={i === 0 ? "solid" : "soft"}
            label={s.name}
            onPress={put((x) => x.id === s.id)}
          />
        ))}
        {spaces.length > 1 && (
          <Button label={spaces.length === 2 ? "Both" : "All"} onPress={put(() => true)} />
        )}
      </Row>
      <T size={13} muted>
        All its chats go to that space. You can change it later.
      </T>
    </SpaceCard>
  );
}

/** The messages of the closed spaces that did not leave, because the user must know. */
export function NotSentElsewhere() {
  const t = useTheme();
  const { spaces, notSent, error, go } = useSpaces();
  return (
    <>
      <ErrorText text={error} />
      {notSent.map((n) => {
        const place = spaces.find((s) => s.id === n.spaceId)?.name ?? "Everything";
        const text = n.messages === 1 ? "1 message was not sent" : `${n.messages} messages were not sent`;
        return (
          <SpaceCard key={`${n.spaceId}/${n.network}`} title={`Not sent in ${place}`}>
            <NetText network={n.network}>
              <T size={14} color={t.danger}>
                {text} in {place}
              </T>
            </NetText>
            <Row>
              <Button label={`Open in ${place}`} onPress={() => go(n.spaceId)} />
            </Row>
          </SpaceCard>
        );
      })}
    </>
  );
}

function SpaceCard(props: { title: string; children: ReactNode }) {
  const t = useTheme();
  return (
    <View role="region" aria-label={props.title} style={{ margin: 8 }}>
      <Card padded style={{ borderColor: t.edge, paddingVertical: 14, gap: 12 }}>
        {props.children}
      </Card>
    </View>
  );
}

const NetText = (props: { network: string; children: ReactNode }) => (
  <View style={{ flexDirection: "row", alignItems: "center", gap: 10 }}>
    <Net network={props.network} />
    <View style={{ flex: 1 }}>{props.children}</View>
  </View>
);

/** Tells which networks of a person are in a closed space. */
export function Elsewhere(props: { name: string; places: ChatElsewhere[] }) {
  const t = useTheme();
  const { go } = useSpaces();
  return [...new Set(props.places.map((p) => p.spaceId))].map((id) => {
    const places = props.places.filter((p) => p.spaceId === id);
    const space = places[0]?.spaceName ?? "";
    const networks = places.map((p) => p.label);
    return (
      <View
        key={id}
        style={{
          minHeight: 49,
          flexDirection: "row",
          flexWrap: "wrap",
          alignItems: "center",
          justifyContent: "center",
          columnGap: 4,
          paddingHorizontal: 20,
          borderBottomWidth: 1,
          borderColor: t.line,
        }}
      >
        <T size={14} muted>
          {networks.join(" and ")} with {firstName(props.name)} {places.length > 1 ? "are" : "is"} in {space}.
        </T>
        <Button kind="quiet" small space="tight" label={`Open in ${space}`} onPress={() => go(id)} />
      </View>
    );
  });
}
