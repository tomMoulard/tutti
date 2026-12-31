import { useEffect, useState } from "react";
import { View } from "react-native";
import { carriers, useChatSearch } from "./Forward";
import { sizeText } from "./files";
import type { Chat, Network } from "./gen/tutti/v1/tutti_pb";
import { Avatar, Card, ErrorText, ListRow, Sheet, T } from "./kit";
import { chatKey } from "./prefs";
import { readShared, type Shared } from "./shell";
import { useTheme } from "./theme";

/**
 * Asks for the chat of what another app of the phone shared. The chat then
 * opens with the files and the text in its composer. Nothing leaves here: the
 * user selects the network there, and sends it or not.
 */
export function ShareSheet(props: {
  shared: Shared;
  /** The chats of the list. A hidden chat is there only while the hidden chats are open. */
  chats: Chat[];
  networks: Network[];
  onOpen: (target: Chat["target"], files: File[]) => void;
  /** The user does not want it. The shared things are forgotten. */
  onClose: () => void;
}) {
  const t = useTheme();
  const { shared, networks } = props;
  // Undefined while the phone gives the files.
  const [files, setFiles] = useState<File[]>();
  const [problems, setProblems] = useState<Record<number, string>>({});
  useEffect(() => {
    let stopped = false;
    const read = async () => {
      const got: File[] = [];
      const failed: Record<number, string> = {};
      for (const [at, file] of shared.files.entries()) {
        if (file.error) continue;
        try {
          got.push(await readShared(shared, at));
        } catch (e) {
          failed[at] = (e as Error).message;
        }
        if (stopped) return;
      }
      setProblems(failed);
      setFiles(got);
    };
    void read();
    return () => {
      stopped = true;
    };
  }, [shared]);
  const { shown, field } = useChatSearch(props.chats);
  const label = (id: string) => networks.find((n) => n.id === id)?.label ?? id;
  const empty = files?.length === 0 && shared.text === "";
  return (
    <Sheet title="Send to" onClose={props.onClose}>
      <View style={{ backgroundColor: t.panel, borderRadius: t.radius, padding: 14, gap: 6 }}>
        {shared.files.map((f, at) => {
          const problem = f.error ?? problems[at];
          return (
            // Two files can have the same name, and the app keeps their order.
            <View key={at} style={{ gap: 2 }}>
              <T size={14} weight="medium" lines={1}>
                {f.name}
                {f.size >= 0 && !problem ? `, ${sizeText(f.size)}` : ""}
              </T>
              <ErrorText text={problem} />
            </View>
          );
        })}
        {shared.text !== "" && <T lines={4}>{shared.text}</T>}
      </View>
      {empty ? (
        <T muted>Tutti has nothing to send. Close this window.</T>
      ) : (
        <>
          <View role="status">
            <T size={14} muted>
              {files
                ? "Select a chat. You can still change the message there, and nothing leaves before you send it."
                : "The phone gives the files to Tutti."}
            </T>
          </View>
          {field}
          <Card>
            {shown.map((c) => {
              const person = c.target.case === "personId";
              const all = c.networks.map(label);
              const off = person && carriers(c, networks, (files?.length ?? 0) > 0).length === 0;
              return (
                <ListRow
                  key={chatKey(c)}
                  left={<Avatar name={c.title} of={c.target} group={!person} size={36} />}
                  title={c.title}
                  subtitle={off ? `${all.join(" and ")} cannot carry files` : all.join(", ")}
                  onPress={files && !off ? () => props.onOpen(c.target, files) : undefined}
                />
              );
            })}
          </Card>
        </>
      )}
    </Sheet>
  );
}
