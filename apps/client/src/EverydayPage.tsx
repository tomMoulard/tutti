import { AutoDraftRow, QuoteThreadsRow, replyRule, replyRules, SendKeys } from "./ChatsPage";
import { fontsInUse } from "./FontsPage";
import { type Chat, type GetSettingsResponse, MailReply, type Settings } from "./gen/tutti/v1/tutti_pb";
import { Card, Column, ErrorText, ListRow, OptionRow, Section, Segments, SwitchRow, T } from "./kit";
import { densities, own, themes } from "./LookPage";
import { ownName, translateInto } from "./languages";
import { type Amount, amountOf, waysOf } from "./notify";
import { showOption, type Tab } from "./options";
import { orders } from "./order";
import { SuggestRow } from "./People";
import { LockOnLeaveRow } from "./PrivacyPage";
import { changeSettings } from "./prefs";
import { useReach } from "./Reach";
import { type Common, notifications, quietText } from "./Rules";
import { textPx, useTheme } from "./theme";
import { offerUndo } from "./undo";

const amounts: { label: string; value: Amount }[] = [
  { label: "Everything", value: "everything" },
  { label: "People", value: "people" },
  { label: "Nothing", value: "nothing" },
];

const mailReplies: Record<MailReply, string> = {
  [MailReply.UNSPECIFIED]: "Reply to everyone",
  [MailReply.SENDER]: "Reply to the sender only",
  [MailReply.ASK]: "Ask me",
};

/** When no notification makes a sound, from the options of the page "Notifications". */
function quietNow(s: Settings): string {
  const { quiet, ignoreDeviceQuiet } = notifications(s);
  if (quiet) return quietText(quiet);
  return ignoreDeviceQuiet ? "Never" : "As on this device";
}

const labelOf = <V,>(options: { label: string; value: V }[], value: V) =>
  options.find((o) => o.value === value)?.label ?? "";

/** The page "Everyday settings". Each option is also on the page of its group. */
export function EverydayPage(
  props: Common & {
    current: GetSettingsResponse;
    chats: Chat[];
    error: string;
    phone: boolean;
    /** There is space for two columns. */
    columns: boolean;
    onTab: (tab: Tab) => void;
  },
) {
  const { settings: s, set, phone } = props;
  const { hasPassphrase, unlocked } = props.current;
  const t = useTheme();
  const reach = useReach();
  const row = (title: string, value: string, onPress: () => void) => (
    <ListRow
      title={title}
      hint={`${title}: ${value}`}
      opens
      right={
        <T size={14} muted lines={1} style={{ maxWidth: "60%" }}>
          {value}
        </T>
      }
      onPress={onPress}
    />
  );
  const link = (title: string, value: string, tab: Tab, option: string) =>
    row(title, value, () => {
      props.onTab(tab);
      showOption(option, t.ink);
    });
  const notifyMe = (amount: Amount) => {
    const before = notifications(s).ways;
    const change = (ways: typeof before) =>
      changeSettings((now) => ({ notifications: { ...notifications(now), ways } }));
    set((now) => ({ notifications: { ...notifications(now), ways: waysOf(amount) } }));
    offerUndo({ text: `Notify me: ${labelOf(amounts, amount)}`, always: true, run: () => change(before) });
  };
  const look = (
    <Section title="Look">
      <Card>
        <OptionRow title="Theme" below={phone}>
          <Segments fill={phone} value={s.theme} onChange={(theme) => set({ theme })} options={themes} />
        </OptionRow>
        <OptionRow title="Spacing" below={phone}>
          <Segments
            fill={phone}
            value={s.density}
            onChange={(density) => set({ density })}
            options={densities}
          />
        </OptionRow>
        {link("Text size", own(s) ? `${Math.round(textPx(s))} px` : "As on this device", "look", "Text")}
        {row("Fonts", `${fontsInUse(s, props.chats)} in use`, () => props.onTab("fonts"))}
        <OptionRow title="Language of Tutti">
          <T size={14} muted>
            English
          </T>
        </OptionRow>
      </Card>
    </Section>
  );
  const notify = (
    <Section title="Notifications">
      <Card>
        <OptionRow title="Notify me" below={phone}>
          <Segments fill={phone} value={amountOf(s.notifications)} onChange={notifyMe} options={amounts} />
        </OptionRow>
        {link("Quiet hours", quietNow(s), "notifications", "Also every night")}
        {row("Who can still reach you", reach.names, reach.change)}
      </Card>
    </Section>
  );
  const hidden = props.chats.filter((c) => c.flags?.hidden).length;
  const privacy = (
    <Section title="Privacy">
      <Card>
        <LockOnLeaveRow current={props.current} settings={s} set={set} />
        <SwitchRow
          title="Tell people I read their message"
          subtitle="On networks that can"
          on={s.readReceipts}
          onChange={(readReceipts) => set({ readReceipts })}
        />
        {link("Hidden chats", hasPassphrase && !unlocked ? "Locked" : `${hidden}`, "privacy", "Hidden now")}
      </Card>
    </Section>
  );
  const chats = (
    <Section title="Chats">
      <Card>
        {link(
          "Translate messages",
          s.autoTranslate ? `Into ${ownName(translateInto(s))}` : "Off",
          "chats",
          "Translate messages",
        )}
        <AutoDraftRow settings={s} set={set} />
        <SuggestRow settings={s} set={set} />
        <QuoteThreadsRow settings={s} set={set} />
        {link("Order of the chats", labelOf(orders, s.chatOrder), "chats", "Order")}
      </Card>
    </Section>
  );
  const writing = (
    <Section title="Writing">
      <Card>
        <OptionRow title="Send with">
          <SendKeys settings={s} set={set} />
        </OptionRow>
        {link("Undo send", s.undoSendSeconds ? `${s.undoSendSeconds} seconds` : "Off", "chats", "Undo send")}
        {link("Reply by", labelOf(replyRules, replyRule(s)), "chats", "Reply by")}
        {link(
          "Email with several people",
          mailReplies[s.mailReply],
          "chats",
          "Reply to an email with several people",
        )}
      </Card>
    </Section>
  );
  return (
    <>
      {props.columns ? (
        <>
          <Column width={400}>
            <ErrorText text={props.error} />
            {look}
            {notify}
            {privacy}
          </Column>
          <Column width={400}>
            {chats}
            {writing}
          </Column>
        </>
      ) : (
        <Column width={400}>
          <ErrorText text={props.error} />
          {look}
          {chats}
          {writing}
          {notify}
          {privacy}
        </Column>
      )}
      {reach.sheet}
    </>
  );
}
