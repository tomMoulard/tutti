import * as Clipboard from "expo-clipboard";
import { useState } from "react";
import { ScrollView, View } from "react-native";
import { useAction } from "./api";
import { Button, ErrorText, Row, T } from "./kit";
import { useTheme } from "./theme";

/** A text for a different program, with a button that copies it. */
export function CopyBox(props: { name: string; text: string }) {
  const t = useTheme();
  const { run, error } = useAction();
  const [copied, setCopied] = useState(false);
  return (
    <View
      role="group"
      aria-label={props.name}
      style={{ gap: 8, padding: 8, borderRadius: 12, backgroundColor: t.ink }}
    >
      {/* A command stays on one line, so the user sees where it ends. */}
      <ScrollView horizontal contentContainerStyle={{ padding: 8 }}>
        <T code size={13} color={t.onInk} style={{ userSelect: "text" }}>
          {props.text}
        </T>
      </ScrollView>
      <Row end>
        <Button
          kind="light"
          label={copied ? "Copied" : "Copy"}
          onPress={() => void run(() => Clipboard.setStringAsync(props.text)).then(setCopied)}
        />
      </Row>
      <ErrorText text={error} />
    </View>
  );
}
