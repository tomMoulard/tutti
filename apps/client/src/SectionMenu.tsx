import { useContext } from "react";
import { useWindowDimensions, View } from "react-native";
import type { Chat, ChatOrder } from "./gen/tutti/v1/tutti_pb";
import { Check, Down, Grip, Read, Send } from "./icons";
import { type Anchor, MenuLine, MenuRow, MenuTitle, Popover, Sheet } from "./kit";
import { Low } from "./kit/low";
import { orders, withSectionOrder } from "./order";
import { PrefsContext } from "./prefs";
import { markChatsRead } from "./read";
import type { Group } from "./Sections";
import { useTheme } from "./theme";
import { changeHere, offerUndo } from "./undo";

/** Marks what the list shows as read. */
async function markAllRead(title: string, unread: Chat[]) {
  await markChatsRead(unread);
  const count = unread.reduce((n, c) => n + c.unread, 0);
  offerUndo({
    text: `${title}: ${count} ${count === 1 ? "message" : "messages"} marked as read`,
    always: true,
  });
}

/** The rows of the sheet are easy to press with a finger. */
const inSheet = { height: 46, size: 15 };

/** What the user can do with a section of the chat list. A phone moves it on the page of the sections. */
export function SectionMenu(props: {
  group: Group;
  anchor: Anchor;
  /** Absent when the section cannot move there. */
  onUp?: () => void;
  onDown?: () => void;
  onOrganise: () => void;
  run: (f: () => Promise<unknown>) => unknown;
  onClose: () => void;
}) {
  const t = useTheme();
  const { sectionOrders, chatOrder } = useContext(PrefsContext);
  const phone = useWindowDimensions().width < 600;
  const { group: g, run, onClose } = props;
  const unread = g.chats.filter((c) => c.unread > 0);
  const act = (choice: () => unknown) => () => {
    onClose();
    choice();
  };
  const order = sectionOrders[g.id] ?? chatOrder;
  const setOrder = (order: ChatOrder) =>
    act(() => run(() => changeHere(`The order of ${g.title} is changed`, withSectionOrder(g.id, order))));
  const look = phone ? inSheet : {};
  const moves = phone ? inSheet : { height: 44 };
  const rows = (
    <Low value>
      {unread.length > 0 && (
        <>
          <MenuRow
            {...look}
            label="Mark all as read"
            left={<Read size={18} color={t.ink} />}
            onPress={act(() => run(() => markAllRead(g.title, unread)))}
          />
          <MenuLine />
        </>
      )}
      <View role="group" aria-label="Order of the chats">
        <MenuTitle text="Order of the chats" />
        {orders.map((o) => {
          const on = order === o.value;
          return (
            <MenuRow
              {...look}
              key={o.label}
              label={o.label}
              checked={on}
              left={<View style={{ width: 18 }}>{on && <Check size={18} color={t.ink} />}</View>}
              onPress={setOrder(o.value)}
            />
          );
        })}
      </View>
      <MenuLine />
      {!phone && props.onUp && (
        <MenuRow
          {...moves}
          label="Move up"
          left={<Send size={18} color={t.ink} />}
          onPress={act(props.onUp)}
        />
      )}
      {!phone && props.onDown && (
        <MenuRow
          {...moves}
          label="Move down"
          left={<Down size={18} color={t.ink} />}
          onPress={act(props.onDown)}
        />
      )}
      <MenuRow
        {...moves}
        label="Organise sections"
        left={!phone && <Grip size={18} color={t.ink} />}
        onPress={act(props.onOrganise)}
      />
    </Low>
  );
  return phone ? (
    <Sheet title={g.title} onClose={onClose}>
      <View>{rows}</View>
    </Sheet>
  ) : (
    <Popover
      end
      gap={2}
      anchor={{ ...props.anchor, width: props.anchor.width - 4 }}
      label={g.title}
      width={230}
      radius={16}
      onClose={onClose}
    >
      {rows}
    </Popover>
  );
}
