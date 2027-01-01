import { View } from "react-native";
import { type Icon, More } from "./icons";
import { Card, IconButton, ListRow, Section, Sheet, T, Tap } from "./kit";
import { sizes } from "./theme";

export type Item = {
  label: string;
  /** What it is for. */
  about?: string;
  icon?: Icon;
  off?: boolean;
  run: () => void;
};
export type Group = { title: string; items: Item[] };

/** The column with each part of a workflow, on a large screen. */
export function Palette(props: {
  groups: Group[];
  /** The column is wide enough for each text on one line. */
  roomy: boolean;
}) {
  return (
    <View
      role="group"
      aria-label="Steps"
      style={{
        paddingHorizontal: props.roomy ? 16 : 12,
        paddingVertical: props.roomy ? 18 : 12,
        gap: 14,
      }}
    >
      {props.groups.map((g) => (
        <View key={g.title} style={{ gap: 6 }}>
          <T size={13} muted>
            {g.title}
          </T>
          {g.items.map((i) => (
            <PaletteItem key={i.label} {...i} high={props.roomy} />
          ))}
        </View>
      ))}
    </View>
  );
}

function PaletteItem(props: Item & { high: boolean }) {
  return (
    <Tap
      kind="card"
      corner="control"
      edge="faint"
      label={props.label}
      disabled={props.off}
      onPress={props.run}
      style={{ minHeight: props.high ? sizes.touch : 40, justifyContent: "center", paddingHorizontal: 12 }}
    >
      <T size={14} weight="medium">
        {props.label}
      </T>
    </Tap>
  );
}

/** The same parts on a phone. A part that is not possible at this place is not in the list. */
export function AddSheet(props: {
  title: string;
  groups: Group[];
  /** Opens the steps that few workflows need. */
  onMore?: () => void;
  onClose: () => void;
}) {
  return (
    <Sheet
      title={props.title}
      beside={props.onMore && <IconButton label="More steps" icon={More} onPress={props.onMore} />}
      onClose={props.onClose}
    >
      <View style={{ gap: 20 }}>
        {props.groups
          .map((g) => ({ ...g, items: g.items.filter((i) => !i.off) }))
          .filter((g) => g.items.length > 0)
          .map((g) => (
            <Section near key={g.title} title={g.title}>
              <Card>
                {g.items.map((i) => (
                  <ListRow key={i.label} icon={i.icon} title={i.label} subtitle={i.about} onPress={i.run} />
                ))}
              </Card>
            </Section>
          ))}
      </View>
    </Sheet>
  );
}
