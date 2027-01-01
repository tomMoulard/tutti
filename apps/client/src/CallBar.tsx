import { useEffect, useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { type Call, CallState, ChangeKind, type Network } from "./gen/tutti/v1/tutti_pb";
import { Mic, MicOff, Video } from "./icons";
import { Avatar, Button, ErrorText, IconButton, T } from "./kit";
import { firstName } from "./names";
import { useTheme } from "./theme";

export function CallBar(props: { networks: Network[] }) {
  const { data } = useLive("calls", [ChangeKind.CALL], (hub) => hub.listActiveCalls({}));
  return (
    <>
      {data?.calls.map((c) => (
        <ActiveCall key={c.id} call={c} networks={props.networks} />
      ))}
    </>
  );
}

const two = (n: number) => String(n).padStart(2, "0");

function ActiveCall(props: { call: Call; networks: Network[] }) {
  const t = useTheme();
  const { call: c } = props;
  const { run, error, busy } = useAction();
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, []);
  const ringing = c.state === CallState.RINGING;
  const incoming = ringing && c.incoming;
  const seconds = c.connectedAt ? Math.max(0, Math.floor(now / 1000 - Number(c.connectedAt.seconds))) : 0;
  const network = props.networks.find((n) => n.id === c.network)?.label ?? c.network;
  const who = firstName(c.personName);
  const title = incoming ? `${who} calls you` : ringing ? `Calling ${who}` : c.personName;
  const detail = incoming
    ? `By ${network}`
    : ringing
      ? `By ${network}, ringing`
      : `${network}, ${two(Math.floor(seconds / 60))}:${two(seconds % 60)}${c.muted ? ", muted" : ""}`;
  const color = ringing ? t.ink : t.onInk;
  return (
    <View role="region" aria-label="Call" style={{ padding: 8, gap: 8 }}>
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: 12,
          paddingLeft: 16,
          paddingRight: 12,
          paddingVertical: 10,
          borderRadius: 18,
          borderWidth: 1,
          borderColor: ringing ? t.edge : t.ink,
          backgroundColor: ringing ? t.surface : t.ink,
        }}
      >
        <Avatar name={c.personName} of={{ case: "personId", value: c.personId }} size={40} />
        <View style={{ flex: 1, minWidth: 0 }}>
          <T bold color={color} lines={1}>
            {title}
          </T>
          <T size={13} color={ringing ? t.muted : color}>
            {detail} (simulated, no sound{c.video ? " and no picture" : ""})
          </T>
        </View>
        {!ringing && c.canMute && (
          <IconButton
            raised
            label={c.muted ? "Unmute" : "Mute"}
            icon={c.muted ? Mic : MicOff}
            disabled={busy}
            onPress={() => void run(() => api.updateCall({ callId: c.id, muted: !c.muted }))}
          />
        )}
        {!ringing && c.canVideo && (
          <IconButton
            raised
            label={c.video ? "Turn off video" : "Turn on video"}
            icon={Video}
            disabled={busy}
            onPress={() => void run(() => api.updateCall({ callId: c.id, video: !c.video }))}
          />
        )}
        <Button
          space="roomy"
          kind={incoming ? "soft" : "danger"}
          label={incoming ? "Decline" : "End"}
          hint={incoming ? "Decline" : "End call"}
          disabled={busy}
          onPress={() => void run(() => api.endCall({ callId: c.id }))}
        />
        {incoming && (
          <Button
            space="roomy"
            kind="solid"
            label="Answer"
            disabled={busy}
            onPress={() => void run(() => api.answerCall({ callId: c.id }))}
          />
        )}
      </View>
      <ErrorText text={error} />
    </View>
  );
}
