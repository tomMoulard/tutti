import type { Chat } from "./gen/tutti/v1/tutti_pb";
import { StarFull } from "./icons";
import { Card, SwitchRow } from "./kit";
import { useTheme } from "./theme";

export const isVip = (c: Chat) => c.options?.vip ?? false;

/** The mark of a VIP. */
export function VipMark(props: { size: number }) {
  return <StarFull size={props.size} color={useTheme().ink} />;
}

/** The switch that makes a person a VIP. */
export function VipCard(props: { on: boolean; onChange: (vip: boolean) => void }) {
  return (
    <Card>
      <SwitchRow
        left={<VipMark size={18} />}
        title="VIP"
        subtitle="You always get a notification. The chat shows even in a closed section."
        {...props}
      />
    </Card>
  );
}
