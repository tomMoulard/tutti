import { timestampMs } from "@bufbuild/protobuf/wkt";
import { useContext } from "react";
import { useWindowDimensions, View } from "react-native";
import { api } from "./api";
import type { Chat, ChatOrder } from "./gen/tutti/v1/tutti_pb";
import { ArrowDown, Check, Read, Rows, Send } from "./icons";
import { type Anchor, MenuRow, Popover, Sheet, T } from "./kit";
import { ownOrders, setSectionOrder } from "./order";
import { PrefsContext } from "./prefs";
import type { Group } from "./Sections";
import { useTheme } from "./theme";
import { offerUndo } from "./undo";

/** Marks what the list shows as read. A message that arrives now stays unread. */
async function markAllRead(title: string, unread: Chat[]) {
  const ids = (kind: "personId" | "teamId") =>
    unread.flatMap(({ target }) => (target.case === kind ? [target.value] : []));
  const until = unread.flatMap((c) => c.lastAt ?? []).toSorted((a, b) => timestampMs(b) - timestampMs(a))[0];
  await api.markChatsRead({ personIds: ids("personId"), teamIds: ids("teamId"), until });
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
  const { sectionOrders } = useContext(PrefsContext);
  const phone = useWindowDimensions().width < 600;
  const { group: g, run, onClose } = props;
  const unread = g.chats.filter((c) => c.unread > 0);
  const act = (choice: () => unknown) => () => {
    onClose();
    choice();
  };
  const setOrder = (order?: ChatOrder) => act(() => run(() => setSectionOrder(g.id, order)));
  const line = (
    <View style={{ height: 1, marginVertical: 6, marginHorizontal: 12, backgroundColor: t.line }} />
  );
  const rows = (
    <>
      {unread.length > 0 && (
        <>
          <MenuRow
            label="Mark all as read"
            left={<Read size={18} color={t.ink} />}
            onPress={act(() => run(() => markAllRead(g.title, unread)))}
          />
          {line}
        </>
      )}
      <View role="group" aria-label="Order of the chats">
        <T size={13} muted style={{ paddingVertical: 4, paddingHorizontal: 12 }}>
          Order of the chats
        </T>
        {ownOrders.map((o) => {
          const on = sectionOrders[g.id] === o.value;
          return (
            <MenuRow
              key={o.label}
              label={o.label}
              checked={on}
              left={<View style={{ width: 18 }}>{on && <Check size={18} color={t.ink} />}</View>}
              onPress={setOrder(o.value)}
            />
          );
        })}
      </View>
      {line}
      {props.onUp && (
        <MenuRow label="Move up" left={<Send size={18} color={t.ink} />} onPress={act(props.onUp)} />
      )}
      {props.onDown && (
        <MenuRow label="Move down" left={<ArrowDown size={18} color={t.ink} />} onPress={act(props.onDown)} />
      )}
      <MenuRow
        label="Organise sections"
        left={<Rows size={18} color={t.ink} />}
        onPress={act(props.onOrganise)}
      />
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
