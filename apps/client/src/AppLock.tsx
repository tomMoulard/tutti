import { type ReactNode, useEffect, useState } from "react";
import { ScrollView, View } from "react-native";
import { leave, onNotification, setUnlockToken, useAction, users } from "./api";
import type { GetSettingsResponse } from "./gen/tutti/v1/tutti_pb";
import { UnlockForm } from "./Hidden";
import { Lock } from "./icons";
import { keptName } from "./kept";
import { startNotifications } from "./notify";
import { keepPress } from "./presses";
import { shell, useShell } from "./shell";
import { useTheme } from "./theme";
import { Button, ErrorText, T } from "./ui";

const name = "last-touch";

/** Keeps the time of the last touch. All the windows of a browser share it. */
export function touched() {
  if (typeof localStorage !== "undefined") localStorage.setItem(keptName(name), String(Date.now()));
}
const quietFor = () =>
  typeof localStorage === "undefined" ? 0 : Date.now() - Number(localStorage.getItem(keptName(name)) ?? 0);

/**
 * Locks the screen after a time without a touch or a key. The chats leave the
 * page, so nobody can read them there. The session stays, so this protects a
 * device that is open on a table, and not a stolen session.
 */
export function AppLock(props: { settings: GetSettingsResponse; children: (target: string) => ReactNode }) {
  const { settings: options, hasPassphrase } = props.settings;
  const minutes = hasPassphrase ? (options?.lockMinutes ?? 0) : 0;
  const [locked, setLocked] = useState(() => minutes > 0 && quietFor() > minutes * 60_000);
  // A notification that the user touched while the screen was locked.
  const [target, setTarget] = useState("");
  useEffect(() => {
    if (locked || typeof document === "undefined") return;
    const look = () => {
      if (minutes === 0 || quietFor() <= minutes * 60_000) return;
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
  }, [minutes, locked]);
  if (locked && minutes > 0)
    return (
      <LockScreen
        settings={props.settings}
        onTarget={setTarget}
        onDone={() => {
          touched();
          setLocked(false);
        }}
      />
    );
  return props.children(target);
}

function LockScreen(props: {
  settings: GetSettingsResponse;
  onTarget: (target: string) => void;
  onDone: () => void;
}) {
  const t = useTheme();
  const { run, error, busy } = useAction();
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
    <ScrollView
      style={{ flex: 1 }}
      keyboardShouldPersistTaps="handled"
      contentContainerStyle={{ flexGrow: 1, justifyContent: "center", padding: 20 }}
    >
      <View
        role="region"
        aria-label="Lock"
        style={{ width: "100%", maxWidth: 360, alignSelf: "center", gap: 18 }}
      >
        <View style={{ alignItems: "center", gap: 10 }}>
          <Lock size={32} color={t.ink} />
          <T bold size={24} heading>
            Tutti is locked
          </T>
        </View>
        <UnlockForm focus screen passphraseOnly={options?.lockPassphraseOnly} onDone={props.onDone} />
        <Button
          wide
          kind="quiet"
          label="Log out"
          disabled={busy}
          onPress={() => void run(() => users.logOut({})).then((ok) => (ok ? leave() : undefined))}
        />
        <ErrorText text={error} />
      </View>
    </ScrollView>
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
