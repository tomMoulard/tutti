import { useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { Send } from "./icons";
import { AssistantMark, Beside, BubbleText, ErrorText, IconButton, SendBox, SendField, T } from "./kit";
import { usePrefs } from "./prefs";
import { sizes, useTheme } from "./theme";
import type { Line } from "./workflow";

// What the conversation with the assistant and the one about a new workflow share.

/** The place to write to the assistant. It is where the bar of a chat is, with the same outline. */
export function AssistantBar(props: {
  text: string;
  onText: (text: string) => void;
  placeholder: string;
  busy: boolean;
  error: string;
  onAsk: (text: string) => void;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const { enterIsSend } = usePrefs();
  const { text, busy } = props;
  const [focus, setFocus] = useState(false);
  const line = Math.round(sizes.text.normal * t.scale * 1.45);
  const ask = () => {
    if (!busy && text.trim()) props.onAsk(text);
  };
  return (
    <View
      style={{
        paddingHorizontal: phone ? 12 : 28,
        paddingTop: 4,
        paddingBottom: phone ? 28 : 20,
        gap: 6,
      }}
    >
      <ErrorText text={props.error} />
      <SendBox focus={focus}>
        <SendField
          label="Ask the assistant"
          onFocus={() => setFocus(true)}
          onBlur={() => setFocus(false)}
          value={text}
          onChangeText={props.onText}
          placeholder={props.placeholder}
          onKeyPress={(e) => {
            const k = e.nativeEvent as unknown as KeyboardEvent;
            if (k.key !== "Enter" || k.isComposing) return;
            if (enterIsSend ? !k.shiftKey : k.metaKey || k.ctrlKey) {
              e.preventDefault();
              ask();
            }
          }}
          // Two lines, also before the first letter.
          style={{ minHeight: 2 * line + 14, lineHeight: line }}
        />
        <View
          style={{
            flexDirection: "row",
            alignItems: "center",
            gap: 10,
            padding: 6,
            paddingTop: 4,
            paddingLeft: 14,
          }}
        >
          <AssistantMark next />
          <View style={{ flex: 1, minWidth: 0 }}>
            <T size={14} weight="medium">
              Ask the assistant
            </T>
            <T size={13} muted lines={1}>
              Only Tutti and your LLM see it
            </T>
          </View>
          <IconButton
            solid
            strong
            round
            label="Send to the assistant"
            icon={Send}
            disabled={busy || !text.trim()}
            onPress={ask}
          />
        </View>
      </SendBox>
    </View>
  );
}

export function Said(props: { body: string; fromMe: boolean; at?: string; by?: string }) {
  const { body, fromMe, at = "" } = props;
  if (!body) return null;
  return (
    <View role="article" aria-label={`${fromMe ? "You" : "Assistant"}: ${body}`}>
      <Beside
        right={fromMe}
        icon={<AssistantMark />}
        below={props.by ? `${at}, by the workflow ${props.by}` : at}
      >
        <BubbleText kind={fromMe ? "mine" : "theirs"}>{body}</BubbleText>
      </Beside>
    </View>
  );
}

/** The steps of a workflow that the assistant wrote. */
export function Lines(props: { of: Line[] }) {
  const t = useTheme();
  return props.of.map((l, i) => (
    // Two steps can have the same title.
    <View key={i} style={{ flexDirection: "row", gap: 12 }}>
      <View
        style={{
          width: 24,
          height: 24,
          borderRadius: 12,
          alignItems: "center",
          justifyContent: "center",
          backgroundColor: t.tile,
        }}
      >
        <T size={13} muted>
          {String(i + 1)}
        </T>
      </View>
      <View style={{ flex: 1, minWidth: 0 }}>
        <T weight="medium">{l.title}</T>
        {l.text !== "" && (
          <T size={14} muted>
            {l.text}
          </T>
        )}
      </View>
    </View>
  ));
}
