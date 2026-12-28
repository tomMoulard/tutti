import type { ReactElement, ReactNode } from "react";
import Svg, { Circle, Path, Rect } from "react-native-svg";

export type Icon = (props: { size?: number; color: string; strokeWidth?: number }) => ReactElement;

/** All the icons share one grid of 20 points and one line width. */
function icon(shapes: ReactNode): Icon {
  return ({ size = 20, color, strokeWidth = 1.6 }) => (
    <Svg
      aria-hidden
      width={size}
      height={size}
      viewBox="0 0 20 20"
      fill="none"
      stroke={color}
      strokeWidth={strokeWidth}
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      {shapes}
    </Svg>
  );
}

const path = (d: string) => icon(<Path d={d} />);

// The networks. To use the official icon of a network, change it here.
export const WhatsApp = path("M10 3.2a6.6 6.6 0 1 1-3.3 12.3L3.4 16.6l1.1-3.2A6.6 6.6 0 0 1 10 3.2z");
export const Sms = icon(
  <>
    <Path d="M3 4h14v9.5H9L5.5 16.8V13.5H3z" />
    <Path d="M7 8.8h.01M10 8.8h.01M13 8.8h.01" strokeWidth={2.2} />
  </>,
);
export const Telegram = path("M3 4h9v6.5H7L4.5 12.8V10.5H3zM14.5 8H17v6.5h-1.5v2.3L13 14.5H9V13");
export const Email = icon(
  <>
    <Rect x={2.8} y={4.5} width={14.4} height={11} rx={1.8} />
    <Path d="M3.3 5.8L10 11l6.7-5.2" />
  </>,
);
export const Slack = path("M8 3.5L6.5 16.5M13.5 3.5L12 16.5M4 7.5h13M3 12.5h13");
export const Group = icon(
  <>
    <Circle cx={7.5} cy={7} r={2.7} />
    <Path d="M2.5 16c0-3 2.2-4.6 5-4.6s5 1.6 5 4.6M13 4.6a2.5 2.5 0 0 1 0 4.8M14.5 11.8c1.9.5 3 2 3 4.2" />
  </>,
);

export const Analysis = icon(
  <>
    <Path d="M4 5h12M4 10h8M4 15h5" />
    <Circle cx={15} cy={14} r={2.2} />
  </>,
);
export const Archive = path("M3 5h14v3H3zM4.5 8v7.5h11V8M8 11h4");
export const Back = path("M12 4l-6 6 6 6");
export const Chats = path(
  "M3 5.5A1.5 1.5 0 0 1 4.5 4h11A1.5 1.5 0 0 1 17 5.5v7a1.5 1.5 0 0 1-1.5 1.5H8l-3.5 3v-3A1.5 1.5 0 0 1 3 12.5z",
);
export const Check = path("M4 10.5l4 4 8-9");
export const Clock = icon(
  <>
    <Circle cx={10} cy={10} r={7} />
    <Path d="M10 6v4.2l2.8 1.6" />
  </>,
);
export const Close = path("M5 5l10 10M15 5L5 15");
export const Copy = path("M5 3h6.5L15 6.5V17H5zM11.5 3v3.5H15");
export const Down = path("M5 8l5 5 5-5");
export const Draft = path("M4 5h12M4 9h7M4 13h4M11 16.5l.6-2.6 4-4 2 2-4 4z");
export const Emoji = icon(
  <>
    <Circle cx={10} cy={10} r={7} />
    <Path d="M7 11.8a3.5 3.5 0 0 0 6 0M7.7 7.8v.4M12.3 7.8v.4" />
  </>,
);
export const Enter = path("M16 4.5v5H4.5M8 6L4.5 9.5 8 13");
export const Fold = icon(
  <>
    <Rect x={3} y={4} width={14} height={12} rx={2} />
    <Path d="M8 4v12" />
  </>,
);
export const Gesture = path("M11.5 5l4.5 4.5-4.5 4.5M16 9.5H9a5 5 0 0 0-5 5");
export const Hide = path("M3 10s2.5-4.5 7-4.5S17 10 17 10s-2.5 4.5-7 4.5S3 10 3 10zM4 16L16 4");
export const Keyboard = path(
  "M4 8a6.3 6.3 0 0 1 11.5-1.5M16 3.5v3.3h-3.3M16 12a6.3 6.3 0 0 1-11.5 1.5M4 16.5v-3.3h3.3",
);
export const Lock = icon(
  <>
    <Rect x={4.5} y={9} width={11} height={8} rx={2} />
    <Path d="M7 9V6.5a3 3 0 0 1 6 0V9" />
  </>,
);
export const Look = icon(
  <>
    <Rect x={3} y={4} width={14} height={12} rx={2} />
    <Circle cx={7.5} cy={8} r={1.2} />
    <Path d="M4 14.5l4-3.5 3 2.5 2.5-2 3 2.5" />
  </>,
);
export const More = icon(
  <>
    <Circle cx={4} cy={10} r={0.8} />
    <Circle cx={10} cy={10} r={0.8} />
    <Circle cx={16} cy={10} r={0.8} />
  </>,
);
export const Move = path("M3 7h13M13 4l3 3-3 3M17 13H4M7 10l-3 3 3 3");
export const Next = path("M8 5l5 5-5 5");
export const Person = icon(
  <>
    <Circle cx={10} cy={7} r={3} />
    <Path d="M4 16.5c0-3 2.6-4.7 6-4.7s6 1.7 6 4.7" />
  </>,
);
export const Phone = path(
  "M4 3.5h3l1.5 4-2 1.3a9 9 0 0 0 4.7 4.7l1.3-2 4 1.5v3a1.2 1.2 0 0 1-1.3 1.2A13 13 0 0 1 2.8 4.8 1.2 1.2 0 0 1 4 3.5z",
);
export const Pin = path("M7 3h6l-.6 6 2.6 3H5l2.6-3zM10 12v5");
export const Play = path("M7 4.5l8 5.5-8 5.5z");
export const Plus = path("M10 4v12M4 10h12");
export const Quote = path("M4 4.5h12v6.5H9l-3.5 3v-3H4zM9.5 14h4l2.5 2.2V11");
export const Search = icon(
  <>
    <Circle cx={9} cy={9} r={5.5} />
    <Path d="M13.2 13.2 17 17" />
  </>,
);
export const Send = path("M10 16V4.5M5 9.5l5-5 5 5");
export const Settings = icon(
  <>
    <Path d="M3 6h6M13 6h4M3 14h3M10 14h7" />
    <Circle cx={11} cy={6} r={2} />
    <Circle cx={8} cy={14} r={2} />
  </>,
);
export const Tag = icon(
  <>
    <Path d="M3.5 4.5h6l7 7-5 5-7-7z" />
    <Circle cx={7} cy={8} r={0.6} />
  </>,
);
export const Unlock = icon(
  <>
    <Rect x={4.5} y={9} width={11} height={8} rx={2} />
    <Path d="M7 9V6a3 3 0 0 1 5.8-1" />
  </>,
);
export const Workflow = icon(
  <>
    <Circle cx={5} cy={5} r={2} />
    <Circle cx={15} cy={15} r={2} />
    <Path d="M7 5h5a2.5 2.5 0 0 1 0 5H8a2.5 2.5 0 0 0 0 5h5" />
  </>,
);
