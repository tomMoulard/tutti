import { useContext } from "react";
import { useWindowDimensions, View } from "react-native";
import type { Chat, ChatOrder } from "./gen/tutti/v1/tutti_pb";
import { ArrowDown, Check, Read, Rows, Send } from "./icons";
import { type Anchor, MenuLine, MenuRow, MenuSwitch, MenuTitle, Popover, Sheet } from "./kit";
import { ownOrders, withSectionOrder } from "./order";
import { PrefsContext } from "./prefs";
import { markChatsRead } from "./read";
import { type Group, hidden } from "./Sections";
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

/** What the user can do with a section of the chat list. */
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
  const { sectionOrders, emptySections } = useContext(PrefsContext);
  const phone = useWindowDimensions().width < 600;
  const { group: g, run, onClose } = props;
  const unread = g.chats.filter((c) => c.unread > 0);
  const act = (choice: () => unknown) => () => {
    onClose();
    choice();
  };
  const setOrder = (order?: ChatOrder) =>
    act(() => run(() => changeHere(`The order of ${g.title} is changed`, withSectionOrder(g.id, order))));
  const hideWhenEmpty = (hides: boolean) =>
    changeHere(hides ? `${g.title} hides when it is empty` : `${g.title} always shows`, (s) => {
      const others = s.emptySections.filter((id) => id !== g.id);
      return { emptySections: hides ? others : [...others, g.id] };
    });
  const rows = (
    <>
      {unread.length > 0 && (
        <>
          <MenuRow
            low={!phone}
            label="Mark all as read"
            left={<Read size={18} color={t.ink} />}
            onPress={act(() => run(() => markAllRead(g.title, unread)))}
          />
          <MenuLine />
        </>
      )}
      <View role="group" aria-label="Order of the chats">
        <MenuTitle text="Order of the chats" />
        {ownOrders.map((o) => {
          const on = sectionOrders[g.id] === o.value;
          return (
            <MenuRow
              low={!phone}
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
      {props.onUp && (
        <MenuRow
          low={!phone}
          label="Move up"
          left={<Send size={18} color={t.ink} />}
          onPress={act(props.onUp)}
        />
      )}
      {props.onDown && (
        <MenuRow
          low={!phone}
          label="Move down"
          left={<ArrowDown size={18} color={t.ink} />}
          onPress={act(props.onDown)}
        />
      )}
      <MenuRow
        low={!phone}
        label="Organise sections"
        left={<Rows size={18} color={t.ink} />}
        onPress={act(props.onOrganise)}
      />
      {g.id !== hidden && (
        <>
          <MenuLine />
          <MenuSwitch
            low={!phone}
            label="Hide when empty"
            on={!emptySections.includes(g.id)}
            onChange={(hides) => act(() => run(() => hideWhenEmpty(hides)))()}
          />
        </>
      )}
    </>
  );
  return phone ? (
    <Sheet title={g.title} onClose={onClose}>
      <View>{rows}</View>
    </Sheet>
  ) : (
    <Popover anchor={props.anchor} label={g.title} width={230} radius={16} onClose={onClose}>
      {rows}
    </Popover>
  );
}
