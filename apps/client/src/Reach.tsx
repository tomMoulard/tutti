import { type ReactNode, useState } from "react";
import { useAction, useLive } from "./api";
import { ChangeKind, type Chat } from "./gen/tutti/v1/tutti_pb";
import { Avatar, Card, ErrorText, Field, MenuRow, Sheet, T } from "./kit";
import { firstOnes } from "./order";
import { changeChat, chatKey } from "./prefs";

/** Selects some chats, for an option that each of them has. */
export function ChatsSheet(props: {
  title: string;
  text: string;
  chats: Chat[];
  isOn: (c: Chat) => boolean;
  onChange: (c: Chat, on: boolean) => Promise<unknown>;
  onClose: () => void;
}) {
  const { isOn } = props;
  const { run, error } = useAction();
  const [search, setSearch] = useState("");
  // The rows keep their place while the user changes them.
  const [first] = useState(() => new Set(props.chats.filter(isOn).map(chatKey)));
  const found = firstOnes(
    props.chats.filter((c) => c.title.toLowerCase().includes(search.trim().toLowerCase())),
    (c) => first.has(chatKey(c)),
  );
  return (
    <Sheet title={props.title} onClose={props.onClose}>
      <T muted>{props.text}</T>
      <ErrorText text={error} />
      <Field label="Search" hideLabel placeholder="Search" value={search} onChangeText={setSearch} />
      <Card>
        {found.slice(0, 50).map((c) => (
          <MenuRow
            key={chatKey(c)}
            label={c.title}
            left={
              <Avatar
                name={c.title}
                of={c.target}
                group={c.target.case === "teamId"}
                size={30}
                selected={isOn(c)}
              />
            }
            selected={isOn(c)}
            onPress={() => void run(() => props.onChange(c, !isOn(c)))}
          />
        ))}
      </Card>
    </Sheet>
  );
}

const alwaysTells = (c: Chat) => c.options?.alwaysNotify ?? false;

/** The people who tell the user in each space and in the quiet hours, and the sheet that selects them. */
export function useReach(): { names: string; change: () => void; sheet: ReactNode } {
  const { data } = useLive("reach", [ChangeKind.CHAT, ChangeKind.DIRECTORY], (hub) =>
    hub.listChats({ allSpaces: true }),
  );
  const [isOpen, setOpen] = useState(false);
  return {
    names:
      data?.chats
        .filter(alwaysTells)
        .map((c) => c.title)
        .join(", ") || "Nobody",
    change: () => setOpen(true),
    sheet: isOpen && data && (
      <ChatsSheet
        title="Who can still reach you"
        text="These chats tell you in every space, and also in the quiet hours."
        chats={data.chats}
        isOn={alwaysTells}
        onChange={(c, alwaysNotify) => changeChat(c, { alwaysNotify }, true)}
        onClose={() => setOpen(false)}
      />
    ),
  };
}
