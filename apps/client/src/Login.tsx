import { create } from "@bufbuild/protobuf";
import { StatusBar } from "expo-status-bar";
import { createContext, type ReactNode, use, useEffect, useState } from "react";
import { ScrollView, useColorScheme, useWindowDimensions, View } from "react-native";
import { opened } from "./AppLock";
import { leave, serverName, useAction, users } from "./api";
import { useHighContrast } from "./device";
import { loadDrafts } from "./drafts";
import { useFont } from "./fonts";
import { SettingsSchema } from "./gen/tutti/v1/tutti_pb";
import type { GetSessionResponse } from "./gen/tutti/v1/users_pb";
import { keepFor, type LastUser, lastUser, setLastUser } from "./kept";
import { Button, ErrorText, Field, T } from "./kit";
import { ContinueWith, servicesOf } from "./LoginWith";
import { Page } from "./look";
import { loadOutbox } from "./outbox";
import { isStrong, PasswordRule } from "./password";
import { ServerChoice } from "./ServerChoice";
import { installWebStyles, makeTheme, ThemeContext, textFont, useTheme } from "./theme";
import { startUpdates } from "./update";

const UserContext = createContext<LastUser | undefined>(undefined);
/** The user of this session. */
export const useUser = () => use(UserContext);

/** Prepares what this device keeps for a user. */
function enter(user: LastUser): LastUser {
  keepFor(user);
  setLastUser(user);
  loadDrafts();
  loadOutbox();
  return user;
}

/**
 * Shows its children to a user who is logged in, and the login to a visitor.
 * The last user of this device enters before the hub answers. If the session
 * ended, the data of that user leaves the device.
 */
export function Gate(props: { children: ReactNode }) {
  const [session, setSession] = useState<GetSessionResponse>();
  const [failed, setFailed] = useState(false);
  const [user, setUser] = useState(() => {
    const last = lastUser();
    return last && enter(last);
  });
  useEffect(() => {
    startUpdates();
    let timer: ReturnType<typeof setTimeout>;
    const load = () =>
      users.getSession({}).then(
        (s) => {
          const last = lastUser();
          if (last && !s.user) return leave();
          // The same user has the drafts already.
          if (s.user && last?.id !== s.user.id) setUser(enter(s.user));
          setSession(s);
        },
        () => {
          setFailed(true);
          timer = setTimeout(load, 1000);
        },
      );
    void load();
    return () => clearTimeout(timer);
  }, []);
  if (user)
    return (
      <UserContext key={user.id} value={user}>
        {props.children}
      </UserContext>
    );
  return (
    <Plain>
      {session ? (
        <LoginPage
          session={session}
          onDone={(u) => {
            const next = enter(u);
            opened(); // The password also opens a locked screen.
            setUser(next);
          }}
        />
      ) : (
        failed && (
          <FormPage title="Tutti cannot reach the hub" text="It tries again every second.">
            <ServerChoice>{null}</ServerChoice>
          </FormPage>
        )
      )}
    </Plain>
  );
}

const noSettings = create(SettingsSchema);

/** The look of the device, because a visitor has no settings. */
function Plain(props: { children: ReactNode }) {
  const dark = useColorScheme() === "dark";
  const theme = makeTheme(noSettings, { dark, high: useHighContrast() });
  const ready = useFont(textFont);
  useEffect(() => installWebStyles(theme));
  return (
    <ThemeContext value={theme}>
      <StatusBar style={dark ? "light" : "dark"} />
      <Page plain>{ready && props.children}</Page>
    </ThemeContext>
  );
}

export function Welcome(props: { title: string; text: string }) {
  return (
    <View style={{ flex: 1, alignItems: "center", justifyContent: "center", gap: 6, padding: 24 }}>
      <T bold size={20}>
        {props.title}
      </T>
      <T muted style={{ textAlign: "center" }}>
        {props.text}
      </T>
    </View>
  );
}

/** A line between two ways to log in. */
function Or() {
  const t = useTheme();
  const line = <View style={{ flex: 1, height: 1, backgroundColor: t.line }} />;
  return (
    <View style={{ flexDirection: "row", alignItems: "center", gap: 12 }}>
      {line}
      <T size={14} muted>
        or
      </T>
      {line}
    </View>
  );
}

/** A page with the name of Tutti and one form. */
function FormPage(props: { title: string; text: string; children: ReactNode }) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  return (
    <ScrollView
      style={{ flex: 1 }}
      keyboardShouldPersistTaps="handled"
      contentContainerStyle={{
        flexGrow: 1,
        justifyContent: "center",
        padding: 20,
        ...(phone && { paddingTop: 48, paddingBottom: 34 }),
      }}
    >
      <View style={{ width: "100%", maxWidth: 400, alignSelf: "center", gap: 22 }}>
        <View style={{ gap: 18, alignItems: "center" }}>
          <T bold size={28} style={{ letterSpacing: 28 * t.scale * -0.03 }}>
            Tutti
          </T>
          <View style={{ gap: 8, alignItems: "center" }}>
            <T bold size={22} heading>
              {props.title}
            </T>
            <T muted style={{ textAlign: "center" }}>
              {props.text}
            </T>
          </View>
        </View>
        {props.children}
      </View>
    </ScrollView>
  );
}

/** What the page tells below its title. */
function loginText(isNew: boolean, first: boolean, phone: boolean) {
  if (isNew && first)
    return "This is the first account. It gets all the chats and networks that are in this Tutti now, and it can add other people.";
  if (isNew) return "One Tutti server can have several people. Each one sees only their own chats.";
  return phone ? "With your Tutti account." : `On ${serverName()}`;
}

function LoginPage(props: { session: GetSessionResponse; onDone: (user: LastUser) => void }) {
  const [{ needsSetUp: first, signUpClosed, ...hub }, setSession] = useState(props.session);
  // Without an account, nobody can log in yet.
  const [isNew, setNew] = useState(first);
  const phone = useWindowDimensions().width < 600;
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [again, setAgain] = useState("");
  /** The user is on the page of Google or Apple. */
  const [away, setAway] = useState(false);
  const { run, error, busy, clear } = useAction();
  const services = servicesOf(hub);
  const different = isNew && again !== "" && password !== again;
  const ready = !busy && name.trim() && password && (!isNew || (isStrong(password) && password === again));
  const enter = () => {
    if (!ready) return;
    void run(async () => {
      const act = !isNew ? users.logIn : first ? users.setUp : users.signUp;
      const { user } = await act({ name, password }).catch(async (e) => {
        // A different device can create the first account while this page is open.
        if (first) await users.getSession({}).then(setSession, () => undefined);
        throw e;
      });
      if (user) props.onDone(user);
    });
  };
  /** The user corrects the text, so its error goes away. */
  const typeIn = (set: (text: string) => void) => (text: string) => {
    clear();
    set(text);
  };
  const change = () => {
    setNew(!isNew);
    setAgain("");
    clear();
  };
  return (
    <FormPage title={isNew ? "Create your account" : "Log in"} text={loginText(isNew, first, phone)}>
      <ServerChoice isNew={isNew}>
        <View style={{ gap: 14 }}>
          {services.length > 0 && (
            <ContinueWith services={services} onProgress={setAway} onDone={props.onDone} />
          )}
          {services.length > 0 && !away && <Or />}
          {!away && (
            <>
              <Field
                label="Name"
                autoFocus
                autoCapitalize={isNew ? "words" : "none"}
                autoCorrect={false}
                autoComplete="username"
                value={name}
                onChangeText={typeIn(setName)}
                onSubmitEditing={enter}
                blurOnSubmit={false}
              />
              <Field
                label="Password"
                secureTextEntry
                autoComplete={isNew ? "new-password" : "current-password"}
                value={password}
                onChangeText={typeIn(setPassword)}
                onSubmitEditing={enter}
                blurOnSubmit={false}
              />
              {isNew && (
                <Field
                  label="Password again"
                  secureTextEntry
                  autoComplete="new-password"
                  value={again}
                  onChangeText={typeIn(setAgain)}
                  onSubmitEditing={enter}
                  blurOnSubmit={false}
                />
              )}
              <ErrorText marked text={different ? "The two passwords are not the same." : error} />
              {isNew && (
                <PasswordRule
                  password={password}
                  then="Your Tutti server stores your messages, so write the password down."
                />
              )}
              <Button
                wide
                kind="solid"
                strong
                label={isNew ? "Create account" : "Log in"}
                disabled={!ready}
                onPress={enter}
              />
            </>
          )}
          {!first && !away && (
            <View
              style={{
                flexDirection: "row",
                flexWrap: "wrap",
                alignItems: "center",
                justifyContent: "center",
                gap: 4,
                marginTop: 8,
              }}
            >
              <T size={14} muted>
                {isNew
                  ? "You have an account?"
                  : signUpClosed
                    ? "New on this server? Ask the person who manages it for an account."
                    : "New on this server?"}
              </T>
              {(isNew || !signUpClosed) && (
                <Button
                  kind="quiet"
                  small
                  space="link"
                  label={isNew ? "Log in" : "Create an account"}
                  onPress={change}
                />
              )}
            </View>
          )}
        </View>
      </ServerChoice>
    </FormPage>
  );
}
