import { Code, ConnectError } from "@connectrpc/connect";
import { View } from "react-native";
import type { ListDevicesResponse } from "./gen/tutti/v1/users_pb";
import { Field, T } from "./kit";
import { ContinueWith, connectedTo, serviceName, servicesOf } from "./LoginWith";

/**
 * Asks who is at the screen. The value is the password. A user without a
 * password confirms with a connected service. The value is then the name of this
 * service, which the hub does not read.
 */
export function Proof(props: {
  label: string;
  account?: ListDevicesResponse;
  value: string;
  /** It is always on the page, so it does not take the keyboard. */
  onPage?: boolean;
  onChange: (value: string) => void;
}) {
  const { account } = props;
  if (!account?.noPassword)
    return (
      <Field
        label={props.label}
        autoFocus={!props.onPage}
        secureTextEntry
        autoComplete="current-password"
        value={props.value}
        onChangeText={props.onChange}
      />
    );
  if (props.value) return <T>{`${props.value} confirmed that it is you.`}</T>;
  const connected = connectedTo(account);
  const here = servicesOf(account);
  const usable = connected.filter((x) => here.includes(x));
  if (usable.length === 0)
    return (
      <T>
        {`This server cannot ask ${connected.map(serviceName).join(" and ")} who you are. The person who manages it can turn this on again.`}
      </T>
    );
  return <ContinueWith services={usable} onDone={(_, service) => props.onChange(serviceName(service))} />;
}

/**
 * Does an action that needs a proof. The confirmation of a service lasts some
 * minutes only. When the hub wants a new one, the buttons return.
 */
export async function withProof(
  account: ListDevicesResponse | undefined,
  onChange: (value: string) => void,
  action: () => Promise<unknown>,
) {
  try {
    await action();
  } catch (e) {
    if (account?.noPassword && ConnectError.from(e).code === Code.PermissionDenied) onChange("");
    throw e;
  }
}

/**
 * The parts of the rule for a new password. The hub decides with the same rule
 * (`internal/core/password.go`), so this copy only tells the user what is
 * missing before the hub refuses.
 */
const parts: { text: string; has: (password: string) => boolean }[] = [
  { text: "12 characters or more", has: (p) => [...p].length >= 12 },
  { text: "one small letter", has: (p) => /\p{Ll}/u.test(p) },
  { text: "one capital letter", has: (p) => /\p{Lu}/u.test(p) },
  { text: "one digit", has: (p) => /\p{Nd}/u.test(p) },
  { text: "one other character, for example &", has: (p) => /[^\p{L}\p{Nd}]/u.test(p) },
];

/** The parts of the rule that a new password does not have. */
export const missingInPassword = (password: string) =>
  parts.filter((x) => !x.has(password)).map((x) => x.text);

/** Tells if the hub accepts this new password. */
export const isStrong = (password: string) => missingInPassword(password).length === 0;

const passwordRule =
  "12 characters or more, with a small letter, a capital letter, a digit, and one other character.";

/** The rule for a new password, and what the password of the user does not have yet. */
export function PasswordRule(props: { password: string; then?: string }) {
  const missing = missingInPassword(props.password);
  return (
    <View style={{ gap: 4 }}>
      <T size={14} muted>
        {passwordRule}
        {props.then && ` ${props.then}`}
      </T>
      {props.password !== "" && missing.length > 0 && (
        <View aria-live="polite">
          <T size={14}>{`Missing: ${missing.join(", ")}.`}</T>
        </View>
      )}
    </View>
  );
}
