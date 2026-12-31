import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { ChatAction, MessageAction, PullAction, type Settings, TapSpeed } from "./gen/tutti/v1/tutti_pb";
import { chatActions as looks } from "./gestures";
import {
  Back,
  Check,
  Clock,
  Close,
  Copy,
  Emoji,
  Forward,
  Hide,
  type Icon,
  More,
  Pencil,
  Pin,
  Reply,
  Star,
  Tag,
  Trash,
} from "./icons";
import {
  Avatar,
  Card,
  type Choice,
  Column,
  ErrorText,
  Net,
  OptionRow,
  Section,
  Select,
  Slider,
  SwitchRow,
  T,
} from "./kit";
import { gesturesOf } from "./prefs";
import type { SetOptions } from "./Settings";
import { Swipe, type SwipeSide } from "./Swipe";
import { useTheme } from "./theme";
import { fromClock, time } from "./time";

type Option<V> = { label: string; value: V; icon?: Icon };

const onChat: Option<ChatAction>[] = [
  ...[
    ChatAction.DRAFT,
    ChatAction.PIN,
    ChatAction.ARCHIVE,
    ChatAction.HIDE,
    ChatAction.MUTE,
    ChatAction.READ,
    ChatAction.CALL,
    ChatAction.PREVIEW,
    ChatAction.NEW_WINDOW,
  ].map((value) => ({ label: looks[value]?.label ?? "", icon: looks[value]?.icon, value })),
  { label: "Nothing", value: ChatAction.NONE, icon: Close },
];

const middleClicks: Choice<ChatAction>[] = [
  { label: "Open in a new window", value: ChatAction.NEW_WINDOW },
  { label: "Open here", value: ChatAction.OPEN },
  { label: "Nothing", value: ChatAction.NONE },
  ...onChat
    .filter((o) => ![ChatAction.NEW_WINDOW, ChatAction.NONE].includes(o.value))
    .map((o) => ({ ...o, old: true })),
];

const onMessage: Option<MessageAction>[] = [
  { label: "Answer", value: MessageAction.QUOTE, icon: Reply },
  { label: "Forward", value: MessageAction.FORWARD, icon: Forward },
  { label: "Remind me", value: MessageAction.REMIND, icon: Clock },
  { label: "Copy", value: MessageAction.COPY, icon: Copy },
  { label: "Topic", value: MessageAction.TOPIC, icon: Tag },
  { label: "My top emoji", value: MessageAction.LIKE, icon: Emoji },
  { label: "Pin", value: MessageAction.PIN, icon: Pin },
  { label: "Star", value: MessageAction.STAR, icon: Star },
  { label: "Edit", value: MessageAction.EDIT, icon: Pencil },
  { label: "Delete", value: MessageAction.DELETE, icon: Trash },
  { label: "Mark as unread", value: MessageAction.UNREAD, icon: Hide },
  { label: "Select many", value: MessageAction.SELECT, icon: Check },
  { label: "All actions", value: MessageAction.MENU, icon: More },
  { label: "Back", value: MessageAction.BACK, icon: Back },
  { label: "Nothing", value: MessageAction.NONE, icon: Close },
];

const pickNote = "Pick what each gesture does. “Nothing” is also a choice.";
const emojiNote = "“My top emoji” is the reaction you use most.";

const percent = (n: number) => `${n}%`;

export function GesturesPage(props: { settings: Settings; set: SetOptions; error: string }) {
  const t = useTheme();
  const { settings: s, set } = props;
  const { chat, message } = gesturesOf(s);
  const touch: {
    title: string;
    chat: ChatAction;
    setChat: (v: ChatAction) => void;
    message: MessageAction;
    setMessage: (v: MessageAction) => void;
    options?: Option<ChatAction>[];
  }[] = [
    {
      title: "Swipe right",
      chat: chat.right,
      setChat: (chatSwipeRight) => set({ chatSwipeRight }),
      message: message.right,
      setMessage: (messageSwipe) => set({ messageSwipe }),
    },
    {
      title: "Long swipe right",
      chat: chat.longRight,
      setChat: (chatLongRight) => set({ chatLongRight }),
      message: message.longRight,
      setMessage: (messageLongRight) => set({ messageLongRight }),
    },
    {
      title: "Swipe left",
      chat: chat.left,
      setChat: (chatSwipeLeft) => set({ chatSwipeLeft }),
      message: message.left,
      setMessage: (messageSwipeLeft) => set({ messageSwipeLeft }),
    },
    {
      title: "Long swipe left",
      chat: chat.longLeft,
      setChat: (chatLongLeft) => set({ chatLongLeft }),
      message: message.longLeft,
      setMessage: (messageLongLeft) => set({ messageLongLeft }),
    },
    {
      title: "Double tap",
      chat: chat.double,
      setChat: (chatDoubleTap) => set({ chatDoubleTap }),
      message: message.double,
      setMessage: (messageDoubleTap) => set({ messageDoubleTap }),
    },
    {
      title: "Press and hold",
      chat: chat.hold,
      setChat: (chatHold) => set({ chatHold }),
      message: message.hold,
      setMessage: (messageHold) => set({ messageHold }),
    },
    {
      title: "Two fingers up",
      chat: chat.twoFingers,
      setChat: (twoFingersUp) => set({ twoFingersUp }),
      message: message.twoFingers,
      setMessage: (messageTwoFingers) => set({ messageTwoFingers }),
      options: [
        {
          label: "Next unread",
          value: ChatAction.NEXT_UNREAD,
          icon: looks[ChatAction.NEXT_UNREAD]?.icon,
        },
        { label: "Nothing", value: ChatAction.NONE, icon: Close },
      ],
    },
  ];
  const phone = useWindowDimensions().width < 600;
  // The name of a gesture takes 30 of 100 parts.
  const part = (flexGrow: number) => ({ flexGrow, flexShrink: 1, flexBasis: 0, minWidth: 0 });
  const head = (text: string) => (
    <T size={13} weight="medium" muted style={{ ...part(35), textAlign: "center" }}>
      {text}
    </T>
  );
  const pageSwipe = (
    <OnOff
      title="Swipe right on a page"
      subtitle="Also left in an open chat, beside the messages"
      on="Back"
      no={s.noPageSwipe}
      onChange={(noPageSwipe) => set({ noPageSwipe })}
    />
  );
  return (
    <>
      <Column width={432} grow={1.35}>
        <ErrorText text={props.error} />
        <Try settings={s} />
        {phone ? (
          <>
            <Section title="On a chat" note={pickNote}>
              <Card>
                {touch.map((g) => (
                  <OptionRow key={g.title} title={g.title}>
                    <Select
                      label={g.title}
                      options={g.options ?? onChat}
                      value={g.chat}
                      onChange={g.setChat}
                    />
                  </OptionRow>
                ))}
                {pageSwipe}
              </Card>
            </Section>
            <Section title="On a message" note={emojiNote}>
              <Card>
                {touch.map((g) => (
                  <OptionRow key={g.title} title={g.title} name={`Message ${g.title.toLowerCase()}`}>
                    <Select
                      label={`Message ${g.title.toLowerCase()}`}
                      options={onMessage}
                      value={g.message}
                      onChange={g.setMessage}
                    />
                  </OptionRow>
                ))}
              </Card>
            </Section>
          </>
        ) : (
          <Section title="Touch" note={`${pickNote} ${emojiNote}`}>
            <Card>
              <View
                style={{
                  flexDirection: "row",
                  alignItems: "center",
                  gap: 12,
                  paddingHorizontal: 6,
                  paddingVertical: 10,
                  backgroundColor: t.panel,
                }}
              >
                <T size={13} weight="medium" muted style={{ ...part(30), paddingLeft: 10 }}>
                  Gesture
                </T>
                {head("On a chat")}
                {head("On a message")}
              </View>
              {touch.map((g) => (
                <View
                  key={g.title}
                  role="group"
                  aria-label={g.title}
                  style={{
                    flexDirection: "row",
                    alignItems: "center",
                    gap: 12,
                    minHeight: 52,
                    paddingHorizontal: 6,
                    paddingVertical: 4,
                  }}
                >
                  <T weight="medium" style={{ ...part(30), paddingLeft: 10 }}>
                    {g.title}
                  </T>
                  <View style={part(35)}>
                    <Select
                      wide
                      tight
                      label={g.title}
                      options={g.options ?? onChat}
                      value={g.chat}
                      onChange={g.setChat}
                    />
                  </View>
                  <View style={part(35)}>
                    <Select
                      wide
                      tight
                      label={`Message ${g.title.toLowerCase()}`}
                      options={onMessage}
                      value={g.message}
                      onChange={g.setMessage}
                    />
                  </View>
                </View>
              ))}
              {pageSwipe}
            </Card>
          </Section>
        )}
      </Column>
      <Column width={320}>
        <Section title="Feel">
          <Card>
            <OptionRow title="Swipe distance" subtitle="How far before it acts">
              <Slider
                label="Swipe distance"
                from={15}
                to={60}
                step={5}
                value={s.swipeDistance || 30}
                text={percent}
                onChange={(swipeDistance) => set({ swipeDistance })}
              />
            </OptionRow>
            <OptionRow title="Long swipe starts at">
              <Slider
                label="Long swipe"
                from={40}
                to={90}
                step={5}
                value={s.longSwipe || 60}
                text={percent}
                onChange={(longSwipe) => set({ longSwipe })}
              />
            </OptionRow>
            <OptionRow title="Vibrate">
              <Select
                label="Vibrate"
                options={[
                  { label: "Same as device", value: false },
                  { label: "Off", value: true },
                ]}
                value={s.noVibration}
                onChange={(noVibration) => set({ noVibration })}
              />
            </OptionRow>
            <OptionRow title="Double tap and hold speed">
              <Select
                label="Double tap and hold speed"
                options={[
                  { label: "Same as device", value: TapSpeed.UNSPECIFIED },
                  { label: "Slow", value: TapSpeed.SLOW },
                  { label: "Fast", value: TapSpeed.FAST },
                ]}
                value={s.tapSpeed}
                onChange={(tapSpeed) => set({ tapSpeed })}
              />
            </OptionRow>
            <OptionRow title="Undo after a gesture">
              <Slider
                label="Undo after a gesture"
                from={0}
                to={30}
                value={s.gestureUndoSeconds ?? 5}
                text={(n) => (n === 0 ? "Off" : `${n} s`)}
                onChange={(gestureUndoSeconds) => set({ gestureUndoSeconds })}
              />
            </OptionRow>
            <SwitchRow
              title="Swap left and right"
              subtitle="For the left hand"
              on={s.swapSides}
              onChange={(swapSides) => set({ swapSides })}
            />
          </Card>
        </Section>
        <Section title="Mouse and trackpad">
          <Card>
            <OnOff
              title="Two-finger swipe on a chat"
              on="Same as touch"
              off="Off"
              no={s.noTrackpadSwipe}
              onChange={(noTrackpadSwipe) => set({ noTrackpadSwipe })}
            />
            <OptionRow title="Middle click">
              <Select
                hideIcon
                label="Middle click"
                options={middleClicks}
                value={chat.middle}
                onChange={(middleClick) => set({ middleClick })}
              />
            </OptionRow>
            <OptionRow title="Drag a chat onto another" subtitle="Hold it there for a moment">
              <Select
                label="Drag a chat onto another"
                value={s.noDragMerge ? "nothing" : s.dragMakesTeam ? "team" : "merge"}
                onChange={(v) => set({ noDragMerge: v === "nothing", dragMakesTeam: v === "team" })}
                options={[
                  { label: "Merge them", value: "merge" },
                  { label: "Make a team", value: "team" },
                  { label: "Nothing", value: "nothing" },
                ]}
              />
            </OptionRow>
            <OptionRow title="Drop a file on a chat">
              <Select
                label="Drop a file on a chat"
                value={s.noDropFiles ? "nothing" : s.askOnDrop ? "ask" : "attach"}
                onChange={(v) => set({ noDropFiles: v === "nothing", askOnDrop: v === "ask" })}
                options={[
                  { label: "Attach, do not send", value: "attach" },
                  { label: "Ask what to do", value: "ask" },
                  { label: "Nothing", value: "nothing", old: true },
                ]}
              />
            </OptionRow>
            <OnOff
              title="Point at a chat"
              on="Show Archive, Pin, Draft"
              no={s.noHoverActions}
              onChange={(noHoverActions) => set({ noHoverActions })}
            />
          </Card>
        </Section>
        <Section title="On a picture or video, full screen" note="They work with the buttons hidden too.">
          <Card>
            {viewerGestures.map(([gesture, does]) => (
              <OptionRow key={gesture} title={gesture}>
                <T size={14} muted>
                  {does}
                </T>
              </OptionRow>
            ))}
          </Card>
        </Section>
        <Section title="Composer">
          <Card>
            <OnOff
              title="Hold the send button"
              on="Send later"
              no={s.noHoldSend}
              onChange={(noHoldSend) => set({ noHoldSend })}
            />
            <OnOff
              title="Swipe the network icon"
              subtitle="Look at the icon before you send"
              on="Next network"
              no={!s.composerSwipe}
              onChange={(no) => set({ composerSwipe: !no })}
            />
            <OptionRow title="Pull down on the list">
              <Select
                label="Pull down on the list"
                options={[
                  { label: "Search", value: PullAction.UNSPECIFIED },
                  { label: "Refresh", value: PullAction.REFRESH },
                  { label: "Nothing", value: PullAction.NONE },
                  { label: "Quick access", value: PullAction.QUICK_ACCESS, old: true },
                ]}
                value={s.pullDown}
                onChange={(pullDown) => set({ pullDown })}
              />
            </OptionRow>
          </Card>
        </Section>
      </Column>
    </>
  );
}

/** The viewer always does the same, so there is nothing to select. */
const viewerGestures = [
  ["Tap once", "Hide or show the buttons"],
  ["Double tap a picture", "Zoom in, then out"],
  ["Double tap a video", "10 seconds back or on"],
  ["Swipe left or right", "Next or previous"],
  ["Swipe down", "Close"],
  ["Two fingers", "Zoom"],
  ["Press and hold", "All actions"],
] as const;

/** One action, or nothing. */
function OnOff(props: {
  title: string;
  subtitle?: string;
  on: string;
  off?: string;
  no: boolean;
  onChange: (no: boolean) => void;
}) {
  return (
    <OptionRow title={props.title} subtitle={props.subtitle}>
      <Select
        label={props.title}
        options={[
          { label: props.on, value: false },
          { label: props.off ?? "Nothing", value: true },
        ]}
        value={props.no}
        onChange={props.onChange}
      />
    </OptionRow>
  );
}

const example = timestampFromDate(fromClock(2027, 0, 5, 9 * 60 + 12));

/** Two example chats that take the swipes, and only tell their action. One is open on each side. */
function Try(props: { settings: Settings }) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const { chat: g } = gesturesOf(props.settings);
  // The row that took the last swipe, and its action.
  const [last, setLast] = useState<{ row: number; label: string }>();
  const [right, longRight, left, longLeft] = props.settings.swapSides
    ? [g.left, g.longLeft, g.right, g.longRight]
    : [g.right, g.longRight, g.left, g.longLeft];
  const side = (action: ChatAction, row: number): SwipeSide | undefined => {
    const look = looks[action];
    return look && { ...look, run: () => setLast({ row, label: look.label }) };
  };
  const name = (action: ChatAction) => looks[action]?.label.toLowerCase() ?? "nothing";
  const rows = [
    { way: "Right", short: right, long: longRight, open: 104 },
    { way: "Left", short: left, long: longLeft, open: -104 },
  ];
  return (
    <Section
      title="Try it"
      note={phone ? "A gesture never sends a message to a person. It opens the composer." : undefined}
    >
      <View style={{ gap: 14 }}>
        {rows.map((r, i) => (
          <View key={r.way} style={{ gap: 8 }}>
            <View style={{ borderRadius: t.radius, borderWidth: 1, borderColor: t.line, overflow: "hidden" }}>
              <Swipe
                trackpad
                rest={looks[r.short] || looks[r.long] ? r.open : 0}
                right={side(right, i)}
                longRight={side(longRight, i)}
                left={side(left, i)}
                longLeft={side(longLeft, i)}
              >
                <View
                  // A screen reader needs the example one time only.
                  {...(i === 0
                    ? { role: "img" as const, "aria-label": "An example chat" }
                    : { "aria-hidden": true })}
                  style={{
                    minHeight: 72,
                    flexDirection: "row",
                    alignItems: "center",
                    gap: 12,
                    paddingHorizontal: 12,
                    paddingVertical: 8,
                    backgroundColor: t.surface,
                    cursor: "pointer",
                  }}
                >
                  <Avatar name="Noor Haddad" size={46} />
                  <View style={{ flex: 1, minWidth: 0, gap: 1 }}>
                    <View style={{ flexDirection: "row", justifyContent: "space-between", gap: 8 }}>
                      <T weight="medium" lines={1} style={{ flexShrink: 1 }}>
                        Noor Haddad
                      </T>
                      <T size={13} muted>
                        {time(example)}
                      </T>
                    </View>
                    <View style={{ flexDirection: "row", alignItems: "center", gap: 7 }}>
                      <Net network="telegram" />
                      <T size={14} muted lines={1} style={{ flexShrink: 1 }}>
                        Yes, if we take the legs off.
                      </T>
                    </View>
                  </View>
                </View>
              </Swipe>
            </View>
            <View aria-live="polite">
              <T size={13} muted>
                {last?.row === i ? `That was: ${last.label}. ` : ""}
                {r.way}: {name(r.short)}, then {name(r.long)}
              </T>
            </View>
          </View>
        ))}
      </View>
    </Section>
  );
}
