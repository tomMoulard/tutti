import { type ComponentRef, useEffect, useRef, useState } from "react";
import { ScrollView, TextInput, View } from "react-native";
import { api, useAction } from "./api";
import { getFile, isPdf, isPhoto } from "./files";
import { fontStyle } from "./fonts";
import type { Attachment } from "./gen/tutti/v1/tutti_pb";
import { Bot, Close, Draft, Send } from "./icons";
import { useModels } from "./Models";
import { closePdf, drawPage, drawPhoto, openPdf } from "./pdf";
import { usePrefs } from "./prefs";
import { useTheme } from "./theme";
import { Button, ErrorText, Header, IconButton, T } from "./ui";

/** A question about a file, with its answer. */
export type Turn = {
  question: string;
  answer: string;
  draft: string;
  /** What the model got of each file that is too long for it. */
  incomplete: string[];
};

const isText = (a: Attachment) => /^text\/|^application\/json$/.test(a.mediaType);
export const canAsk = (a: Attachment) => isPhoto(a) || isPdf(a) || isText(a);

// The hub refuses more of them.
const maxPages = 8;
const maxOthers = 3;
/** A model makes a larger picture smaller. */
const side = 1568;

/** The pictures of a file for the model. The hub reads a text file itself. */
async function read(a: Attachment): Promise<{ pages: Uint8Array[]; pageCount?: number }> {
  if (isText(a)) return { pages: [] };
  const bytes = async (b: Blob) => new Uint8Array(await b.arrayBuffer());
  const file = await getFile(a.id);
  if (isPhoto(a)) return { pages: [await bytes(await drawPhoto(file, side))] };
  const pdf = await openPdf(file);
  try {
    const pages: Uint8Array[] = [];
    for (let i = 1; i <= Math.min(pdf.numPages, maxPages); i++) {
      pages.push(await bytes((await drawPage(pdf, i, side, side)).picture));
    }
    return { pages, pageCount: pdf.numPages };
  } finally {
    closePdf(pdf);
  }
}

// The networks give these names to a file that has none. They are also usual
// words of a question.
const usual = /^(attachment|audio|document|file|image|photo|picture|sound|sticker|video|voice)$/;

/**
 * The files that a question names, with or without their endings. A name that
 * two files of the chat have does not tell which one, so it names no file.
 */
function named(question: string, file: Attachment, others: Attachment[]): Attachment[] {
  const full = (f: Attachment) => f.name.toLowerCase();
  const short = (f: Attachment) => full(f).replace(/\.[a-z0-9]{1,5}$/, "");
  const says = (f: Attachment, nameOf: (f: Attachment) => string) => {
    const name = nameOf(f);
    if (name.length < 3 || usual.test(name)) return false;
    if ([file, ...others].some((x) => x.id !== f.id && nameOf(x) === name)) return false;
    const safe = name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    return new RegExp(`(^|[^\\p{L}\\p{N}])${safe}($|[^\\p{L}\\p{N}])`, "iu").test(question);
  };
  return others.filter((f) => says(f, full) || says(f, short));
}

/** The questions about one file. Only the user sees them, and no device keeps them. */
export function AskPanel(props: {
  file: Attachment;
  /** The other files of the chat. A question can name them. */
  others: Attachment[];
  /** The first name of the other person, in a chat with one person. */
  to?: string;
  turns: Turn[];
  onTurn: (turn: Turn) => void;
  /** Puts a question in the message field. */
  onDraft?: (text: string) => void;
  onClose: () => void;
}) {
  const t = useTheme();
  const { file, turns } = props;
  const { known, inUse } = useModels();
  const { enterIsSend } = usePrefs();
  const [text, setText] = useState("");
  const [focus, setFocus] = useState(false);
  const [asked, setAsked] = useState("");
  const { run, error, busy } = useAction();
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  const model = inUse?.name ?? "the assistant";
  // A question about two files stays about both of them.
  const all = [...turns.map((x) => x.question), text].join("\n");
  const also = named(all, file, props.others).filter(canAsk).slice(0, maxOthers);
  const ready = inUse !== undefined && text.trim() !== "" && !busy;
  const ask = async () => {
    if (!ready) return;
    const question = text.trim();
    setAsked(question);
    setText("");
    const ok = await run(async () => {
      const files = [];
      for (const f of [file, ...also]) files.push({ fileId: f.id, ...(await read(f)) });
      const { answer, draft, incomplete } = await api.askAboutFile({
        files,
        question,
        earlier: turns.map((x) => ({ question: x.question, answer: x.answer })),
      });
      props.onTurn({ question, answer, draft, incomplete });
    });
    setAsked("");
    if (!ok) setText((now) => now || question); // The user can try again.
  };
  useEffect(() => {
    const timer = setTimeout(() => scroll.current?.scrollToEnd({ animated: true }), 0);
    return () => clearTimeout(timer);
  }, [turns.length, asked]);
  return (
    <View role="region" aria-label="Ask about this file" style={{ flex: 1, backgroundColor: t.surface }}>
      <Header narrow title="Ask about this file" subtitle="Only you see this.">
        <IconButton label="Close" icon={Close} onPress={props.onClose} />
      </Header>
      <ScrollView
        ref={scroll}
        style={{ flex: 1 }}
        contentContainerStyle={{
          flexGrow: 1,
          justifyContent: "flex-end",
          paddingHorizontal: 16,
          paddingVertical: 20,
        }}
      >
        <View role="log" aria-label="Questions about this file" style={{ gap: 16 }}>
          {turns.map((x, i) => (
            <View key={i} style={{ gap: 16 }}>
              <Mine text={x.question} />
              <Answer text={x.answer}>
                {x.incomplete.length > 0 && (
                  <T size={13} muted>
                    {model} got only {x.incomplete.join(", and ")}.
                  </T>
                )}
                {x.draft !== "" && props.onDraft && (
                  <Button
                    kind="light"
                    icon={Draft}
                    label={props.to ? `Draft a question to ${props.to}` : "Draft a question"}
                    onPress={() => props.onDraft?.(x.draft)}
                  />
                )}
              </Answer>
            </View>
          ))}
          {asked !== "" && (
            <>
              <Mine text={asked} />
              <Answer text="I read the file." />
            </>
          )}
        </View>
      </ScrollView>
      <View style={{ paddingHorizontal: 12, paddingBottom: 14, gap: 8 }}>
        <ErrorText text={error} />
        {known && !inUse && (
          <T size={14} muted>
            To use this, add a model in Settings, Assistant.
          </T>
        )}
        {also.length > 0 && (
          <T size={13} muted>
            {model} also gets {also.map((f) => f.name).join(", ")}.
          </T>
        )}
        <View
          style={{
            borderRadius: 20,
            borderWidth: 1,
            borderColor: focus ? t.ink : t.edge,
            backgroundColor: t.surface,
          }}
        >
          <TextInput
            aria-label={`Question about ${file.name}`}
            multiline
            onFocus={() => setFocus(true)}
            onBlur={() => setFocus(false)}
            value={text}
            onChangeText={setText}
            placeholder={`Ask about ${file.name}`}
            placeholderTextColor={t.muted}
            onKeyPress={(e) => {
              const k = e.nativeEvent as unknown as KeyboardEvent;
              if (k.key !== "Enter" || k.isComposing) return;
              if (enterIsSend ? !k.shiftKey : k.metaKey || k.ctrlKey) {
                e.preventDefault();
                void ask();
              }
            }}
            style={{
              minHeight: 44,
              maxHeight: 160,
              paddingTop: 12,
              paddingHorizontal: 16,
              paddingBottom: 2,
              ...fontStyle(t.font),
              fontSize: 15 * t.scale,
              color: t.ink,
            }}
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
            <Robot next />
            <View style={{ flex: 1, minWidth: 0 }}>
              <T size={14} weight="medium" lines={1}>
                Ask {model}
              </T>
              <T size={13} muted lines={1}>
                Not sent to {props.to ?? "the chat"}
              </T>
            </View>
            <IconButton
              solid
              round
              label={`Ask ${model}`}
              icon={Send}
              disabled={!ready}
              onPress={() => void ask()}
            />
          </View>
        </View>
      </View>
    </View>
  );
}

function Robot(props: { next?: boolean }) {
  const t = useTheme();
  return (
    <View
      style={{
        width: 21,
        height: 21,
        borderRadius: 6,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: props.next ? t.signal : t.tile,
      }}
    >
      <Bot size={16} color={props.next ? t.onSignal : t.ink} />
    </View>
  );
}

function Mine(props: { text: string }) {
  const t = useTheme();
  return (
    <View
      role="article"
      aria-label={`You: ${props.text}`}
      style={{
        alignSelf: "flex-end",
        maxWidth: "88%",
        paddingHorizontal: 14,
        paddingVertical: 10,
        borderRadius: t.radius,
        backgroundColor: t.mine,
      }}
    >
      <T color={t.onMine}>{props.text}</T>
    </View>
  );
}

function Answer(props: { text: string; children?: React.ReactNode }) {
  const t = useTheme();
  return (
    <View
      role="article"
      aria-label={`Assistant: ${props.text}`}
      style={{ flexDirection: "row", gap: 8, maxWidth: "94%" }}
    >
      <View style={{ paddingTop: 11 }}>
        <Robot />
      </View>
      <View style={{ flexShrink: 1, minWidth: 0, gap: 8, alignItems: "flex-start" }}>
        <View
          style={{
            paddingHorizontal: 14,
            paddingVertical: 10,
            borderRadius: t.radius,
            backgroundColor: t.theirs,
          }}
        >
          <T color={t.onTheirs} style={{ userSelect: "text" }}>
            {props.text}
          </T>
        </View>
        {props.children}
      </View>
    </View>
  );
}
