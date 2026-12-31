import { View } from "react-native";
import * as I from "../icons";
import { useTheme } from "../theme";

const marks: Record<string, I.Icon> = {
  whatsapp: I.WhatsApp,
  signal: I.Signal,
  sms: I.Sms,
  telegram: I.Telegram,
  email: I.Email,
  slack: I.Slack,
  teams: I.Teams,
  imessage: I.IMessage,
  linkedin: I.LinkedIn,
  instagram: I.Instagram,
  messenger: I.Messenger,
  zulip: I.Zulip,
  irc: I.Irc,
  bluesky: I.Bluesky,
  gvoice: I.GoogleVoice,
  x: I.XCom,
  googlechat: I.GoogleChat,
  phone: I.Phone,
};

/** An icon on a small tile. "next" means that the next message goes there. */
function Tile(props: {
  icon: I.Icon;
  network?: string;
  color?: string;
  next?: boolean;
  on?: boolean;
  size?: number;
}) {
  const t = useTheme();
  const { icon: Mark, size = 21 } = props;
  return (
    <View
      {...{ dataSet: { network: props.network } }}
      style={{
        width: size,
        height: size,
        borderRadius: size * 0.29,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: props.next ? t.signal : props.on ? t.ink : t.tile,
      }}
    >
      <Mark
        size={size * 0.76}
        strokeWidth={1.7}
        color={props.next ? t.onSignal : props.on ? t.onInk : (props.color ?? t.ink)}
      />
    </View>
  );
}

/**
 * The icon of a network, in the color of its network. "next" means that the
 * next message goes there: the tile then has the highlight color, and the icon
 * has the color of the text on it, so the color of a network never says it.
 */
export function Net(props: { network: string; next?: boolean; on?: boolean; size?: number }) {
  const t = useTheme();
  return <Tile {...props} icon={marks[props.network] ?? I.Group} color={t.networks[props.network]} />;
}

/** The icon of the assistant, in the place of the icon of a network. */
export function AssistantMark(props: { next?: boolean }) {
  return <Tile icon={I.Bot} next={props.next} />;
}
