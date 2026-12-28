import { Pressable, View } from "react-native";
import { Emoji } from "./icons";
import { useTheme } from "./theme";
import { IconButton, Popover, type Press, T, useAnchor } from "./ui";

const groups = [
  { title: "Faces", emoji: "😀 😄 😂 🤣 😊 😉 😍 😘 😎 🤔 🙂 🙃 😅 😬 😴 😢 😭 😡 🥳 🤯 🤗 🙄 😇 🥲" },
  {
    title: "Hands and hearts",
    emoji: "👍 👎 👌 🙏 👏 💪 👋 🤝 ✌️ 🤞 🤷 👀 ❤️ 🧡 💛 💚 💙 💜 🖤 💔 ✨ 🔥 💯 ⭐",
  },
  { title: "Things", emoji: "🎉 🎂 🎁 🍻 ☕ 🍕 🏠 🚗 ✈️ 🚆 📅 ⏰ 📍 📞 💼 💡 📎 ✅ ❌ ⚠️ ☀️ 🌧️ ⚽ 🎵" },
];

/** The common emoji. The keyboard of the device has all the others. */
export function EmojiMenu(props: { onPick: (emoji: string) => void; label?: string; size?: number }) {
  const t = useTheme();
  const { ref, anchor, open, close } = useAnchor();
  return (
    <>
      <View ref={ref}>
        <IconButton label={props.label ?? "Emoji"} size={props.size} icon={Emoji} onPress={open} />
      </View>
      {anchor && (
        <Popover anchor={anchor} label="Emoji" width={8 * 40 + 14} onClose={close}>
          {groups.map((g) => (
            <View key={g.title}>
              <T size={13} weight="medium" muted style={{ padding: 8 }}>
                {g.title}
              </T>
              <View style={{ flexDirection: "row", flexWrap: "wrap" }}>
                {g.emoji.split(" ").map((e) => (
                  <Pressable
                    key={e}
                    role="button"
                    aria-label={e}
                    onPress={() => {
                      close();
                      props.onPick(e);
                    }}
                    style={({ pressed, hovered }: Press) => ({
                      width: 40,
                      height: 40,
                      borderRadius: 10,
                      alignItems: "center",
                      justifyContent: "center",
                      backgroundColor: pressed ? t.pressed : hovered ? t.soft : "transparent",
                    })}
                  >
                    <T size={20 / t.scale}>{e}</T>
                  </Pressable>
                ))}
              </View>
            </View>
          ))}
        </Popover>
      )}
    </>
  );
}
