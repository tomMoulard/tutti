import { useState } from "react";
import { useWindowDimensions } from "react-native";
import { receiptsNote } from "./delivery";
import { onlyTouch, tellsWifi, thisDevice } from "./device";
import { EmojiMenu } from "./Emoji";
import { speeds, useVoiceSpeed } from "./files";
import {
  AssistantLevel,
  type Chat,
  type ChatView,
  FollowThreads,
  MailReply,
  type Network,
  ReplyBy,
  SaveFiles,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import { Plus } from "./icons";
import {
  Button,
  Card,
  type Choice,
  Column,
  ErrorText,
  Folded,
  ListRow,
  OptionRow,
  Row,
  Section,
  Segments,
  Select,
  Slider,
  SwitchRow,
  T,
} from "./kit";
import { LanguageSelect } from "./LanguageSheet";
import {
  deviceLanguage,
  flipLanguage,
  languageNames,
  ofDevice,
  ownName,
  readLanguages,
  translateInto,
} from "./languages";
import { isStopped, levelEverywhere, withDrafts } from "./levels";
import { orders } from "./order";
import { reactionsOf, sendKey } from "./prefs";
import { type Common, failNote, failOptions } from "./Rules";
import { allGroups, SectionsSheet, useSections } from "./Sections";
import type { SetOptions } from "./Settings";
import { SpeechSheet } from "./SpeechSheet";
import { fileChoices } from "./saving";
import { canAskPlace } from "./shell";
import { canHear, possibleVoice, speechPacks } from "./speech";
import { TranslationSheet } from "./Translation";
import { translationPacks, whyNotHere } from "./translateHere";
import { useViewCount, ViewSheet } from "./Views";

/** No number of days, for the photos that stay in Tutti. */
const never = -1;
const quiet = [14, 30, 90, 180];
/** The days without a message, when the user turns "Archive quiet chats" on. */
const usualQuiet = 30;

export const replyRules: Choice<ReplyBy | "used">[] = [
  { label: "Network of the last message", value: ReplyBy.UNSPECIFIED },
  { label: "The one I use most", value: ReplyBy.MOST_USED },
  { label: "Ask each time", value: ReplyBy.ASK },
  { label: "Network that I used last", value: "used", old: true },
];
export const replyRule = (s: Settings) =>
  s.replyBy || (s.replyByLastUsed ? ("used" as const) : ReplyBy.UNSPECIFIED);

/** The option for the threads that Tutti builds. */
export function QuoteThreadsRow(props: Common) {
  return (
    <SwitchRow
      title="Build threads from quotes"
      subtitle="WhatsApp, SMS, Telegram and others"
      on={!props.settings.quotesInChat}
      onChange={(on) => props.set({ quotesInChat: !on })}
    />
  );
}

/** The option for a draft of the assistant, until the user stops the assistant. */
export function AutoDraftRow(
  props: Common & {
    /** Without the last point. */
    open?: boolean;
  },
) {
  const level = levelEverywhere(props.settings);
  if (isStopped(props.settings)) return null;
  const own = `A network or a chat can have its own choice${props.open ? "" : "."}`;
  return (
    <SwitchRow
      title="Write a draft when a message arrives"
      subtitle={
        level === AssistantLevel.ALONE ? `Now the assistant sends a reply. ${own}` : `Everywhere. ${own}`
      }
      on={level === AssistantLevel.ASK}
      onChange={(on) => props.set(withDrafts(on))}
    />
  );
}

/** Selects the keys that send a message. */
export function SendKeys(props: Common & { roomy?: boolean; fill?: boolean }) {
  const { roomy, fill } = props;
  const key = sendKey();
  const mac = typeof navigator !== "undefined" && /Mac|iP(hone|ad)/.test(navigator.platform);
  return (
    <Segments
      high={roomy && "row"}
      fill={fill}
      value={props.settings[key]}
      onChange={(on) => props.set({ [key]: on })}
      options={[
        { label: "↵", hint: "Enter", width: roomy ? 40 : 38, value: true },
        { label: mac ? "⌘ ↵" : "Ctrl ↵", hint: "Command and Enter", width: roomy ? 56 : 54, value: false },
      ]}
    />
  );
}

/** The page "Chats and messages". */
export function ChatsPage(props: {
  settings: Settings;
  set: SetOptions;
  chats: Chat[];
  networks: Network[];
  error: string;
  canTranscribe: boolean;
  freeTranslation: boolean;
}) {
  const { settings: s, set, chats, networks } = props;
  const [sheet, setSheet] = useState<"sections" | { view?: ChatView }>();
  const [speed, setSpeed] = useVoiceSpeed();
  const count = useViewCount(chats);
  const read = readLanguages(s);
  // The list can change while the sheet is open, so a place in it is not enough.
  const edited = typeof sheet === "object" ? sheet.view : undefined;
  const at = edited
    ? s.views.findIndex((v) => v === edited || (v.name === edited.name && v.query === edited.query))
    : s.views.length;
  const names = allGroups(chats, useSections())
    .filter((g) => g.id !== "archived")
    .map((g) => g.title)
    .join(", ");
  const phone = useWindowDimensions().width < 600;
  const filters = (
    <Section
      title="Your filters"
      note="A filter is a search that you keep. It shows when you open the search."
    >
      {s.views.length > 0 && (
        <Card>
          {s.views.map((v, i) => (
            <ListRow
              // Two filters can have the same name.
              key={`${i}/${v.name}`}
              title={v.name}
              subtitle={v.query}
              right={
                <Row gap={4} wrap={false}>
                  <T size={14} muted>
                    {count(v.query)}
                  </T>
                  <Button
                    space="roomy"
                    kind="quiet"
                    label="Edit"
                    hint={`Edit ${v.name}`}
                    onPress={() => setSheet({ view: v })}
                  />
                </Row>
              }
            />
          ))}
        </Card>
      )}
      <Row>
        <Button
          space="roomy"
          icon={Plus}
          label="New filter"
          disabled={s.views.length >= 20}
          onPress={() => setSheet({})}
        />
      </Row>
    </Section>
  );
  const undoSend = (
    <OptionRow title="Undo send" subtitle="Holds each message">
      <Slider
        label="Undo send"
        from={0}
        // An older version permitted 60 seconds.
        to={Math.max(30, s.undoSendSeconds)}
        step={5}
        value={s.undoSendSeconds}
        text={(n) => (n ? `${n} s` : "Off")}
        onChange={(undoSendSeconds) => set({ undoSendSeconds })}
      />
    </OptionRow>
  );
  const newEmail = (
    <OptionRow title="Email from the main chat">
      <Select
        label="Email from the main chat"
        value={s.newEmail}
        onChange={(newEmail) => set({ newEmail })}
        options={[
          { label: "In the newest thread", value: false },
          { label: "As a new email", value: true },
        ]}
      />
    </OptionRow>
  );
  const rare = (
    <Folded>
      <Card>
        {!phone && (
          <OptionRow title="Open a thread" subtitle="On a large window">
            <Select
              label="Open a thread"
              value={s.threadsFull}
              onChange={(threadsFull) => set({ threadsFull })}
              options={[
                { label: "Beside the chat", value: false },
                { label: "In the place of the chat", value: true },
              ]}
            />
          </OptionRow>
        )}
        <OptionRow title="The line “New” goes away">
          <Select
            label="The line “New” goes away"
            value={s.newLineStays}
            onChange={(newLineStays) => set({ newLineStays })}
            options={[
              { label: "When I answer", value: false },
              { label: "When I leave the chat", value: true },
            ]}
          />
        </OptionRow>
        <SwitchRow
          title="Show drafts that are ready"
          subtitle="A mark on each chat with a message in its field"
          on={!s.hideDrafts}
          onChange={(on) => set({ hideDrafts: !on })}
        />
        {s.archiveAfterDays > 0 && (
          <OptionRow title="Archive a quiet chat after" subtitle="A new message brings a chat back">
            <Select
              label="Archive a quiet chat after"
              value={s.archiveAfterDays}
              onChange={(archiveAfterDays) => set({ archiveAfterDays })}
              options={[...new Set([...quiet, s.archiveAfterDays])]
                .toSorted((a, b) => a - b)
                .map((n) => ({ label: `${n} days`, value: n }))}
            />
          </OptionRow>
        )}
        {phone ? undoSend : newEmail}
        <OptionRow title="Quick reactions" subtitle={phone ? "" : "The mouse shows the first three"}>
          <Row gap={2} wrap={false}>
            {reactionsOf(s).map((emoji, i, all) => (
              <EmojiMenu
                // Two places can hold the same emoji.
                key={`${i}-${emoji}`}
                onPick={(e) => set({ quickReactions: all.with(i, e) })}
              >
                {(open) => (
                  <Button
                    kind="quiet"
                    label={emoji}
                    hint={`Quick reaction ${i + 1}, ${emoji}`}
                    onPress={open}
                  />
                )}
              </EmojiMenu>
            ))}
          </Row>
        </OptionRow>
        <TranslationPlace
          settings={s}
          free={props.freeTranslation}
          onChange={(translateOnDevice) => set({ translateOnDevice })}
        />
        <OptionRow title="Save files by itself" subtitle="Up to 10 MB, before you open them">
          <Select
            label="Save files by itself"
            value={s.saveFiles || SaveFiles.NEVER}
            onChange={(saveFiles) => set({ saveFiles })}
            options={fileChoices}
          />
        </OptionRow>
        {!s.noVoiceText && (
          <VoicePlace
            settings={s}
            hubCan={props.canTranscribe}
            onChange={(voiceTextOnDevice) => set({ voiceTextOnDevice })}
          />
        )}
      </Card>
      <Section
        title="What other people see"
        note="Each network can have its own value, in Rules by network. SMS and email have no such signals."
      >
        <Card>
          <SwitchRow
            title="Tell people that you read their message"
            subtitle={receiptsNote}
            on={s.readReceipts}
            onChange={(readReceipts) => set({ readReceipts })}
          />
          <SwitchRow
            title="Show when you are typing"
            on={s.typingSignal}
            onChange={(typingSignal) => set({ typingSignal })}
          />
        </Card>
      </Section>
    </Folded>
  );
  return (
    <>
      <Column width={400}>
        <ErrorText text={props.error} />
        <Section title="Chat list">
          <Card>
            <OptionRow title="Order" subtitle="A section can have its own">
              <Select
                label="Order"
                value={s.chatOrder}
                onChange={(chatOrder) => set({ chatOrder })}
                options={orders}
              />
            </OptionRow>
            <SwitchRow
              title="New messages from VIPs at the top"
              subtitle="Of their section"
              on={!s.noVipFirst}
              onChange={(on) => set({ noVipFirst: !on })}
            />
            <SwitchRow
              title="Keep the order while you look"
              subtitle="New messages do not move the list"
              on={s.keepOrder}
              onChange={(keepOrder) => set({ keepOrder })}
            />
            <OptionRow title="Sections" subtitle={names}>
              <Button
                space="roomy"
                label="Organise"
                hint="Organise the sections"
                onPress={() => setSheet("sections")}
              />
            </OptionRow>
            {phone && <QuoteThreadsRow settings={s} set={set} />}
            <OptionRow title="Show threads" subtitle={phone ? "Email and Slack" : "Slack, Teams and email"}>
              <Select
                label="Show threads"
                value={s.repliesInChat}
                onChange={(repliesInChat) => set({ repliesInChat })}
                options={[
                  { label: "Under the first message", value: false },
                  { label: "In the chat", value: true },
                ]}
              />
            </OptionRow>
            {!phone && <QuoteThreadsRow settings={s} set={set} />}
            <OptionRow title="Follow a thread" subtitle="New replies show in Threads">
              <Select
                label="Follow a thread"
                value={s.followThreads}
                onChange={(followThreads) => set({ followThreads })}
                options={[
                  {
                    label: "When I write in it",
                    hint: "And each thread of one person",
                    value: FollowThreads.UNSPECIFIED,
                  },
                  { label: "Always", value: FollowThreads.ALL },
                  { label: "Only when I ask", value: FollowThreads.NONE },
                ]}
              />
            </OptionRow>
            <OptionRow title="Lines of text for each chat">
              <Segments
                high="row"
                value={s.hidePreviews ? 0 : s.longPreviews ? 2 : 1}
                onChange={(n) => set({ hidePreviews: n === 0, longPreviews: n === 2 })}
                options={[0, 1, 2].map((n) => ({ label: `${n}`, hint: `Lines of text: ${n}`, value: n }))}
              />
            </OptionRow>
            <AutoDraftRow settings={s} set={set} />
            <SwitchRow
              title="Archive quiet chats"
              subtitle={`After ${s.archiveAfterDays || usualQuiet} days without a message`}
              on={s.archiveAfterDays > 0}
              onChange={(on) => set({ archiveAfterDays: on ? usualQuiet : 0 })}
            />
            <OptionRow title="Open Tutti on">
              <Select
                label="Open Tutti on"
                value={s.openActivity ? "activity" : s.openLastChat ? "chat" : "list"}
                onChange={(on) => set({ openActivity: on === "activity", openLastChat: on === "chat" })}
                options={[
                  { label: "Last chat", value: "chat" },
                  { label: "Chat list", value: "list" },
                  { label: "Activity", value: "activity" },
                ]}
              />
            </OptionRow>
          </Card>
        </Section>
        {!phone && filters}
      </Column>
      <Column width={400}>
        <Section title="Writing and sending">
          <Card>
            {onlyTouch() ? (
              <SwitchRow
                title="Return key sends"
                subtitle="Off: it starts a new line"
                on={s.phoneEnterSends}
                onChange={(phoneEnterSends) => set({ phoneEnterSends })}
              />
            ) : (
              <OptionRow title="Send with">
                <SendKeys roomy settings={s} set={set} />
              </OptionRow>
            )}
            {!phone && undoSend}
            <OptionRow title="Reply by">
              <Select
                label="Reply by"
                value={replyRule(s)}
                onChange={(v) => v !== "used" && set({ replyBy: v, replyByLastUsed: false })}
                options={replyRules}
              />
            </OptionRow>
            {phone && newEmail}
            <OptionRow
              below
              title="Reply to an email with several people"
              subtitle="You can change it for each reply"
            >
              <Segments
                fill
                value={s.mailReply}
                onChange={(mailReply) => set({ mailReply })}
                options={[
                  { label: "Everyone", value: MailReply.UNSPECIFIED },
                  { label: "Sender only", value: MailReply.SENDER },
                  { label: "Ask me", value: MailReply.ASK },
                ]}
              />
            </OptionRow>
            <OptionRow
              title="Warn before a reply to many people"
              subtitle="Also when someone outside your company joins"
            >
              <Select
                label="Warn before a reply to many people"
                value={s.warnPeople}
                onChange={(warnPeople) => set({ warnPeople })}
                options={[
                  { label: "More than 5", value: 5 },
                  { label: "More than 10", value: 0 },
                  { label: "More than 20", value: 20 },
                  { label: "Never", value: -1 },
                ]}
              />
            </OptionRow>
            <SwitchRow
              title="Ask before a first message"
              subtitle="When a network is new for a person"
              on={s.askFirst}
              onChange={(askFirst) => set({ askFirst })}
            />
            <OptionRow title="If sending fails" subtitle={s.sendTries ? failNote : ""}>
              <Select
                label="If sending fails"
                value={s.sendTries}
                onChange={(sendTries) => set({ sendTries })}
                options={failOptions(s.sendTries)}
              />
            </OptionRow>
            <OptionRow title="Correct spelling">
              <Select
                label="Correct spelling"
                value={s.noSpelling ? "off" : s.alwaysSpelling ? "on" : "device"}
                onChange={(v) => set({ noSpelling: v === "off", alwaysSpelling: v === "on" })}
                options={[
                  { label: "Same as device", value: "device" },
                  { label: "On", value: "on" },
                  { label: "Off", value: "off" },
                ]}
              />
            </OptionRow>
            <SwitchRow
              title="Turn :) into an emoji"
              on={s.textEmoji}
              onChange={(textEmoji) => set({ textEmoji })}
            />
            <SwitchRow
              title="Use Markdown"
              subtitle="Bold, lists and code"
              on={!s.plainText}
              onChange={(on) => set({ plainText: !on })}
            />
            <OptionRow title="When you forward, say who wrote it">
              <Select
                label="When you forward, say who wrote it"
                value={s.askForward ? "ask" : s.forwardSilent ? "no" : "yes"}
                onChange={(v) => set({ askForward: v === "ask", forwardSilent: v === "no" })}
                options={[
                  { label: "Yes", value: "yes" },
                  { label: "No", value: "no" },
                  { label: "Ask each time", value: "ask" },
                ]}
              />
            </OptionRow>
          </Card>
        </Section>
        <Section
          title="Translation"
          note={`${whoTranslates(s.translateOnDevice, props.freeTranslation)} Each chat can have its own language.`}
        >
          <Card>
            <SwitchRow
              title="Translate messages"
              subtitle={`The original stays one ${phone ? "tap" : "click"} away`}
              on={s.autoTranslate}
              onChange={(autoTranslate) => set({ autoTranslate })}
            />
            <OptionRow title="Into">
              <LanguageSelect
                label="Translate into"
                title="Translate into"
                text={s.translateInto === ofDevice ? "Same as device" : ownName(translateInto(s))}
                first={[
                  { label: "Same as device", detail: `${ownName(deviceLanguage(s))} now`, value: ofDevice },
                ]}
                selected={[s.translateInto || translateInto(s)]}
                onPick={(into) => set({ translateInto: into })}
              />
            </OptionRow>
            <OptionRow title="Languages you read" subtitle="Tutti does not translate these">
              <LanguageSelect
                label="Languages you read"
                title="Languages you read"
                text={read.length > 2 ? `${read.length} languages` : read.map(ownName).join(", ")}
                selected={read}
                onPick={(name) => set(flipLanguage(name))}
              />
            </OptionRow>
          </Card>
        </Section>
        <Section title="Files and previews">
          <Card>
            <SwitchRow
              title="Show link previews"
              on={!s.hideLinkPreviews}
              onChange={(on) => set({ hideLinkPreviews: !on })}
            />
            <OptionRow title="Play videos and GIFs" subtitle={autoplayNote(s)}>
              <Select
                label="Play videos and GIFs"
                value={s.autoplay ? (s.autoplayOnWifi ? "wifi" : "yes") : "no"}
                onChange={(v) => set({ autoplay: v !== "no", autoplayOnWifi: v === "wifi" })}
                options={[
                  { label: phone ? "When I tap" : "When I click", value: "no" },
                  { label: "By themselves", value: "yes" },
                  { label: "On Wi-Fi only", value: "wifi", old: !phone },
                ]}
              />
            </OptionRow>
            <OptionRow
              title="Save photos to the camera roll"
              subtitle={phone ? "Each chat can differ" : "On the phone. Each chat can differ."}
            >
              <Select
                label="Save photos to the camera roll"
                value={s.cameraRoll ? s.cameraRollAfterDays : never}
                onChange={(days) =>
                  set({ cameraRoll: days !== never, cameraRollAfterDays: Math.max(days, 0) })
                }
                options={[
                  { label: "Never", value: never },
                  { label: "At once", value: 0 },
                  { label: "After 1 day", value: 1 },
                  { label: "After 1 week", value: 7 },
                  { label: "After 1 month", value: 30 },
                ]}
              />
            </OptionRow>
            <OptionRow
              title="Save files in"
              subtitle={canAskPlace() ? "" : `This ${thisDevice()} selects the place`}
            >
              <Select
                label="Save files in"
                value={s.askSavePlace}
                onChange={(askSavePlace) => set({ askSavePlace })}
                options={[
                  { label: "Same as device", value: false },
                  { label: "Ask me each time", value: true },
                ]}
              />
            </OptionRow>
            <SwitchRow
              title="Voice messages as text"
              on={!s.noVoiceText}
              onChange={(on) => set({ noVoiceText: !on })}
            />
            <OptionRow title="Voice speed">
              <Segments
                high="row"
                value={speed}
                onChange={setSpeed}
                options={speeds.map((n) => ({ label: `${n}×`, hint: `Voice speed ${n}`, value: n }))}
              />
            </OptionRow>
            <SwitchRow
              title="Remove the place from photos"
              subtitle="Before they leave"
              on={!s.keepPhotoPlace}
              onChange={(on) => set({ keepPhotoPlace: !on })}
            />
          </Card>
        </Section>
        {phone && filters}
        {rare}
      </Column>
      {sheet === "sections" && (
        <SectionsSheet chats={chats} networks={networks} onClose={() => setSheet(undefined)} />
      )}
      {typeof sheet === "object" && at >= 0 && (
        <ViewSheet
          views={s.views}
          at={at}
          count={count}
          onChange={(views) => {
            set({ views });
            setSheet(undefined);
          }}
          onClose={() => setSheet(undefined)}
        />
      )}
    </>
  );
}

/** Selects who writes the voice messages as text. The device needs a download first. */
const autoplayNote = (s: Settings) => {
  if (!s.autoplay) return undefined;
  return s.autoplayOnWifi && !tellsWifi() ? "This phone does not tell if it uses Wi-Fi" : "Without sound";
};

function VoicePlace(props: { settings: Settings; hubCan: boolean; onChange: (onDevice: boolean) => void }) {
  const { settings, hubCan, onChange } = props;
  const [asks, setAsks] = useState(false);
  const mine = speechPacks.useKept();
  const languages = languageNames(mine?.flatMap((f) => f.languages) ?? []);
  const onDevice = possibleVoice(settings, hubCan).voiceTextOnDevice;
  const about = [
    settings.voiceTextOnDevice && !onDevice && "This device is too old for it, or has too little memory.",
    !hubCan && "The computer of Tutti needs the programs whisper-cpp and ffmpeg first.",
    hubCan && !onDevice && "The computer of Tutti writes them. No other service hears them.",
    onDevice && `The text stays on this device. ${languages || "It needs a download first"}.`,
  ];
  const select = (device: boolean) => {
    if (device && canHear() && !languages) setAsks(true);
    else onChange(device);
  };
  return (
    <>
      <OptionRow below title="Voice messages become text" subtitle={about.filter(Boolean).join(" ")}>
        <Row gap={6}>
          {onDevice && (
            <Button
              kind="quiet"
              label="Languages"
              hint="Get languages for voice messages"
              onPress={() => setAsks(true)}
            />
          )}
          <Select
            label="Voice messages become text"
            value={onDevice}
            onChange={select}
            options={[
              { label: "On the server", value: false },
              { label: "On this device", value: true },
            ]}
          />
        </Row>
      </OptionRow>
      {asks && <SpeechSheet onClose={() => setAsks(false)} onDone={() => onChange(true)} />}
    </>
  );
}

/** Selects who translates the messages. A device asks before the download of each language. */
function TranslationPlace(props: {
  settings: Settings;
  free: boolean;
  onChange: (onDevice: boolean) => void;
}) {
  const [asks, setAsks] = useState(false);
  const mine = translationPacks.useKept() ?? [];
  const languages = languageNames(mine.flatMap((f) => f.languages));
  const onDevice = props.settings.translateOnDevice;
  const into = translateInto(props.settings);
  const problem = whyNotHere(into);
  const about = problem
    ? `${problem} No message goes to a server.`
    : `${languages || "Each language needs a download first"}.`;
  return (
    <>
      <OptionRow below={onDevice} title="Where Tutti translates" subtitle={onDevice ? about : undefined}>
        <Row gap={6}>
          {onDevice && !problem && (
            <Button
              kind="quiet"
              label="Languages"
              hint="Get languages for translations"
              onPress={() => setAsks(true)}
            />
          )}
          <Select
            label="Where Tutti translates"
            value={onDevice}
            onChange={props.onChange}
            options={[
              { label: props.free ? "On the server" : "With the assistant", value: false },
              { label: "On this device", value: true },
            ]}
          />
        </Row>
      </OptionRow>
      {asks && <TranslationSheet into={into} onClose={() => setAsks(false)} />}
    </>
  );
}

/** Who gets the messages for a translation. */
function whoTranslates(onDevice: boolean, free: boolean): string {
  if (onDevice) return "This device translates, and your messages stay on it.";
  if (free) return "It is free, and the messages stay on the computer of Tutti.";
  return "The model of the assistant translates.";
}
