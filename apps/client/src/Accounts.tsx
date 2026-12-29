import { base64Encode } from "@bufbuild/protobuf/wire";
import { useEffect, useRef, useState } from "react";
import { Image, Linking, View } from "react-native";
import { api, useAction, useLive } from "./api";
import { Contacts } from "./Contacts";
import {
  type Account,
  AccountState,
  ChangeKind,
  type ConnectAccountResponse,
  type LoginForm,
  LoginStep,
} from "./gen/tutti/v1/tutti_pb";
import { Button, Card, ErrorText, Field, Net, Row, Section, T } from "./ui";

/** The login of each network. */
export function Accounts(props: {
  /** Without a title, for a screen that has its own. */
  bare?: boolean;
}) {
  const { data, error } = useLive("accounts", [ChangeKind.ACCOUNT], (hub) => hub.listAccounts({}));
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
          {accounts.map((a, i) => (
            <AccountRow
              key={a.id || a.network}
              account={a}
              google={data?.google}
              many={accounts.some((b) => b !== a && b.network === a.network)}
              last={accounts[i + 1]?.network !== a.network}
            />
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

function AccountRow(props: { account: Account; google?: boolean; many: boolean; last: boolean }) {
  const a = props.account;
  const [form, setForm] = useState<"login" | "another">();
  const close = () => setForm(undefined);
  // The name of a button must tell which account it changes.
  const name = props.many ? `${a.label} ${a.address}` : a.label;
  const { run, error, busy } = useAction();
  const available = !a.simulated && a.state !== AccountState.UNAVAILABLE;
  const active = available && a.state !== AccountState.DISCONNECTED;
  return (
    <View
      role="region"
      aria-label={props.many ? `${a.label} account ${a.address}` : `${a.label} account`}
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
                hint={active ? `Log in again to ${name}` : `Connect ${a.label}`}
                onPress={() => setForm("login")}
              />
            )}
            {active && (
              <Button
                label="Disconnect"
                hint={`Disconnect ${name}`}
                disabled={busy}
                onPress={() => void run(() => api.disconnectAccount({ network: a.network, accountId: a.id }))}
              />
            )}
          </Row>
        )}
      </View>
      <ErrorText text={error || a.error} />
      {active && !form && props.last && !a.single && (
        <Row>
          <Button
            kind="quiet"
            label="Add another account"
            hint={`Add another ${a.label} account`}
            onPress={() => setForm("another")}
          />
        </Row>
      )}
      {form && a.network === "telegram" && <TelegramForm onClose={close} />}
      {form && a.loginForm && (
        <NetworkForm network={a.network} label={a.label} form={a.loginForm} onClose={close} />
      )}
      {form && a.network === "email" && (
        <EmailForm google={props.google} address={form === "login" ? a.address : ""} onClose={close} />
      )}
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

/** The sign-in on the page of Google. It ends here, or with a code from that page. */
function GoogleForm(props: {
  name: string;
  address: string;
  onClose: () => void;
  onStep: (on: boolean) => void;
}) {
  const { name, address, onClose, onStep } = props;
  const [step, setStep] = useState<ConnectAccountResponse>();
  const [code, setCode] = useState("");
  const { run, error, busy } = useAction();
  const open = useRef(true);
  useEffect(() => {
    open.current = true;
    return () => {
      open.current = false;
    };
  }, []);
  const ask = (value: { name?: string; address?: string; wait?: boolean; code?: string }) =>
    api.connectAccount({ login: { case: "google", value } });
  const start = () =>
    void run(async () => {
      let next = await ask({ name, address });
      setStep(next);
      onStep(true);
      // Some browsers open no page after a wait. The user then has the button.
      void Linking.openURL(next.url).catch(() => undefined);
      while (open.current && next.next === LoginStep.BROWSER) {
        next = await ask({ wait: true });
        setStep(next);
      }
      if (next.next === LoginStep.UNSPECIFIED) onClose();
    }).then((ok) => {
      if (ok) return;
      setStep(undefined);
      onStep(false);
    });
  if (step?.next === LoginStep.CODE) {
    return (
      <View style={{ gap: 12 }}>
        <Field
          label="The code on the page of Google"
          autoFocus
          inputMode="numeric"
          value={code}
          onChangeText={setCode}
        />
        <Row>
          <Button
            kind="solid"
            label={busy ? "Connecting" : "Connect account"}
            disabled={busy || code.replaceAll(" ", "").length < 6}
            onPress={() => void run(() => ask({ code })).then((ok) => ok && onClose())}
          />
          <Button kind="quiet" label="Cancel" onPress={onClose} />
        </Row>
        <ErrorText text={error} />
      </View>
    );
  }
  if (step) {
    return (
      <View style={{ gap: 12 }}>
        <T>Finish on the page of Google. Tutti continues after it.</T>
        <Row>
          <Button label="Open the page" onPress={() => void Linking.openURL(step.url)} />
          <Button kind="quiet" label="Cancel" onPress={onClose} />
        </Row>
      </View>
    );
  }
  return (
    <View style={{ gap: 12 }}>
      <Row>
        <Button kind="solid" label="Sign in with Google" disabled={busy} onPress={start} />
      </Row>
      <T size={13} muted>
        For Gmail, and for the address of a company at Google. For all other addresses, use an app password.
      </T>
      <ErrorText text={error} />
    </View>
  );
}

function EmailForm(props: { google?: boolean; address: string; onClose: () => void }) {
  const [atGoogle, setAtGoogle] = useState(false);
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
      {!atGoogle && <Field label="Your name, as other people see it" value={name} onChangeText={setName} />}
      {props.google && (
        <GoogleForm name={name} address={props.address} onClose={props.onClose} onStep={setAtGoogle} />
      )}
      {!atGoogle && (
        <>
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
        </>
      )}
    </View>
  );
}

/** The login of a network that describes its own form. */
function NetworkForm(props: { network: string; label: string; form: LoginForm; onClose: () => void }) {
  const { form, network, onClose } = props;
  const [values, setValues] = useState<Record<string, string>>({});
  const [step, setStep] = useState<ConnectAccountResponse>();
  const { run, error, busy } = useAction();
  const open = useRef(true);
  useEffect(() => {
    open.current = true;
    return () => {
      open.current = false;
    };
  }, []);
  // The login needs the phone or a browser, so this waits for each next step.
  const connect = () =>
    void run(async () => {
      let wait = false;
      while (open.current) {
        const next = await api.connectAccount({ login: { case: "form", value: { network, values, wait } } });
        if (next.next === LoginStep.UNSPECIFIED) {
          onClose();
          return;
        }
        setStep(next);
        wait = true;
      }
    }).then((ok) => ok || setStep(undefined));
  const ready = form.fields.every((f) => f.optional || values[f.key]?.trim());
  return (
    <View style={{ gap: 12 }}>
      {step ? (
        <StepView step={step} label={props.label} />
      ) : (
        <>
          <T size={14}>{form.help}</T>
          {form.warning !== "" && (
            <T size={14} weight="medium">
              {form.warning}
            </T>
          )}
          {form.links.length > 0 && (
            <Row>
              {form.links.map((l) => (
                <Button key={l.url} label={l.label} onPress={() => void Linking.openURL(l.url)} />
              ))}
            </Row>
          )}
          {form.fields.map((f) => (
            <Field
              key={f.key}
              label={f.label}
              placeholder={f.placeholder}
              autoCapitalize="none"
              secureTextEntry={f.secret}
              value={values[f.key] ?? ""}
              onChangeText={(x) => setValues({ ...values, [f.key]: x })}
            />
          ))}
        </>
      )}
      <Row>
        {!step && (
          <Button
            kind="solid"
            label={busy ? "Please wait" : form.action}
            disabled={busy || !ready}
            onPress={connect}
          />
        )}
        <Button kind="quiet" label="Cancel" onPress={onClose} />
      </Row>
      <ErrorText text={error} />
    </View>
  );
}

function StepView(props: { step: ConnectAccountResponse; label: string }) {
  const { step, label } = props;
  if (step.next === LoginStep.SCAN) {
    return (
      <View style={{ gap: 12, alignItems: "flex-start" }}>
        <T>Scan this code with {label} on your phone. The code changes after some seconds.</T>
        <Image
          aria-label="QR code"
          source={{ uri: `data:image/png;base64,${base64Encode(step.qrCode)}` }}
          style={{ width: 280, height: 280, borderRadius: 12 }}
        />
      </View>
    );
  }
  return (
    <View style={{ gap: 12, alignItems: "flex-start" }}>
      <T>
        {step.next === LoginStep.OPEN
          ? "Open the page, enter this code, and log in there. Tutti continues after it."
          : "Look at your phone. Select or confirm this there:"}
      </T>
      <T size={26} weight="semibold" style={{ userSelect: "text" }}>
        {step.text}
      </T>
      {step.url !== "" && (
        <Button kind="solid" label="Open the page" onPress={() => void Linking.openURL(step.url)} />
      )}
    </View>
  );
}

/** Telegram sends a code to your other devices. The second password is optional there. */
function TelegramForm(props: { onClose: () => void }) {
  const [apiId, setApiId] = useState("");
  const [apiHash, setApiHash] = useState("");
  const [phone, setPhone] = useState("");
  const [code, setCode] = useState("");
  const [password, setPassword] = useState("");
  const [step, setStep] = useState<LoginStep>();
  const { run, error, busy } = useAction();
  const connect = () =>
    void run(async () => {
      const { next } = await api.connectAccount({
        login: {
          case: "telegram",
          value: {
            apiId: Number(apiId),
            apiHash: apiHash.trim(),
            phone: phone.trim(),
            code: step === undefined ? "" : code.trim(),
            password,
          },
        },
      });
      if (next === LoginStep.UNSPECIFIED) props.onClose();
      else setStep(next);
    });
  const ready =
    step === undefined
      ? Number(apiId) > 0 && apiHash.trim() && phone.trim()
      : step === LoginStep.CODE
        ? code.trim()
        : password;
  return (
    <View style={{ gap: 12 }}>
      {step === undefined && (
        <>
          <T size={13} muted>
            Telegram gives a free API ID to each person. Create an application on its page, then copy the two
            values here.
          </T>
          <Row>
            <Button
              label="Open my.telegram.org"
              onPress={() => void Linking.openURL("https://my.telegram.org/apps")}
            />
          </Row>
          <Field label="API ID" inputMode="numeric" value={apiId} onChangeText={setApiId} />
          <Field label="API hash" autoCapitalize="none" value={apiHash} onChangeText={setApiHash} />
          <Field
            label="Phone number"
            placeholder="+33 6 12 34 56 78"
            inputMode="tel"
            value={phone}
            onChangeText={setPhone}
          />
        </>
      )}
      {step === LoginStep.CODE && (
        <>
          <T>Telegram sent a code to your other devices. Enter it here.</T>
          <Field label="Code" autoFocus inputMode="numeric" value={code} onChangeText={setCode} />
        </>
      )}
      {step === LoginStep.PASSWORD && (
        <>
          <T>Your Telegram account has a second password.</T>
          <Field
            label="Telegram password"
            autoFocus
            secureTextEntry
            value={password}
            onChangeText={setPassword}
          />
        </>
      )}
      <Row>
        <Button
          kind="solid"
          label={busy ? "Connecting" : step === undefined ? "Send the code" : "Continue"}
          disabled={busy || !ready}
          onPress={connect}
        />
        <Button kind="quiet" label="Cancel" onPress={props.onClose} />
      </Row>
      <ErrorText text={error} />
    </View>
  );
}
