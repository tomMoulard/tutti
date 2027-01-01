import type { Timestamp } from "@bufbuild/protobuf/wkt";
import { useEffect, useState } from "react";
import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { Button, Card, ErrorText, OptionRow, Row, Section, T } from "./kit";
import { canPush, pushWay, setPush, startPush, usablePushes } from "./push";
import { askToStayAwake, type PhonePush, phonePushes, shell } from "./shell";
import { sizes, spaces } from "./theme";
import { dayInside, time } from "./time";

const wayNotes: Record<PhonePush["by"], string> = {
  Apple: "The notifications go through Apple. It cannot read them.",
  Firebase: "The notifications go through Firebase, a service of Google. It cannot read them.",
  connection:
    "The app keeps a connection to your server. Android shows a small notification for it. No other service is in between.",
};

const browserNote =
  "The notifications go through the service of your browser, for example Google or Apple. It cannot read them.";

/** Why nothing can bring the notifications to the app of this phone. */
const noWayNote = () =>
  phonePushes()[0]?.by === "Apple"
    ? "This server has no key of Apple, so nothing arrives after the iPhone stops Tutti. The person who operates the server can add it."
    : "This server has no Firebase, and this app is too old to keep its own connection. So nothing arrives after Android stops Tutti. Install the new version of the app, or open Tutti in Chrome and permit its notifications.";

function lastSeen(ts: Timestamp) {
  const name = dayInside(ts);
  return `Last seen ${name}${name === "today" ? `, ${time(ts)}` : ""}`;
}

/** What this device can do. It waits for the start of the push, and for the server. */
function useThisDevice(permitted: boolean, onStart: () => Promise<unknown>) {
  const isPhone = phonePushes().length > 0;
  const [usable, setUsable] = useState(phonePushes);
  const can = permitted && canPush();
  useEffect(() => {
    if (!can) return;
    void startPush().then(onStart);
    void usablePushes().then(setUsable, () => undefined);
  }, [can, onStart]);
  return { can, blocked: can && isPhone && usable.length === 0, by: pushWay() ?? usable[0]?.by };
}

/** The search of the settings finds the list with this name. */
const title = "Devices that get notifications";

/** The devices that get the notifications while Tutti is closed. */
export function PushDevices(props: { permitted: boolean }) {
  const { data, reload } = useLive("push-devices", [], (hub) => hub.listPushDevices({}));
  const { can, blocked, by } = useThisDevice(props.permitted, reload);
  /** The ID of the device that the user just tested. */
  const [tested, setTested] = useState("");
  const { run, error, busy } = useAction();
  const act = (action: () => Promise<unknown>) => {
    setTested("");
    return run(action).finally(reload);
  };
  const devices = data?.devices ?? [];
  const here = devices.some((d) => d.current);
  return (
    <Section title={title} note="Your Tutti server sends them, also when the app is closed.">
      <ErrorText text={error} />
      <View role="group" aria-label={title}>
        <Card>
          {can && !blocked && data && !here && (
            <OptionRow title="This device" subtitle="It gets nothing while Tutti is closed">
              <Button
                label="Add"
                hint="Add this device"
                disabled={busy}
                onPress={() => void act(() => setPush(true))}
              />
            </OptionRow>
          )}
          {devices.map((d) => {
            const name = d.name || "Unknown device";
            const test = async () => {
              if (await act(() => api.testPush({ deviceId: d.id }))) setTested(d.id);
            };
            return (
              <OptionRow
                key={d.id}
                title={name}
                subtitle={
                  d.id === tested
                    ? "Test sent. Did you see it?"
                    : d.current
                      ? "You are here"
                      : d.lastSeen && lastSeen(d.lastSeen)
                }
              >
                <Row wrap={false}>
                  <Button label="Test" hint={`Test ${name}`} disabled={busy} onPress={() => void test()} />
                  <Button
                    kind="quiet"
                    danger
                    label="Remove"
                    hint={`Remove ${name}`}
                    disabled={busy}
                    onPress={() =>
                      void act(() => (d.current ? setPush(false) : api.removePush({ deviceId: d.id })))
                    }
                  />
                </Row>
              </OptionRow>
            );
          })}
          {can && <Line text={blocked ? noWayNote() : by ? wayNotes[by] : browserNote} />}
          <Line text="To add a device, open Tutti on it and allow notifications." />
        </Card>
      </View>
      {here && by === "connection" && <StayAwake />}
    </Section>
  );
}

const Line = (props: { text: string }) => (
  <View style={{ padding: spaces.side }}>
    <T size={sizes.text.second} muted>
      {props.text}
    </T>
  </View>
);

/** Android gives a connection to an app only at times while the phone sleeps, if the user does not permit more. */
function StayAwake() {
  const [sleeps, setSleeps] = useState(() => shell()?.directSleeps?.() ?? false);
  if (!sleeps) return null;
  const ask = () => askToStayAwake().then(() => setSleeps(shell()?.directSleeps?.() ?? false));
  return (
    <Card padded>
      <T>
        To save the battery, Android can hold your messages back while the phone sleeps. Permit Tutti to run
        in the background, and they arrive at once.
      </T>
      <Row>
        <Button label="Permit it" onPress={() => void ask()} />
      </Row>
    </Card>
  );
}
