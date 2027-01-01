import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import type { ReactNode } from "react";
import { useWindowDimensions } from "react-native";
import { api, baseUrl, useAction } from "./api";
import { thisDevice } from "./device";
import type { Network } from "./gen/tutti/v1/tutti_pb";
import { callNow, lastContact, useReach } from "./hubState";
import { Check, NoServer, NoSignal } from "./icons";
import { Button, Notice } from "./kit";
import { LiveBar } from "./live";
import { useWent } from "./outbox";
import { shell } from "./shell";
import { dayTime } from "./time";

/** The hub of this page, without the "https://". */
const host = () => new URL(baseUrl).host;

/**
 * Tells one time what does not answer: this device, the server, or one network
 * of the chat. It takes the place of an error on each page.
 */
export function OfflineBar(props: { networks?: Network[] }) {
  const reach = useReach();
  const went = useWent();
  const phone = useWindowDimensions().width < 600;
  if (reach === "calling") return <Notice bar state="busy" title="Calling your server" text={host()} />;
  if (reach === "back")
    return (
      <Notice
        bar
        icon={Check}
        title="Your server is back"
        text={went === 0 ? undefined : went === 1 ? "Your message went out." : "Your messages went out."}
      />
    );
  if (reach === "silent") return <Silent phone={phone} />;
  const broken = props.networks?.find((n) => n.accounts.some((a) => a.noAnswer));
  return broken ? <NoNetwork key={broken.id} network={broken} /> : null;
}

function Silent(props: { phone: boolean }) {
  if (!navigator.onLine)
    return (
      <Notice
        bar
        icon={NoSignal}
        title={`This ${thisDevice()} is offline`}
        text="It tries again by itself."
      />
    );
  const last = lastContact();
  const change = shell()?.changeServer;
  return (
    <Notice
      bar
      icon={NoServer}
      title={`Your ${props.phone ? "" : "Tutti "}server does not answer`}
      text={`${last ? `Last contact ${dayTime(timestampFromDate(last))}. ` : ""}You can read what this ${thisDevice()} has kept.`}
    >
      {change && <Button kind="quiet" label="Change the address" onPress={() => shell()?.changeServer?.()} />}
      <Button kind="raised" label="Try now" onPress={callNow} />
    </Notice>
  );
}

function NoNetwork({ network: n }: { network: Network }) {
  const { run, busy, error } = useAction();
  const again = () =>
    void run(() =>
      Promise.all(n.accounts.filter((a) => a.noAnswer).map((a) => api.retryAccount({ accountId: a.id }))),
    );
  return (
    <Notice
      bar
      network={n.id}
      title={`${n.label} does not answer`}
      text={error || `The other networks work. Your ${n.label} messages wait.`}
    >
      <Button kind="raised" label="Try now" disabled={busy} onPress={again} />
    </Notice>
  );
}

/** A page that shows the bars above its own header. */
export const BelowBar = (props: { children: ReactNode }) => (
  <>
    <OfflineBar />
    <LiveBar />
    {props.children}
  </>
);
