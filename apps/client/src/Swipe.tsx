import { type ReactNode, useRef } from "react";
import { Animated, type GestureResponderEvent, PanResponder, View, type ViewStyle } from "react-native";
import { isDragging } from "./drag";
import type { Icon } from "./icons";
import { useTheme } from "./theme";
import { T } from "./ui";

export type SwipeSide = { label: string; icon: Icon; run: () => void };

const start = 10;
const enough = 50;
let lastSwipe = 0;
// The browser scrolls up and down only. Without this, it takes the swipe.
const vertical = { touchAction: "pan-y" } as ViewStyle;

/** A mouse button that goes up after a swipe is also a click. Ignore it. */
export const justSwiped = () => Date.now() - lastSwipe < 150;

/** Moves with the finger, and runs the action of the side after 60 points. */
export function Swipe(props: {
  children: ReactNode;
  right?: SwipeSide;
  left?: SwipeSide;
  /** True to leave the mouse alone, because it selects text here. */
  touchOnly?: boolean;
  style?: ViewStyle;
}) {
  const t = useTheme();
  const x = useRef(new Animated.Value(0)).current;
  const latest = useRef(props);
  latest.current = props;
  const pan = useRef(
    PanResponder.create({
      onMoveShouldSetPanResponderCapture: (e: GestureResponderEvent, g) => {
        const { type } = e.nativeEvent as typeof e.nativeEvent & { type?: string };
        const { right, left, touchOnly } = latest.current;
        if (isDragging()) return false;
        if (touchOnly && type?.startsWith("mouse")) return false;
        if (Math.abs(g.dx) < start || Math.abs(g.dx) < 2 * Math.abs(g.dy)) return false;
        return Boolean(g.dx > 0 ? right : left);
      },
      onPanResponderTerminationRequest: () => false,
      onPanResponderMove: (_, g) => {
        const { right, left } = latest.current;
        x.setValue(Math.max(left ? -96 : 0, Math.min(right ? 96 : 0, g.dx)));
      },
      onPanResponderEnd: (_, g) => {
        lastSwipe = Date.now();
        Animated.timing(x, { toValue: 0, duration: 140, useNativeDriver: false }).start();
        if (g.dx > enough) latest.current.right?.run();
        if (g.dx < -enough) latest.current.left?.run();
      },
      onPanResponderTerminate: () => x.setValue(0),
    }),
  ).current;
  const hint = (side: SwipeSide | undefined, right: boolean) =>
    side && (
      <Animated.View
        aria-hidden
        style={{
          position: "absolute",
          top: 0,
          bottom: 0,
          width: 84,
          alignItems: "center",
          justifyContent: "center",
          gap: 2,
          [right ? "left" : "right"]: 0,
          opacity: x.interpolate({
            inputRange: right ? [8, enough] : [-enough, -8],
            outputRange: right ? [0, 1] : [1, 0],
            extrapolate: "clamp",
          }),
        }}
      >
        <side.icon color={t.ink} />
        <T size={12} weight="medium" lines={1}>
          {side.label}
        </T>
      </Animated.View>
    );
  return (
    <View style={[props.style, vertical]} {...pan.panHandlers}>
      {hint(props.right, true)}
      {hint(props.left, false)}
      <Animated.View style={{ transform: [{ translateX: x }] }}>{props.children}</Animated.View>
    </View>
  );
}
