import { useState } from "react";
import { ScrollView, useWindowDimensions, View } from "react-native";
import { AddAccount, wayOf } from "./Accounts";
import { Contacts } from "./Contacts";
import { type Account, AccountState, type Network } from "./gen/tutti/v1/tutti_pb";
import { Button, Card, ErrorText, ListRow, Net, Segments, T } from "./kit";
import { type OneNetwork, stateOf, useAccounts } from "./NetworksPage";
import { putInSpace, startNames, useSpaces } from "./Spaces";
import { spaces as gaps, sizes, useTheme } from "./theme";

const isConnected = (a: Account) => a.state === AccountState.CONNECTED;

/** The first screen: each network connects in its row, and gets its space there. */
export function FirstSteps(props: { networks: Network[]; onDone: () => void }) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const accounts = useAccounts();
  const { networks, all } = accounts;
  const { spaces, error: spaceError, change } = useSpaces();
  const [adds, setAdds] = useState<string>();
  const connected = networks.filter((n) => n.accounts.some(isConnected));
  const done = connected.length > 0;
  const names = spaces.length > 0 ? spaces.map((s) => s.name) : startNames;
  const spaceOf = (n: OneNetwork) =>
    spaces.find((s) => n.accounts.some((a) => s.accountIds.includes(a.id)))?.name;
  /** The space of a network when the user selects nothing. */
  const usualSpaceOf = (n: OneNetwork) => {
    const isForWork = props.networks.find((x) => x.id === n.id)?.work;
    return names.find((name) => name === (isForWork ? "Work" : "Private"));
  };
  const finish = () => {
    change(async () => {
      for (const n of connected) {
        const usual = usualSpaceOf(n);
        if (usual && !spaceOf(n)) await putInSpace(n.accounts, usual);
      }
    });
    // At once, so it takes the user away from nothing that they open next.
    props.onDone();
  };
  const size = phone ? 26 : 30;
  return (
    <View style={{ flex: 1 }}>
      <ScrollView
        style={{ flex: 1 }}
        contentContainerStyle={{
          flexGrow: 1,
          justifyContent: "center",
          paddingVertical: phone ? 20 : 28,
          paddingHorizontal: phone ? gaps.side : gaps.page,
        }}
      >
        <View style={{ width: "100%", maxWidth: 460, alignSelf: "center", gap: 20 }}>
          <View style={{ gap: 12 }}>
            <T bold size={size} heading style={{ lineHeight: Math.round(size * t.scale * 1.15) }}>
              {done ? "Add another, or start" : "Connect your first network"}
            </T>
            <T muted>
              {done
                ? "Work and Private are spaces. In one, you see nothing of the other. You can change this later."
                : "Tutti then shows one chat for each person, with the messages from every network you connect. An icon beside each message shows where it came from."}
            </T>
          </View>
          <ErrorText text={accounts.error || spaceError} />
          <Card>
            {networks.map((n, i) => (
              <FirstRow
                key={n.id}
                network={n}
                first={i === 0}
                names={names}
                space={spaceOf(n) ?? usualSpaceOf(n)}
                onSpace={(name) => change(() => putInSpace(n.accounts, name))}
                onConnect={() => setAdds(n.id)}
              />
            ))}
          </Card>
          {all.some((a) => !a.simulated && isConnected(a)) && <Contacts onlyQuestion />}
        </View>
      </ScrollView>
      {done && (
        <View
          style={{
            flexDirection: "row",
            alignItems: "center",
            justifyContent: phone ? "space-between" : "center",
            gap: 16,
            paddingVertical: 14,
            paddingHorizontal: phone ? gaps.side : gaps.page,
            borderTopWidth: 1,
            borderColor: t.line,
            backgroundColor: t.surface,
          }}
        >
          <T size={sizes.text.second} muted>
            {connected.length === 1 ? "1 network" : `${connected.length} networks`}
          </T>
          <Button kind="solid" label="Open Tutti" onPress={finish} />
        </View>
      )}
      {adds && <AddAccount first accounts={accounts} network={adds} onClose={() => setAdds(undefined)} />}
    </View>
  );
}

function FirstRow(props: {
  network: OneNetwork;
  /** One clear way to start. */
  first: boolean;
  names: string[];
  space?: string;
  onSpace: (name: string) => void;
  onConnect: () => void;
}) {
  const { network: n } = props;
  const state = stateOf(n);
  const connected = n.accounts.some(isConnected);
  return (
    <View role="region" aria-label={n.label}>
      <ListRow
        left={<Net network={n.id} />}
        title={n.label}
        subtitle={connected ? "Connected. Which space?" : state.danger ? state.text : wayOf(n.id, false)}
        danger={!connected && state.danger}
        right={
          connected ? (
            <View role="group" aria-label={`Space of ${n.label}`}>
              <Segments
                low
                options={props.names.map((name) => ({ label: name, value: name }))}
                value={props.space}
                onChange={props.onSpace}
              />
            </View>
          ) : state.busy ? (
            <View role="status">
              <T size={sizes.text.second} muted>
                {state.text}
              </T>
            </View>
          ) : (
            n.accounts.length === 0 && (
              <Button
                kind={props.first ? "solid" : "soft"}
                label="Connect"
                hint={`Connect ${n.label}`}
                onPress={props.onConnect}
              />
            )
          )
        }
      />
    </View>
  );
}
