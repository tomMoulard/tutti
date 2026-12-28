import { useEffect, useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { type Call, CallState, ChangeKind, type Network } from "./gen/tutti/v1/tutti_pb";
import { Phone } from "./icons";
import { networkFill, useTheme } from "./theme";
import { Button, ErrorText, Glyph, T } from "./ui";

export function CallBar(props: { networks: Network[] }) {
  const { data } = useLive("calls", [ChangeKind.CALL], () => api.listActiveCalls({}));
  return (
    <>
      {data?.calls.map((c) => (
        <ActiveCall key={c.id} call={c} networks={props.networks} />
      ))}
    </>
  );
}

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
  const seconds = c.connectedAt ? Math.max(0, Math.floor(now / 1000 - Number(c.connectedAt.seconds))) : 0;
  const state = ringing
    ? c.incoming
      ? "Incoming call"
      : "Ringing"
    : `Connected ${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
  const label = props.networks.find((n) => n.id === c.network)?.label ?? c.network;
  return (
    <View role="region" aria-label="Call" style={{ backgroundColor: networkFill(t, c.network) }}>
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: 12,
          paddingHorizontal: 16,
          paddingVertical: 10,
        }}
      >
        <Glyph network={c.network} size={22} color="#FFFFFF" />
        <View style={{ flex: 1, minWidth: 0 }}>
          <T bold color="#FFFFFF" lines={1}>
            {c.personName} · {label}
          </T>
          <T size={13} color="#FFFFFF" lines={1}>
            {state} (simulated, no sound)
          </T>
        </View>
        {ringing && c.incoming && (
          <Button
            kind="light"
            icon={Phone}
            label="Answer"
            disabled={busy}
            onPress={() => void run(() => api.answerCall({ callId: c.id }))}
          />
        )}
        <Button
          kind="light"
          label={ringing && c.incoming ? "Decline" : "End call"}
          disabled={busy}
          onPress={() => void run(() => api.endCall({ callId: c.id }))}
        />
      </View>
      {error && (
        <View style={{ backgroundColor: t.surface, padding: 12 }}>
          <ErrorText text={error} />
        </View>
      )}
    </View>
  );
}
