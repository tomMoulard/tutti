import { useEffect, useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { type Call, CallState, ChangeKind, type Network } from "./gen/tutti/v1/tutti_pb";
import { networkColor, useTheme } from "./theme";
import { Button, ErrorText, Row, T } from "./ui";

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
    <View
      role="region"
      aria-label="Call"
      style={{ backgroundColor: networkColor(t, c.network), padding: 12, gap: 6 }}
    >
      <Row>
        <View style={{ flexGrow: 1 }}>
          <T bold color={t.onInk}>
            {c.personName} · {label}
          </T>
          <T size={13} color={t.onInk}>
            {state} (simulated, no sound)
          </T>
        </View>
        {ringing && c.incoming && (
          <Button
            label="Answer"
            color={t.onInk}
            disabled={busy}
            onPress={() => void run(() => api.answerCall({ callId: c.id }))}
          />
        )}
        <Button
          label={ringing && c.incoming ? "Decline" : "End call"}
          color={t.onInk}
          disabled={busy}
          onPress={() => void run(() => api.endCall({ callId: c.id }))}
        />
      </Row>
      <ErrorText text={error} />
    </View>
  );
}
