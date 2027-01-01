import { timestampMs } from "@bufbuild/protobuf/wkt";
import { useEffect, useRef, useState } from "react";
import { Linking, useWindowDimensions, View } from "react-native";
import { api, useAction, useLive } from "./api";
import { startCall } from "./CallSheet";
import { type Call, CallState, ChangeKind, type PastCall } from "./gen/tutti/v1/tutti_pb";
import { Calls, Incoming, Outgoing, Video } from "./icons";
import { Avatar, Card, ErrorText, Header, IconButton, Net, Page, Section, Segments, T, Tap } from "./kit";
import { isNumber } from "./NewChat";
import { whenLooking } from "./read";
import { inWords } from "./targets";
import { sizes, spaces, useTheme } from "./theme";
import { day, howLong, time } from "./time";

type Past = PastCall & { call: Call };

/** What happened, for example "You called. 41 min, video". */
function textOf({ call: c, missed }: Past): string {
  const since = (at = c.startedAt) =>
    at && c.endedAt ? howLong(Math.ceil((timestampMs(c.endedAt) - timestampMs(at)) / 1000)) : "";
  if (missed) return `Missed. ${isNumber(c.personName) ? "Not in your contacts" : `Rang ${since()}`}`;
  const who = c.incoming ? "Called you." : "You called.";
  if (c.state === CallState.FAILED) return `${who} ${c.error}`;
  if (c.connectedAt) return `${who} ${since(c.connectedAt)}${c.video ? ", video" : ""}`;
  return `${who} ${c.incoming ? "You declined" : "No answer"}`;
}

/**
 * The number of the missed calls in the menu. A look at the page makes them read,
 * but their number stays until the end of the visit.
 */
export function useMissedNumber(unread: number, visiting: boolean): number {
  const shown = useRef(unread);
  const last = useRef(unread);
  shown.current = visiting ? shown.current + Math.max(unread - last.current, 0) : unread;
  last.current = unread;
  return shown.current;
}

/** The calls in Tutti, the newest first. */
export function CallsPage(props: { onOpen: (personId: string) => void; onBack?: () => void }) {
  const phone = useWindowDimensions().width < 600;
  const [onlyMissed, setOnlyMissed] = useState(false);
  const { data, error } = useLive(
    `calls-page/${onlyMissed}`,
    [ChangeKind.CALL, ChangeKind.ACTIVITY, ChangeKind.DIRECTORY, ChangeKind.ACCOUNT],
    (hub) => hub.listCalls({ onlyMissed }),
  );
  const { run, error: callError, busy } = useAction();
  const calls = (data?.calls ?? []).filter((p): p is Past => p.call !== undefined);
  // The user sees the missed calls here, so they are not new after a look at the page.
  const seen = calls
    .map((p) => p.activityId)
    .filter(Boolean)
    .join();
  useEffect(() => {
    if (!seen) return;
    return whenLooking(() => void api.markActivityRead({ ids: seen.split(",") }).catch(() => undefined));
  }, [seen]);
  const days = new Map<string, Past[]>();
  for (const p of calls) {
    const title = day(p.call.startedAt);
    days.set(title, [...(days.get(title) ?? []), p]);
  }
  const callBack = ({ call, back, accountId }: Past) =>
    back &&
    void run(() =>
      back.inApp
        ? startCall(call.personId, back, { accountId, video: call.video && back.canVideo })
        : Linking.openURL(back.handoffUrl),
    );
  const choice = (
    <View
      role="group"
      aria-label="Which calls"
      style={phone ? { width: "100%" } : { width: 228, marginRight: spaces.gap }}
    >
      <Segments
        fill
        high
        value={onlyMissed}
        onChange={setOnlyMissed}
        options={[
          { label: "All", value: false },
          { label: "Missed", value: true },
        ]}
      />
    </View>
  );
  return (
    <View style={{ flex: 1 }}>
      <Header title="Calls" onBack={props.onBack}>
        {!phone && choice}
      </Header>
      <Page max={720}>
        <View style={{ width: "100%", gap: 20 }}>
          {phone && choice}
          <ErrorText text={error || callError} />
          {data && calls.length === 0 && (
            <T muted style={{ textAlign: "center", padding: 24 }}>
              {onlyMissed ? "No missed calls." : "No calls yet."}
            </T>
          )}
          {[...days].map(([title, list]) => (
            <Section key={title} title={title}>
              <View role="list" aria-label={`Calls, ${title}`}>
                <Card>
                  {list.map((p) => (
                    <CallRow
                      key={p.call.id}
                      past={p}
                      busy={busy}
                      onOpen={() => props.onOpen(p.call.personId)}
                      onCall={() => callBack(p)}
                    />
                  ))}
                </Card>
              </View>
            </Section>
          ))}
          <T size={14} muted>
            A call goes back on the network it came from. Phone calls are in the phone app of your device.
            Calls with hidden chats show only while they are unlocked.
          </T>
        </View>
      </Page>
    </View>
  );
}

function CallRow(props: { past: Past; busy: boolean; onOpen: () => void; onCall: () => void }) {
  const t = useTheme();
  const { call: c, back, missed } = props.past;
  const Way = c.incoming ? Incoming : Outgoing;
  const text = textOf(props.past);
  const at = time(c.startedAt);
  return (
    <View role="listitem" style={{ flexDirection: "row", alignItems: "center", paddingRight: 8 }}>
      <Tap
        label={`${c.personName}, ${text}, ${at}`}
        onPress={props.onOpen}
        style={{
          flex: 1,
          minWidth: 0,
          minHeight: 66,
          flexDirection: "row",
          alignItems: "center",
          gap: 12,
          paddingLeft: 16,
          paddingRight: 12,
          paddingVertical: 10,
        }}
      >
        <Avatar name={c.personName} of={{ case: "personId", value: c.personId }} size={40} />
        <View style={{ flex: 1, minWidth: 0, gap: 2 }}>
          <View style={{ flexDirection: "row", gap: 8 }}>
            <T weight={missed ? "semibold" : "medium"} lines={1} style={{ flex: 1 }}>
              {c.personName}
            </T>
            <T size={sizes.text.small} muted>
              {at}
            </T>
          </View>
          <View style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
            <Net network={c.network} />
            <Way size={16} color={t.muted} />
            <T size={14} muted lines={1} style={{ flex: 1 }}>
              {text}
            </T>
          </View>
        </View>
      </Tap>
      {back && (
        <IconButton
          label={`Call ${c.personName} by ${inWords(back.label)}`}
          icon={c.video && back.canVideo ? Video : Calls}
          disabled={props.busy}
          onPress={props.onCall}
        />
      )}
    </View>
  );
}
