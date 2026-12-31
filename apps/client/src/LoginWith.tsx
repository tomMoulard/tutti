import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useRef, useState } from "react";
import { Linking, View, type ViewStyle } from "react-native";
import { isUnreachable, useAction, users } from "./api";
import {
  EntryStep,
  type FinishLoginResponse,
  type ListDevicesResponse,
  LoginWith,
  type User,
} from "./gen/tutti/v1/users_pb";
import { Button, ErrorText, Field, Row, T } from "./kit";

/** The services that can log in a user. */
export const allServices = [LoginWith.GOOGLE, LoginWith.APPLE];

export const serviceName = (service: LoginWith) => (service === LoginWith.APPLE ? "Apple" : "Google");

/** The services that this device can continue with. */
export const servicesOf = (hub: { google: boolean; apple: boolean }) =>
  allServices.filter((x) => (x === LoginWith.APPLE ? hub.apple : hub.google));

/** The address of the connected account of a service, or an empty text. */
export const addressAt = (account: ListDevicesResponse, service: LoginWith) =>
  service === LoginWith.APPLE ? account.appleAddress : account.googleAddress;

/** The services that log in this user. */
export const connectedTo = (account: ListDevicesResponse) => allServices.filter((x) => addressAt(account, x));

/**
 * Asks until the browser is back from Google or Apple. A phone can stop Tutti
 * while their page is in front, so a lost connection does not end the login.
 */
export async function untilBack<T>(
  signal: AbortSignal,
  ask: () => Promise<T>,
  isAway: (answer: T) => boolean,
): Promise<T> {
  for (;;) {
    try {
      const answer = await ask();
      if (!isAway(answer)) return answer;
    } catch (e) {
      if (signal.aborted || !isUnreachable(e)) throw e;
      await new Promise((done) => setTimeout(done, 1000));
    }
  }
}

/** The user is on the page of the service. */
export function PageWait(props: { service: LoginWith; url: string; onClose: () => void }) {
  return (
    <View style={{ gap: 12 }}>
      <T>{`Finish on the page of ${serviceName(props.service)}. Tutti continues after it.`}</T>
      <Row>
        <Button label="Open the page" onPress={() => void Linking.openURL(props.url)} />
        <Button kind="quiet" label="Cancel" onPress={props.onClose} />
      </Row>
    </View>
  );
}

/** A different browser came back from the service, and it shows a code. */
export function PageCode(props: {
  service: LoginWith;
  label: string;
  busy: boolean;
  error: string;
  onCode: (code: string) => void;
  onClose: () => void;
}) {
  const [code, setCode] = useState("");
  return (
    <View style={{ gap: 12 }}>
      <Field
        label={`The code on the page of ${serviceName(props.service)}`}
        autoFocus
        inputMode="numeric"
        value={code}
        onChangeText={setCode}
      />
      <Row>
        <Button
          kind="solid"
          label={props.label}
          disabled={props.busy || code.replaceAll(" ", "").length < 8}
          onPress={() => props.onCode(code)}
        />
        <Button kind="quiet" label="Cancel" onPress={props.onClose} />
      </Row>
      <ErrorText text={props.error} />
    </View>
  );
}

/** Creates a user for an account of a service that no user has. */
function NewUserName(props: {
  service: LoginWith;
  name: string;
  busy: boolean;
  error: string;
  onName: (name: string) => void;
  onClose: () => void;
}) {
  const [name, setName] = useState(props.name);
  const service = serviceName(props.service);
  return (
    <View style={{ gap: 12 }}>
      <T>
        {`No user has this ${service} account. If you have an account here already, log in with your password, then connect ${service} in the settings.`}
      </T>
      <Field
        label="Name"
        autoFocus
        autoCapitalize="words"
        autoComplete="name"
        value={name}
        onChangeText={setName}
      />
      <ErrorText text={props.error} />
      <Row>
        <Button
          kind="solid"
          label="Create account"
          disabled={props.busy || !name.trim()}
          onPress={() => props.onName(name)}
        />
        <Button kind="quiet" label="Cancel" onPress={props.onClose} />
      </Row>
    </View>
  );
}

/** Tells if the user can correct the answer of a step. All other errors end the login. */
function canCorrect(step: EntryStep | undefined, e: unknown): boolean {
  if (step === undefined) return false;
  const { code } = ConnectError.from(e);
  const isNameInUse = step === EntryStep.NAME && code === Code.AlreadyExists;
  return isUnreachable(e) || code === Code.InvalidArgument || isNameInUse;
}

/** A login that is in progress on the page of a service. */
type Trip = { service: LoginWith; url: string; step?: FinishLoginResponse };

/**
 * The buttons of the services, and what follows them. A visitor logs in. A user
 * connects an account with the password, or confirms the connected one.
 */
export function ContinueWith(props: {
  services: LoginWith[];
  password?: string;
  disabled?: boolean;
  /** Tells if the login is in progress, to hide the other ways. The function must stay the same. */
  onProgress?: (on: boolean) => void;
  onDone: (user: User, service: LoginWith) => void;
}) {
  const [trip, setTrip] = useState<Trip>();
  const { run, error, busy } = useAction();
  const life = useRef(new AbortController());
  const { onProgress } = props;
  // The parent shows the other ways again, also when these buttons leave in the middle of a login.
  useEffect(
    () => () => {
      life.current.abort();
      onProgress?.(false);
    },
    [onProgress],
  );
  const show = (next?: Trip) => {
    setTrip(next);
    onProgress?.(next !== undefined);
  };
  const finish = async (now: Trip, ask: (signal: AbortSignal) => Promise<FinishLoginResponse>) => {
    const { signal } = life.current;
    try {
      const step = await ask(signal);
      if (step.user) props.onDone(step.user, now.service);
      else show({ ...now, step });
    } catch (e) {
      if (signal.aborted) return;
      if (!canCorrect(now.step?.next, e)) show();
      throw e;
    }
  };
  const start = (service: LoginWith) =>
    void run(async () => {
      life.current = new AbortController();
      const { signal } = life.current;
      const { url } = await users.startLogin({ with: service, password: props.password }, { signal });
      show({ service, url });
      // Some browsers open no page after a wait. The user then has the button.
      void Linking.openURL(url).catch(() => undefined);
      await finish({ service, url }, (signal) =>
        untilBack(
          signal,
          () => users.finishLogin({}, { signal }),
          (x) => x.next === EntryStep.BROWSER,
        ),
      );
    });
  if (!trip)
    return (
      <View style={{ gap: 12 }}>
        <Row>
          {props.services.map((service) => (
            <View key={service} style={equalButton}>
              <Button
                wide
                small
                kind="light"
                height={46}
                label={`Continue with ${serviceName(service)}`}
                disabled={busy || props.disabled}
                onPress={() => start(service)}
              />
            </View>
          ))}
        </Row>
        <ErrorText text={error} />
      </View>
    );
  const cancel = () => {
    life.current.abort();
    show();
  };
  const answer = (value: { code?: string; name?: string }) =>
    void run(() => finish(trip, (signal) => users.finishLogin(value, { signal })));
  const form = { service: trip.service, busy, error, onClose: cancel };
  if (trip.step?.next === EntryStep.CODE)
    return <PageCode {...form} label="Continue" onCode={(code) => answer({ code })} />;
  if (trip.step?.next === EntryStep.NAME)
    return <NewUserName {...form} name={trip.step.name} onName={(name) => answer({ name })} />;
  return <PageWait service={trip.service} url={trip.url} onClose={cancel} />;
}

/** The buttons are equal, and a large text puts them one below the other. */
const equalButton = { flexGrow: 1, flexBasis: 0, minWidth: "max-content" } as unknown as ViewStyle;
