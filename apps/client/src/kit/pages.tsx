import type { ReactNode } from "react";
import { ScrollView, useWindowDimensions, View, type ViewStyle } from "react-native";
import { spaces } from "../theme";

/** The body of a screen. The columns go below each other on a phone. */
export function Page(props: {
  children: ReactNode;
  max?: number;
  /** The space between two columns. */
  gap?: number;
}) {
  const phone = useWindowDimensions().width < 600;
  return (
    <ScrollView
      style={{ flex: 1 }}
      contentContainerStyle={{ padding: phone ? spaces.side : spaces.page, paddingBottom: 48 }}
    >
      <View
        style={{
          width: "100%",
          maxWidth: props.max ?? 1120,
          alignSelf: "center",
          flexDirection: "row",
          flexWrap: "wrap",
          alignItems: "flex-start",
          gap: props.gap ?? 26,
        }}
      >
        {props.children}
      </View>
    </ScrollView>
  );
}

export function Column(props: {
  children: ReactNode;
  width?: number;
  /** The part of the free space that it takes. */
  grow?: number;
  /** The space between two sections. */
  gap?: number;
  /** Stays below the header while the other column scrolls. */
  stays?: boolean;
}) {
  return (
    <View
      style={{
        ...(props.stays && ({ position: "sticky", top: spaces.page } as unknown as ViewStyle)),
        flexGrow: props.grow ?? 1,
        flexShrink: 1,
        flexBasis: props.width ?? 320,
        minWidth: 0,
        maxWidth: "100%",
        gap: props.gap ?? 26,
      }}
    >
      {props.children}
    </View>
  );
}
