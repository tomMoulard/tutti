import { type ComponentRef, createContext, useContext, useRef } from "react";
import { View } from "react-native";
import * as I from "../icons";
import { useTheme } from "../theme";
import { Touch } from "./press";
import { useTip } from "./tip";

const signs: Record<string, I.Icon> = {
  whatsapp: I.WhatsApp,
  signal: I.Signal,
  sms: I.Sms,
  telegram: I.Telegram,
  email: I.Email,
  slack: I.Slack,
  teams: I.Group,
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
  discord: I.Discord,
  phone: I.Phone,
};

/** The names of the networks, for the mouse on a sign. */
export const NetworkNames = createContext<Record<string, string>>({});

/**
 * A sign on a small tile. "next" tells that the next message goes there: with a
 * line around the color of a network, or with the complete tile when it has none.
 */
function Tile(props: { icon?: I.Icon; network?: string; next?: boolean; full?: boolean; size?: number }) {
  const t = useTheme();
  const { icon: Sign, network = "", next, full, size = 21 } = props;
  const color = t.networks[network];
  const tile = useRef<ComponentRef<typeof View>>(null);
  useTip(tile, useContext(NetworkNames)[network]);
  const line = full ? `0 0 0 1px ${t.signalEdge}` : `0 0 0 3px ${t.signal}, 0 0 0 4px ${t.signalEdge}`;
  return (
    <View
      ref={tile}
      {...{ dataSet: { network } }}
      style={{
        width: size,
        height: size,
        borderRadius: size * 0.29,
        alignItems: "center",
        justifyContent: "center",
        backgroundColor: next && full ? t.signal : (color ?? t.tile),
        boxShadow: next ? line : undefined,
      }}
    >
      {Sign && (
        <Sign
          size={size * 0.76}
          strokeWidth={1.7}
          color={color ? "#FFFFFF" : next && full ? t.onSignal : t.ink}
        />
      )}
    </View>
  );
}

/**
 * The sign of a network, on a tile in the color of its network. "next" means
 * that the next message goes there. Only the line in the highlight color says
 * it, and never the color of a network.
 */
export function Net(props: { network: string; next?: boolean; size?: number }) {
  return <Tile {...props} icon={signs[props.network] ?? I.Group} />;
}

/** The sign of a network that shows only its messages after a press. */
export function NetFilter(props: {
  network: string;
  label: string;
  on: boolean;
  /** Other networks are on, so this one is pale. */
  pale: boolean;
  onPress: () => void;
}) {
  return (
    <Touch
      role="button"
      aria-label={`Show only ${props.label}`}
      aria-pressed={props.on}
      onPress={props.onPress}
      // The finger gets a larger target, and the line keeps its height.
      style={({ hovered }) => ({
        paddingHorizontal: 2,
        paddingBottom: 12,
        marginHorizontal: -2,
        marginBottom: -12,
        opacity: props.pale && !hovered ? 0.35 : 1,
      })}
    >
      <Net network={props.network} />
    </Touch>
  );
}

/** The sign of the assistant, in the place of the one of a network. */
export function AssistantMark(props: { next?: boolean }) {
  return <Tile full icon={I.Bot} next={props.next} />;
}

/** The next message goes to a network that is not known now. */
export const NextMark = () => <Tile full next size={24} />;
