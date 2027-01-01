import { timestampMs } from "@bufbuild/protobuf/wkt";
import { createContext, type ReactNode, useContext, useEffect, useState, useSyncExternalStore } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { ChangeKind, type Chat, type LiveShare } from "./gen/tutti/v1/tutti_pb";
import { MapPin } from "./icons";
import { keptName } from "./kept";
import { Button, Card, ErrorText, ListRow, PlaceRow, Sheet, T } from "./kit";
import { firstName } from "./names";
import { type Fix, followMe, timeLeft } from "./place";
import { plural } from "./Topics";
import { spaces, useTheme } from "./theme";
import { time } from "./time";

/** The time of now, again after some seconds. */
export function useNow(seconds: number, runs = true): number {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    if (!runs) return;
    setNow(Date.now()); // It can start long after the first draw.
    const timer = setInterval(() => setNow(Date.now()), seconds * 1000);
    return () => clearInterval(timer);
  }, [seconds, runs]);
  return now;
}

const listeners = new Set<() => void>();
const startedHere = () => localStorage.getItem(keptName("live")) ?? "";
const maxKept = 20;

/** This device gives the position of the live location, also after a reload of the page. */
export function giveMyPosition(messageId: string) {
  const ids = [...startedHere().split(" "), messageId].slice(-maxKept);
  localStorage.setItem(keptName("live"), ids.join(" ").trim());
  for (const tell of listeners) tell();
}

const useStartedHere = () =>
  useSyncExternalStore((tell) => {
    listeners.add(tell);
    return () => listeners.delete(tell);
  }, startedHere);

const every = 15_000;

/** Gives the position of this device to its live locations. True when the device cannot see it. */
function useMyPosition(shares: LiveShare[]): boolean {
  const here = useStartedHere().split(" ");
  const ids = shares
    .map((s) => s.messageId)
    .filter((id) => here.includes(id))
    .join(" ");
  const [lost, setLost] = useState(false);
  useEffect(() => {
    if (!ids) return;
    let at: Fix | undefined;
    const stop = followMe((next) => {
      at = next;
      setLost(!next);
    });
    const timer = setInterval(() => {
      if (!at) return;
      for (const messageId of ids.split(" ")) {
        // The next position can arrive. The hub ends each live location alone.
        api.moveLive({ messageId, place: at }).catch(() => undefined);
      }
    }, every);
    return () => {
      stop();
      clearInterval(timer);
      setLost(false);
    };
  }, [ids]);
  return lost;
}

type Sharing = {
  shares: LiveShare[];
  /** The time of now, for the time that is left. */
  now: number;
  /** This device cannot see its position. */
  lost: boolean;
  busy: boolean;
  error: string;
  stop: (shares: LiveShare[]) => void;
  /** Opens the chat of a live location. Undefined on the locked screen. */
  onOpen?: (s: LiveShare) => void;
  /** Shows all the live locations. */
  onAll: () => void;
};
const SharingContext = createContext<Sharing | undefined>(undefined);

const nameOf = (s: LiveShare) => s.title || "A hidden chat";
const whoOf = (s: LiveShare) => (s.personId ? firstName(s.title) : nameOf(s));
const chatOf = (s: LiveShare): Chat["target"] =>
  s.teamId ? { case: "teamId", value: s.teamId } : { case: "personId", value: s.personId };
const until = (s: LiveShare, now: number) =>
  s.endsAt ? `Until ${time(s.endsAt)}, ${timeLeft(timestampMs(s.endsAt) - now)} left` : "Until you stop";

/**
 * Gives the position of this device to its live locations, on each screen. Without
 * onChat, the screen is locked.
 */
export function LiveShares(props: { onChat?: (target: Chat["target"]) => void; children: ReactNode }) {
  const { onChat } = props;
  const { data } = useLive("live", [ChangeKind.CHAT], (hub) => hub.listLive({}));
  const now = useNow(20, Boolean(data?.shares.length));
  const shares = (data?.shares ?? []).filter((s) => !s.endsAt || timestampMs(s.endsAt) > now);
  const lost = useMyPosition(shares);
  const { run, error, busy } = useAction();
  const [all, setAll] = useState(false);
  if (all && shares.length === 0) setAll(false); // The next live location must not open the sheet.
  const sharing: Sharing = {
    shares,
    now,
    lost,
    busy,
    error,
    stop: (list) => void run(() => Promise.all(list.map((s) => api.stopLive({ messageId: s.messageId })))),
    onOpen:
      onChat &&
      ((s) => {
        setAll(false);
        onChat(chatOf(s));
      }),
    onAll: () => setAll(true),
  };
  return (
    <SharingContext value={sharing}>
      {props.children}
      {all && <SharesSheet {...sharing} onClose={() => setAll(false)} />}
    </SharingContext>
  );
}

/** Tells that somebody sees where the user is, and stops it with one press. The locked screen tells no name. */
export function LiveBar() {
  const t = useTheme();
  const sharing = useContext(SharingContext);
  if (!sharing) return null;
  const { shares, now, lost, error, onOpen } = sharing;
  const [first] = shares;
  if (!first) return <ErrorText text={error} />;
  const many = shares.length > 1;
  const who = onOpen ? whoOf(first) : "A chat";
  const about = many ? onOpen && "Select it to see them" : until(first, now);
  const opens = onOpen && (many ? sharing.onAll : first.title ? () => onOpen(first) : undefined);
  return (
    <View role="region" aria-label="Your live location" style={{ backgroundColor: t.soft }}>
      <View style={{ flexDirection: "row", alignItems: "center", paddingLeft: 8, paddingRight: spaces.near }}>
        <View style={{ flex: 1, minWidth: 0 }}>
          <ListRow
            bold
            inner
            height={56}
            icon={MapPin}
            title={`${many ? `${shares.length} chats see` : `${who} sees`} where you are`}
            subtitle={lost ? "Tutti cannot see where you are" : about}
            danger={lost}
            onPress={opens}
          />
        </View>
        <StopButton {...sharing} of={shares} hint="Stop sharing" />
      </View>
      <ErrorText text={error} />
    </View>
  );
}

/** The line of the chat list, while the user shares a live location. */
export function LiveRow() {
  const sharing = useContext(SharingContext);
  if (!sharing?.shares.length) return null;
  return (
    <PlaceRow
      bold
      label="You share your location"
      icon={MapPin}
      note={plural(sharing.shares.length, "chat")}
      onPress={sharing.onAll}
    />
  );
}

function StopButton(props: Pick<Sharing, "stop" | "busy"> & { of: LiveShare[]; hint: string }) {
  return (
    <Button
      danger
      kind="light"
      label="Stop"
      hint={props.hint}
      disabled={props.busy}
      onPress={() => props.stop(props.of)}
    />
  );
}

function SharesSheet(props: Sharing & { onClose: () => void }) {
  const { shares, now, onOpen } = props;
  return (
    <Sheet title="You share your location" onClose={props.onClose}>
      <Card>
        {shares.map((s) => (
          <ListRow
            key={s.messageId}
            title={nameOf(s)}
            subtitle={until(s, now)}
            onPress={onOpen && s.title ? () => onOpen(s) : undefined}
            right={<StopButton {...props} of={[s]} hint={`Stop sharing with ${nameOf(s)}`} />}
          />
        ))}
      </Card>
      <ErrorText text={props.error} />
      <T size={14} muted>
        Tutti keeps only the last position, and deletes it at the end.
      </T>
    </Sheet>
  );
}
