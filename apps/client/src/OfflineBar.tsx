import { View } from "react-native";
import { useOffline } from "./api";
import { Button, T } from "./kit";
import { shell } from "./shell";
import { useTheme } from "./theme";

/** Tells one time that there is no connection, in place of an error on each page. */
export function OfflineBar() {
  const t = useTheme();
  const offline = useOffline();
  const change = shell()?.changeServer;
  if (!offline) return null;
  return (
    <View
      role="status"
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 12,
        minHeight: 40,
        paddingHorizontal: 20,
        paddingVertical: 6,
        backgroundColor: t.panel,
        borderBottomWidth: 1,
        borderColor: t.line,
      }}
    >
      <T size={14} muted style={{ flex: 1 }}>
        No connection to Tutti. You can read and write, and send later.
      </T>
      {change && <Button kind="quiet" label="Change the address" onPress={() => shell()?.changeServer?.()} />}
    </View>
  );
}
