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
export const Signal = icon(
  <>
    <Circle cx={10.4} cy={9.6} r={6.8} strokeDasharray="2.5 1.77" />
    <Path d="M5.6 14.4l-2 2.8 3.6-1" />
    <Circle cx={10.4} cy={9.6} r={3.4} />
  </>,
);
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
export const IMessage = path(
  "M10 3.8c4 0 7 2.4 7 5.6S14 15 10 15c-.8 0-1.6-.1-2.3-.3L4.4 16l.7-2.6C3.8 12.4 3 11 3 9.4c0-3.2 3-5.6 7-5.6z",
);
export const LinkedIn = icon(
  <>
    <Rect x={3} y={3} width={14} height={14} rx={2.4} />
    <Path d="M6.7 9v4.6M6.7 6.5h.01M9.8 13.6V9M9.8 11c0-1.3.8-2 1.9-2s1.7.7 1.7 2v2.6" />
  </>,
);
export const Instagram = icon(
  <>
    <Rect x={3} y={3} width={14} height={14} rx={4.2} />
    <Circle cx={10} cy={10} r={3.3} />
    <Path d="M13.9 6.1h.01" />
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
export const At = icon(
  <>
    <Circle cx={10} cy={10} r={3} />
    <Path d="M13 7v4a2 2 0 0 0 4 0v-1a7 7 0 1 0-2.7 5.5" />
  </>,
);
export const Attach = path(
  "M14.5 9.5l-5 5a3 3 0 0 1-4.3-4.3l6-6a2 2 0 0 1 2.9 2.9l-5.8 5.8a1 1 0 0 1-1.4-1.4l5-5",
);
export const Bell = path("M5 13.5V9a5 5 0 0 1 10 0v4.5l1.3 1.5H3.7zM8.3 17.3h3.4");
export const Bot = icon(
  <>
    <Rect x={4} y={7} width={12} height={9} rx={2.5} />
    <Path d="M10 7V4M7.7 11v1M12.3 11v1" />
  </>,
);
export const Archive = path("M3 5h14v3H3zM4.5 8v7.5h11V8M8 11h4");
export const Back = path("M12 4l-6 6 6 6");
export const Camera = icon(
  <>
    <Rect x={3} y={5.5} width={9.5} height={9} rx={2} />
    <Path d="M12.5 9l4.5-2.5v7L12.5 11" />
  </>,
);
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
export const Globe = icon(
  <>
    <Circle cx={10} cy={10} r={7} />
    <Path d="M3 10h14M10 3c4 4 4 10 0 14M10 3c-4 4-4 10 0 14" />
  </>,
);
export const Close = path("M5 5l10 10M15 5L5 15");
export const Copy = icon(
  <>
    <Rect x={7} y={7} width={9.5} height={9.5} rx={2} />
    <Path d="M4 13V5.5A1.5 1.5 0 0 1 5.5 4H13" />
  </>,
);
export const ArrowDown = path("M10 4v11.5M5 10.5l5 5 5-5");
export const Down = path("M5 8l5 5 5-5");
export const Download = path("M10 3.5v9M6 9l4 4 4-4M4 16.5h12");
export const Draft = path("M4 5h12M4 9h7M4 13h4M11 16.5l.6-2.6 4-4 2 2-4 4z");
export const Emoji = icon(
  <>
    <Circle cx={10} cy={10} r={7} />
    <Path d="M7 11.8a3.5 3.5 0 0 0 6 0M7.7 7.8v.4M12.3 7.8v.4" />
  </>,
);
export const Enter = path("M16 4.5v5H4.5M8 6L4.5 9.5 8 13");
export const File = path("M5.5 3h6L15 6.5V17h-9.5zM11.5 3v3.5H15");
export const Forward = path("M11.5 5l4.5 4.5-4.5 4.5M16 9.5H9a5 5 0 0 0-5 5");
export const Fold = icon(
  <>
    <Rect x={3} y={4} width={14} height={12} rx={2} />
    <Path d="M8 4v12" />
  </>,
);
export const Gesture = path("M11.5 5l4.5 4.5-4.5 4.5M16 9.5H9a5 5 0 0 0-5 5");
export const Grip = icon(
  [5, 10, 15].flatMap((y) => [7.5, 12.5].map((x) => <Circle key={`${x}/${y}`} cx={x} cy={y} r={0.8} />)),
);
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
export const Mic = icon(
  <>
    <Rect x={7.5} y={3} width={5} height={8.5} rx={2.5} />
    <Path d="M4.8 9.5a5.2 5.2 0 0 0 10.4 0M10 14.7V17" />
  </>,
);
export const Mute = path("M5 13.5V9a5 5 0 0 1 8.5-3.6M15 9v4.5l1.3 1.5H6M8.3 17.3h3.4M3.5 3.5l13 13");
export const Pause = path("M7 5v10M13 5v10");
export const Redo = path("M4 10a6 6 0 0 1 10.3-4.2M14.8 3v3.2h-3.2M16 10a6 6 0 0 1-10.3 4.2M5.2 17v-3.2h3.2");
export const Reply = path("M8 5L3.5 9.5 8 14M3.5 9.5H11a5 5 0 0 1 5 5");
export const Stop = icon(<Rect x={5.5} y={5.5} width={9} height={9} rx={1.5} />);
export const Thread = path("M3 4h11v7.5H8L5 14v-2.5H3zM16.5 8v8.5L14 14.5H8.5");
export const Up = path("M5 12l5-5 5 5");
export const Move = path("M3 7h13M13 4l3 3-3 3M17 13H4M7 10l-3 3 3 3");
export const Next = path("M8 5l5 5-5 5");
export const Pencil = path("M4 16l.8-3.4L13 4.4l2.6 2.6-8.2 8.2zM11.3 6.1l2.6 2.6");
export const Person = icon(
  <>
    <Circle cx={10} cy={7} r={3} />
    <Path d="M4 16.5c0-3 2.6-4.7 6-4.7s6 1.7 6 4.7" />
  </>,
);
export const Phone = path(
  "M4 3.5h3l1.5 4-2 1.3a9 9 0 0 0 4.7 4.7l1.3-2 4 1.5v3a1.2 1.2 0 0 1-1.3 1.2A13 13 0 0 1 2.8 4.8 1.2 1.2 0 0 1 4 3.5z",
);
export const Photo = icon(
  <>
    <Rect x={3} y={4} width={14} height={12} rx={2} />
    <Circle cx={7.5} cy={8} r={1.2} />
    <Path d="M4 14.5l4-3.5 3 2.5 2.5-2 3 2.5" />
  </>,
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
export const Camera = icon(
  <>
    <Path d="M3 6.5h3.2L7.6 4.5h4.8l1.4 2H17v9H3z" />
    <Circle cx={10} cy={10.8} r={2.6} />
  </>,
);
export const Picture = icon(
  <>
    <Rect x={3} y={3.5} width={14} height={13} rx={2} />
    <Circle cx={7.2} cy={7.6} r={1.3} />
    <Path d="M3.5 14.5l4-3.6 2.6 2.2 3-3 3.6 3.6" />
  </>,
);
export const Star = path("M10 3l2.1 4.5 4.9.6-3.6 3.4.9 4.9-4.3-2.4-4.3 2.4.9-4.9L3 8.1l4.9-.6z");
export const Tag = icon(
  <>
    <Path d="M3.5 4.5h6l7 7-5 5-7-7z" />
    <Circle cx={7} cy={8} r={0.6} />
  </>,
);
export const Trash = path("M4 5.5h12M8 5.5V3.5h4v2M5.5 5.5l.8 11h7.4l.8-11");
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
