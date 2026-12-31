import { type ReactNode, useState } from "react";
import { View } from "react-native";
import { useAction } from "./api";
import { Button, ErrorText, Field, Select, T } from "./kit";
import { openServer, opensOneServer, servers } from "./shell";

const here = location.origin;
const isHttps = (address: string) => /^https:\/\/[a-z0-9.-]+(:\d+)?$/.test(address);
const nameOf = (address: string) => address.replace("https://", "");

/** The phone app refuses an address without HTTPS, see Servers.java. A browser also opens a server at home. */
function addressOf(text: string): string {
  try {
    const { origin, protocol } = new URL(text.includes("://") ? text.trim() : `https://${text.trim()}`);
    const permitted = isHttps(origin) || (!servers() && protocol === "http:");
    return origin === here || permitted ? origin : "";
  } catch {
    return ""; // The user did not finish the address.
  }
}

/**
 * Shows the server below its form, and lets the user select a different one.
 * The form belongs to the server of this page, so it goes away before the user
 * enters another address. Thus a password goes only to the server that the user sees.
 */
export function ServerChoice(props: { isNew?: boolean; children: ReactNode }) {
  const [known] = useState(servers);
  const [entering, setEntering] = useState(false);
  const { run, error, busy } = useAction();
  const open = (address: string) => {
    if (address === here) setEntering(false);
    else void run(() => openServer(address));
  };
  const select = (address: string) => (address ? open(address) : setEntering(true));
  /** Without the ones that this app does not know. */
  const addresses = new Set([known?.hosted || here, here, known?.own || here]);
  return (
    <View style={{ gap: 14 }}>
      {entering ? (
        <OwnServer busy={busy} onOpen={open} onCancel={() => setEntering(false)} />
      ) : (
        !busy && props.children
      )}
      <ErrorText marked text={error} />
      {busy ? (
        <T muted style={{ textAlign: "center" }}>
          Tutti looks for this server.
        </T>
      ) : (
        !entering && (
          <View style={{ alignItems: "center", gap: 4 }}>
            <View style={{ flexDirection: "row", alignItems: "center", maxWidth: "100%" }}>
              <T size={14} muted>
                Server:
              </T>
              <Select
                look="quiet"
                label="Tutti server"
                value={here}
                options={[
                  ...[...addresses].map((a) => ({ label: nameOf(a), value: a })),
                  { label: "Self-hosted server", value: "" },
                ]}
                onChange={select}
              />
            </View>
            {props.isNew && known?.hosted === here && (
              <T size={14} muted style={{ textAlign: "center" }}>
                The people who run Tutti could read your messages. You can move to your own server later.
              </T>
            )}
          </View>
        )
      )}
    </View>
  );
}

function OwnServer(props: { busy: boolean; onOpen: (address: string) => void; onCancel: () => void }) {
  const [text, setText] = useState("");
  const address = addressOf(text);
  const open = () => address && props.onOpen(address);
  return (
    <>
      <Field
        label="Address of your Tutti server"
        placeholder="tutti.home.example"
        autoFocus
        autoCapitalize="none"
        autoCorrect={false}
        autoComplete="off"
        inputMode="url"
        editable={!props.busy}
        value={text}
        onChangeText={setText}
        onSubmitEditing={open}
      />
      {opensOneServer() && (
        <T size={14} muted>
          This app opens one server only, so your own server opens in your browser.
        </T>
      )}
      <Button wide kind="solid" label="Continue" disabled={props.busy || !address} onPress={open} />
      <Button wide kind="quiet" label="Cancel" disabled={props.busy} onPress={props.onCancel} />
    </>
  );
}
