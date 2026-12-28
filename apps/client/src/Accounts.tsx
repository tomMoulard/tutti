import { useState } from "react";
import { Linking, View } from "react-native";
import { api, useAction, useLive } from "./api";
import { Contacts } from "./Contacts";
import { type Account, AccountState, ChangeKind } from "./gen/tutti/v1/tutti_pb";
import { Button, Card, ErrorText, Field, Net, Row, Section, T } from "./ui";

/** The login of each network. */
export function Accounts(props: {
  /** Without a title, for a screen that has its own. */
  bare?: boolean;
}) {
  const { data, error } = useLive("accounts", [ChangeKind.ACCOUNT], () => api.listAccounts({}));
  const later = (a: Account) => Number(a.state === AccountState.UNAVAILABLE);
  const accounts = (data?.accounts ?? []).toSorted((a, b) => later(a) - later(b));
  const simulated = accounts.some((a) => a.simulated);
  const connected = accounts.some((a) => !a.simulated && a.state === AccountState.CONNECTED);
  return (
    <>
      <Section
        title={props.bare ? undefined : "Your accounts"}
        note={
          simulated
            ? 'These networks are simulated, so you cannot connect a real account here. Start Tutti with "make run" to use your real accounts.'
            : "Tutti stores each login encrypted, on this computer only."
        }
      >
        <ErrorText text={error} />
        <Card>
          {accounts.map((a) => (
            <AccountRow key={a.network} account={a} />
          ))}
        </Card>
      </Section>
      {connected && <Contacts onlyQuestion />}
    </>
  );
}

function stateText(a: Account): string {
  if (a.simulated) return "Simulated";
  switch (a.state) {
    case AccountState.CONNECTED:
      return `Connected as ${a.address}`;
    case AccountState.CONNECTING:
      return `Connecting ${a.address}`;
    case AccountState.FAILED:
      return `Problem with ${a.address}`;
    case AccountState.DISCONNECTED:
      return "Not connected";
    default:
      return "Not possible yet";
  }
}

function AccountRow(props: { account: Account }) {
  const a = props.account;
  const [form, setForm] = useState(false);
  const { run, error, busy } = useAction();
  const available = !a.simulated && a.state !== AccountState.UNAVAILABLE;
  const active = available && a.state !== AccountState.DISCONNECTED;
  return (
    <View
      role="region"
      aria-label={`${a.label} account`}
      style={{ paddingHorizontal: 16, paddingVertical: 8, gap: 12 }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: 12, minHeight: 44 }}>
        <Net network={a.network} />
        <View style={{ flex: 1, minWidth: 0 }}>
          <T weight="medium">{a.label}</T>
          <T size={14} muted>
            {stateText(a)}
          </T>
        </View>
        {available && !form && (
          <Row>
            {(!active || a.state === AccountState.FAILED) && (
              <Button
                kind="solid"
                label={active ? "Log in again" : "Connect"}
                hint={active ? `Log in again to ${a.label}` : `Connect ${a.label}`}
                onPress={() => setForm(true)}
              />
            )}
            {active && (
              <Button
                label="Disconnect"
                hint={`Disconnect ${a.label}`}
                disabled={busy}
                onPress={() => void run(() => api.disconnectAccount({ network: a.network }))}
              />
            )}
          </Row>
        )}
      </View>
      <ErrorText text={error || a.error} />
      {form && <EmailForm address={a.address} onClose={() => setForm(false)} />}
    </View>
  );
}

const appPasswords = [
  {
    domains: ["gmail.com", "googlemail.com"],
    label: "Create a Google app password",
    url: "https://myaccount.google.com/apppasswords",
  },
  {
    domains: ["icloud.com", "me.com", "mac.com"],
    label: "Create an Apple app password",
    url: "https://account.apple.com/account/manage",
  },
  {
    domains: ["yahoo.com", "yahoo.fr"],
    label: "Create a Yahoo app password",
    url: "https://login.yahoo.com/account/security",
  },
];

function EmailForm(props: { address: string; onClose: () => void }) {
  const [name, setName] = useState("");
  const [address, setAddress] = useState(props.address);
  const [password, setPassword] = useState("");
  const [servers, setServers] = useState(false);
  const [imapServer, setImap] = useState("");
  const [smtpServer, setSmtp] = useState("");
  const { run, error, busy } = useAction();
  const domain = address.trim().toLowerCase().split("@")[1] ?? "";
  const help = appPasswords.find((x) => x.domains.includes(domain));
  const email = {
    name,
    address,
    password,
    imapServer: servers ? imapServer : "",
    smtpServer: servers ? smtpServer : "",
  };
  return (
    <View style={{ gap: 12 }}>
      <Field label="Your name, as other people see it" value={name} onChangeText={setName} />
      <Field
        label="Email address"
        autoCapitalize="none"
        autoComplete="email"
        inputMode="email"
        value={address}
        onChangeText={setAddress}
      />
      <Field label="App password" secureTextEntry value={password} onChangeText={setPassword} />
      <T size={13} muted>
        Most providers need an app password: a second password that you create for one program.
      </T>
      {help && (
        <Row>
          <Button label={help.label} onPress={() => void Linking.openURL(help.url)} />
        </Row>
      )}
      {servers && (
        <Row>
          <Field
            label="IMAP server"
            placeholder="imap.example.com:993"
            autoCapitalize="none"
            value={imapServer}
            onChangeText={setImap}
          />
          <Field
            label="SMTP server"
            placeholder="smtp.example.com:465"
            autoCapitalize="none"
            value={smtpServer}
            onChangeText={setSmtp}
          />
        </Row>
      )}
      <T size={13} muted>
        Tutti reads the mail of the last 30 days from people. It ignores newsletters and automatic mail.
      </T>
      <Row>
        <Button
          kind="solid"
          label={busy ? "Connecting" : "Connect account"}
          disabled={busy || !address.trim() || !password}
          onPress={() =>
            void run(() => api.connectAccount({ login: { case: "email", value: email } })).then(
              (ok) => ok && props.onClose(),
            )
          }
        />
        <Button kind="quiet" label="Cancel" onPress={props.onClose} />
        {!servers && <Button kind="quiet" label="Enter the servers" onPress={() => setServers(true)} />}
      </Row>
      <ErrorText text={error} />
    </View>
  );
}
