import type { ReactNode } from "react";
import { useWindowDimensions, View } from "react-native";
import { useLive } from "./api";
import { Cover, type Pending, PendingFiles } from "./files";
import { type Attachment, ChangeKind } from "./gen/tutti/v1/tutti_pb";
import { PictureLine, Send } from "./icons";
import {
  AssistantMark,
  Beside,
  BubbleText,
  ErrorText,
  IconButton,
  MenuRow,
  MenuTitle,
  Popover,
  SendBox,
  SendField,
  T,
  Tap,
  useAnchor,
} from "./kit";
import { useModels } from "./Models";
import { usePrefs } from "./prefs";
import { mix, sizes, useTheme } from "./theme";
import type { Line } from "./workflow";

// What the conversation with the assistant and the one about a new workflow share.

export const useTalk = () =>
  // A change of a chat can be the end of a message that the assistant sends.
  useLive("assistant", [ChangeKind.ASSISTANT, ChangeKind.CHAT], (hub) => hub.listAssistantMessages({}));

/** The place to write to the assistant. It is where the bar of a chat is, with the same outline. */
export function AssistantBar(props: {
  text: string;
  onText: (text: string) => void;
  placeholder: string;
  busy: boolean;
  error: string;
  /** The picture that the next question is about. Without this, the bar takes no picture. */
  picture?: { file?: Pending; onSelect: () => void; onRemove: () => void; onRetry: () => void };
  /** The model that answers. Its menu changes it for this conversation only. */
  model?: { id: string; onSelect: (id: string) => void };
  /** In the same column, above the place to write. */
  above?: ReactNode;
  /** At the left of the buttons, in place of where the text goes. */
  start?: ReactNode;
  onAsk: (text: string) => void;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const { enterIsSend } = usePrefs();
  const { text, busy, picture } = props;
  const line = Math.round(sizes.text.normal * t.scale * 1.45);
  const ready = !busy && Boolean(text.trim() || picture?.file);
  const ask = () => {
    if (ready) props.onAsk(text);
  };
  return (
    <View
      style={{
        paddingHorizontal: phone ? 12 : 28,
        paddingTop: 4,
        paddingBottom: phone ? (props.start ? 24 : 28) : 20,
        gap: props.start ? 8 : 6,
      }}
    >
      <ErrorText text={props.error} />
      {props.above}
      <SendBox>
        {picture?.file && (
          <PendingFiles list={[picture.file]} onRemove={picture.onRemove} onRetry={picture.onRetry} />
        )}
        <SendField
          label="Ask the assistant"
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
          // It has two lines, also before the first letter.
          style={{ minHeight: (phone && !props.start ? 1 : 2) * line + 14, lineHeight: line }}
        />
        <View
          style={{
            flexDirection: "row",
            alignItems: "center",
            gap: 4,
            padding: 6,
            paddingTop: 4,
            paddingLeft: 6,
          }}
        >
          {props.start && <View style={{ flex: 1, alignItems: "flex-start" }}>{props.start}</View>}
          {props.model && <ModelMenu {...props.model} />}
          {picture && (
            <IconButton label="Add a picture" icon={PictureLine} disabled={busy} onPress={picture.onSelect} />
          )}
          <IconButton
            solid
            waits
            round
            label="Send to the assistant"
            icon={Send}
            disabled={!ready}
            onPress={ask}
          />
        </View>
      </SendBox>
    </View>
  );
}

/** Where the text goes, and who sees it. */
const ToAssistant = () => (
  <>
    <AssistantMark next />
    <View style={{ flex: 1, minWidth: 0 }}>
      <T size={14} weight="medium">
        Ask the assistant
      </T>
      <T size={13} muted lines={1}>
        Only Tutti and your LLM see it
      </T>
    </View>
  </>
);

/** The same as a button. Its menu selects the model that answers this conversation. */
function ModelMenu(props: { id: string; onSelect: (id: string) => void }) {
  const { models, inUse } = useModels();
  const { ref, anchor, open, close } = useAnchor();
  const selected = props.id || inUse?.id;
  return (
    <View style={{ flex: 1, minWidth: 0 }}>
      <Tap
        ref={ref}
        label="Ask the assistant. Change the model"
        aria-haspopup="menu"
        corner="control"
        onPress={open}
        style={{
          minHeight: sizes.touch,
          flexDirection: "row",
          alignItems: "center",
          gap: 10,
          paddingHorizontal: 8,
          paddingVertical: 2,
        }}
      >
        <ToAssistant />
      </Tap>
      {anchor && (
        <Popover anchor={anchor} label="Model" width={260} onClose={close}>
          <MenuTitle
            text={models.length > 0 ? "The model for this conversation" : "Settings, Assistant adds a model"}
          />
          {models.map((m) => (
            <MenuRow
              key={m.id}
              label={m.name}
              selected={m.id === selected}
              onPress={() => {
                close();
                props.onSelect(m.id);
              }}
            />
          ))}
        </Popover>
      )}
    </View>
  );
}

export function Said(props: {
  body: string;
  fromMe: boolean;
  at?: string;
  by?: string;
  picture?: Attachment;
}) {
  const { body, fromMe, at = "", picture } = props;
  if (!body && !picture) return null;
  return (
    <View role="article" aria-label={`${fromMe ? "You" : "Assistant"}: ${body || "Picture"}`}>
      <Beside
        right={fromMe}
        done={fromMe}
        icon={<AssistantMark />}
        below={props.by ? `${at}, by the workflow ${props.by}` : at}
      >
        {picture && (
          <View style={{ width: 220, height: 160, borderRadius: 16, overflow: "hidden" }}>
            <Cover file={picture} />
          </View>
        )}
        {body !== "" && <BubbleText kind={fromMe ? "mine" : "theirs"}>{body}</BubbleText>}
      </Beside>
    </View>
  );
}

/** The steps of a workflow that the assistant wrote. */
export function Lines(props: { of: Line[] }) {
  const t = useTheme();
  // On the gray circle of a light page, the number is darker than the other second texts.
  const number = t.dark ? t.muted : mix(t.muted, t.ink, 0.14);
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
        <T size={13} weight="medium" color={number}>
          {String(i + 1)}
        </T>
      </View>
      <View style={{ flex: 1, minWidth: 0, paddingTop: 1 }}>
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
