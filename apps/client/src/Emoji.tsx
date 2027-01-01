import { type ReactNode, useEffect, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { useActions } from "./actions";
import { Emoji, Search } from "./icons";
import { EmojiButton, Field, IconButton, Popover, Segments, Sheet, T, useAnchor } from "./kit";
import { useKept } from "./prefs";

// A search finds all the others.
const common =
  "😀 😂 😊 😍 😉 😎 🤔 😅 😭 😴 😬 🙄 👍 👎 👏 🙏 💪 👋 🤝 👌 ❤️ 🔥 🎉 ✨ ✅ ❌ ⏰ 📍 🏠 🔑 🚚 📦 ☕ 🍕 🎂 🚆".split(
    " ",
  );

const maxFound = 72;

/** The emoji whose names have all the words. A name that starts with the text is first. */
export function findEmoji(names: Record<string, string[]>, text: string): string[] {
  const words = text
    .toLowerCase()
    .split(/[\s_]+/)
    .filter(Boolean);
  if (words.length === 0) return [];
  const score = (all: string[]) => {
    const name = (all[0] ?? "").replaceAll("_", " ");
    return name === words.join(" ")
      ? 0
      : all.includes(words.join("_"))
        ? 1
        : name.startsWith(words[0] ?? "")
          ? 2
          : 3;
  };
  return Object.entries(names)
    .filter(([, all]) =>
      words.every((w) => all.some((n) => n.split(/[\s_]+/).some((part) => part.startsWith(w)))),
    )
    .map(([emoji, all]) => ({ emoji, score: score(all) }))
    .toSorted((a, b) => a.score - b.score)
    .slice(0, maxFound)
    .map((x) => x.emoji);
}

/** The emoji in a sheet, for a phone. */
export function EmojiPickerSheet(props: {
  onPick: (emoji: string) => void;
  onGif?: () => void;
  onClose: () => void;
}) {
  return (
    <Sheet page title="Emoji" onClose={props.onClose}>
      <Picker columns={7} onPick={props.onPick} onGif={props.onGif} />
    </Sheet>
  );
}

/** Opens a window with a search, the emoji that the user picks often, and the common ones. */
export function EmojiMenu(props: {
  onPick: (emoji: string) => void;
  /** Stays open after a pick, because a message can have many of them. */
  stays?: boolean;
  /** Opens the search of the GIFs. */
  onGif?: () => void;
  label?: string;
  size?: number;
  width?: number;
  /** The box that has the button. The window does not cover it. */
  around?: Parameters<typeof useAnchor>[0];
  /** The action of the keyboard that opens it. */
  action?: string;
  /** A different button. */
  children?: (open: () => void) => ReactNode;
}) {
  const { ref, anchor, open, close } = useAnchor(props.around);
  const phone = useWindowDimensions().width < 600;
  const pick = (emoji: string) => {
    if (!props.stays) close();
    props.onPick(emoji);
  };
  useActions(props.action ? [{ id: props.action, run: open }] : []);
  const gif =
    props.onGif &&
    (() => {
      close();
      props.onGif?.();
    });
  return (
    <>
      <View ref={ref}>
        {props.children?.(open) ?? (
          <IconButton
            label={props.label ?? "Emoji"}
            size={props.size}
            width={props.width}
            icon={Emoji}
            onPress={open}
          />
        )}
      </View>
      {anchor && phone && <EmojiPickerSheet onPick={pick} onGif={gif} onClose={close} />}
      {anchor && !phone && (
        <Popover
          anchor={anchor}
          label="Emoji"
          width={440}
          height={450}
          radius={20}
          gap={props.around ? 8 : undefined}
          end={Boolean(props.around)}
          onClose={close}
        >
          <View style={{ padding: 8 }}>
            <Picker columns={9} onPick={pick} onGif={gif} />
          </View>
        </Popover>
      )}
    </>
  );
}

function Picker(props: { columns: number; onPick: (emoji: string) => void; onGif?: () => void }) {
  const { columns } = props;
  const [text, setText] = useState("");
  const [names, setNames] = useState<Record<string, string[]>>();
  const [counts, setCounts] = useKept<Record<string, number>>("emoji", {});
  useEffect(() => {
    // The names are large, and only a search needs them.
    if (text && !names) void import("emojilib").then((m) => setNames(m.default as Record<string, string[]>));
  }, [text, names]);
  const often = Object.entries(counts)
    .toSorted((a, b) => b[1] - a[1])
    .slice(0, columns)
    .map(([emoji]) => emoji);
  const found = names && findEmoji(names, text);
  const grid = (title: string, list: string[]) => (
    <View role="group" aria-label={title}>
      <T size={13} muted style={{ paddingVertical: 10 }}>
        {title}
      </T>
      <View style={{ flexDirection: "row", flexWrap: "wrap" }}>
        {list.map((e) => (
          <EmojiButton
            key={e}
            look="grid"
            width={`${100 / columns}%`}
            emoji={e}
            label={e}
            onPress={() => {
              setCounts({ ...counts, [e]: (counts[e] ?? 0) + 1 });
              props.onPick(e);
            }}
          />
        ))}
      </View>
    </View>
  );
  return (
    <View>
      {props.onGif && (
        <View role="group" aria-label="Emoji or GIF" style={{ paddingBottom: 16 }}>
          <Segments
            fill
            high
            options={[
              { label: "Emoji", value: "emoji" },
              { label: "GIF", value: "gif" },
            ]}
            value="emoji"
            onChange={(to) => to === "gif" && props.onGif?.()}
          />
        </View>
      )}
      <Field
        label="Search emojis"
        hideLabel
        pale
        low
        icon={Search}
        placeholder="Search emojis"
        value={text}
        onChangeText={setText}
      />
      {text.trim() === "" ? (
        <>
          {often.length > 0 && grid("You use these often", often)}
          {grid("All", common.slice(0, common.length - (common.length % columns)))}
        </>
      ) : found && found.length === 0 ? (
        <T muted style={{ textAlign: "center", padding: 24 }}>
          No emoji has this name.
        </T>
      ) : (
        found && grid("Found", found)
      )}
    </View>
  );
}
