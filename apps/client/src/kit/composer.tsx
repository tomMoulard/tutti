import { type ComponentProps, type ComponentRef, type ReactNode, type Ref, useContext } from "react";
import { View } from "react-native";
import { useTheme } from "../theme";
import { Input } from "./fields";
import { ShownState } from "./press";
import { T } from "./text";

/** The place where the user writes a message: the text, and the buttons that send it. */
export function SendBox(props: {
  ref?: Ref<ComponentRef<typeof View>>;
  /** The cursor is in the text. */
  focus: boolean;
  /** Keeps its content while something else is in its place. */
  hidden?: boolean;
  children: ReactNode;
}) {
  const t = useTheme();
  const focus = useContext(ShownState) === "focus" || props.focus;
  return (
    <View
      ref={props.ref}
      style={{
        display: props.hidden ? "none" : "flex",
        borderRadius: 20,
        borderWidth: 1,
        borderColor: focus ? t.ink : t.edge,
        // The second pixel is a shadow, so that nothing moves.
        boxShadow: focus ? `inset 0 0 0 1px ${t.ink}` : undefined,
        backgroundColor: t.surface,
      }}
    >
      {props.children}
    </View>
  );
}

/** Where a message goes, for a line that the user presses: its mark, a title, and a note. */
export function Destination(props: {
  mark: ReactNode;
  title: string;
  /** An address and its note must be complete, also on two lines. */
  whole?: boolean;
  note?: string;
  danger?: boolean;
}) {
  return (
    <>
      {props.mark}
      <View style={{ flex: 1, minWidth: 0 }}>
        <T bold lines={props.whole ? 2 : 1}>
          {props.title}
        </T>
        {props.note ? (
          <T size={13} muted={!props.danger} danger={props.danger} lines={props.whole ? 2 : 1}>
            {props.note}
          </T>
        ) : null}
      </View>
    </>
  );
}

/** The text in a `SendBox`. It grows with its lines. */
export function SendField({ style, ...rest }: ComponentProps<typeof Input>) {
  const t = useTheme();
  return (
    <Input
      multiline
      placeholderTextColor={t.hint}
      style={[{ paddingTop: 12, paddingHorizontal: 16, paddingBottom: 2, maxHeight: 180 }, style]}
      {...rest}
    />
  );
}
