import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useRef, useState } from "react";
import { Linking, View } from "react-native";
import { isUnreachable, useAction, users } from "./api";
import { type FinishGoogleResponse, GoogleStep, type User } from "./gen/tutti/v1/users_pb";
import * as I from "./icons";
import { Button, ErrorText, Field, Row, T } from "./kit";

/**
 * Asks until the browser is back from Google. A phone can stop Tutti while the
 * page of Google is in front, so a lost connection does not end the login.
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

/** The user is on the page of Google. */
export function GoogleWait(props: { url: string; onClose: () => void }) {
  return (
    <View style={{ gap: 12 }}>
      <T>Finish on the page of Google. Tutti continues after it.</T>
      <Row>
        <Button label="Open the page" onPress={() => void Linking.openURL(props.url)} />
        <Button kind="quiet" label="Cancel" onPress={props.onClose} />
      </Row>
    </View>
  );
}

/** A different browser came back from Google, and it shows a code. */
export function GoogleCode(props: {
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
        label="The code on the page of Google"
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

/** Creates a user for a Google account that no user has. */
function GoogleName(props: {
  name: string;
  busy: boolean;
  error: string;
  onName: (name: string) => void;
  onClose: () => void;
}) {
  const [name, setName] = useState(props.name);
  return (
    <View style={{ gap: 12 }}>
      <T>
        No user has this Google account. If you have an account here already, log in with your password, then
        connect Google in the settings.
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
function canCorrect(step: GoogleStep | undefined, e: unknown): boolean {
  if (step === undefined) return false;
  const { code } = ConnectError.from(e);
  const isNameInUse = step === GoogleStep.NAME && code === Code.AlreadyExists;
  return isUnreachable(e) || code === Code.InvalidArgument || isNameInUse;
}

/**
 * The button of Google, and what follows it. A visitor logs in. A user connects
 * a Google account with the password, or confirms the connected one.
 */
export function ContinueWithGoogle(props: {
  password?: string;
  disabled?: boolean;
  /** Tells if the login is in progress, to hide the other ways. */
  onProgress?: (on: boolean) => void;
  onDone: (user: User) => void;
}) {
  const [url, setUrl] = useState("");
  const [step, setStep] = useState<FinishGoogleResponse>();
  const { run, error, busy } = useAction();
  const trip = useRef(new AbortController());
  useEffect(() => () => trip.current.abort(), []);
  const show = (address: string) => {
    setUrl(address);
    setStep(undefined);
    props.onProgress?.(address !== "");
  };
  const finish = async (ask: (signal: AbortSignal) => Promise<FinishGoogleResponse>) => {
    const { signal } = trip.current;
    try {
      const next = await ask(signal);
      if (next.user) props.onDone(next.user);
      else setStep(next);
    } catch (e) {
      if (signal.aborted) return;
      if (!canCorrect(step?.next, e)) show("");
      throw e;
    }
  };
  const start = () =>
    void run(async () => {
      trip.current = new AbortController();
      const page = await users.startGoogle({ password: props.password });
      show(page.url);
      // Some browsers open no page after a wait. The user then has the button.
      void Linking.openURL(page.url).catch(() => undefined);
      await finish((signal) =>
        untilBack(
          signal,
          () => users.finishGoogle({}, { signal }),
          (x) => x.next === GoogleStep.BROWSER,
        ),
      );
    });
  const cancel = () => {
    trip.current.abort();
    show("");
  };
  const answer = (value: { code?: string; name?: string }) =>
    void run(() => finish((signal) => users.finishGoogle(value, { signal })));
  const form = { busy, error, onClose: cancel };
  if (step?.next === GoogleStep.CODE)
    return <GoogleCode {...form} label="Continue" onCode={(code) => answer({ code })} />;
  if (step?.next === GoogleStep.NAME)
    return <GoogleName {...form} name={step.name} onName={(name) => answer({ name })} />;
  if (url) return <GoogleWait url={url} onClose={cancel} />;
  return (
    <View style={{ gap: 12 }}>
      <Button
        wide
        kind="light"
        icon={I.Google}
        label="Continue with Google"
        disabled={busy || props.disabled}
        onPress={start}
      />
      <ErrorText text={error} />
    </View>
  );
}
