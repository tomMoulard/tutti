import { type ReactNode, useEffect, useState } from "react";
import { ScrollView, View } from "react-native";
import { leave, onNotification, setUnlockToken, useAction, users } from "./api";
import { hasLeft } from "./device";
import type { GetSettingsResponse } from "./gen/tutti/v1/tutti_pb";
import type { ListDevicesResponse } from "./gen/tutti/v1/users_pb";
import { UnlockForm } from "./Hidden";
import { Lock } from "./icons";
import { keptName, lastUser } from "./kept";
import { Button, ErrorText, Sheet, SheetButtons, T } from "./kit";
import { connectedTo, serviceName } from "./LoginWith";
import { LiveBar, LiveShares } from "./live";
import { Page } from "./look";
import { startNotifications } from "./notify";
import { keepPress } from "./presses";
import { shell, useShell } from "./shell";
import { useTheme } from "./theme";

const name = "last-touch";
/** Set while the user wants the lock, so a new load of the page stays locked. */
const flag = "locked";
const isWanted = () => typeof localStorage !== "undefined" && localStorage.getItem(keptName(flag)) !== null;

/** Locks this browser now, with all its windows. */
export function lockApp() {
  localStorage.setItem(keptName(flag), "1");
  setUnlockToken("");
  dispatchEvent(new Event(flag)); // The browser tells only the other windows.
}

/** The user gave a passphrase, a password, or a key. */
export function opened() {
  if (typeof localStorage !== "undefined") {
    localStorage.removeItem(keptName(flag));
    localStorage.removeItem(keptName(away));
  }
  touched();
}

/** Keeps the time of the last touch. All the windows of a browser share it. */
function touched() {
  if (typeof localStorage !== "undefined") localStorage.setItem(keptName(name), String(Date.now()));
}

const away = "left-at";
const minute = 60_000;

/** Keeps the time when the user left the last window. All the windows of a browser share it. */
function noteAway() {
  if (!hasLeft()) localStorage.removeItem(keptName(away));
  else if (awayFor() === 0) localStorage.setItem(keptName(away), String(Date.now()));
}
const awayFor = () => {
  const left = typeof localStorage === "undefined" ? null : localStorage.getItem(keptName(away));
  return left ? Date.now() - Number(left) : 0;
};

/** The value of the option for a lock as soon as the user leaves. */
export const atOnce = -1;
const quietFor = () =>
  typeof localStorage === "undefined" ? 0 : Date.now() - Number(localStorage.getItem(keptName(name)) ?? 0);

/**
 * Locks the screen after a time without a touch or a key, or when the user wants
 * it. The chats leave the page, so nobody can read them there. The session
 * stays, so this protects a device that is open on a table, and not a stolen
 * session.
 */
export function AppLock(props: { settings: GetSettingsResponse; children: (target: string) => ReactNode }) {
  const { settings: options, hasPassphrase } = props.settings;
  const minutes = hasPassphrase ? (options?.lockMinutes ?? 0) : 0;
  const locksOnLeave = hasPassphrase && (options?.lockOnLeave ?? false);
  const isLate = () => minutes > 0 && quietFor() > minutes * minute;
  const isAway = () => (locksOnLeave && awayFor() > minute) || (minutes === atOnce && hasLeft());
  const [locked, setLocked] = useState(() => isWanted() || isLate() || isAway());
  // A notification that the user touched while the screen was locked.
  const [target, setTarget] = useState("");
  // Another window can lock, and it can open the lock for all of them.
  useEffect(() => {
    if (typeof window === "undefined") return;
    const look = (e: Event) => {
      if (e instanceof StorageEvent && e.key !== keptName(flag)) return;
      if (isWanted()) setUnlockToken("");
      setTarget("");
      setLocked(isWanted());
    };
    addEventListener(flag, look);
    addEventListener("storage", look);
    return () => {
      removeEventListener(flag, look);
      removeEventListener("storage", look);
    };
  }, []);
  useEffect(() => {
    if (locked || typeof document === "undefined") return;
    const look = () => {
      // All the windows lock, and the lock stays when the user closes this one.
      if (isAway()) lockApp();
      noteAway();
      if (!isLate()) return;
      setUnlockToken("");
      setTarget("");
      setLocked(true);
    };
    // The options of this device can be old, and the hub then turns the lock on.
    // Thus each touch counts, also without a lock.
    look();
    const timer = setInterval(look, 5000);
    const onTouch = () => {
      // The timer of a page in the background can be late.
      look();
      touched();
    };
    document.addEventListener("pointerdown", onTouch, true);
    document.addEventListener("keydown", onTouch, true);
    document.addEventListener("visibilitychange", look);
    return () => {
      clearInterval(timer);
      document.removeEventListener("pointerdown", onTouch, true);
      document.removeEventListener("keydown", onTouch, true);
      document.removeEventListener("visibilitychange", look);
    };
  }, [minutes, locksOnLeave, locked]);
  // Without a passphrase, nobody can open the lock.
  if (locked && hasPassphrase && (minutes !== 0 || locksOnLeave || isWanted()))
    return (
      <Page plain>
        <LockScreen
          settings={props.settings}
          onTarget={setTarget}
          onDone={() => {
            opened();
            setLocked(false);
          }}
        />
      </Page>
    );
  return <Page>{props.children(target)}</Page>;
}

function LockScreen(props: {
  settings: GetSettingsResponse;
  onTarget: (target: string) => void;
  onDone: () => void;
}) {
  const t = useTheme();
  const options = props.settings.settings;
  // A button of a notification waits until the screen is open.
  const onTarget = (target: string) => {
    if (!keepPress(target)) props.onTarget(target);
  };
  useShell(() => false, onTarget);
  // The messages still arrive, and they tell the user.
  useEffect(() => {
    const stop = startNotifications(() => options?.notifications, onTarget);
    return () => {
      stop();
      onNotification(() => undefined);
    };
  }, []);
  return (
    <View style={{ flex: 1 }}>
      <LiveShares>
        <LiveBar />
      </LiveShares>
      <ScrollView
        style={{ flex: 1 }}
        keyboardShouldPersistTaps="handled"
        contentContainerStyle={{ flexGrow: 1, justifyContent: "center", padding: 20 }}
      >
        <View
          role="region"
          aria-label="Lock"
          style={{ width: "100%", maxWidth: 400, alignSelf: "center", gap: 22 }}
        >
          <View style={{ alignItems: "center", gap: 16 }}>
            <View
              aria-hidden
              style={{
                width: 64,
                height: 64,
                borderRadius: 20,
                alignItems: "center",
                justifyContent: "center",
                backgroundColor: t.ink,
              }}
            >
              <Lock size={28} color={t.onInk} />
            </View>
            <View style={{ alignItems: "center", gap: 6 }}>
              <T bold size={24} heading>
                Tutti is locked
              </T>
              <T muted style={{ textAlign: "center" }}>
                Messages still arrive. Failed messages wait for you.
              </T>
            </View>
          </View>
          <View style={{ gap: 14 }}>
            <UnlockForm focus screen passphraseOnly={options?.lockPassphraseOnly} onDone={props.onDone} />
          </View>
          <LogOut />
        </View>
      </ScrollView>
    </View>
  );
}

/** Who is logged in, and the way out of a screen without the settings. */
function LogOut() {
  const user = lastUser();
  const [leaves, setLeaves] = useState(false);
  return (
    <View style={{ alignItems: "center", gap: 2 }}>
      {user && (
        <T size={14} muted lines={1}>
          {`Logged in as ${user.name}`}
        </T>
      )}
      <Button kind="quiet" label="Log out" onPress={() => setLeaves(true)} />
      {leaves && <LogOutSheet onClose={() => setLeaves(false)} />}
    </View>
  );
}

/** What the user needs to log in again. */
function wayBack(account?: ListDevicesResponse) {
  const services = account ? connectedTo(account).map((x) => `your ${serviceName(x)} account`) : [];
  const own = account?.noPassword ? [] : ["your name and account password"];
  return `You need ${[...own, ...services].join(" or ")} to come back.`;
}

function LogOutSheet(props: { onClose: () => void }) {
  const [account, setAccount] = useState<ListDevicesResponse>();
  const { run, error, busy } = useAction();
  useEffect(() => void users.listDevices({}).then(setAccount, () => undefined), []);
  return (
    <Sheet title="Log out of Tutti?" onClose={props.onClose}>
      <T>{wayBack(account)}</T>
      <T>Your messages stay on your Tutti server.</T>
      <ErrorText text={error} />
      <SheetButtons>
        <Button label="Cancel" onPress={props.onClose} />
        <Button
          kind="solid"
          label="Log out"
          hint="Log out now"
          disabled={busy}
          onPress={() => void run(() => users.logOut({})).then((ok) => (ok ? leave() : undefined))}
        />
      </SheetButtons>
    </Sheet>
  );
}

/** Makes the page not clear while a different app or tab is in front. */
export function useCover(clear: boolean, blockScreenshots: boolean) {
  useEffect(() => {
    shell()?.cover?.(blockScreenshots, !clear);
    if (clear || typeof document === "undefined") return;
    const root = document.documentElement;
    const look = () => {
      root.style.filter = document.visibilityState === "hidden" ? "blur(24px)" : "";
    };
    document.addEventListener("visibilitychange", look);
    return () => {
      document.removeEventListener("visibilitychange", look);
      root.style.filter = "";
    };
  }, [clear, blockScreenshots]);
}
