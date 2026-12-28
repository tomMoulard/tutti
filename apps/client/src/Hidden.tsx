import { useState } from "react";
import { api, setUnlockToken, useAction } from "./api";
import { Button, ErrorText, Field, Sheet, T } from "./ui";

/** Hides the chats again. The token must go even if the hub does not answer. */
export function lockNow() {
  const forget = () => setUnlockToken("");
  void api.lock({}).then(forget, forget);
}

/** Asks for the passphrase. */
export function UnlockForm(props: { onDone?: () => void; focus?: boolean }) {
  const [passphrase, setPassphrase] = useState("");
  const { run, error, busy } = useAction();
  const unlock = () =>
    void run(async () => setUnlockToken((await api.unlock({ passphrase })).token)).then((ok) => {
      setPassphrase("");
      if (ok) props.onDone?.();
    });
  return (
    <>
      <Field
        label="Passphrase"
        secureTextEntry
        autoFocus={props.focus}
        value={passphrase}
        onChangeText={setPassphrase}
        onSubmitEditing={() => passphrase && unlock()}
      />
      <ErrorText text={error} />
      <Button wide kind="solid" label="Unlock" disabled={busy || !passphrase} onPress={unlock} />
    </>
  );
}

export function UnlockSheet(props: { minutes: number; onClose: () => void }) {
  return (
    <Sheet title="Show hidden chats" onClose={props.onClose}>
      <T>
        They appear in your chat list, with the other chats. They lock again after {props.minutes} min without
        activity, or when you close Tutti.
      </T>
      <UnlockForm focus onDone={props.onClose} />
    </Sheet>
  );
}
