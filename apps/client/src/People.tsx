import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { Contacts } from "./Contacts";
import { ChangeKind, type MergeSuggestion, type Person } from "./gen/tutti/v1/tutti_pb";
import { useTheme } from "./theme";
import { Avatar, Button, Card, ErrorText, ListRow, Row, Section, T } from "./ui";

/** The merges: what Tutti suggests, and what the user did. */
export function People() {
  const { data, error } = useLive("suggestions", [ChangeKind.CHAT, ChangeKind.DIRECTORY], () =>
    api.listMergeSuggestions({}),
  );
  const { data: merges } = useLive("merges", [ChangeKind.DIRECTORY], () => api.listMerges({}));
  const { run, error: undoError } = useAction();
  const suggestions = data?.suggestions ?? [];
  const merged = merges?.merges ?? [];
  return (
    <>
      <Contacts />
      <Section title="Same person?" note="Merge two entries of one person to get one chat. You can undo it.">
        <Card>
          {suggestions.map((s) => (
            <Suggestion key={`${s.keep?.id}/${s.merge?.id}`} suggestion={s} />
          ))}
          {data && suggestions.length === 0 && (
            <View style={{ padding: 14 }}>
              <T muted>Tutti has no suggestions.</T>
            </View>
          )}
        </Card>
        <ErrorText text={error} />
      </Section>
      {merged.length > 0 && (
        <Section title="Merged">
          <Card>
            {merged.map((m) => (
              <ListRow
                key={m.id}
                title={m.mergedName}
                right={
                  <Button
                    small
                    label="Undo merge"
                    hint={`Undo the merge of ${m.mergedName}`}
                    onPress={() => void run(() => api.undoMerge({ mergeId: m.id }))}
                  />
                }
              />
            ))}
          </Card>
          <ErrorText text={undoError} />
        </Section>
      )}
    </>
  );
}

const networks = (p: Person) => [...new Set(p.identities.map((i) => i.network))];

function Suggestion(props: { suggestion: MergeSuggestion }) {
  const t = useTheme();
  const { run, error, busy } = useAction();
  const { keep, merge, reason } = props.suggestion;
  if (!keep || !merge) return null;
  const title = keep.name === merge.name ? keep.name : `${keep.name} and ${merge.name}`;
  return (
    <View role="region" aria-label={`Same person: ${title}`} style={{ padding: 14, gap: 12 }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: 12 }}>
        <View style={{ flexDirection: "row" }}>
          <Avatar name={keep.name} networks={networks(keep)} size={38} />
          <View style={{ marginLeft: -10, borderRadius: 19, backgroundColor: t.surface }}>
            <Avatar name={merge.name} networks={networks(merge)} size={38} />
          </View>
        </View>
        <View style={{ flex: 1, minWidth: 0 }}>
          <T weight="medium">{title}</T>
          <T size={13} muted>
            {reason}
          </T>
        </View>
      </View>
      <Row>
        <Button
          small
          kind="solid"
          label="Merge"
          disabled={busy}
          onPress={() => void run(() => api.mergePersons({ keepPersonId: keep.id, mergePersonId: merge.id }))}
        />
        <Button
          small
          label="Not the same"
          disabled={busy}
          onPress={() =>
            void run(() => api.dismissMergeSuggestion({ personId: keep.id, otherPersonId: merge.id }))
          }
        />
      </Row>
      <ErrorText text={error} />
    </View>
  );
}
