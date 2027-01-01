import { base64Encode } from "@bufbuild/protobuf/wire";
import { Code, ConnectError } from "@connectrpc/connect";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { Image, Linking, View } from "react-native";
import { api, useAction } from "./api";
import { onlyTouch } from "./device";
import {
  type Account,
  AccountState,
  type ConnectAccountResponse,
  type LoginForm,
  type LoginForm_Field,
  LoginStep,
} from "./gen/tutti/v1/tutti_pb";
import { LoginWith } from "./gen/tutti/v1/users_pb";
import { Chat, Mobile, OtherApp } from "./icons";
import {
  Button,
  Card,
  ChoiceRows,
  ErrorText,
  Field,
  ListRow,
  Net,
  Row,
  Section,
  Sheet,
  Spinner,
  T,
} from "./kit";
import { PageCode, PageWait, untilBack } from "./LoginWith";
import { NameField, type useAccounts } from "./NetworksPage";
import { PhoneSmsPage } from "./PhoneSms";
import { rememberAccounts, useSpaces } from "./Spaces";
import { closeLogin, isApp, loginWindow, phoneSms } from "./shell";
import { useTheme } from "./theme";
import { askAgain, useTrip } from "./trip";

const copied = "Copy a request from your browser";

/** How the user connects an account, for the list of the networks. */
const ways: Record<string, { first: string; more?: string }> = {
  whatsapp: { first: "Scan a code with your phone", more: "Scan a code with the phone that has the number" },
  sms: { first: "From an Android phone, or Google Messages" },
  telegram: { first: "Sign in with your number", more: "Sign in with another number" },
  email: { first: "Gmail, Outlook or IMAP" },
  slack: { first: "Sign in to a workspace", more: "Sign in to another workspace" },
  teams: { first: "Sign in with your work account", more: "Sign in with another work account" },
  linkedin: { first: "Sign in with your email and password" },
  instagram: { first: copied },
  messenger: { first: copied },
  gvoice: { first: "Use your US number of Google Voice", more: "Use another Google account" },
  x: { first: copied },
  signal: { first: "Scan a code with your phone", more: "Scan a code with the phone that has the number" },
  zulip: { first: "Use the API key of your account", more: "Sign in to another organization" },
  irc: { first: "Choose a server and a nickname", more: "Connect to another server" },
  bluesky: { first: "Use an app password", more: "Sign in to another account" },
  googlechat: { first: copied, more: "Sign in to another account" },
  discord: { first: copied, more: "Sign in to another account" },
  imessage: { first: "Needs a Mac that is on" },
};
export const wayOf = (network: string, more: boolean) => {
  const way = ways[network];
  const text = (more && way?.more) || way?.first;
  // The page of Discord keeps its session where no window of an app can read it.
  const hasLoginPage = text === copied && network !== "discord";
  return hasLoginPage && loginWindow() ? "Log in on its own page" : text;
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
  discord: "Add a Discord account",
  imessage: "Add Apple Messages",
};

/** The button after the name of the account. */
const nextLabels: Record<string, string> = {
  whatsapp: "Show the code",
  signal: "Show the code",
  sms: "Next",
  email: "Next",
  linkedin: "Next",
  imessage: "Next",
};

/** Who carries the SMS. */
export type SmsSource = "phone" | "google";

const isConnecting = (a: Account) => a.state === AccountState.CONNECTING;

/** Connects one account: the network, its login, and the wait for its first answer. */
export function AddAccount(props: {
  accounts: ReturnType<typeof useAccounts>;
  /** Without a network, the user selects it first. */
  network?: string;
  /** An account that needs a new login. */
  account?: Account;
  /** The user selected it on the page of SMS. */
  source?: SmsSource;
  /** The first screen tells the progress in the row of the network, and asks for the space there. */
  first?: boolean;
  onClose: () => void;
}) {
  const { account, first, onClose } = props;
  const { all, networks, google, telegramApp, reload } = props.accounts;
  const [picked, setPicked] = useState(props.network);
  const [name, setName] = useState("");
  const [done, setDone] = useState(false);
  // The first screen has the name above the login.
  const [named, setNamed] = useState(Boolean(account || first));
  const [source, setSource] = useState(props.source ?? sourceOf(account, first));
  const n = networks.find((x) => x.id === picked);
  // The list from before the login does not have the new account.
  const [isNewList, setNewList] = useState(false);
  const ready = isNewList && n !== undefined && n.accounts.length > 0 && !n.accounts.some(isConnecting);
  const { spaces } = useSpaces();
  const asksLater = spaces.length > 0 && !first;
  useEffect(() => {
    if (asksLater) rememberAccounts(networks, spaces);
  }, [asksLater]);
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
  const bySms = named && n.id === "sms";
  const phone = bySms && source === "phone" ? phoneSms() : undefined;
  if (phone && (!account || account.address === phone.name)) {
    return (
      <PhoneSmsPage
        phone={phone}
        accountName={name}
        accounts={n.accounts}
        onGoogle={() => setSource("google")}
        onClose={onClose}
      />
    );
  }
  const form = all.find((a) => a.network === n.id)?.loginForm;
  const way = wayOf(n.id, n.accounts.length > 0);
  const title = account || !titles[n.id] ? `Connect ${n.label}` : (titles[n.id] ?? "");
  const cancel = () => {
    closeLogin();
    onClose();
  };
  const nameField = !account && <NameField network={n.id} value={name} onChange={setName} />;
  const onDone = () => {
    if (first) return onClose();
    setDone(true);
    void reload().then(() => setNewList(true));
  };
  const login = { accountName: name, onClose: cancel, onDone };
  return (
    <Sheet title={title} network={n.id} onClose={cancel}>
      {done ? (
        <Connecting to={n.id === "email" ? "your email" : n.label} />
      ) : !named ? (
        <>
          <T>{wayOf(n.id, n.accounts.length > 0)}.</T>
          {form && startsAlone(n.id, form) && <Warning form={form} />}
          <NameField network={n.id} value={name} onChange={setName} onSubmit={() => setNamed(true)} />
          <Button
            wide
            kind="solid"
            label={nextLabels[n.id] ?? `Sign in to ${n.label}`}
            onPress={() => setNamed(true)}
          />
        </>
      ) : bySms && !source ? (
        <SmsSources onPick={setSource} />
      ) : bySms && source === "phone" ? (
        <T>
          Open the Tutti app on your Android phone. In its settings, open Networks, then SMS, and add the
          number there.
        </T>
      ) : (
        <>
          {!account && way && <T>{`${way}.`}</T>}
          {!form && nameField}
          {n.id === "telegram" && <TelegramForm hasApp={telegramApp} {...login} />}
          {n.id === "email" && <EmailForm google={google} address={account?.address ?? ""} {...login} />}
          {form && (
            <NetworkForm
              network={n.id}
              label={n.label}
              form={form}
              account={account}
              alone={!first && !account && startsAlone(n.id, form)}
              {...login}
            >
              {nameField}
            </NetworkForm>
          )}
        </>
      )}
    </Sheet>
  );
}

/** An account keeps its source. The first screen asks no question, and takes what this device can do. */
function sourceOf(account?: Account, first?: boolean): SmsSource | undefined {
  if (account) return account.onPhone ? "phone" : "google";
  return first ? (phoneSms() ? "phone" : "google") : undefined;
}

/** The user has nothing to enter, so the code comes at once. Apple Messages asks the owner of the Mac first. */
const startsAlone = (network: string, form: LoginForm) =>
  network !== "imessage" && !form.window && form.fields.every((f) => f.optional);

function Connecting(props: { to: string }) {
  const t = useTheme();
  return (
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
      <Spinner />
      <View style={{ flex: 1 }}>
        <T weight="medium">Connecting to {props.to}</T>
        <T size={14} muted>
          Old messages come next. You can close this window.
        </T>
      </View>
    </View>
  );
}

const otherNetwork = "Apple Messages is a separate network.";

function SmsSources(props: { onPick: (source: SmsSource) => void }) {
  return (
    <>
      <T>Choose where your SMS come from.</T>
      <Card>
        <ListRow
          opens
          icon={Mobile}
          title="Your Android phone"
          subtitle="Open Tutti on the phone and allow SMS there"
          onPress={() => props.onPick("phone")}
        />
        <ListRow
          opens
          icon={Chat}
          title="Google Messages"
          subtitle="Select an emoji in Google Messages on the phone"
          onPress={() => props.onPick("google")}
        />
      </Card>
      <T size={14} muted>
        {otherNetwork}
      </T>
    </>
  );
}

/** The same question on the page of SMS. A different answer connects the other source. */
export function SmsSourceChoice(props: { accounts: Account[]; onPick: (source: SmsSource) => void }) {
  const now = props.accounts.find((a) => a.newChats) ?? props.accounts[0];
  return (
    <Section title="Where your SMS come from" note={otherNetwork}>
      <ChoiceRows
        label="Where your SMS come from"
        value={sourceOf(now)}
        onChange={props.onPick}
        options={[
          { title: "Android phone", text: "Tutti on the phone reads and sends the SMS", value: "phone" },
          { title: "Google Messages", text: "Tutti uses Google Messages on the phone", value: "google" },
        ]}
      />
    </Section>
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
/** For a network that gives a session for the password. */
const keptLogin = "Your Tutti server keeps the login to stay signed in, and not the password.";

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
  const trip = useTrip();
  const ask = (value: { name?: string; address?: string; wait?: boolean; code?: string }) =>
    api.connectAccount({ accountName, login: { case: "google", value } }, { signal: trip.signal() });
  const start = () =>
    void run(async () => {
      trip.start();
      const page = await ask({ name, address });
      setStep(page);
      onStep(true);
      // Some browsers open no page after a wait. The user then has the button.
      void Linking.openURL(page.url).catch(() => undefined);
      const next = await untilBack(
        trip.signal(),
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
      <PageCode
        service={LoginWith.GOOGLE}
        label={busy ? "Connecting" : "Connect account"}
        busy={busy}
        error={error}
        onCode={(code) => void run(() => ask({ code })).then((ok) => ok && onDone())}
        onClose={onClose}
      />
    );
  }
  if (step) return <PageWait service={LoginWith.GOOGLE} url={step.url} onClose={onClose} />;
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
  const [more, setMore] = useState(false);
  const [imapServer, setImap] = useState("");
  const [smtpServer, setSmtp] = useState("");
  const { run, error, busy } = useAction();
  const domain = address.trim().toLowerCase().split("@")[1] ?? "";
  const help = appPasswords.find((x) => x.domains.includes(domain));
  const email = {
    name,
    address,
    password,
    imapServer: more ? imapServer : "",
    smtpServer: more ? smtpServer : "",
  };
  return (
    <View style={{ gap: 12 }}>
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
          <T>Sign in to your email.</T>
          <Field
            label="Email address"
            autoCapitalize="none"
            autoComplete="email"
            inputMode="email"
            value={address}
            onChangeText={setAddress}
          />
          <Field label="App password" secureTextEntry value={password} onChangeText={setPassword} />
          <T size={14} muted>
            Most providers need an app password: a second password that you create for one program. {kept}
          </T>
          {help && (
            <Row>
              <Button label={help.label} onPress={() => void Linking.openURL(help.url)} />
            </Row>
          )}
          {more && (
            <>
              <Field label="Your name, as other people see it" value={name} onChangeText={setName} />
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
              <T size={14} muted>
                Tutti ignores newsletters and automatic mail.
              </T>
            </>
          )}
          <Button
            wide
            kind="solid"
            label={busy ? "Connecting" : "Sign in"}
            disabled={busy || !address.trim() || !password}
            onPress={() =>
              void run(() =>
                api.connectAccount({ accountName, login: { case: "email", value: email } }),
              ).then((ok) => ok && onDone())
            }
          />
          {!more && <Button kind="quiet" label="Your name and the servers" onPress={() => setMore(true)} />}
          <ErrorText text={error} />
        </>
      )}
    </View>
  );
}

/** How a network with its own form gets a login: the stored one, the fields, its login page, or a copied request. */
type Way = "renew" | "fields" | "page" | "request";
const requestKey = "request";

/** The login of a network that describes its own form. */
function NetworkForm(
  props: Login & {
    network: string;
    label: string;
    form: LoginForm;
    account?: Account;
    /** Starts at once, without an answer of the user. */
    alone?: boolean;
    /** Above the form, until it is sent. */
    children: ReactNode;
  },
) {
  const { form, network, account, accountName, onDone } = props;
  const page = form.window;
  const openPage = page && loginWindow();
  const requests = form.fields.filter((f) => f.key === requestKey);
  const fields = form.fields.filter((f) => f.key !== requestKey);
  const possible: Way[] = [];
  if (account?.signedOut && form.renew) possible.push("renew");
  if (fields.length > 0 || requests.length === 0) possible.push("fields");
  if (openPage) possible.push("page");
  if (requests.length > 0) possible.push("request");
  const [way, setWay] = useState<Way>(possible[0] ?? "fields");
  const other = possible[possible.indexOf(way) + 1];
  const [values, setValues] = useState<Record<string, string>>({});
  const [step, setStep] = useState<ConnectAccountResponse>();
  const [scanned, setScanned] = useState<ConnectAccountResponse>();
  const { run, error, busy } = useAction();
  const trip = useTrip();
  const ask = (value: { values?: Record<string, string>; renew?: string; wait?: boolean; code?: string }) =>
    api.connectAccount(
      { accountName, login: { case: "form", value: { network, ...value } } },
      { signal: trip.signal() },
    );
  const signIn = async (login: { values?: Record<string, string>; renew?: string; code?: string }) => {
    trip.start();
    let next = await ask(login);
    while (next.next !== LoginStep.UNSPECIFIED) {
      setStep(next);
      if (next.next === LoginStep.CODE) return; // The user enters it here.
      // The user does all other steps in a different app or on a different device.
      next = await askAgain(trip.signal(), () => ask({ wait: true }));
    }
    onDone();
  };
  const signInOnPage = async () => {
    const headers = page && (await openPage?.(page));
    if (headers) await signIn({ values: { [requestKey]: headers } });
  };
  const start: Record<Way, () => Promise<void>> = {
    renew: () => signIn({ renew: account?.id }),
    page: signInOnPage,
    fields: () => signIn({ values: { ...values, [requestKey]: "" } }),
    request: () => signIn({ values }),
  };
  const action: Record<Way, string> = {
    renew: "Sign in again",
    page: `Log in to ${page?.name}`,
    fields: form.action,
    request: form.action,
  };
  const otherLabel = () => {
    if (way === "renew") return "Use a new login";
    return other === "page" ? action.page : "Paste a request";
  };
  const backToForm = (e: unknown) => {
    setStep(undefined);
    if (trip.signal().aborted) return; // The user went back.
    const isRefused = ConnectError.from(e).code === Code.InvalidArgument;
    if (isRefused && way === "renew" && other) setWay(other);
    throw e;
  };
  const connect = () => void run(() => start[way]().catch(backToForm));
  // A phone cannot scan its own screen, so there the user can enter a number first.
  useEffect(() => {
    if (props.alone && !(onlyTouch() && fields.length > 0)) connect();
  }, []);
  const ready =
    (way !== "fields" || fields.every((f) => f.optional || values[f.key]?.trim())) &&
    (way !== "request" || Boolean(values[requestKey]?.trim()));
  if (step && step === scanned) return <Connecting to={props.label} />;
  if (step?.next === LoginStep.CODE)
    return (
      <View style={{ gap: 12 }}>
        <CodeStep
          key={step.help}
          help={step.help}
          busy={busy}
          onCode={(code) => void run(() => signIn({ code }).catch(backToForm))}
        />
        <ErrorText text={error} />
      </View>
    );
  if (step)
    return (
      <View style={{ gap: 12 }}>
        <StepView step={step} label={props.label} />
        {step.next === LoginStep.SCAN && (
          <Button wide kind="solid" label="I scanned it" onPress={() => setScanned(step)} />
        )}
        {step.next === LoginStep.SCAN && fields.length > 0 && (
          <Button kind="quiet" label="Use the phone number" onPress={trip.end} />
        )}
      </View>
    );
  return (
    <View style={{ gap: 12 }}>
      {props.children}
      {way === "renew" ? (
        <T size={14}>{form.renew}</T>
      ) : (
        <>
          <FormHelp form={form} />
          {way === "page" ? (
            <T size={13} muted>
              The page of {page?.name} opens in its own window. Tutti does not see your password. Your Tutti
              server keeps the login to stay signed in.
            </T>
          ) : (
            <FormValues
              form={form}
              fields={way === "request" ? requests : fields}
              values={values}
              onChange={setValues}
            />
          )}
        </>
      )}
      <Button
        wide
        kind="solid"
        icon={way === "page" ? OtherApp : undefined}
        label={busy ? "Please wait" : action[way]}
        disabled={busy || !ready}
        onPress={connect}
      />
      {other && <Button label={otherLabel()} disabled={busy} onPress={() => setWay(other)} />}
      <ErrorText text={error} />
    </View>
  );
}

function FormHelp({ form }: { form: LoginForm }) {
  return (
    <>
      {form.help !== "" && <T size={14}>{form.help}</T>}
      <Warning form={form} />
    </>
  );
}

function Warning({ form }: { form: LoginForm }) {
  return form.warning === "" ? null : (
    <T size={14} weight="medium">
      {form.warning}
    </T>
  );
}

/** Tells which app opens the login page of the network. */
function AppHint() {
  return (
    <T size={14}>
      {isApp()
        ? "This version of the app cannot open the login page. Install the new one to log in without a paste."
        : "The Tutti app for Android, Mac, or iPhone opens the login page, so you paste nothing there."}
    </T>
  );
}

function FormValues(props: {
  form: LoginForm;
  fields: LoginForm_Field[];
  values: Record<string, string>;
  onChange: (values: Record<string, string>) => void;
}) {
  const { form, fields, values, onChange } = props;
  const isRequest = fields[0]?.key === requestKey;
  return (
    <>
      {isRequest && form.window && !loginWindow() && <AppHint />}
      {isRequest && form.copy !== "" && <T size={14}>{form.copy}</T>}
      {form.links.length > 0 && (
        <Row>
          {form.links.map((l) => (
            <Button key={l.url} label={l.label} onPress={() => void Linking.openURL(l.url)} />
          ))}
        </Row>
      )}
      {fields.map((f) => (
        <Field
          key={f.key}
          label={f.label}
          placeholder={f.placeholder}
          autoCapitalize="none"
          secureTextEntry={f.secret}
          value={values[f.key] ?? ""}
          onChangeText={(x) => onChange({ ...values, [f.key]: x })}
        />
      ))}
      {fields.some((f) => f.secret) && (
        <T size={14} muted>
          {fields.length < form.fields.length && !isRequest ? keptLogin : kept}
        </T>
      )}
    </>
  );
}

/** The network sent a code to the user. */
function CodeStep(props: { help: string; busy: boolean; onCode: (code: string) => void }) {
  const [code, setCode] = useState("");
  const send = () => props.onCode(code.trim());
  return (
    <>
      <T>{props.help}</T>
      <Field
        label="Code"
        inputMode="numeric"
        autoComplete="one-time-code"
        autoFocus
        value={code}
        onChangeText={setCode}
        onSubmitEditing={() => code.trim() && send()}
      />
      <Row>
        <Button kind="solid" label="Continue" disabled={props.busy || !code.trim()} onPress={send} />
      </Row>
    </>
  );
}

function StepView(props: { step: ConnectAccountResponse; label: string }) {
  const t = useTheme();
  const { step, label } = props;
  if (step.next === LoginStep.SCAN) {
    return (
      <View style={{ gap: 12, alignItems: "flex-start" }}>
        <T>{step.help || `On your phone, open ${label}, then Linked devices. Scan this code.`}</T>
        <View
          style={{
            alignSelf: "center",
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
            style={{ width: 176, aspectRatio: 1 }}
          />
        </View>
        <T size={14} muted>
          The code changes after some seconds.
        </T>
      </View>
    );
  }
  return (
    <View style={{ gap: 12, alignItems: "flex-start" }}>
      <T>
        {step.next === LoginStep.OPEN
          ? "Open the page, enter this code, and log in there. Tutti continues after it."
          : step.help || "Look at your phone. Select or confirm this there:"}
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
function TelegramForm(props: Login & { /** The server has its own API ID. */ hasApp: boolean }) {
  const { hasApp } = props;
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
      ? (hasApp || (Number(apiId) > 0 && apiHash.trim())) && phone.trim()
      : step === LoginStep.CODE
        ? code.trim()
        : password;
  return (
    <View style={{ gap: 12 }}>
      {step === undefined && (
        <>
          {!hasApp && (
            <>
              <T size={13} muted>
                Telegram gives a free API ID to each person. Create an application on its page, then copy the
                two values here.
              </T>
              <Row>
                <Button
                  label="Open my.telegram.org"
                  onPress={() => void Linking.openURL("https://my.telegram.org/apps")}
                />
              </Row>
              <Field label="API ID" inputMode="numeric" value={apiId} onChangeText={setApiId} />
              <Field label="API hash" autoCapitalize="none" value={apiHash} onChangeText={setApiHash} />
            </>
          )}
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
      <Button
        wide
        kind="solid"
        label={busy ? "Connecting" : step === undefined ? "Send the code" : "Continue"}
        disabled={busy || !ready}
        onPress={connect}
      />
      <ErrorText text={error} />
    </View>
  );
}
