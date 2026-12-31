import { type ReactNode, useState } from "react";
import { View } from "react-native";
import { useAction } from "./api";
import { Button, ErrorText, Field, Segments, T } from "./kit";
import { openServer, type Servers, servers } from "./shell";

/** The app permits the same addresses, see Servers.java. A test build can open this page without HTTPS. */
function addressOf(text: string): string {
  try {
    const { origin } = new URL(text.includes("://") ? text.trim() : `https://${text.trim()}`);
    return origin === location.origin || /^https:\/\/[a-z0-9.-]+(:\d+)?$/.test(origin) ? origin : "";
  } catch {
    return ""; // The user did not finish the address.
  }
}

const withoutHttps = (address: string) => address.replace("https://", "");

/**
 * Lets the user of the phone app select the server. The children are the form of
 * the server that this page belongs to. Thus a password goes only to the server
 * that the user sees. A browser has no choice, and shows only the children.
 */
export function ServerChoice(props: { isNew?: boolean; children: ReactNode }) {
  const [known] = useState(servers);
  return known ? <Choice known={known} {...props} /> : props.children;
}

function Choice(props: { known: Servers; isNew?: boolean; children: ReactNode }) {
  const { hosted, own } = props.known;
  const [isOwn, setOwn] = useState(location.origin !== hosted);
  const [text, setText] = useState(withoutHttps(isOwn ? location.origin : own));
  const { run, error, busy } = useAction();
  const wanted = isOwn ? addressOf(text) : hosted;
  const open = () => void (wanted && run(() => openServer(wanted)));
  return (
    <View style={{ gap: 14 }}>
      <View role="group" aria-label="Tutti server">
        <Segments
          fill
          disabled={busy}
          options={[
            { label: "Hosted by Tutti", value: false },
            { label: "My own server", value: true },
          ]}
          value={isOwn}
          onChange={setOwn}
        />
      </View>
      {isOwn ? (
        <Field
          label="Address of your Tutti server"
          placeholder="tutti.home.example"
          autoCapitalize="none"
          autoCorrect={false}
          autoComplete="off"
          inputMode="url"
          editable={!busy}
          value={text}
          onChangeText={setText}
          onSubmitEditing={open}
        />
      ) : (
        <T size={14} muted>
          {`On ${withoutHttps(hosted)}.`}
          {props.isNew &&
            " The people who run Tutti could read your messages. You can move to your own server later."}
        </T>
      )}
      {wanted === location.origin ? (
        props.children
      ) : (
        <>
          <ErrorText marked text={error} />
          {busy && <T muted>Tutti looks for this server.</T>}
          <Button wide kind="solid" label="Continue" disabled={busy || !wanted} onPress={open} />
        </>
      )}
    </View>
  );
}
