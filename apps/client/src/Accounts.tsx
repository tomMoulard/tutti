import { base64Encode } from "@bufbuild/protobuf/wire";
import { useEffect, useRef, useState } from "react";
import { ActivityIndicator, Image, Linking, View } from "react-native";
import { api, useAction } from "./api";
import { Contacts } from "./Contacts";
import {
  type Account,
  AccountState,
  type ConnectAccountResponse,
  type LoginForm,
  LoginStep,
} from "./gen/tutti/v1/tutti_pb";
import { GoogleCode, GoogleWait, untilBack } from "./google";
import { NameField, stateOf, useAccounts } from "./NetworksPage";
import { rememberAccounts, useSpaces } from "./Spaces";
import { useTheme } from "./theme";
import { Button, Card, ErrorText, Field, ListRow, Net, Row, Sheet, T } from "./ui";

/** How the user connects an account, for the list of the networks. */
const ways: Record<string, { first: string; more?: string }> = {
  whatsapp: { first: "Scan a code with your phone", more: "Scan a code with the phone that has the number" },
  sms: { first: "Use the number on your phone", more: "From an Android phone, with Google Messages" },
  telegram: { first: "Sign in with your number", more: "Sign in with another number" },
  email: { first: "Gmail, Outlook or IMAP" },
  slack: { first: "Sign in to a workspace", more: "Sign in to another workspace" },
  teams: { first: "Sign in with your work account", more: "Sign in with another work account" },
  linkedin: { first: "Sign in with your email and password" },
  instagram: { first: "Sign in to your account" },
  messenger: { first: "Sign in to your account" },
  gvoice: { first: "Use your US number of Google Voice", more: "Use another Google account" },
  x: { first: "Sign in to your account" },
  signal: { first: "Scan a code with your phone", more: "Scan a code with the phone that has the number" },
  zulip: { first: "Use the API key of your account", more: "Sign in to another organization" },
  irc: { first: "Choose a server and a nickname", more: "Connect to another server" },
  bluesky: { first: "Use an app password", more: "Sign in to another account" },
  googlechat: { first: "Copy a request from your browser", more: "Sign in to another account" },
  imessage: { first: "Needs a Mac that is on" },
};
const wayOf = (network: string, more: boolean) => {
  const way = ways[network];
  return (more && way?.more) || way?.first;
};

const titles: Record<string, string> = {
  whatsapp: "Add a WhatsApp number",
  sms: "Add an SMS number",
  signal: "Add a Signal number",
  telegram: "Add a Telegram account",
  email: "Add an email address",
  slack: "Add a Slack workspace",
  teams: "Add a Teams account",
  linkedin: "Add a LinkedIn account",
  instagram: "Add an Instagram account",
  messenger: "Add a Messenger account",
  gvoice: "Add a Google Voice number",
  x: "Add an X account",
  zulip: "Add a Zulip organization",
  irc: "Add an IRC server",
  bluesky: "Add a Bluesky account",
  googlechat: "Add a Google Chat account",
  imessage: "Add Apple Messages",
};

const isConnecting = (a: Account) => a.state === AccountState.CONNECTING;

/** Connects one account: the network, its login, and the wait for its first answer. */
export function AddAccount(props: {
  accounts: ReturnType<typeof useAccounts>;
  /** Without a network, the user selects it first. */
  network?: string;
  /** An account that needs a new login. */
  account?: Account;
  onClose: () => void;
}) {
  const t = useTheme();
  const { account, onClose } = props;
  const { all, networks, google } = props.accounts;
  const [picked, setPicked] = useState(props.network);
  const [name, setName] = useState("");
  const [done, setDone] = useState(false);
  const n = networks.find((x) => x.id === picked);
  const ready = done && n !== undefined && n.accounts.length > 0 && !n.accounts.some(isConnecting);
  const { spaces } = useSpaces();
  const hasSpaces = spaces.length > 0;
  useEffect(() => {
    if (hasSpaces) rememberAccounts(networks, spaces);
  }, [hasSpaces]);
  const close = useRef(onClose);
  close.current = onClose;
  useEffect(() => {
    if (ready) close.current();
  }, [ready]);
  if (!n) {
    return (
      <Sheet title="Add an account" onClose={onClose}>
        <Card>
          {networks
            .filter((x) => !(x.accounts.length > 0 && x.accounts[0]?.single))
            .map((x) => (
              <ListRow
                key={x.id}
                left={<Net network={x.id} />}
                title={x.label}
                subtitle={wayOf(x.id, x.accounts.length > 0)}
                opens
                onPress={() => setPicked(x.id)}
              />
            ))}
        </Card>
      </Sheet>
    );
  }
  const form = all.find((a) => a.network === n.id)?.loginForm;
  const title = account || !titles[n.id] ? `Connect ${n.label}` : (titles[n.id] ?? "");
  const login = { accountName: name, onClose, onDone: () => setDone(true) };
  return (
    <Sheet title={title} onClose={onClose}>
      {done ? (
        <View
          role="status"
          style={{
            flexDirection: "row",
            alignItems: "center",
            gap: 12,
            paddingHorizontal: 16,
            paddingVertical: 14,
            borderRadius: t.radius,
            backgroundColor: t.panel,
          }}
        >
          <ActivityIndicator size="small" color={t.ink} />
          <View style={{ flex: 1 }}>
            <T weight="medium">Connecting to {n.id === "email" ? "your email" : n.label}</T>
            <T size={14} muted>
              Old messages come next. You can close this window.
            </T>
          </View>
        </View>
      ) : (
        <>
          {!account && <NameField network={n.id} value={name} onChange={setName} />}
          {n.id === "telegram" && <TelegramForm {...login} />}
          {n.id === "email" && <EmailForm google={google} address={account?.address ?? ""} {...login} />}
          {form && <NetworkForm network={n.id} label={n.label} form={form} {...login} />}
        </>
      )}
    </Sheet>
  );
}

/** The networks on the first screen, with what each one needs. */
export function FirstAccounts() {
  const accounts = useAccounts();
  const { networks, all, error } = accounts;
  const [network, setNetwork] = useState<string>();
  const none = networks.every((n) => n.accounts.length === 0);
  return (
    <>
      <ErrorText text={error} />
      <Card>
        {networks.map((n, i) => {
          const connected = n.accounts.length > 0;
          const state = stateOf(n);
          return (
            <View key={n.id} role="region" aria-label={n.label}>
              <ListRow
                left={<Net network={n.id} />}
                title={n.label}
                subtitle={connected ? state.text : wayOf(n.id, false)}
                danger={state.danger}
                right={
                  connected ? (
                    state.busy && <ActivityIndicator size="small" />
                  ) : (
                    <Button
                      // One clear way to start.
                      kind={none && i === 0 ? "solid" : "soft"}
                      label="Connect"
                      hint={`Connect ${n.label}`}
                      onPress={() => setNetwork(n.id)}
                    />
                  )
                }
              />
            </View>
          );
        })}
      </Card>
      {all.some((a) => !a.simulated && a.state === AccountState.CONNECTED) && <Contacts onlyQuestion />}
      {network && <AddAccount accounts={accounts} network={network} onClose={() => setNetwork(undefined)} />}
    </>
  );
}

/** What each login form gets. */
type Login = {
  /** The name of the account in Tutti. Each request of a login has it. */
  accountName: string;
  onClose: () => void;
  onDone: () => void;
};

const kept = "Your Tutti server keeps it to stay signed in.";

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
function GoogleForm(props: Login & { name: string; address: string; onStep: (on: boolean) => void }) {
  const { name, address, accountName, onClose, onDone, onStep } = props;
  const [step, setStep] = useState<ConnectAccountResponse>();
  const { run, error, busy } = useAction();
  const trip = useRef(new AbortController());
  useEffect(() => () => trip.current.abort(), []);
  const ask = (value: { name?: string; address?: string; wait?: boolean; code?: string }) =>
    api.connectAccount({ accountName, login: { case: "google", value } }, { signal: trip.current.signal });
  const start = () =>
    void run(async () => {
      trip.current = new AbortController();
      const page = await ask({ name, address });
      setStep(page);
      onStep(true);
      // Some browsers open no page after a wait. The user then has the button.
      void Linking.openURL(page.url).catch(() => undefined);
      const next = await untilBack(
        trip.current.signal,
        () => ask({ wait: true }),
        (x) => x.next === LoginStep.BROWSER,
      );
      setStep(next);
      if (next.next === LoginStep.UNSPECIFIED) onDone();
    }).then((ok) => {
      if (ok) return;
      setStep(undefined);
      onStep(false);
    });
  if (step?.next === LoginStep.CODE) {
    return (
      <GoogleCode
        label={busy ? "Connecting" : "Connect account"}
        busy={busy}
        error={error}
        onCode={(code) => void run(() => ask({ code })).then((ok) => ok && onDone())}
        onClose={onClose}
      />
    );
  }
  if (step) return <GoogleWait url={step.url} onClose={onClose} />;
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

function EmailForm(props: Login & { google: boolean; address: string }) {
  const { accountName, onClose, onDone } = props;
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
        <GoogleForm
          name={name}
          address={props.address}
          accountName={accountName}
          onClose={onClose}
          onDone={onDone}
          onStep={setAtGoogle}
        />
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
            Most providers need an app password: a second password that you create for one program. {kept}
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
                void run(() =>
                  api.connectAccount({ accountName, login: { case: "email", value: email } }),
                ).then((ok) => ok && onDone())
              }
            />
            <Button kind="quiet" label="Cancel" onPress={onClose} />
            {!servers && <Button kind="quiet" label="Enter the servers" onPress={() => setServers(true)} />}
          </Row>
          <ErrorText text={error} />
        </>
      )}
    </View>
  );
}

/** The login of a network that describes its own form. */
function NetworkForm(props: Login & { network: string; label: string; form: LoginForm }) {
  const { form, network, accountName, onClose, onDone } = props;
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
        const next = await api.connectAccount({
          accountName,
          login: { case: "form", value: { network, values, wait } },
        });
        if (next.next === LoginStep.UNSPECIFIED) {
          onDone();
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
          {form.fields.some((f) => f.secret) && (
            <T size={13} muted>
              {kept}
            </T>
          )}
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
  const t = useTheme();
  const { step, label } = props;
  if (step.next === LoginStep.SCAN) {
    return (
      <View style={{ gap: 12, alignItems: "flex-start" }}>
        <T>Scan this code with {label} on your phone. The code changes after some seconds.</T>
        <View
          style={{
            alignSelf: "center",
            maxWidth: "100%",
            padding: 14,
            borderRadius: t.radius,
            borderWidth: 1,
            borderColor: t.line,
            // A camera reads the code only on white, so this is not a color of the theme.
            backgroundColor: "#FFFFFF",
          }}
        >
          <Image
            aria-label="QR code"
            source={{ uri: `data:image/png;base64,${base64Encode(step.qrCode)}` }}
            style={{ width: 280, maxWidth: "100%", aspectRatio: 1 }}
          />
        </View>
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
function TelegramForm(props: Login) {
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
        accountName: props.accountName,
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
      if (next === LoginStep.UNSPECIFIED) props.onDone();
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
