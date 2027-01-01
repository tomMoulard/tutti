import type { ReactElement, ReactNode } from "react";
import Svg, { Circle, Path, Rect } from "react-native-svg";

export type Icon = (props: { size?: number; color: string; strokeWidth?: number }) => ReactElement;

/** All the icons share one grid of 20 points and one line width. */
function icon(shapes: ReactNode, full = false): Icon {
  return ({ size = 20, color, strokeWidth = 1.6 }) => (
    <Svg
      aria-hidden
      width={size}
      height={size}
      viewBox="0 0 20 20"
      fill={full ? color : "none"}
      stroke={color}
      strokeWidth={strokeWidth}
      strokeLinecap="round"
      strokeLinejoin="round"
      style={{ flexShrink: 0 }}
    >
      {shapes}
    </Svg>
  );
}

const path = (d: string) => icon(<Path d={d} />);

// The networks. Each sign is a drawing of a few lines, because it is white on a
// small tile in the color of its network. To change the sign of a network,
// change it here.
export const WhatsApp = path("M10 3.2a6.6 6.6 0 1 1-3.3 12.3L3.4 16.6l1.1-3.2A6.6 6.6 0 0 1 10 3.2z");
export const Signal = icon(
  <>
    <Circle cx={10} cy={10} r={7} strokeDasharray="2.6 2.4" />
    <Path d="M7.8 9.3V8.2a2.2 2.2 0 0 1 4.4 0v1.1M7 9.3h6v4H7z" />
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
  "M10 3.5c4 0 7.2 2.6 7.2 5.9 0 1.7-.8 3.2-2.2 4.3l.8 2.8-3.3-1.5c-.8.2-1.6.3-2.5.3-4 0-7.2-2.6-7.2-5.9S6 3.5 10 3.5zM7 8h6M7 10.8h4",
);
/** A case for the work. */
export const LinkedIn = icon(
  <>
    <Rect x={2.8} y={6.5} width={14.4} height={10} rx={1.8} />
    <Path d="M7 6.5V5a1.5 1.5 0 0 1 1.5-1.5h3A1.5 1.5 0 0 1 13 5v1.5M2.8 11h14.4M10 10.2v1.6" />
  </>,
);
export const Instagram = icon(
  <>
    <Rect x={3} y={3} width={14} height={14} rx={4.2} />
    <Circle cx={10} cy={10} r={3.3} />
    <Path d="M13.9 6.1h.01" />
  </>,
);
/** A round balloon with a flash. */
export const Messenger = path(
  "M10 3c-4.1 0-7.2 2.9-7.2 6.7 0 2 .9 3.7 2.3 4.9v2.6l2.5-1.3c.8.3 1.6.4 2.4.4 4.1 0 7.2-2.9 7.2-6.6S14.1 3 10 3zM6.3 11.2l2.6-2.8 2.2 1.9 2.6-2.3",
);
/** A round balloon with a handset. */
export const GoogleVoice = path(
  "M10 2.8a6.8 6.8 0 1 0 0 13.6v2l3-2.7A6.8 6.8 0 0 0 10 2.8zM7.6 6.5c0 3.2 2.1 5.6 5 5.7l.3-1.6-1.7-.7-.8.8a4 4 0 0 1-1.5-1.6l.8-.8-.6-1.7z",
);
export const XCom = path("M3.5 3.5h3.2l9.8 13h-3.2zM16 3.5l-5 5.6M9 11.2l-5 5.3");
export const Slack = path("M8 3.5L6.5 16.5M13.5 3.5L12 16.5M4 7.5h13M3 12.5h13");
export const Zulip = path("M5 4.5h10.5L8.2 12M11.8 8L4.5 15.5H15M8 8.2h1.5M10.5 11.8H12");
/** A butterfly. */
export const Bluesky = path(
  "M10 9C8.8 6.5 6 3.8 3 3.8c0 3.2.5 6.7 3.8 6.9-2.5.6-2.9 2.6-1.5 4.2 2 2.3 3.9.3 4.7-2 .8 2.3 2.7 4.3 4.7 2 1.4-1.6 1-3.6-1.5-4.2C16.5 10.5 17 7 17 3.8c-3 0-5.8 2.7-7 5.2z",
);
/** A square balloon with a smile. */
export const GoogleChat = path(
  "M5 3.5h10a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H9l-3.5 2.7v-2.7H5a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2zM7 8.8c.6 1.2 1.7 1.9 3 1.9s2.4-.7 3-1.9",
);
/** A headset. */
export const Discord = path(
  "M4 12v-2a6 6 0 0 1 12 0v2M4 11.5h2.2v4.2H5.2A1.2 1.2 0 0 1 4 14.5zM16 11.5h-2.2v4.2h1a1.2 1.2 0 0 0 1.2-1.2zM15.5 15.5c-.5 1.4-2 1.8-3.8 1.8",
);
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
/** One more time, in a different way. */
export const Again = path(
  "M4 8a6.3 6.3 0 0 1 11.5-1.5M16 3.5v3.3h-3.3M16 12a6.3 6.3 0 0 1-11.5 1.5M4 16.5v-3.3h3.3",
);
export const At = icon(
  <>
    <Circle cx={10} cy={10} r={3} />
    <Path d="M13 7v4a2 2 0 0 0 4 0v-1a7 7 0 1 0-2.7 5.5" />
  </>,
);
export const Attach = path(
  "M15.5 9.5l-5.7 5.7a3.5 3.5 0 0 1-5-5L11 4a2.3 2.3 0 0 1 3.3 3.3l-6 6a1.1 1.1 0 0 1-1.6-1.6l5.3-5.3",
);
export const Bell = path("M5.5 13V9a4.5 4.5 0 0 1 9 0v4l1.5 1.5H4zM8.5 17h3");
export const Bot = icon(
  <>
    <Rect x={3.5} y={6} width={13} height={9} rx={1.5} />
    <Path d="M10 3v2.5M7.5 10v1M12.5 10v1" />
  </>,
);
export const Archive = path("M3 5h14v3H3zM4.5 8v7.5h11V8M8 11h4");
export const Account = path("M13 7a3 3 0 1 1-6 0 3 3 0 0 1 6 0M4 16.5c.6-3 3-4.5 6-4.5s5.4 1.5 6 4.5");
export const Back = path("M12 4l-6 6 6 6");
/** Beside a field, where the large one is too strong. */
export const BackSmall = path("M12 5l-5 5 5 5");
export const Chats = path(
  "M3 5.5A1.5 1.5 0 0 1 4.5 4h11A1.5 1.5 0 0 1 17 5.5v7a1.5 1.5 0 0 1-1.5 1.5H8l-3.5 3v-3A1.5 1.5 0 0 1 3 12.5z",
);
/** The list of the calls. */
export const Calls = path(
  "M6.5 3.5l2 3.5-1.5 1.5c.8 1.8 2.2 3.2 4 4l1.5-1.5 3.5 2-.5 2.5c-6 1-12.5-5.5-11.5-11.5z",
);
export const Calendar = path("M4 5h12v11H4zM4 9h12M7 3v3M13 3v3");
export const NoSignal = path("M3 7.5a10 10 0 0 1 14 0M5.5 10.5a6.5 6.5 0 0 1 9 0M10 14.5h.01M3 3l14 14");
export const NoServer = path("M3 4.5h14v8.5H3zM7 16.5h6M10 13v3.5M8 7l4 4M12 7l-4 4");
export const Gif = path("M4 5h12v10H4zM8.5 8.5l3.5 1.5-3.5 1.5z");
/** The same with its name, for the large tiles of a phone. */
export const GifTile = path(
  "M3 5h14v10H3zM8 8.5H6.5a1.5 1.5 0 0 0 0 3H8V10M10.5 8.5v3M13 11.5v-3h2M13 10h1.5",
);
export const Poll = path("M4 16V9M10 16V4M16 16v-5");
export const AddToCalendar = icon(
  <>
    <Rect x={3.5} y={4.5} width={13} height={12} rx={2} />
    <Path d="M3.5 8.5h13M7 3v3M13 3v3" />
  </>,
);
export const Alarm = icon(
  <>
    <Circle cx={10} cy={11} r={6} />
    <Path d="M10 8v3l2 1.5M3 5.5l2.5-2M17 5.5l-2.5-2" />
  </>,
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
/** The mark of a message that left. */
export const Tick = path("M4.5 10.5L8 14l7.5-8.5");
/** One more tick than `Tick`, on the same line. */
export const Ticks = path("M1.5 10.5L5 14l7-8.5M9 13l1 1 7.5-8.5");
/** A full mark. `on` is the color of its tick. */
export const ReadMark = ({ size = 20, color, on }: { size?: number; color: string; on: string }) => (
  <Svg aria-hidden width={size} height={size} viewBox="0 0 20 20" fill="none">
    <Circle cx={10} cy={10} r={8} fill={color} />
    <Path
      d="M6 10.2l2.8 2.8 5.2-6"
      stroke={on}
      strokeWidth={1.8}
      strokeLinecap="round"
      strokeLinejoin="round"
    />
  </Svg>
);
export const Code = path("M7 6l-4 4 4 4M13 6l4 4-4 4");
export const Copy = icon(
  <>
    <Rect x={7} y={7} width={9.5} height={9.5} rx={2} />
    <Path d="M4 13V5.5A1.5 1.5 0 0 1 5.5 4H13" />
  </>,
);
export const ArrowDown = path("M10 4v11.5M5 10.5l5 5 5-5");
export const Down = path("M5 8l5 5 5-5");
export const Download = path("M10 3.5v9M6.5 9.2l3.5 3.5 3.5-3.5M4 16.5h12");
export const Draft = path("M4 5h12M4 9h7M4 13h4M11 16.5l.6-2.6 4-4 2 2-4 4z");
export const Emoji = icon(
  <>
    <Circle cx={10} cy={10} r={7} />
    <Path d="M7 11.8a3.5 3.5 0 0 0 6 0M7.7 7.8v.4M12.3 7.8v.4" />
  </>,
);
export const Enter = path("M16 4.5v5H4.5M8 6L4.5 9.5 8 13");
/** A file that a search found. */
export const Paper = path("M5 2.5h7l3.5 3.5v11.5H5zM12 2.5V6h3.5");
export const File = path("M5 3h6.5L15 6.5V17H5zM11.5 3v3.5H15");
export const Forward = path("M11.5 5l4.5 4.5-4.5 4.5M16 9.5H9a5 5 0 0 0-5 5");
/** The star of the page "Everyday settings". */
export const Everyday = path("M10 3.5l2 4.2 4.5.6-3.3 3.2.8 4.5-4-2.2-4 2.2.8-4.5L3.5 8.3 8 7.7z");
export const Fold = icon(
  <>
    <Rect x={3} y={4} width={14} height={12} rx={2} />
    <Path d="M8 4v12" />
  </>,
);
export const Key = path("M8 11a3.5 3.5 0 1 1 2.8-1.4L16.5 15v1.5H14V15h-1.5v-1.5H11L9.5 11.5");
export const Letter = path("M3 5h14v10H3zM3.5 6L10 11l6.5-5");
/** A face in a frame. */
export const Face = path(
  "M4 7V5.5A1.5 1.5 0 0 1 5.5 4H7M13 4h1.5A1.5 1.5 0 0 1 16 5.5V7M16 13v1.5a1.5 1.5 0 0 1-1.5 1.5H13M7 16H5.5A1.5 1.5 0 0 1 4 14.5V13M7.5 8v1M12.5 8v1M7.5 12a3.6 3.6 0 0 0 5 0",
);
export const Fingerprint = path("M5 13.5V10a5 5 0 0 1 10 0v2M8 16v-6a2 2 0 0 1 4 0v3.5M10 10v5M15 14.5v1");
export const Eye = path(
  "M3 10s2.5-4.5 7-4.5S17 10 17 10s-2.5 4.5-7 4.5S3 10 3 10zM12 10a2 2 0 1 1-4 0 2 2 0 0 1 4 0z",
);
export const Gesture = path("M11.5 5l4.5 4.5-4.5 4.5M16 9.5H9a5 5 0 0 0-5 5");
export const Grip = icon(
  [5, 10, 15].flatMap((y) => [7.5, 12.5].map((x) => <Circle key={`${x}/${y}`} cx={x} cy={y} r={0.8} />)),
);
export const Hide = path("M3 10s2.5-4.5 7-4.5S17 10 17 10s-2.5 4.5-7 4.5S3 10 3 10zM4 16L16 4");
export const Lock = icon(
  <>
    <Rect x={4.5} y={9} width={11} height={7.5} rx={1} />
    <Path d="M7 9V6.5a3 3 0 0 1 6 0V9" />
  </>,
);
export const Grid = path("M3.5 4.5h5.5v5H3.5zM11 4.5h5.5v5H11zM3.5 11.5h5.5v4.5H3.5zM11 11.5h5.5v4.5H11z");
export const Look = icon(
  <>
    <Rect x={3} y={4} width={14} height={12} rx={2} />
    <Circle cx={7.5} cy={8} r={1.2} />
    <Path d="M4 14.5l4-3.5 3 2.5 2.5-2 3 2.5" />
  </>,
);
export const More = icon(<Path d="M5 10h.01M10 10h.01M15 10h.01" strokeWidth={2.4} />);
/** The same for the line below a message. */
export const LineDots: Icon = ({ size = 20, color }) => (
  <Svg aria-hidden width={size} height={size} viewBox="0 0 20 20" fill={color}>
    <Circle cx={4} cy={10} r={1.5} />
    <Circle cx={10} cy={10} r={1.5} />
    <Circle cx={16} cy={10} r={1.5} />
  </Svg>
);
export const Mic = icon(
  <>
    <Rect x={7.5} y={3} width={5} height={9} rx={2.5} />
    <Path d="M4.8 9.8a5.2 5.2 0 0 0 10.4 0M10 15v2.2" />
  </>,
);
export const MicOff = path(
  "M7.5 8V5.5a2.5 2.5 0 0 1 5 0V10M5 9.5a5 5 0 0 0 8.5 3.5M10 14.5V17M3.5 3.5l13 13",
);
export const Mute = path("M5.5 13V9a4.5 4.5 0 0 1 7.7-3.2M14.5 9v4l1.5 1.5H6.5M8.5 17h3M3.5 3.5l13 13");
export const Pause = path("M7 5v10M13 5v10");
export const Read = path("M2.5 10.5l3.5 3.5 7-8M9.5 13l1 1 7-8");
export const Rows = path("M4 6h12M4 10h12M4 14h12");
export const Redo = path(
  "M4 8a6.3 6.3 0 0 1 11.5-1.5M16 3.5v3.3h-3.3M16 12a6.3 6.3 0 0 1-11.5 1.5M4 16.5v-3.3h3.3",
);
export const Reply = path("M8 5L3.5 9.5 8 14M3.5 9.5H11a5 5 0 0 1 5 5");
export const Sound = path("M4 8h2.5L10 5v10l-3.5-3H4zM12.5 8a3 3 0 0 1 0 4M14.5 6a6 6 0 0 1 0 8");
export const SoundOff = path("M4 8h2.5L10 5v10l-3.5-3H4zM13 8l4 4M17 8l-4 4");
export const Stop = icon(<Rect x={5.5} y={5.5} width={9} height={9} rx={1.5} />);
export const Thread = path("M4 4.5h12v6.5H9l-3.5 3v-3H4zM9.5 14h4l2.5 2.2V11");
export const Up = path("M5 12l5-5 5 5");
export const Move = path("M3 7h13M13 4l3 3-3 3M17 13H4M7 10l-3 3 3 3");
export const Next = path("M8 5l5 5-5 5");
export const OtherApp = path("M8 4.5H4.5v11h11V12M11.5 4.5h4v4M15 5l-6 6");
export const Outgoing = path("M6 14l8-8M8 6h6v6");
export const Incoming = path("M14 6l-8 8M12 14H6V8");
export const Pencil = path("M4 16l.8-3.5L13 4.3 15.7 7l-8.2 8.2z");
export const Person = icon(
  <>
    <Circle cx={10} cy={7} r={3} />
    <Path d="M4 16.5c0-3 2.6-4.7 6-4.7s6 1.7 6 4.7" />
  </>,
);
export const Phone = path(
  "M4 3.5h3l1.5 4-2 1.3a9 9 0 0 0 4.7 4.7l1.3-2 4 1.5v3a1.2 1.2 0 0 1-1.3 1.2A13 13 0 0 1 2.8 4.8 1.2 1.2 0 0 1 4 3.5z",
);
export const Mobile = path(
  "M7 2.5h6a1 1 0 0 1 1 1v13a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1v-13a1 1 0 0 1 1-1M9 15h2",
);
export const Chat = path("M3 4h14v10H9l-4 3v-3H3zM7 8h6M7 10.5h4");
export const Pin = path("M7 3h6l-.6 6 2.6 3H5l2.6-3zM10 12v5");
export const MapPin = icon(
  <>
    <Path d="M10 17.5s-5.7-5-5.7-9.3a5.7 5.7 0 0 1 11.4 0c0 4.3-5.7 9.3-5.7 9.3z" />
    <Circle cx={10} cy={8.2} r={2} />
  </>,
);
export const Locate = icon(
  <>
    <Circle cx={10} cy={10} r={4} />
    <Path d="M10 3v2M10 15v2M3 10h2M15 10h2" />
  </>,
);
const playShape = "M7 4.5l8.5 5.5L7 15.5z";
export const Play = path(playShape);
/** The same sign as a full shape, on the small picture of a video. */
export const PlayOver = icon(<Path d={playShape} />, true);
/** A full shape without a line, on a round button. */
export const PlayFull: Icon = ({ size = 20, color }) => (
  <Svg aria-hidden width={size} height={size} viewBox="0 0 20 20" fill={color}>
    <Path d="M7 4.5v11l9-5.5z" />
  </Svg>
);
export const Plus = path("M10 4v12M4 10h12");
export const Minus = path("M4 10h12");
export const Quote = path("M4 4.5h12v6.5H9l-3.5 3v-3H4zM9.5 14h4l2.5 2.2V11");
export const Server = path("M4 4h12v4H4zM4 12h12v4H4zM7 6h.01M7 14h.01");
export const FindGif = path("M9 4a5 5 0 1 0 0 10a5 5 0 0 0 0-10M13 13l3.5 3.5");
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
    <Path d="M10 6v5M10 14h.01" />
  </>,
);
export const Info = icon(
  <>
    <Circle cx={10} cy={10} r={7} />
    <Path d="M10 9v5M10 6h.01" />
  </>,
);
export const Camera = icon(
  <>
    <Path d="M3 7.5A1.5 1.5 0 0 1 4.5 6H6l1.3-2h5.4L14 6h1.5A1.5 1.5 0 0 1 17 7.5v7a1.5 1.5 0 0 1-1.5 1.5h-11A1.5 1.5 0 0 1 3 14.5z" />
    <Circle cx={10} cy={10.8} r={2.6} />
  </>,
);
/** The chats that the assistant reads. */
export const ChatBox = path("M4 5h12v8H9l-3.5 3v-3H4z");
/** A picture that the assistant reads. */
export const PictureLine = path("M3.5 4.5h13v11h-13zM3.5 13l3.5-3.5 3 3 2.5-2.5 4 4M7 7.500v.01");
export const Picture = icon(
  <>
    <Rect x={3} y={4} width={14} height={12} rx={2} />
    <Circle cx={7.5} cy={8} r={1.2} />
    <Path d="M4 14.5l4-3.5 3 2.5 2.5-2 3 2.5" />
  </>,
);
export const Star = path("M10 3l2.1 4.5 4.9.6-3.6 3.4.9 4.9-4.3-2.4-4.3 2.4.9-4.9L3 8.1l4.9-.6z");
/** The same sign as a full shape. */
export const StarFull: Icon = ({ size = 20, color }) => (
  <Svg aria-hidden width={size} height={size} viewBox="0 0 20 20" fill={color}>
    <Path d="M10 2.8l2.2 4.6 5 .7-3.6 3.5.9 5-4.5-2.4-4.5 2.4.9-5L2.8 8.1l5-.7z" />
  </Svg>
);
export const Tag = icon(
  <>
    <Path d="M3.5 4.5h6l7 7-5 5-7-7z" />
    <Circle cx={7} cy={8} r={0.6} />
  </>,
);
export const Trash = path("M4 5.5h12M8 5.5V3.5h4v2M5.5 5.5l.8 11h7.4l.8-11M8.5 8.5v5M11.5 8.5v5");
export const Unlock = icon(
  <>
    <Rect x={4.5} y={9} width={11} height={7.5} rx={1} />
    <Path d="M7 9V6a3 3 0 0 1 5.8-1" />
  </>,
);
export const Video = icon(
  <>
    <Rect x={3} y={5.5} width={9.5} height={9} rx={2} />
    <Path d="M12.5 9L17 6.5v7L12.5 11" />
  </>,
);
// The steps of a workflow.
export const IfElse = path("M10 3v5M10 8c0 4-5 3-5 8M10 8c0 4 5 3 5 8");
export const Repeat = path(
  "M4 10a6 6 0 0 1 10.5-4L16 7.5M16 4v3.5h-3.5M16 10a6 6 0 0 1-10.5 4L4 12.5M4 16v-3.5h3.5",
);
export const Find = path("M9 4a5 5 0 1 0 0 10a5 5 0 0 0 0-10M13 13l3.5 3.5");
export const Write = path("M4 16l1-4 8-8 3 3-8 8zM11 6l3 3");
export const Agent = path("M5 7h10v8H5zM10 4v3M8 11v.5M12 11v.5");
export const Yes = path("M4 10l4 4 8-8");
export const SendUp = path("M10 16V4M5 9l5-5 5 5");
/** One line that divides into two. */
export const Fork = path("M10 4v6l-5 6M10 10l5 6");
/** Many ways become one. */
export const Join = path("M4 4l6 6v6M16 4l-6 6");
export const Refresh = path("M16 10a6 6 0 1 1-1.8-4.3M16 3.5v3h-3");
export const Workflow = icon(
  <>
    <Circle cx={5} cy={5} r={2} />
    <Circle cx={15} cy={15} r={2} />
    <Path d="M7 5h5a2.5 2.5 0 0 1 0 5H8a2.5 2.5 0 0 0 0 5h5" />
  </>,
);
export const Merge = path("M7 4v3.5a3 3 0 0 0 3 3h0a3 3 0 0 0 3-3V4M10 10.5V16");
export const Split = path("M10 3.5v4.8c0 2.4-5 3-5 5v3.2M10 8.3c0 2.4 5 3 5 5v3.2");
