import { View } from "react-native";
import { api, useAction, useLive } from "./api";
import { Contacts } from "./Contacts";
import { ChangeKind, type Chat, type MergeSuggestion, type Person } from "./gen/tutti/v1/tutti_pb";
import { Button, Card, ErrorText, ListRow, Net, Row, Section, SwitchRow, T } from "./kit";
import type { Common } from "./Rules";
import { BlockedPeople } from "./Safety";
import { placeName } from "./targets";

/** The option for the questions about two chats of one person. */
export function SuggestRow(props: Common) {
  return (
    <SwitchRow
      title="Suggest chats of the same person"
      subtitle="It always asks before a merge"
      on={!props.settings.noMergeSuggestions}
      onChange={(on) => props.set({ noMergeSuggestions: !on })}
    />
  );
}

/** The merges: what Tutti suggests, and what the user did. */
export function People(props: Common & { chats: Chat[] }) {
  const { data, error } = useLive("suggestions", [ChangeKind.CHAT, ChangeKind.DIRECTORY], (hub) =>
    hub.listMergeSuggestions({}),
  );
  const { data: merges } = useLive("merges", [ChangeKind.DIRECTORY], (hub) => hub.listMerges({}));
  const { run, error: undoError } = useAction();
  const suggestions = data?.suggestions ?? [];
  const merged = merges?.merges ?? [];
  return (
    <>
      <Contacts>
        <Card>
          <SwitchRow
            title="Update contacts by itself"
            subtitle="Once a day, when you open Tutti. Only from the device that gave its contacts last."
            on={!props.settings.noContactUpdates}
            onChange={(on) => props.set({ noContactUpdates: !on })}
          />
        </Card>
      </Contacts>
      <Section
        title="Is this the same person?"
        note="Merge two entries of one person to get one chat. You can undo it."
      >
        <Card>
          <SuggestRow {...props} />
          {suggestions.map((s) => (
            <Suggestion key={`${s.keep?.id}/${s.merge?.id}`} suggestion={s} />
          ))}
          {data && suggestions.length === 0 && !props.settings.noMergeSuggestions && (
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
                    space="roomy"
                    label="Split"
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
      <BlockedPeople chats={props.chats} />
    </>
  );
}

const networks = (p: Person) => [...new Set(p.identities.map((i) => i.network))];

function Suggestion(props: { suggestion: MergeSuggestion }) {
  const { run, error, busy } = useAction();
  const { keep, merge, reason } = props.suggestion;
  if (!keep || !merge) return null;
  const title = keep.name === merge.name ? keep.name : `${keep.name} and ${merge.name}`;
  return (
    <View role="region" aria-label={`Same person: ${title}`} style={{ padding: 16, gap: 12 }}>
      <View style={{ gap: 6 }}>
        <T weight="medium">{title}</T>
        {/* The two entries are on one line when they fit. */}
        <View style={{ flexDirection: "row", flexWrap: "wrap", columnGap: 12, rowGap: 6 }}>
          {[keep, merge].map((p) => (
            <View key={p.id} style={{ flexDirection: "row", alignItems: "center", gap: 6, maxWidth: "100%" }}>
              {networks(p).map((n) => (
                <Net key={n} network={n} />
              ))}
              <T size={14} muted lines={1} style={{ flexShrink: 1 }}>
                {p.name}, {p.identities.map(placeName).filter(Boolean).join(", ")}
              </T>
            </View>
          ))}
        </View>
        <T size={14} muted>
          {reason}
        </T>
      </View>
      <Row>
        <Button
          kind="solid"
          label="Merge"
          disabled={busy}
          onPress={() => void run(() => api.mergePersons({ keepPersonId: keep.id, mergePersonId: merge.id }))}
        />
        <Button
          kind="quiet"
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
