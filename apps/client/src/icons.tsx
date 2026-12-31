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

/** A network has its own mark, in one flat color, so that a look is enough. */
function mark(shapes: (color: string) => ReactNode): Icon {
  return ({ size = 20, color }) => (
    <Svg aria-hidden width={size} height={size} viewBox="0 0 20 20" fill={color}>
      {shapes(color)}
    </Svg>
  );
}

/** The mark of Google has its own four colors, and Google permits no others. */
export const Google: Icon = ({ size = 20 }) => (
  <Svg aria-hidden width={size} height={size} viewBox="0 0 48 48">
    <Path
      fill="#EA4335"
      d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z"
    />
    <Path
      fill="#4285F4"
      d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z"
    />
    <Path
      fill="#FBBC05"
      d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z"
    />
    <Path
      fill="#34A853"
      d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z"
    />
  </Svg>
);

// The networks. Each mark is one shape in one color: `networkColors` of the
// theme gives the color, and the destination of the next message gives its own.
// To change the icon of a network, change it here.
export const WhatsApp: Icon = ({ size = 20, color }) => (
  <Svg aria-hidden width={size} height={size} viewBox="40 36 219 219">
    <Path
      fill={color}
      fillRule="evenodd"
      d="M223.777,70.979c-19.623-19.646-45.719-30.47-73.522-30.482 c-57.288,0-103.914,46.623-103.937,103.929c-0.007,18.318,4.778,36.198,13.874,51.961l-14.745,53.858l55.098-14.453 c15.181,8.28,32.273,12.645,49.668,12.651h0.043c57.282,0,103.912-46.629,103.936-103.936 C254.202,116.737,243.4,90.624,223.777,70.979z M150.256,230.89h-0.035c-15.501-0.006-30.705-4.171-43.968-12.042l-3.155-1.871 l-32.696,8.576l8.727-31.878l-2.054-3.27c-8.647-13.753-13.215-29.65-13.208-45.974c0.019-47.63,38.772-86.38,86.424-86.38 c23.073,0.008,44.764,9.005,61.074,25.335c16.31,16.329,25.286,38.033,25.277,61.116 C236.623,192.136,197.87,230.89,150.256,230.89z M197.641,166.189c-2.597-1.299-15.364-7.582-17.745-8.449 c-2.38-0.865-4.112-1.299-5.843,1.301c-1.731,2.6-6.709,8.449-8.224,10.183c-1.515,1.732-3.03,1.95-5.626,0.649 c-2.598-1.299-10.965-4.042-20.885-12.89c-7.72-6.886-12.932-15.39-14.447-17.991c-1.515-2.6-0.162-4.005,1.139-5.3 c1.168-1.164,2.597-3.034,3.896-4.55s1.731-2.6,2.597-4.333s0.433-3.25-0.217-4.549c-0.649-1.301-5.843-14.084-8.007-19.284 c-2.108-5.063-4.249-4.378-5.843-4.458c-1.513-0.075-3.246-0.092-4.978-0.092c-1.731,0-4.544,0.65-6.925,3.25 c-2.38,2.6-9.089,8.883-9.089,21.666c0,12.783,9.305,25.131,10.604,26.865c1.298,1.733,18.313,27.964,44.364,39.214 c6.195,2.676,11.033,4.273,14.805,5.471c6.222,1.977,11.883,1.697,16.357,1.029c4.99-0.746,15.365-6.283,17.529-12.349 c2.164-6.067,2.164-11.267,1.515-12.35C201.969,168.14,200.238,167.49,197.641,166.189z"
    />
  </Svg>
);
export const Signal = mark((color) => (
  <>
    <Circle
      cx={10}
      cy={10}
      r={7.6}
      fill="none"
      stroke={color}
      strokeWidth={1.5}
      strokeDasharray="3.4 1.38"
      strokeDashoffset={1}
    />
    <Path d="M10 4.6a5.4 5.4 0 0 0-4.7 8.1l-.75 2.75 2.75-.75A5.4 5.4 0 1 0 10 4.6z" />
  </>
));
export const Sms = icon(
  <>
    <Path d="M3 4h14v9.5H9L5.5 16.8V13.5H3z" />
    <Path d="M7 8.8h.01M10 8.8h.01M13 8.8h.01" strokeWidth={2.2} />
  </>,
);
export const Telegram = mark(() => (
  <Path d="M17.3 3.1 2.6 8.8c-.9.35-.88 1.05-.1 1.3l3.7 1.15 1.45 4.5c.18.5.33.68.68.68.33 0 .5-.15.72-.37l1.8-1.75 3.75 2.77c.7.38 1.2.18 1.37-.65l2.47-11.65c.25-1.02-.39-1.48-1.14-1.68zM7.1 11l7.5-4.7c.35-.22.68-.1.4.15L8.9 12l-.25 2.75z" />
));
export const Email = icon(
  <>
    <Rect x={2.8} y={4.5} width={14.4} height={11} rx={1.8} />
    <Path d="M3.3 5.8L10 11l6.7-5.2" />
  </>,
);
export const IMessage = mark(() => (
  <Path d="M10 3c4.4 0 8 2.9 8 6.5S14.4 16 10 16c-.8 0-1.6-.1-2.3-.3-.9.8-2.2 1.3-3.6 1.4.7-.7 1.1-1.6 1.2-2.6C3.3 13.3 2 11.5 2 9.5 2 5.9 5.6 3 10 3z" />
));
export const LinkedIn = mark(() => (
  <Path
    fillRule="evenodd"
    d="M4.6 2.5h10.8a2.1 2.1 0 0 1 2.1 2.1v10.8a2.1 2.1 0 0 1-2.1 2.1H4.6a2.1 2.1 0 0 1-2.1-2.1V4.6a2.1 2.1 0 0 1 2.1-2.1zM5.2 6.3a1.15 1.15 0 1 0 2.3 0a1.15 1.15 0 1 0-2.3 0zM5.4 8.4h1.9v6.2H5.4zM8.7 8.4h1.8v.85c.4-.65 1.1-1.05 2-1.05 1.6 0 2.3 1 2.3 2.75v3.65h-1.9v-3.3c0-.9-.3-1.45-1.05-1.45-.8 0-1.25.6-1.25 1.5v3.25H8.7z"
  />
));
export const Instagram = icon(
  <>
    <Rect x={3} y={3} width={14} height={14} rx={4.2} />
    <Circle cx={10} cy={10} r={3.3} />
    <Path d="M13.9 6.1h.01" />
  </>,
);
// A round balloon with a flash.
export const Messenger = mark(() => (
  <Path
    fillRule="evenodd"
    d="M10 2.2c-4.5 0-8 3.3-8 7.6 0 2.3.95 4.3 2.5 5.7.15.13.22.3.23.5l.05 1.4c.02.45.48.75.9.56l1.55-.7a.65.65 0 0 1 .43-.03c.73.2 1.52.32 2.34.32 4.5 0 8-3.3 8-7.75S14.5 2.2 10 2.2zM5.2 12l2.35-3.73a1.2 1.2 0 0 1 1.74-.32l1.87 1.4a.48.48 0 0 0 .58 0l2.52-1.92c.34-.25.78.15.55.5l-2.36 3.73a1.2 1.2 0 0 1-1.74.32l-1.87-1.4a.48.48 0 0 0-.58 0l-2.52 1.92c-.33.25-.77-.15-.54-.5z"
  />
));
// A round balloon with a handset.
export const GoogleVoice = mark(() => (
  <Path
    fillRule="evenodd"
    d="M10 1.8a7.6 7.6 0 1 0 0 15.2h.4v2l3.2-2.9A7.6 7.6 0 0 0 10 1.8zM7.1 5.3h1.5a.6.6 0 0 1 .56.4l.62 1.8a.6.6 0 0 1-.2.66l-.78.6a6.2 6.2 0 0 0 2.6 2.6l.6-.78a.6.6 0 0 1 .66-.2l1.8.62a.6.6 0 0 1 .4.56v1.5a.6.6 0 0 1-.66.6A8 8 0 0 1 6.5 5.96a.6.6 0 0 1 .6-.66z"
  />
));
export const XCom = mark(() => (
  <Path
    fillRule="evenodd"
    d="M15.2 1.88h2.76l-6.02 6.88 7.09 9.37H13.48l-4.34-5.68L4.16 18.12H1.4l6.44-7.36L1.04 1.88H6.73l3.93 5.19zM14.24 16.47h1.53L5.9 3.44H4.26z"
  />
));
// Four bars and four drops, which turn around the center.
export const Slack = mark(() => (
  <>
    <Rect x={2} y={7.05} width={7.65} height={2.6} rx={1.3} />
    <Path d="M8.35 2a1.3 1.3 0 0 0 0 2.6h1.3V3.3A1.3 1.3 0 0 0 8.35 2z" />
    <Rect x={10.35} y={2} width={2.6} height={7.65} rx={1.3} />
    <Path d="M18 8.35a1.3 1.3 0 0 0-2.6 0v1.3h1.3A1.3 1.3 0 0 0 18 8.35z" />
    <Rect x={10.35} y={10.35} width={7.65} height={2.6} rx={1.3} />
    <Path d="M11.65 18a1.3 1.3 0 0 0 0-2.6h-1.3v1.3a1.3 1.3 0 0 0 1.3 1.3z" />
    <Rect x={7.05} y={10.35} width={2.6} height={7.65} rx={1.3} />
    <Path d="M2 11.65a1.3 1.3 0 0 0 2.6 0v-1.3H3.3A1.3 1.3 0 0 0 2 11.65z" />
  </>
));
// The letter T on a tile, and two people behind it.
export const Teams = mark(() => (
  <>
    <Path
      fillRule="evenodd"
      d="M3 5.2h8.2a1 1 0 0 1 1 1v8.2a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1V6.2a1 1 0 0 1 1-1zM4.5 7.6v1.5h1.85v4.6h1.5V9.1H9.7V7.6z"
    />
    <Circle cx={15.2} cy={5} r={2} />
    <Path d="M13.3 8h3.7a1 1 0 0 1 1 1v3.6a3 3 0 0 1-4.7 2.5z" />
    <Circle cx={10.2} cy={3.4} r={1.5} />
  </>
));
export const Zulip = path("M5 4.5h10.5L8.2 12M11.8 8L4.5 15.5H15M8 8.2h1.5M10.5 11.8H12");
// A butterfly.
export const Bluesky = mark(() => (
  <Path d="M5.3 3.66C7.2 5.09 9.25 7.99 10 9.54c.75-1.55 2.8-4.45 4.7-5.88C16.07 2.63 18.3 1.83 18.3 4.37c0 .51-.29 4.26-.46 4.87-.59 2.12-2.75 2.66-4.67 2.33C16.52 12.14 17.38 14.03 15.53 15.93c-3.5 3.59-5.03-.9-5.43-2.05-.07-.21-.11-.31-.11-.23 0-.08-.03 .01-.11 .23-.39 1.15-1.92 5.65-5.43 2.05-1.84-1.89-.99-3.79 2.37-4.36-1.92 .33-4.08-.21-4.67-2.33C1.99 8.63 1.7 4.88 1.7 4.37 1.7 1.83 3.93 2.63 5.3 3.66z" />
));
// A square balloon with a smile.
export const GoogleChat = mark(() => (
  <Path
    fillRule="evenodd"
    d="M4.5 2.8h11A2.5 2.5 0 0 1 18 5.3v7.9a2.5 2.5 0 0 1-2.5 2.5H8.6l-3.4 2.5a.75.75 0 0 1-1.2-.6v-2A2.5 2.5 0 0 1 2 13.2V5.3a2.5 2.5 0 0 1 2.5-2.5zM5.6 8.2a.8.8 0 0 0-.3 1.1c1 1.8 2.7 2.8 4.7 2.8s3.7-1 4.7-2.8a.8.8 0 0 0-1.4-.8c-.7 1.3-1.9 2-3.3 2s-2.6-.7-3.3-2a.8.8 0 0 0-1.1-.3z"
  />
));
export const Irc = path("M7.5 5.5L6 14.5M12 5.5l-1.5 9M4.5 8.5h9M4 11.5h9M15.5 14.5h2");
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
/** One more tick than `Check`, on the same line. */
export const Ticks = path("M1.5 10.5L5 14l7-8.5M9 13l1 1 7.5-8.5");
/** A full mark. `on` is the color of its tick. */
export const ReadMark = ({ size = 20, color, on }: { size?: number; color: string; on: string }) => (
  <Svg aria-hidden width={size} height={size} viewBox="0 0 20 20" fill="none">
    <Circle cx={10} cy={10} r={8.9} fill={color} />
    <Path
      d="M6 10.2l2.8 2.8 5.2-6"
      stroke={on}
      strokeWidth={1.8}
      strokeLinecap="round"
      strokeLinejoin="round"
    />
  </Svg>
);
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
export const Fingerprint = path("M5 13.5V10a5 5 0 0 1 10 0v2M8 16v-6a2 2 0 0 1 4 0v3.5M10 10v5M15 14.5v1");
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
export const Grid = icon(
  <>
    <Rect x={3} y={4} width={5.6} height={5} rx={1} />
    <Rect x={11.4} y={4} width={5.6} height={5} rx={1} />
    <Rect x={3} y={11.5} width={5.6} height={5} rx={1} />
    <Rect x={11.4} y={11.5} width={5.6} height={5} rx={1} />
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
export const MicOff = path(
  "M7.5 8V5.5a2.5 2.5 0 0 1 5 0V10M5 9.5a5 5 0 0 0 8.5 3.5M10 14.5V17M3.5 3.5l13 13",
);
export const Mute = path("M5 13.5V9a5 5 0 0 1 8.5-3.6M15 9v4.5l1.3 1.5H6M8.3 17.3h3.4M3.5 3.5l13 13");
export const Pause = path("M7 5v10M13 5v10");
export const Read = path("M2.5 10.5l3.5 3.5 7-8M9.5 13l1 1 7-8");
export const Rows = path("M4 6h12M4 10h12M4 14h12");
export const Redo = path("M4 10a6 6 0 0 1 10.3-4.2M14.8 3v3.2h-3.2M16 10a6 6 0 0 1-10.3 4.2M5.2 17v-3.2h3.2");
export const Reply = path("M8 5L3.5 9.5 8 14M3.5 9.5H11a5 5 0 0 1 5 5");
export const Stop = icon(<Rect x={5.5} y={5.5} width={9} height={9} rx={1.5} />);
export const Thread = path("M4 4.5h12v6.5H9l-3.5 3v-3H4zM9.5 14h4l2.5 2.2V11");
export const Up = path("M5 12l5-5 5 5");
export const Move = path("M3 7h13M13 4l3 3-3 3M17 13H4M7 10l-3 3 3 3");
export const Next = path("M8 5l5 5-5 5");
export const OtherApp = path("M8 4.5H4.5v11h11V12M11.5 4.5h4v4M15 5l-6 6");
export const Outgoing = path("M6 14l8-8M8 6h6v6");
export const Incoming = path("M14 6l-8 8M12 14H6V8");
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
export const Pin = path("M7 3h6l-.6 6 2.6 3H5l2.6-3zM10 12v5");
export const MapPin = icon(
  <>
    <Path d="M10 17.5s-5.7-5-5.7-9.3a5.7 5.7 0 0 1 11.4 0c0 4.3-5.7 9.3-5.7 9.3z" />
    <Circle cx={10} cy={8.2} r={2} />
  </>,
);
export const Locate = icon(
  <>
    <Circle cx={10} cy={10} r={4.5} />
    <Path d="M10 2.5v3M10 14.5v3M2.5 10h3M14.5 10h3" />
  </>,
);
export const Play = path("M7 4.5l8 5.5-8 5.5z");
/** The same sign as a full shape, on a round button. */
export const PlayFull: Icon = ({ size = 20, color }) => (
  <Svg aria-hidden width={size} height={size} viewBox="0 0 20 20" fill={color}>
    <Path d="M7 4.5v11l9-5.5z" />
  </Svg>
);
export const Plus = path("M10 4v12M4 10h12");
export const Minus = path("M4 10h12");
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
export const ErrorMark = icon(
  <>
    <Circle cx={10} cy={10} r={7} />
    <Path d="M10 6.5v4M10 13.2v.1" />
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
export const StarFull = mark(() => (
  <Path d="M10 2.8l2.2 4.6 5 .7-3.6 3.5.9 5-4.5-2.4-4.5 2.4.9-5L2.8 8.1l5-.7z" />
));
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
export const Video = icon(
  <>
    <Rect x={3} y={5.5} width={9.5} height={9} rx={2} />
    <Path d="M12.5 9L17 6.5v7L12.5 11" />
  </>,
);
/** One line that divides into two. */
export const Fork = path("M4 4l6 6v6M16 4l-6 6");
export const Refresh = path("M16 10a6 6 0 1 1-1.8-4.3M16 3.5v3h-3");
export const Workflow = icon(
  <>
    <Circle cx={5} cy={5} r={2} />
    <Circle cx={15} cy={15} r={2} />
    <Path d="M7 5h5a2.5 2.5 0 0 1 0 5H8a2.5 2.5 0 0 0 0 5h5" />
  </>,
);
export const Merge = path("M5 3.5v3.2c0 2 5 2.6 5 5v4.8M15 3.5v3.2c0 2-5 2.6-5 5");
export const Split = path("M10 3.5v4.8c0 2.4-5 3-5 5v3.2M10 8.3c0 2.4 5 3 5 5v3.2");
