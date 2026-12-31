import { timestampMs } from "@bufbuild/protobuf/wkt";
import { useEffect, useState, useSyncExternalStore } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { ChangeKind, type Chat, type LiveShare } from "./gen/tutti/v1/tutti_pb";
import { MapPin } from "./icons";
import { keptName } from "./kept";
import { Button, Card, ErrorText, ListRow, Sheet, T } from "./kit";
import { type Fix, followMe, timeLeft } from "./place";
import { useTheme } from "./theme";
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

const nameOf = (s: LiveShare) => s.title || "A hidden chat";
const chatOf = (s: LiveShare): Chat["target"] =>
  s.teamId ? { case: "teamId", value: s.teamId } : { case: "personId", value: s.personId };

/**
 * Tells on each screen that somebody sees where the user is, and stops it with
 * one press. Without onChat, it tells no name: the screen is locked.
 */
export function LiveBar({ onChat }: { onChat?: (target: Chat["target"]) => void }) {
  const t = useTheme();
  const { data } = useLive("live", [ChangeKind.CHAT], (hub) => hub.listLive({}));
  const now = useNow(20, Boolean(data?.shares.length));
  const shares = (data?.shares ?? []).filter((s) => s.endsAt && timestampMs(s.endsAt) > now);
  const lost = useMyPosition(shares);
  const { run, error, busy } = useAction();
  const [all, setAll] = useState(false);
  const stop = (list: LiveShare[]) =>
    void run(() => Promise.all(list.map((s) => api.stopLive({ messageId: s.messageId }))));
  const until = (s: LiveShare) =>
    s.endsAt ? `Until ${time(s.endsAt)}, ${timeLeft(timestampMs(s.endsAt) - now)} left` : "";
  const [first] = shares;
  if (!first) return <ErrorText text={error} />;
  const many = shares.length > 1;
  const open = (s: LiveShare) => {
    setAll(false);
    onChat?.(chatOf(s));
  };
  const opens = onChat && (many || first.title !== "");
  const who = many ? `${shares.length} chats see` : `${onChat ? nameOf(first) : "A chat"} sees`;
  const about = many ? opens && "Select it to see them" : until(first);
  return (
    <View
      role="region"
      aria-label="Your live location"
      style={{ backgroundColor: t.soft, borderBottomWidth: 1, borderColor: t.line }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: 14, minHeight: 56, paddingRight: 14 }}>
        <View style={{ flex: 1, minWidth: 0 }}>
          <ListRow
            icon={MapPin}
            title={`${who} where you are`}
            subtitle={lost ? "Tutti cannot see where you are" : about || undefined}
            danger={lost}
            onPress={opens ? () => (many ? setAll(true) : open(first)) : undefined}
          />
        </View>
        <Button kind="light" label="Stop" hint="Stop sharing" disabled={busy} onPress={() => stop(shares)} />
      </View>
      <ErrorText text={error} />
      {all && (
        <Sheet title="You share your location" onClose={() => setAll(false)}>
          <Card>
            {shares.map((s) => (
              <ListRow
                key={s.messageId}
                title={nameOf(s)}
                subtitle={until(s)}
                onPress={s.title ? () => open(s) : undefined}
                right={
                  <Button
                    kind="light"
                    label="Stop"
                    hint={`Stop sharing with ${nameOf(s)}`}
                    disabled={busy}
                    onPress={() => stop([s])}
                  />
                }
              />
            ))}
          </Card>
          <T size={14} muted>
            Tutti keeps only the last position, and deletes it at the end.
          </T>
        </Sheet>
      )}
    </View>
  );
}
