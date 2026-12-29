import { timestampMs } from "@bufbuild/protobuf/wkt";
import { useEffect, useState } from "react";
import { Linking, Pressable, useWindowDimensions, View } from "react-native";
import { api, useAction, useLive } from "./api";
import { startCall } from "./CallSheet";
import { type Call, CallState, ChangeKind, type PastCall } from "./gen/tutti/v1/tutti_pb";
import { Incoming, Outgoing, Phone, Video } from "./icons";
import { isNumber } from "./NewChat";
import { whenLooking } from "./read";
import { useTheme } from "./theme";
import { dayTitle, howLong, time } from "./time";
import {
  Avatar,
  Card,
  ErrorText,
  Header,
  IconButton,
  Net,
  Page,
  type Press,
  Section,
  Segments,
  T,
} from "./ui";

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
    const title = p.call.startedAt ? dayTitle(p.call.startedAt) : "";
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
    <View role="group" aria-label="Which calls" style={{ width: phone ? "100%" : 228 }}>
      <Segments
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
        <View style={{ width: "100%", gap: 22 }}>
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
      <Pressable
        role="button"
        aria-label={`${c.personName}, ${text}, ${at}`}
        onPress={props.onOpen}
        style={({ pressed, hovered }: Press) => ({
          flex: 1,
          minWidth: 0,
          minHeight: 66,
          flexDirection: "row",
          alignItems: "center",
          gap: 12,
          paddingLeft: 16,
          paddingRight: 8,
          paddingVertical: 10,
          backgroundColor: pressed ? t.pressed : hovered ? t.soft : "transparent",
        })}
      >
        <Avatar name={c.personName} of={{ case: "personId", value: c.personId }} size={40} />
        <View style={{ flex: 1, minWidth: 0, gap: 3 }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
            <T bold={missed} weight="medium" lines={1} style={{ flex: 1 }}>
              {c.personName}
            </T>
            <T size={14} muted>
              {at}
            </T>
          </View>
          <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
            <Net network={c.network} />
            <Way size={16} color={t.muted} />
            <T size={14} muted lines={1} style={{ flex: 1 }}>
              {text}
            </T>
          </View>
        </View>
      </Pressable>
      {back && (
        <IconButton
          label={`Call ${c.personName} by ${back.label === "Phone" ? "phone" : back.label}`}
          icon={c.video && back.canVideo ? Video : Phone}
          disabled={props.busy}
          onPress={props.onCall}
        />
      )}
    </View>
  );
}
