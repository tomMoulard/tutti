import * as Clipboard from "expo-clipboard";
import { useEffect, useState } from "react";
import { ScrollView, View } from "react-native";
import { useAction } from "./api";
import { Button, ErrorText, T } from "./kit";
import { useTheme } from "./theme";

/** A text for a different program, with a button that copies it. */
export function CopyBox(props: { name: string; text: string }) {
  const t = useTheme();
  const { run, error } = useAction();
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(false), 2000);
    return () => clearTimeout(timer);
  }, [copied]);
  return (
    <View role="group" aria-label={props.name} style={{ borderRadius: 14, backgroundColor: t.ink }}>
      {/* A command stays on one line, so the user sees where it ends. */}
      <ScrollView
        horizontal
        contentContainerStyle={{ paddingTop: 14, paddingHorizontal: 16, paddingBottom: 60 }}
      >
        <T code size={13} color={t.onInk} style={{ userSelect: "text", lineHeight: 20.8 * t.scale }}>
          {props.text}
        </T>
      </ScrollView>
      <View style={{ position: "absolute", right: 8, bottom: 8 }}>
        <Button
          small
          kind="light"
          label={copied ? "Copied" : "Copy"}
          onPress={() => void run(() => Clipboard.setStringAsync(props.text)).then(setCopied)}
        />
      </View>
      <ErrorText text={error} />
    </View>
  );
}
