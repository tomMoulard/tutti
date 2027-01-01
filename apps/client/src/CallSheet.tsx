import { type ReactNode, useState } from "react";
import { Linking } from "react-native";
import { api, useAction, useLive } from "./api";
import { type CallOption, CallState, type Network, type TeamMember } from "./gen/tutti/v1/tutti_pb";
import { OtherApp } from "./icons";
import { Avatar, Button, Card, ErrorText, ListRow, Net, Row, Section, Sheet, T } from "./kit";
import { firstName } from "./names";
import { inWords, readable } from "./targets";

type Run = ReturnType<typeof useAction>["run"];

/** The hub returns a call that failed at once, with the reason. */
export async function startCall(
  personId: string,
  option: CallOption,
  more: { video?: boolean; accountId?: string } = {},
) {
  const { network, address, label } = option;
  const { call } = await api.startCall({ personId, network, address, ...more });
  if (call?.state === CallState.FAILED) throw new Error(`No call by ${label}: ${call.error}`);
}

/** The main choice: the network of the last call, or the first one. */
export const mainCall = (options: CallOption[]) => options.find((o) => o.lastUsed) ?? options[0];

/** The ways to call one person. The user selects the network. */
export function CallSheet(props: {
  personId: string;
  name: string;
  /** Undefined while they load. */
  options?: CallOption[];
  error?: string;
  /** Starts the call after the sheet closed, and shows its problem. */
  run: Run;
  onClose: () => void;
}) {
  const { options = [] } = props;
  const { run, error } = useAction();
  // The network of the app that is open.
  const [opened, setOpened] = useState<string>();
  const main = mainCall(options);
  const start = (o: CallOption, video = false) => {
    props.onClose();
    void props.run(() => startCall(props.personId, o, { video }));
  };
  const row = (o: CallOption, subtitle: string, right: ReactNode) => (
    <ListRow
      key={o.network}
      // The phone uses the address of the SMS network.
      left={<Net network={o.label === "Phone" ? "phone" : o.network} />}
      title={o.label}
      subtitle={subtitle}
      whole
      right={right}
    />
  );
  const inside = options.filter((o) => o.inApp);
  const others = options.filter((o) => !o.inApp);
  return (
    <Sheet title={`Call ${firstName(props.name)}`} width={540} page roomy onClose={props.onClose}>
      <ErrorText text={props.error || error} />
      {props.options?.length === 0 && <T muted>There is no way to call {props.name} on your networks.</T>}
      {inside.length > 0 && (
        <Section title="Inside Tutti">
          <Card>
            {inside.map((o) =>
              row(
                o,
                [readable(o.address), o.lastUsed && "Used last."].filter(Boolean).join(". "),
                <Row gap={12} wrap={false}>
                  {o.canVideo && (
                    <Button
                      label="Video"
                      space="snug"
                      hint={`Video call with ${o.label}`}
                      onPress={() => start(o, true)}
                    />
                  )}
                  <Button
                    label="Call"
                    space="snug"
                    kind={o === main ? "solid" : "soft"}
                    hint={`Call with ${o.label}`}
                    onPress={() => start(o)}
                  />
                </Row>,
              ),
            )}
          </Card>
        </Section>
      )}
      {others.length > 0 && (
        <Section
          title="Opens another app"
          note={
            others.some((o) => o.label === "Phone")
              ? "Tutti does not carry a phone call. The phone app of this device does, with your phone plan."
              : "Tutti does not carry this call. The app of the network does."
          }
        >
          <Card>
            {others.map((o) =>
              row(
                o,
                o.network === opened
                  ? `The ${inWords(o.label)} app is open. Come back when you finish.`
                  : readable(o.address),
                <Button
                  label="Open"
                  space="snug"
                  icon={OtherApp}
                  hint={`Open ${o.label}`}
                  onPress={() =>
                    void run(() => Linking.openURL(o.handoffUrl)).then((ok) => ok && setOpened(o.network))
                  }
                />,
              ),
            )}
          </Card>
        </Section>
      )}
    </Sheet>
  );
}

/** A group has no call for everyone, so the user selects one member. */
export function TeamCallSheet(props: {
  name: string;
  members: TeamMember[];
  networks: Network[];
  run: Run;
  onClose: () => void;
}) {
  const [member, setMember] = useState<TeamMember>();
  if (member) return <MemberCallSheet member={member} run={props.run} onClose={props.onClose} />;
  // One person can be in many groups of the same chat.
  const members = props.members.filter(
    (m, i, all) => m.personId && all.findIndex((x) => x.personId === m.personId) === i,
  );
  return (
    <Sheet title={`Call ${props.name}`} width={540} page roomy onClose={props.onClose}>
      <Section note="A call is with one person. Select who you want to call.">
        <Card>
          {members.map((m) => (
            <ListRow
              key={m.personId}
              opens
              left={<Avatar name={m.name} of={{ case: "personId", value: m.personId }} size={40} />}
              title={m.name}
              subtitle={props.networks.find((n) => n.id === m.network)?.label ?? m.network}
              hint={`Call ${m.name}`}
              onPress={() => setMember(m)}
            />
          ))}
        </Card>
      </Section>
    </Sheet>
  );
}

function MemberCallSheet(props: { member: TeamMember; run: Run; onClose: () => void }) {
  const { personId, name } = props.member;
  const { data, error } = useLive(`call/${personId}`, [], (hub) => hub.getPersonChat({ personId, limit: 1 }));
  return (
    <CallSheet
      personId={personId}
      name={name}
      options={data?.callOptions}
      error={error}
      run={props.run}
      onClose={props.onClose}
    />
  );
}
